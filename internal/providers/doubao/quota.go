package doubao

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
)

// quotaResp 是额度接口的响应（2026-11-29 实测校准：真实路径为
// data.incentive_quota_section.*，非早期调研笔记里的 window_limit_section）。
type quotaResp struct {
	envelope
	Data struct {
		HasActiveSubscription bool `json:"has_active_subscription"`
		CurrentSubscription   struct {
			Status    int   `json:"status"`
			StartTime int64 `json:"start_time"`
			EndTime   int64 `json:"end_time"`
			Display   struct {
				ShortName   string `json:"short_name"`
				ProductName string `json:"product_name"`
			} `json:"display"`
		} `json:"current_subscription"`
		IncentiveQuota struct {
			EntitlementCount int  `json:"entitlement_count"`
			UsageExhausted   bool `json:"usage_exhausted"`
			Groups           []struct {
				FeatureGroupName string `json:"feature_group_name"`
				WindowLimits     []struct {
					WindowType  int     `json:"window_type"`
					UsedPercent float64 `json:"used_percent"`
					EndTime     int64   `json:"end_time"`
				} `json:"window_limits"`
			} `json:"window_limit_groups"`
		} `json:"incentive_quota_section"`
	} `json:"data"`
}

// quotaSummary 输出额度摘要。豆包该接口只给百分比与笔数，**不给绝对额度值**
// （客户端「可用额度 783」来自另一个尚未逆向的接口）——所以 Total 用剩余百分比表达，
// Detail 带笔数与已用比例，面板按 `%` 计价显示而不是混进积分。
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
	plan := out.Data.CurrentSubscription.Display.ShortName
	if plan == "" {
		plan = out.Data.CurrentSubscription.Display.ProductName
	}
	// 剩余百分比：对所有 window_limits 取最小剩余（最紧的那档才是用户真实可用空间）。
	remainMin := 100.0
	hasLimit := false
	var earliest time.Time
	for _, g := range out.Data.IncentiveQuota.Groups {
		for _, wl := range g.WindowLimits {
			hasLimit = true
			if r := 100 - wl.UsedPercent; r < remainMin {
				remainMin = r
			}
			if wl.EndTime > 0 {
				ts := time.UnixMilli(wl.EndTime)
				if earliest.IsZero() || ts.Before(earliest) {
					earliest = ts
				}
			}
		}
	}
	detail := map[string]float64{}
	if !hasLimit {
		remainMin = 0
	} else {
		detail["entitlement_count"] = float64(out.Data.IncentiveQuota.EntitlementCount)
	}
	return &core.Balance{
		Total:     remainMin,
		Currency:  "%",
		ExpiresAt: earliest,
		Detail:    detail,
	}, nil, nil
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
