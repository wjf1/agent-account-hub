package qoder

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
)

// campaign 是活动列表的单项（只取判定所需字段）。
type campaign struct {
	CampaignID        string `json:"campaignId"`
	CampaignKey       string `json:"campaignKey"`
	Name              string `json:"name"`
	ActionType        string `json:"actionType"`
	ClaimStatus       string `json:"claimStatus"`
	StartAt           int64  `json:"startAt"`
	EndAt             int64  `json:"endAt"`
	UnavailableReason string `json:"unavailableReason"`
	Benefit           struct {
		Kind   string  `json:"kind"`
		Amount float64 `json:"amount"`
	} `json:"benefit"`
}

// campaignsResp 是 GET campaigns 的响应（兼容顶层或 data 包裹，client.do 已处理包裹）。
type campaignsResp struct {
	ShowCampaign bool       `json:"showCampaign"`
	Claimable    bool       `json:"claimable"`
	Campaigns    []campaign `json:"campaigns"`
}

// epochNorm 把秒 / 毫秒时间戳归一成秒。
func epochNorm(v int64) int64 {
	if v > 1e12 { // 毫秒
		return v / 1000
	}
	return v
}

// roundStart 返回「今天本轮」的起点（东八区当日 10:00）。
// 一轮活动 = 当天 10:00 → 次日 09:59；startAt 在本轮起点之前的 CLAIMED 是昨天的。
func roundStart(now time.Time) time.Time {
	local := now.In(tzCST)
	dayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, tzCST)
	return dayStart.Add(10 * time.Hour)
}

// classifyCampaigns 把活动列表分成：今日可领 / 今日已领 / 其它。
// 注意：官方可能把已领活动的 actionType 降级成 VIEW_DETAILS，
// 所以「已领」归类必须先于 actionType 过滤。
func classifyCampaigns(list []campaign, now time.Time) (claimable []campaign, claimedToday *campaign) {
	rs := roundStart(now)
	for i := range list {
		c := &list[i]
		start := epochNorm(c.StartAt)
		todayRound := start >= rs.Unix() || start == 0 // 无时间戳的视为当轮
		isClaimed := c.ClaimStatus == claimStatusClaimed
		if isClaimed && todayRound && c.Benefit.Amount > 0 {
			if claimedToday == nil {
				claimedToday = c
			}
			continue
		}
		if c.ActionType != actionClaimBenefit || c.ClaimStatus != "CLAIMABLE" {
			continue
		}
		if c.Benefit.Kind != "" && c.Benefit.Kind != "CREDITS" {
			continue // 只领积分类，跳过券 / 兑换码
		}
		claimable = append(claimable, *c)
	}
	return claimable, claimedToday
}

// claimResp 是 POST claim 的响应。
type claimResp struct {
	Status      string `json:"status"`
	GrantID     string `json:"grantId"`
	ClaimedAt   string `json:"claimedAt"`
	Replayed    bool   `json:"replayed"`
	FailureCode string `json:"failureCode"`
	Benefit     struct {
		Amount float64 `json:"amount"`
	} `json:"benefit"`
}

// doCheckin 执行一次签到流程：拉列表 → 分类 → 领取。
// tokenProvider 用于 401 后续期重放（由 Provider 层注入 refresh 逻辑）。
func (c *client) doCheckin(ctx context.Context, token string, now time.Time) (*core.TaskResult, error) {
	list, raw, err := c.fetchCampaigns(ctx, token)
	if err != nil {
		return nil, err
	}
	if isSessionDead(raw) {
		return mkResult(core.StatusSessionDead, "凭据已失效，需重新授权", "TOKEN_EXPIRE"), nil
	}
	claimable, claimedToday := classifyCampaigns(list, now)
	if claimedToday != nil {
		return mkResult(core.StatusAlready,
			fmt.Sprintf("今日已领取 %.0f Credits", claimedToday.Benefit.Amount), claimedToday.CampaignKey), nil
	}
	if len(claimable) == 0 {
		// 未到 10:00 开窗或当天无活动。
		return mkResult(core.StatusPending, "暂无可领取的每日活动（可能未开窗）", ""), nil
	}
	// 通常只有一条每日 Credits 活动；有多条则全领，取第一条的结果做汇总。
	var last *core.TaskResult
	for _, cp := range claimable {
		res := c.claimOne(ctx, token, cp)
		last = res
		if res.Status == core.StatusSessionDead {
			return res, nil
		}
		time.Sleep(time.Second) // 相邻 claim 间隔 ≥1s
	}
	return last, nil
}

// fetchCampaigns 拉取活动列表；空列表重试 2 次（上游偶发返回空）。
func (c *client) fetchCampaigns(ctx context.Context, token string) ([]campaign, []byte, error) {
	h := campaignHeaders(token)
	var out campaignsResp
	var raw []byte
	var err error
	var code int
	for attempt := 0; attempt < 3; attempt++ {
		code, raw, err = c.do(ctx, http.MethodGet, pathCampaigns, h, nil, &out)
		if err != nil {
			return nil, raw, err
		}
		if code == http.StatusUnauthorized {
			return nil, raw, errUnauthorized
		}
		if code == http.StatusOK && len(out.Campaigns) > 0 {
			return out.Campaigns, raw, nil
		}
		if attempt < 2 {
			time.Sleep(time.Duration(attempt+1) * 800 * time.Millisecond)
		}
	}
	return out.Campaigns, raw, nil
}

// claimOne 领取单个活动并映射结果。
func (c *client) claimOne(ctx context.Context, token string, cp campaign) *core.TaskResult {
	h := campaignHeaders(token)
	h.Set("Content-Type", "application/json")
	var out claimResp
	code, raw, err := c.do(ctx, http.MethodPost, fmt.Sprintf(pathClaimFmt, cp.CampaignID), h, map[string]any{}, &out)
	if err != nil {
		return mkResult(core.StatusUnknown, "领取请求失败: "+err.Error(), "")
	}
	if code == http.StatusUnauthorized {
		return mkResult(core.StatusSessionDead, "凭据已失效", snippet(raw))
	}
	if isSessionDead(raw) {
		return mkResult(core.StatusSessionDead, "凭据已失效，需重新授权", snippet(raw))
	}
	switch {
	case out.Status == claimStatusClaimed && out.Replayed:
		return mkResult(core.StatusAlready, "今日已领取（幂等确认）", cp.CampaignKey)
	case out.Status == claimStatusClaimed || out.Status == "SUCCESS" || out.Status == "GRANTED":
		return mkAmountResult(core.StatusSuccess,
			fmt.Sprintf("领取成功 +%.0f Credits", out.Benefit.Amount), cp.CampaignKey, out.Benefit.Amount)
	case out.Status == "BLOCKED" || out.FailureCode != "":
		switch out.FailureCode {
		case failSamePerson:
			return mkResult(core.StatusBlocked, "同设备身份今日已领过（同人去重）", out.FailureCode)
		case failOutOfStock:
			return mkResult(core.StatusBlocked, "名额已发完，明日 10:00 再试", out.FailureCode)
		case failNotActive:
			return mkResult(core.StatusBlocked, "活动未开始或已结束", out.FailureCode)
		default:
			return mkResult(core.StatusBlocked, "平台拒绝: "+out.FailureCode, out.FailureCode)
		}
	default:
		return mkResult(core.StatusUnknown, fmt.Sprintf("未知领取状态（HTTP %d）: %s", code, snippet(raw)), cp.CampaignKey)
	}
}

// errUnauthorized 由 fetchCampaigns 抛给 Provider 层触发续期重放。
var errUnauthorized = fmt.Errorf("qoder: unauthorized")

func mkResult(st core.Status, msg, raw string) *core.TaskResult {
	return &core.TaskResult{Kind: core.TaskCheckin, Status: st, Message: msg, RawCode: raw, At: time.Now()}
}

func mkAmountResult(st core.Status, msg, raw string, amount float64) *core.TaskResult {
	r := mkResult(st, msg, raw)
	r.Amount = amount
	return r
}

var _ = strings.TrimSpace
