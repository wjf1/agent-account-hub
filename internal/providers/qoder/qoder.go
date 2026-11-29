package qoder

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
	"github.com/wjf1/agent-account-hub/internal/store"
)

// CredentialSaver 由 Hub 实现：RT 轮换后把新凭据写回存储。
// 接口按 Platform+Region+AccountID 定位账号，Provider 不持有 store。
type CredentialSaver interface {
	SaveCredential(cred *provider.Credential) error
}

// Provider 实现 qoder 平台适配器（中国版 + 国际版双 region）。
type Provider struct {
	hc *http.Client // 共享连接池
	// baseOverride 非空时所有 region 都用它（httptest 注入）；生产为空。
	baseOverride string
	saver        CredentialSaver
	mu           sync.Mutex
	locks        map[string]*sync.Mutex // per-account 串行化，保护 RT 轮换
}

// New 创建适配器。baseURL 为空走生产双 base；测试注入 httptest 地址。
func New(baseURL string) *Provider {
	return &Provider{
		hc:           &http.Client{Timeout: 20 * time.Second},
		baseOverride: baseURL,
		locks:        map[string]*sync.Mutex{},
	}
}

// clFor 返回该 region 的 client；baseOverride 存在时优先（httptest）。
func (p *Provider) clFor(r core.Region) *client {
	base := realmOf(r).base
	if p.baseOverride != "" {
		base = p.baseOverride
	}
	return &client{base: strings.TrimRight(base, "/"), hc: p.hc}
}

// SetSaver 注入凭据回写回调（Hub 装配时调用）。
func (p *Provider) SetSaver(s CredentialSaver) { p.saver = s }

// lockFor 返回账号级互斥锁。
func (p *Provider) lockFor(accountID string) *sync.Mutex {
	p.mu.Lock()
	defer p.mu.Unlock()
	if l, ok := p.locks[accountID]; ok {
		return l
	}
	l := &sync.Mutex{}
	p.locks[accountID] = l
	return l
}

// ID 返回平台标识。
func (p *Provider) ID() core.Platform { return core.PlatformQoder }

// Capabilities 声明任务与地域（CN + Intl）。签到窗口 10:00 起全天（东八区轮次在 checkin 内部判定）。
func (p *Provider) Capabilities() core.Capabilities {
	return core.Capabilities{
		Tasks:         []core.TaskKind{core.TaskCheckin, core.TaskBalance, core.TaskKeepalive},
		Regions:       []core.Region{core.RegionCN, core.RegionGlobal},
		CheckinWindow: core.Window{OpenMin: 600, CloseMin: 1440},
	}
}

// regionFromInput 从登录 input 取 region（cn / global），默认 cn。
func regionFromInput(input map[string]string) core.Region {
	if strings.EqualFold(input["region"], "global") || strings.EqualFold(input["region"], "intl") {
		return core.RegionGlobal
	}
	return core.RegionCN
}

// Login 发起登录。
//   - kind="pat"：input{"personal_token": "pt-...", "region": "cn"|"global"}
//   - kind="device"：interact 推送授权 URL 并等待确认，然后轮询 10 分钟。
//   - kind="manual"：input{"access_token": "dt-...", "refresh_token"?(可选), "region"?(默认 cn)}
func (p *Provider) Login(ctx context.Context, kind string, input map[string]string, interact func(string) (string, error)) (*provider.Credential, error) {
	if input == nil {
		input = map[string]string{}
	}
	region := regionFromInput(input)
	rc := realmOf(region)
	cl := p.clFor(region)
	var tr *tokenResp
	switch kind {
	case "pat":
		pt := input["personal_token"]
		if pt == "" {
			return nil, errors.New("qoder: 缺少 personal_token")
		}
		t, err := cl.exchangePAT(ctx, rc, pt)
		if err != nil {
			return nil, err
		}
		tr = t
	case "device":
		if interact == nil {
			return nil, errors.New("qoder: 设备流需要交互回调")
		}
		pk, err := newPKCE(rc)
		if err != nil {
			return nil, err
		}
		if _, err := interact("请在浏览器打开并确认授权（10 分钟内有效）: " + pk.loginURL(rc)); err != nil {
			return nil, err
		}
		t, err := cl.waitDevice(ctx, pk)
		if err != nil {
			return nil, err
		}
		tr = t
	case "manual":
		// 浏览器 F12 抓的 token 直接入池（不过期默认按 30 天计）。
		at := strings.TrimPrefix(strings.TrimPrefix(input["access_token"], "Bearer "), "bearer ")
		if at == "" {
			return nil, errors.New("qoder: 缺少 access_token")
		}
		if !strings.HasPrefix(at, "dt-") && !strings.HasPrefix(at, "jt-") {
			return nil, errors.New("qoder: access_token 应以 dt- / jt- 开头（F12 抓 authorization 头）")
		}
		expiry := time.Now().Add(30 * 24 * time.Hour)
		if h := input["expires_hours"]; h != "" {
			if n, perr := strconv.Atoi(h); perr == nil && n > 0 {
				expiry = time.Now().Add(time.Duration(n) * time.Hour)
			}
		}
		secret := map[string]string{
			secAccess:  at,
			secExpires: expiry.Format(time.RFC3339),
			secKind:    "manual",
		}
		if rt := strings.TrimPrefix(input["refresh_token"], "Bearer "); strings.HasPrefix(rt, "drt-") {
			secret[secRefresh] = rt
		}
		cred := &provider.Credential{
			Platform:  core.PlatformQoder,
			Region:    region,
			Secret:    secret,
			ExpiresAt: expiry,
		}
		if uid := p.fetchUID(ctx, rc, at); uid != "" {
			cred.AccountID = uid
			cred.Secret[secUID] = uid
		}
		return cred, nil
	default:
		return nil, fmt.Errorf("%w: qoder 不支持登录方式 %q", provider.ErrNotSupported, kind)
	}
	cred := credFromToken(tr, kind, region)
	// 拉 userinfo 补 uid。
	if uid := p.fetchUID(ctx, rc, cred.Secret[secAccess]); uid != "" {
		cred.AccountID = uid
		cred.Secret[secUID] = uid
	}
	return cred, nil
}

// fetchUID 用 access token 拉 userinfo 的 id；失败返回空（不阻塞登录）。
func (p *Provider) fetchUID(ctx context.Context, rc realmCfg, token string) string {
	h := businessHeaders(token, rc.uaBusiness)
	var out struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	_, _, err := p.clFor(rcRegion(rc)).do(ctx, http.MethodGet, pathUserinfo, h, nil, &out)
	if err != nil || out.ID == "" {
		return ""
	}
	return out.ID
}

// rcRegion 把 realmCfg 还原成 Region（Intl 判据 = base 是 .sh）。
func rcRegion(rc realmCfg) core.Region {
	if rc.base == baseIntl {
		return core.RegionGlobal
	}
	return core.RegionCN
}

// credFromToken 把 tokenResp 装进 Credential（AccountID 留空，由 userinfo 补）。
func credFromToken(tr *tokenResp, kind string, region core.Region) *provider.Credential {
	secret := map[string]string{
		secAccess:  tr.access(),
		secRefresh: tr.refresh(),
		secExpires: tr.expiry(kind).Format(time.RFC3339),
		secKind:    kind,
	}
	if tr.UserID != "" {
		secret[secUID] = tr.UserID
	}
	return &provider.Credential{
		Platform:  core.PlatformQoder,
		Region:    region,
		Secret:    secret,
		ExpiresAt: tr.expiry(kind),
	}
}

// needsRefresh 判断凭据是否进入续期窗口（到期前 2 分钟）。
func needsRefresh(cred *provider.Credential) bool {
	raw := cred.Secret[secExpires]
	if raw == "" {
		return false
	}
	ts, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return false
	}
	return time.Until(ts) < refreshWindow
}

// ensureFresh 在锁内确保 token 新鲜；续期后写回 saver 并返回新凭据。
// 调用方必须使用返回的 cred（可能轮换了 RT）。
func (p *Provider) ensureFresh(ctx context.Context, cred *provider.Credential) (*provider.Credential, error) {
	lock := p.lockFor(cred.AccountID)
	lock.Lock()
	defer lock.Unlock()

	if !needsRefresh(cred) {
		return cred, nil
	}
	rt := cred.Secret[secRefresh]
	if rt == "" {
		return cred, nil // PAT 账号无 RT：过期即死，等重登
	}
	rc := realmOf(cred.Region)
	tr, err := p.clFor(cred.Region).refreshTokens(ctx, rc, rt)
	if err != nil {
		return nil, err
	}
	nc := credFromToken(tr, cred.Secret[secKind], cred.Region)
	nc.AccountID = cred.AccountID
	nc.Label = cred.Label
	nc.Device = cred.Device
	if cred.Secret[secPersonal] != "" {
		nc.Secret[secPersonal] = cred.Secret[secPersonal]
	}
	if p.saver != nil {
		if err := p.saver.SaveCredential(nc); err != nil {
			return nil, fmt.Errorf("qoder: RT 轮换后写回失败（凭据已消费，必须落盘）: %w", err)
		}
	}
	return nc, nil
}

// SaveCredential 实现 hub 侧的定位写回：按 ID 更新 store。
// 由 hub.Hub 适配（见 hub.go 的 qoderSaver）。
var _ = store.MakeID
