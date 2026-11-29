package qoder

import (
	"context"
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
func (c *client) doBalance(ctx context.Context, token string) (*core.Balance, error) {
	h := businessHeaders(token)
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
	}, nil
}
