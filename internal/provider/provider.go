// Package provider 定义平台适配器的统一契约。
// 新增一个平台 = 实现本文件的 Provider 接口 + 在 registry 注册，
// 不需要改调度器、面板或存储层。
package provider

import (
	"context"
	"errors"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
)

// ErrNotSupported 表示该平台不支持此任务或地域。
var ErrNotSupported = errors.New("provider: not supported")

// Credential 是平台凭据的统一视图。各平台把 OAuth token / Cookie / PAT
// 装进 Secret（加密存储），Provider 自己负责解析。
type Credential struct {
	Platform core.Platform `json:"platform"`
	Region   core.Region   `json:"region"`
	// AccountID 是平台侧的稳定账号标识（uid / email / 手机号哈希）。
	AccountID string `json:"account_id"`
	// Label 是用户给的备注名。
	Label string `json:"label,omitempty"`
	// Secret 是平台特定的凭据载荷（JSON），由 Provider 定义形状，存储层加密。
	Secret map[string]string `json:"secret"`
	// ExpiresAt 是凭据整体到期时间（access token 到期）；零值表示未知。
	ExpiresAt time.Time `json:"expires_at,omitempty"`
	// Device 是账号绑定的设备身份（Qoder 需要；其它平台可为空）。
	Device map[string]string `json:"device,omitempty"`
}

// NeedsRefresh 判断凭据是否已进入续期窗口（到期前 15 分钟）。
func (c *Credential) NeedsRefresh(now time.Time) bool {
	if c.ExpiresAt.IsZero() {
		return false
	}
	return now.Add(15 * time.Minute).After(c.ExpiresAt)
}

// Provider 是平台适配器契约。所有方法必须：
//   - 遵守 ctx 取消；
//   - 把平台返回码映射到 core.Status，不向调用方泄漏平台状态码；
//   - 不在内部做无限重试（重试策略归调度器）。
type Provider interface {
	// ID 返回平台标识。
	ID() core.Platform
	// Capabilities 声明支持的任务与地域。
	Capabilities() core.Capabilities

	// Login 发起登录流程。kind 由 Provider 自定义（"oauth" / "pat" / "cookie" / "import"），
	// 返回的 Credential 仅含 AccountID/Region/Secret，不含 Label。
	// 需要用户交互（扫码 / 设备码）的流程通过 interact 回调把指令推给面板。
	Login(ctx context.Context, kind string, input map[string]string, interact func(prompt string) (string, error)) (*Credential, error)

	// Refresh 续期凭据。返回新的 Credential（可能轮换了 refresh token，调用方必须落盘）。
	Refresh(ctx context.Context, cred *Credential) (*Credential, error)

	// Run 执行一次任务。task 必须在 Capabilities().Tasks 内。
	Run(ctx context.Context, cred *Credential, task core.TaskKind) (*core.TaskResult, error)

	// Balance 查询余额快照。
	Balance(ctx context.Context, cred *Credential) (*core.Balance, error)
}

// Registry 是 Provider 注册表。调度器与面板通过它按平台取实例。
type Registry struct {
	byID map[core.Platform]Provider
}

// NewRegistry 创建空注册表。
func NewRegistry() *Registry {
	return &Registry{byID: map[core.Platform]Provider{}}
}

// Register 注册 Provider；重复注册同一平台视为编程错误（panic）。
func (r *Registry) Register(p Provider) {
	id := p.ID()
	if _, dup := r.byID[id]; dup {
		panic("provider: duplicate register: " + string(id))
	}
	r.byID[id] = p
}

// Get 按平台取 Provider。
func (r *Registry) Get(id core.Platform) (Provider, bool) {
	p, ok := r.byID[id]
	return p, ok
}

// List 返回已注册的平台列表（顺序不保证）。
func (r *Registry) List() []Provider {
	out := make([]Provider, 0, len(r.byID))
	for _, p := range r.byID {
		out = append(out, p)
	}
	return out
}
