package doubao

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
)

// quotaResp 是额度接口的响应（只取需要的字段，其余走 deepFind 兜底）。
type quotaResp struct {
	envelope
	Data struct {
		HasActiveSubscription bool `json:"has_active_subscription"`
		CurrentSubscription   struct {
			Status    int   `json:"status"`
			StartTime int64 `json:"start_time"` // 毫秒
			EndTime   int64 `json:"end_time"`   // 毫秒
			Display   struct {
				ShortName   string `json:"short_name"`
				ProductName string `json:"product_name"`
			} `json:"display"`
		} `json:"current_subscription"`
		MembershipDisplayName string `json:"membership_display_name"`
		WindowLimitSection    struct {
			Groups []struct {
				FeatureGroupName string `json:"feature_group_name"`
				WindowLimits     []struct {
					WindowType     int     `json:"window_type"` // 1=当前时段 2=近7天
					UsedPercent    float64 `json:"used_percent"`
					UsageExhausted bool    `json:"usage_exhausted"`
				} `json:"window_limits"`
			} `json:"window_limit_groups"`
		} `json:"window_limit_section"`
	} `json:"data"`
}

// quotaSummary 输出人类可读的额度摘要（豆包是百分比制，没有绝对积分）。
func (p *Provider) quotaSummary(ctx context.Context, cred *credentialView) (*core.Balance, *core.TaskResult, error) {
	hc := &httpClient{base: p.base, hc: sharedClient}
	var out quotaResp
	code, _, err := hc.do(ctx, http.MethodPost, pathQuota, cred.cookie, map[string]string{"product_line": "membership"}, &out)
	if err != nil {
		return nil, nil, err
	}
	if biz := codeOf(&out.envelope); biz != "" || code >= 400 {
		res := classify(core.TaskBalance, code, biz, out.Msg)
		return nil, res, nil
	}
	// 归一：豆包额度是窗口百分比，Total 用「剩余百分比均值」表达（0-100）。
	var remainAvg, n float64
	plan := out.Data.CurrentSubscription.Display.ShortName
	if plan == "" {
		plan = out.Data.CurrentSubscription.Display.ProductName
	}
	if plan == "" {
		plan = out.Data.MembershipDisplayName
	}
	for _, g := range out.Data.WindowLimitSection.Groups {
		for _, wl := range g.WindowLimits {
			if wl.WindowType == 1 { // 当前时段
				remainAvg += 100 - wl.UsedPercent
				n++
			}
		}
	}
	total := 0.0
	if n > 0 {
		total = remainAvg / n
	}
	detail := map[string]float64{}
	if n > 0 {
		detail["remaining_percent"] = total
	}
	b := &core.Balance{Total: total, Currency: "%", Detail: detail}
	if out.Data.CurrentSubscription.EndTime > 0 {
		b.ExpiresAt = time.UnixMilli(out.Data.CurrentSubscription.EndTime)
	}
	return b, nil, nil
}

// keepalive 触发滑动续期：GET /info/v2/ 不跟随重定向；响应 Set-Cookie 里的
// sessionid / sid_guard 回写凭据（滑动续期的核心）。页面内容本身不可判据。
func (p *Provider) keepalive(ctx context.Context, cred *credentialView) (*core.TaskResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+pathRenewProbe, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", uaDesktop)
	if cred.cookie != "" {
		req.Header.Set("Cookie", cred.cookie)
	}
	resp, err := sharedClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	drain(resp)
	updated := mergeSetCookies(cred.cookie, resp.Cookies())
	if updated != cred.cookie {
		cred.cookieNew = updated
	}
	return mk(core.TaskKeepalive, core.StatusSuccess,
		fmt.Sprintf("保活探针完成（HTTP %d，Cookie 已按需滑动续期）", resp.StatusCode), ""), nil
}
