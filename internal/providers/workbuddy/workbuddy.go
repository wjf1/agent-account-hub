// Package workbuddy 是 WorkBuddy 的「代理模式」适配器。
//
// 它不直接持有 WorkBuddy 凭据，也不调用腾讯上游接口，而是通过 HTTP 调用
// 本机已部署的 wb2api 网关管理接口（/panel/api/*）来读取账号池、触发签到、
// 刷新余额。这样凭据刷新只由 wb2api 一方负责，杜绝两个进程抢刷同一个
// refresh token 导致的双花失效。
//
// 鉴权：wb2api 面板接口统一用 Authorization: Bearer <api_key>（无 cookie
// session）；api_key 为空时 wb2api 放行。
package workbuddy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
)

// ErrGatewayUnreachable 表示 wb2api 不可达。
var ErrGatewayUnreachable = errors.New("workbuddy: wb2api 网关不可达")

// ErrUnauthorized 表示 api_key 错误。
var ErrUnauthorized = errors.New("workbuddy: api_key 无效")

// Config 是适配器配置。
type Config struct {
	// BaseURL 是 wb2api 地址，如 http://127.0.0.1:7863
	BaseURL string `json:"base_url"`
	// APIKey 与 wb2api config.json 的 api_key 一致；为空则不带鉴权头。
	APIKey string `json:"api_key"`
	// Timeout 单次 HTTP 超时。
	Timeout time.Duration `json:"-"`
	// CheckinGap 是多账号签到之间的最小间隔（对齐上游节奏，降低风控）。
	CheckinGap time.Duration `json:"-"`
}

// Status 是 wb2api overview 返回的单账号形状（只取我们关心的字段）。
type Status struct {
	UID                      string    `json:"uid"`
	Nickname                 string    `json:"nickname"`
	Credits                  int64     `json:"credits"`
	CreditsTotal             int64     `json:"credits_total"`
	CreditsExpiring          int64     `json:"credits_expiring"`
	CreditsEarliestExpiry    time.Time `json:"credits_earliest_expiry"`
	CreditsEarliestRemaining int64     `json:"credits_earliest_remaining"`
	Cooling                  bool      `json:"cooling"`
	Realm                    string    `json:"realm"`
	Disabled                 bool      `json:"disabled"`
	DisabledReason           string    `json:"disabled_reason"`
	DeadKind                 string    `json:"dead_kind"`
	MemberTier               string    `json:"member_tier"`
	MemberPkg                string    `json:"member_pkg"`
	Paused                   bool      `json:"paused"`
	CheckinDone              bool      `json:"checkin_done"`
}

// Overview 是 /panel/api/overview 的形状（只取我们关心的字段）。
type Overview struct {
	Version      string   `json:"version"`
	AuthRequired bool     `json:"auth_required"`
	Total        int      `json:"total"`
	Healthy      int      `json:"healthy"`
	Accounts     []Status `json:"accounts"`
}

// checkinResp 是 POST /accounts/{uid}/checkin 的响应。
type checkinResp struct {
	OK             bool   `json:"ok"`
	CheckinDone    bool   `json:"checkin_done"`
	CheckinMessage string `json:"checkin_message"`
	Credits        int64  `json:"credits"`
	CreditsTotal   int64  `json:"credits_total"`
	BalanceError   string `json:"balance_error"`
	Error          string `json:"error"`
}

// balanceResp 是 POST /accounts/{uid}/balance 的响应。
type balanceResp struct {
	OK           bool   `json:"ok"`
	Credits      int64  `json:"credits"`
	CreditsTotal int64  `json:"credits_total"`
	Error        string `json:"error"`
}

// Provider 实现 provider.Provider。
type Provider struct {
	cfgMu  sync.Mutex
	cfg    Config
	client *http.Client
	// realm 是该实例负责的地域；wb2api 的 overview 混合 cn / global 账号，
	// 我们只接管与自己 realm 匹配的那些。
	realm core.Region
	// gap 控制多账号签到的最小间隔。
	gap   time.Duration
	mu    sync.Mutex
	lastP time.Time
}

// New 创建适配器。baseURL 为空时默认 http://127.0.0.1:7863。
func New(baseURL, apiKey string, realm core.Region) *Provider {
	return NewWithGap(baseURL, apiKey, realm, 3*time.Second)
}

// NewWithGap 创建适配器并指定多账号操作的最小间隔；gap<=0 用默认 3s。
// 测试用 0 跳过等待（生产路径一律走 New）。
func NewWithGap(baseURL, apiKey string, realm core.Region, gap time.Duration) *Provider {
	if baseURL == "" {
		baseURL = "http://127.0.0.1:7863"
	}
	if realm == "" {
		realm = core.RegionCN
	}
	if gap <= 0 {
		gap = 3 * time.Second
	}
	return &Provider{
		cfg: Config{
			BaseURL: strings.TrimRight(baseURL, "/"),
			APIKey:  apiKey,
		},
		client: &http.Client{Timeout: 20 * time.Second},
		realm:  realm,
		gap:    gap,
	}
}

// UpdateConfig 热更新 wb2api 地址与 api_key。
func (p *Provider) UpdateConfig(baseURL, apiKey string) {
	p.cfgMu.Lock()
	defer p.cfgMu.Unlock()
	if baseURL != "" {
		p.cfg.BaseURL = baseURL
	}
	p.cfg.APIKey = apiKey
}

// baseURL / apiKey 返回配置副本字段（热更新安全读）。
func (p *Provider) baseURL() string {
	p.cfgMu.Lock()
	defer p.cfgMu.Unlock()
	return p.cfg.BaseURL
}

func (p *Provider) apiKey() string {
	p.cfgMu.Lock()
	defer p.cfgMu.Unlock()
	return p.cfg.APIKey
}

// ID 返回平台标识。
func (p *Provider) ID() core.Platform { return core.PlatformWorkBuddy }

// Capabilities 声明支持的任务与地域。国际版无签到体系，只支持余额与保活。
func (p *Provider) Capabilities() core.Capabilities {
	c := core.Capabilities{Regions: []core.Region{core.RegionCN, core.RegionGlobal}}
	if p.realm == core.RegionGlobal {
		c.Tasks = []core.TaskKind{core.TaskBalance, core.TaskKeepalive, core.TaskGrowth}
		return c
	}
	c.Tasks = []core.TaskKind{
		core.TaskCheckin, core.TaskBalance, core.TaskKeepalive, core.TaskGrowth,
	}
	return c
}

// Ping 探测 wb2api 可达性与 api_key 正确性。
func (p *Provider) Ping(ctx context.Context) error {
	_, err := p.overview(ctx)
	return err
}

// ListAccounts 从 wb2api 拉取本 realm 的账号列表，映射成 Credential 视图。
// 这里不持有任何 WorkBuddy 凭据：Secret 为空，AccountID 就是 wb2api 的 uid。
func (p *Provider) ListAccounts(ctx context.Context) ([]*provider.Credential, []Status, error) {
	ov, err := p.overview(ctx)
	if err != nil {
		return nil, nil, err
	}
	creds := make([]*provider.Credential, 0, len(ov.Accounts))
	sts := make([]Status, 0, len(ov.Accounts))
	for _, a := range ov.Accounts {
		r := realmOf(a.Realm)
		if r != p.realm {
			continue
		}
		creds = append(creds, &provider.Credential{
			Platform:  core.PlatformWorkBuddy,
			Region:    r,
			AccountID: a.UID,
			Secret:    map[string]string{},
		})
		sts = append(sts, a)
	}
	return creds, sts, nil
}

func realmOf(s string) core.Region {
	if strings.EqualFold(s, "global") || strings.EqualFold(s, "intl") {
		return core.RegionGlobal
	}
	return core.RegionCN
}

// do 发送带鉴权头的请求，处理 401 / 网络错误。
func (p *Provider) do(ctx context.Context, method, path string, body []byte, out any) error {
	u := p.baseURL() + path
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if key := p.apiKey(); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrGatewayUnreachable, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if resp.StatusCode >= 500 {
		return fmt.Errorf("workbuddy: wb2api %s %s 返回 %d: %s", method, path, resp.StatusCode, snippet(raw))
	}
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("workbuddy: wb2api 返回 404（账号不在池或路径不存在）")
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("workbuddy: wb2api %s %s 返回 %d: %s", method, path, resp.StatusCode, snippet(raw))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("workbuddy: 解析响应失败: %w", err)
		}
	}
	return nil
}

// snippet 截取错误体前 200 字节用于错误信息。
func snippet(b []byte) string {
	if len(b) > 200 {
		b = b[:200]
	}
	return strings.TrimSpace(string(b))
}

// overview 拉取 overview。
func (p *Provider) overview(ctx context.Context) (*Overview, error) {
	var ov Overview
	if err := p.do(ctx, http.MethodGet, "/panel/api/overview", nil, &ov); err != nil {
		return nil, err
	}
	return &ov, nil
}

// waitGap 保证多账号操作之间至少间隔 gap。
func (p *Provider) waitGap(ctx context.Context) {
	p.mu.Lock()
	wait := time.Duration(0)
	if !p.lastP.IsZero() {
		if d := time.Since(p.lastP); d < p.gap {
			wait = p.gap - d
		}
	}
	p.lastP = time.Now()
	p.mu.Unlock()
	if wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
		}
	}
}

// Login 代理模式下不适用：账号由 wb2api 自己管理（扫码在 wb2api 面板完成）。
// 返回 ErrNotSupported 并提示去 wb2api 添加。
func (p *Provider) Login(ctx context.Context, kind string, input map[string]string, interact func(string) (string, error)) (*provider.Credential, error) {
	return nil, fmt.Errorf("%w: WorkBuddy 账号请在 wb2api 面板添加（http://127.0.0.1:7863/panel/）", provider.ErrNotSupported)
}

// Refresh 代理模式下由 wb2api 内部调度器负责；这里改为触发一次 keepalive。
func (p *Provider) Refresh(ctx context.Context, cred *provider.Credential) (*provider.Credential, error) {
	return cred, nil
}

// Revive 转发 wb2api 的死号复活接口（重新登录拉起）。
// 代理模式下凭据归 wb2api 管，hub 只触发动作。
func (p *Provider) Revive(ctx context.Context, accountID string) error {
	uid := url.PathEscape(accountID)
	return p.do(ctx, http.MethodPost, "/panel/api/accounts/"+uid+"/revive", nil, nil)
}

// Run 执行任务。
func (p *Provider) Run(ctx context.Context, cred *provider.Credential, task core.TaskKind) (*core.TaskResult, error) {
	if cred == nil || cred.AccountID == "" {
		return nil, errors.New("workbuddy: 凭据缺少 account_id")
	}
	uid := url.PathEscape(cred.AccountID)
	switch task {
	case core.TaskCheckin:
		return p.checkin(ctx, uid)
	case core.TaskBalance:
		return p.balanceTask(ctx, uid)
	case core.TaskKeepalive:
		// 代理模式下 keepalive 由 wb2api 调度器自动执行；这里只做一次探活。
		if err := p.do(ctx, http.MethodPost, "/panel/api/keepalive_all", nil, nil); err != nil {
			return mkResult(task, core.StatusUnknown, "保活触发失败: "+err.Error(), ""), err
		}
		return mkResult(task, core.StatusSuccess, "已触发 wb2api 全池保活", ""), nil
	default:
		return nil, provider.ErrNotSupported
	}
}

// checkin 调单账号签到。
func (p *Provider) checkin(ctx context.Context, uid string) (*core.TaskResult, error) {
	p.waitGap(ctx)
	var r checkinResp
	if err := p.do(ctx, http.MethodPost, "/panel/api/accounts/"+uid+"/checkin", nil, &r); err != nil {
		return nil, err
	}
	switch {
	case r.OK && r.CheckinDone:
		msg := "签到成功"
		if strings.Contains(r.CheckinMessage, "已签到") || strings.Contains(r.CheckinMessage, "already") {
			msg = "今日已签到"
			return &core.TaskResult{
				Kind: core.TaskCheckin, Status: core.StatusAlready, Message: msg,
				RawCode: r.CheckinMessage, At: time.Now(),
			}, nil
		}
		return &core.TaskResult{
			Kind: core.TaskCheckin, Status: core.StatusSuccess, Message: msg,
			RawCode: r.CheckinMessage, At: time.Now(),
		}, nil
	case r.OK && !r.CheckinDone:
		// wb2api 回 ok 但 checkin_done=false：通常是上游拒绝（风控 / 活动）
		return classifyUpstream(core.TaskCheckin, r.CheckinMessage, r.BalanceError), nil
	default:
		return classifyUpstream(core.TaskCheckin, r.Error, ""), nil
	}
}

// Balance 从 overview 读取该账号的积分快照（零上游请求，wb2api 侧缓存）。
func (p *Provider) Balance(ctx context.Context, cred *provider.Credential) (*core.Balance, error) {
	if cred == nil || cred.AccountID == "" {
		return nil, errors.New("workbuddy: 凭据缺少 account_id")
	}
	ov, err := p.overview(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range ov.Accounts {
		if a.UID != cred.AccountID {
			continue
		}
		b := &core.Balance{
			Total:    float64(a.Credits),
			Currency: "积分",
			Detail:   map[string]float64{},
		}
		if a.CreditsTotal > 0 {
			b.Detail["total"] = float64(a.CreditsTotal)
		}
		if a.CreditsExpiring > 0 {
			b.Detail["expiring"] = float64(a.CreditsExpiring)
		}
		if !a.CreditsEarliestExpiry.IsZero() {
			b.ExpiresAt = a.CreditsEarliestExpiry
		}
		return b, nil
	}
	return nil, fmt.Errorf("workbuddy: 账号 %s 不在 wb2api 池中", cred.AccountID)
}

// balanceTask 调单账号刷余额。
func (p *Provider) balanceTask(ctx context.Context, uid string) (*core.TaskResult, error) {
	p.waitGap(ctx)
	var r balanceResp
	if err := p.do(ctx, http.MethodPost, "/panel/api/accounts/"+uid+"/balance", nil, &r); err != nil {
		return nil, err
	}
	if !r.OK {
		return classifyUpstream(core.TaskBalance, r.Error, ""), nil
	}
	return &core.TaskResult{
		Kind: core.TaskBalance, Status: core.StatusSuccess,
		Message: fmt.Sprintf("余额 %d 积分", r.Credits), At: time.Now(),
	}, nil
}

// classifyUpstream 把 wb2api 透传回来的上游文案归类。
func classifyUpstream(kind core.TaskKind, msg, balanceErr string) *core.TaskResult {
	m := strings.ToLower(msg + " " + balanceErr)
	switch {
	case strings.Contains(m, "session dead"), strings.Contains(m, "session_dead"),
		strings.Contains(m, "401"), strings.Contains(m, "token expired"):
		return mkResult(kind, core.StatusSessionDead, "登录态失效，请在 wb2api 重登", msg)
	case strings.Contains(m, "11140"), strings.Contains(m, "risk"), strings.Contains(m, "forbidden"),
		strings.Contains(m, "403"):
		return mkResult(kind, core.StatusBlocked, "命中风控，已停止重试", msg)
	}
	return mkResult(kind, core.StatusUnknown, "签到失败: "+msg, msg)
}

func mkResult(kind core.TaskKind, st core.Status, msg, raw string) *core.TaskResult {
	return &core.TaskResult{Kind: kind, Status: st, Message: msg, RawCode: raw, At: time.Now()}
}
