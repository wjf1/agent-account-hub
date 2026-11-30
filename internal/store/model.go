// Package store 提供账号、任务结果与余额快照的本地持久化。
// 凭据 Secret 用 AES-256-GCM 加密后落盘，密钥由本机派生、不进入仓库。
package store

import (
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
)

// Account 是一个纳入管理的账号。
type Account struct {
	ID        string        `json:"id"`
	Platform  core.Platform `json:"platform"`
	Region    core.Region   `json:"region"`
	AccountID string        `json:"account_id"`
	Label     string        `json:"label"`
	Group     string        `json:"group,omitempty"`
	Enabled   bool          `json:"enabled"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`

	Credential       *provider.Credential              `json:"-"`
	LastResult       map[core.TaskKind]core.TaskResult `json:"last_result,omitempty"`
	LastBalance      *core.Balance                     `json:"last_balance,omitempty"`
	BalanceAt        time.Time                         `json:"balance_at,omitempty"`
	ConsecutiveFails int                               `json:"consecutive_fails"`
	CooldownUntil    time.Time                         `json:"cooldown_until,omitempty"`
	CooldownKind     string                            `json:"cooldown_kind,omitempty"`
	SoftStreak       int                               `json:"soft_streak,omitempty"`
	SessionDead      bool                              `json:"session_dead"`
	SessionDeadFails int                               `json:"session_dead_fails,omitempty"`
}

// Status 计算账号当前的可读状态。
func (a *Account) Status() string {
	switch {
	case !a.Enabled:
		return "disabled"
	case a.SessionDead:
		return "session_dead"
	case !a.CooldownUntil.IsZero() && time.Now().Before(a.CooldownUntil):
		return "cooldown"
	default:
		return "ready"
	}
}

// Snapshot 是每小时余额快照的一行。
type Snapshot struct {
	At      time.Time          `json:"at"`
	Account string             `json:"account"`
	Total   float64            `json:"total"`
	Detail  map[string]float64 `json:"detail,omitempty"`
}

// diskAccount 是落盘形状（凭据密封）。
type diskAccount struct {
	ID               string                            `json:"id"`
	Platform         core.Platform                     `json:"platform"`
	Region           core.Region                       `json:"region"`
	AccountID        string                            `json:"account_id"`
	Label            string                            `json:"label"`
	Group            string                            `json:"group,omitempty"`
	Enabled          bool                              `json:"enabled"`
	CreatedAt        time.Time                         `json:"created_at"`
	UpdatedAt        time.Time                         `json:"updated_at"`
	Credential       sealedCredential                  `json:"credential"`
	LastResult       map[core.TaskKind]core.TaskResult `json:"last_result,omitempty"`
	LastBalance      *core.Balance                     `json:"last_balance,omitempty"`
	BalanceAt        time.Time                         `json:"balance_at,omitempty"`
	ConsecutiveFails int                               `json:"consecutive_fails"`
	CooldownUntil    time.Time                         `json:"cooldown_until,omitempty"`
	CooldownKind     string                            `json:"cooldown_kind,omitempty"`
	SoftStreak       int                               `json:"soft_streak,omitempty"`
	SessionDead      bool                              `json:"session_dead"`
	SessionDeadFails int                               `json:"session_dead_fails,omitempty"`
}

// sealedCredential 是加密后的凭据。
type sealedCredential struct {
	Nonce []byte `json:"nonce"`
	Data  []byte `json:"data"`
}
