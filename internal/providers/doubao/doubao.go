// Package doubao 实现豆包（桌面/web 个人账号）的额度巡检、保活与可选签到。
//
// 协议源自 dsh-checkin-all doubao.js 与 TraeWorkAssistant 的逆向结论：
//   - 凭据是浏览器 Cookie（必需 sessionid / sessionid_ss）；
//   - 额度：POST /alice/commerce/sale/subscription/quota/summary/ {"product_line":"membership"}；
//   - 保活：GET /info/v2/（对任意 sid 返回 200 SPA，仅用于触发滑动续期，
//     响应 Set-Cookie 里的 sessionid/sid_guard 需回写凭据）；
//   - 签到仅个人账号可用（工作版/飞书企业号无此玩法），且风控最严
//     （TraeWorkAssistant 作者级账号曾被封），因此签到做成显式配置开关，默认关闭；
//   - 710012001 = 登录失效；710010702 = 无可领活动（工作版/需设备签名），不算故障。
package doubao

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
)

// 常量。
const (
	baseProd = "https://www.doubao.com"
	// uaDesktop 必须带 DoubaoDesktop 前缀且版本与本机客户端一致，否则活动页
	// 会报 campaign not found（dsh-checkin-all 实测）。
	uaDesktop = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) DoubaoDesktop/2.32.6 Chrome/147.0.7727.149 Safari/537.36"
)

// openapi 路径。
const (
	pathQuota      = "/alice/commerce/sale/subscription/quota/summary/"
	pathCheckinV3  = "/alice/ug/campaign/v3/detail/"
	pathCheckin    = "/alice/ug/campaign/landing/checkin"
	pathRenewProbe = "/info/v2/"
	checkinScene   = "pc_incentive_task_mvp_v3"
)

// 业务码。
const (
	codeLoginInvalid = "710012001" // Cookie 失效
	codeNoActivity   = "710010702" // 无可领活动（工作版 / 缺设备签名）
)

// 凭据 Secret 字段。
const (
	secCookie  = "cookie"     // 整串浏览器 Cookie
	secSession = "sessionid"  // 提取的主会话 ID（账号定位）
	secRenewed = "renewed_at" // 最近一次保活时间（RFC3339）
)

// Provider 实现豆包适配器。
type Provider struct {
	base    string // 可注入 httptest；生产 baseProd
	checkin bool   // 签到显式开关（默认关，风控最严）
}

// New 创建适配器。baseURL 为空走生产；checkinEnabled 显式开启签到。
func New(baseURL string, checkinEnabled bool) *Provider {
	if baseURL == "" {
		baseURL = baseProd
	}
	return &Provider{base: strings.TrimRight(baseURL, "/"), checkin: checkinEnabled}
}

// ID 返回平台标识。
func (p *Provider) ID() core.Platform { return core.PlatformDoubao }

// Capabilities 声明任务：额度 + 保活恒有；签到仅在配置显式开启时出现。
func (p *Provider) Capabilities() core.Capabilities {
	tasks := []core.TaskKind{core.TaskBalance, core.TaskKeepalive}
	if p.checkin {
		tasks = append(tasks, core.TaskCheckin)
	}
	return core.Capabilities{
		Tasks:   tasks,
		Regions: []core.Region{core.RegionCN},
	}
}

// Login kind="cookie"：input{"cookie": "sessionid=...; sessionid_ss=..."}。
// Cookie 等同登录态，调用方与日志都不得打印其值。
func (p *Provider) Login(ctx context.Context, kind string, input map[string]string, _ func(string) (string, error)) (*provider.Credential, error) {
	if kind != "cookie" {
		return nil, errors.New("doubao: 仅支持 cookie 登录（浏览器 F12 复制整串 Cookie）")
	}
	raw := strings.TrimSpace(input["cookie"])
	if raw == "" {
		return nil, errors.New("doubao: 缺少 cookie")
	}
	cookies := parseCookie(raw)
	sid := cookies["sessionid"]
	if sid == "" {
		sid = cookies["sessionid_ss"]
	}
	if sid == "" {
		return nil, errors.New("doubao: Cookie 中必须包含 sessionid 或 sessionid_ss")
	}
	return &provider.Credential{
		Platform:  core.PlatformDoubao,
		Region:    core.RegionCN,
		AccountID: maskSession(sid),
		Secret: map[string]string{
			secCookie:  raw,
			secSession: sid,
		},
	}, nil
}

// Refresh 对豆包无意义（Cookie 滑动续期由保活任务完成），原样返回。
func (p *Provider) Refresh(ctx context.Context, cred *provider.Credential) (*provider.Credential, error) {
	return cred, nil
}

// ImportLocal 导出本机 Cookie 自动发现（面板 /api/doubao/import-local 用）。
// 仅 Windows 有效；Cookies 可能多个账号，Message 含锁定引导。
func ImportLocal() *ImportResult { return importLocal() }

// maskSession 会话 ID 打码（只留首尾 4 位）。
func maskSession(s string) string {
	if len(s) <= 8 {
		return strings.Repeat("*", len(s))
	}
	return s[:4] + "…" + s[len(s)-4:]
}

// needsKeepalive 距上次保活超过 24h。
func needsKeepalive(cred *provider.Credential) bool {
	raw := cred.Secret[secRenewed]
	if raw == "" {
		return true
	}
	ts, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return true
	}
	return time.Since(ts) > 24*time.Hour
}
