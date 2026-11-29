package qoder

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
)

// quotaBucket 是额度桶（userQuota / addOnQuota 共用形状）。
type quotaBucket struct {
	Used      float64 `json:"used"`
	Total     float64 `json:"total"`
	Remaining float64 `json:"remaining"`
}

// quotaUsage 是 GET /api/v2/quota/usage 的响应（camelCase）。
type quotaUsage struct {
	UserQuota         quotaBucket `json:"userQuota"`
	AddOnQuota        quotaBucket `json:"addOnQuota"`
	DedicatedPackages []struct {
		Name      string  `json:"name"`
		Remaining float64 `json:"remaining"`
		ExpiresAt int64   `json:"expiresAt"` // 毫秒；253402214400000 = 永不过期占位
		Available bool    `json:"available"`
	} `json:"dedicatedResourcePackages"`
	IsQuotaExceeded bool `json:"isQuotaExceeded"`
}

// doBalance 查询额度并归一成 core.Balance。
// Intl 的 /api/v2/quota/usage 不稳定（404/403），非 200 时降级到
// /api/v1/me/usage（snake_case）；CN 端点稳定直接返回错误。
func (c *client) doBalance(ctx context.Context, rc realmCfg, token string) (*core.Balance, error) {
	h := businessHeaders(token, rc.uaBusiness)
	var out quotaUsage
	code, raw, err := c.do(ctx, http.MethodGet, pathQuotaUsage, h, nil, &out)
	if err != nil {
		return nil, err
	}
	if code == http.StatusUnauthorized {
		return nil, errUnauthorized
	}
	if isSessionDead(raw) {
		return nil, errSessionDead
	}
	if code != http.StatusOK {
		if !rc.fullDevice {
			return nil, fmt.Errorf("qoder: quota 返回 %d", code)
		}
		return c.doBalanceAlt(ctx, rc, token)
	}
	return balanceFrom(&out), nil
}

// doBalanceAlt 是 Intl 的降级端点 /api/v1/me/usage（snake_case）。
func (c *client) doBalanceAlt(ctx context.Context, rc realmCfg, token string) (*core.Balance, error) {
	h := businessHeaders(token, rc.uaBusiness)
	var alt struct {
		PlanTierName string      `json:"plan_tier_name"`
		UserQuota    quotaBucket `json:"user_quota"`
		AddOnQuota   quotaBucket `json:"add_on_quota"`
	}
	code, raw, err := c.do(ctx, http.MethodGet, pathMeUsage, h, nil, &alt)
	if err != nil {
		return nil, err
	}
	if code == http.StatusUnauthorized {
		return nil, errUnauthorized
	}
	if isSessionDead(raw) {
		return nil, errSessionDead
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("qoder: quota 候选端点全部失败（最后 %d）", code)
	}
	out := quotaUsage{UserQuota: alt.UserQuota, AddOnQuota: alt.AddOnQuota}
	return balanceFrom(&out), nil
}

// balanceFrom 归一 quotaUsage：套餐 + 赠送 + 可用专属包；剔除永不过期占位。
func balanceFrom(out *quotaUsage) *core.Balance {
	total := out.UserQuota.Remaining + out.AddOnQuota.Remaining
	detail := map[string]float64{
		"plan": out.UserQuota.Remaining,
		"gift": out.AddOnQuota.Remaining,
	}
	var earliest time.Time
	for _, p := range out.DedicatedPackages {
		if !p.Available {
			continue
		}
		total += p.Remaining
		detail[p.Name] = p.Remaining
		// 永不过期占位（9999 年）不算最早到期。
		if p.ExpiresAt > 0 && p.ExpiresAt < 253402214400000 {
			ts := time.UnixMilli(p.ExpiresAt)
			if earliest.IsZero() || ts.Before(earliest) {
				earliest = ts
			}
		}
	}
	return &core.Balance{
		Total:     total,
		Currency:  "Credits",
		ExpiresAt: earliest,
		Detail:    detail,
	}
}
