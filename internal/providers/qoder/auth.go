package qoder

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// errSessionDead 表示凭据已失效（TOKEN_EXPIRE / 12153 / RT 过期），需重新授权。
var errSessionDead = errors.New("qoder: 凭据已失效，需重新授权")

// ErrSessionDead 供包外判断凭据失效错误（errors.Is 用）。
func ErrSessionDead() error { return errSessionDead }

const (
	secAccess   = "access_token"   // dt- / jt-
	secRefresh  = "refresh_token"  // drt- / jrt-
	secExpires  = "expires_at"     // RFC3339
	secPersonal = "personal_token" // pt-（PAT 账号才有）
	secKind     = "kind"           // oauth | pat
	secUID      = "uid"
)

// tokenResp 是 poll / exchange / refresh 三类响应的并集形状。
// token 字段有四种写法（token / device_token / accessToken / access_token）。
type tokenResp struct {
	Token         string `json:"token"`
	DeviceToken   string `json:"device_token"`
	AccessToken   string `json:"accessToken"`
	AccessToken2  string `json:"access_token"`
	RefreshToken  string `json:"refresh_token"`
	RefreshToken2 string `json:"refreshToken"`
	ExpiresIn     int64  `json:"expires_in"` // 毫秒
	ExpiresAt     string `json:"expires_at"` // RFC3339
	UserID        string `json:"user_id"`
}

// access 返回归一后的 access token。
func (t *tokenResp) access() string {
	for _, v := range []string{t.Token, t.DeviceToken, t.AccessToken, t.AccessToken2} {
		if v != "" {
			return v
		}
	}
	return ""
}

// refresh 返回归一后的 refresh token。
func (t *tokenResp) refresh() string {
	if t.RefreshToken != "" {
		return t.RefreshToken
	}
	return t.RefreshToken2
}

// expiry 计算到期时间：优先 expires_in（毫秒），回退 expires_at（RFC3339），
// 都没有时按 access 30 天、PAT 24h 兜底。
func (t *tokenResp) expiry(kind string) time.Time {
	now := time.Now()
	if t.ExpiresIn > 0 {
		return now.Add(time.Duration(t.ExpiresIn) * time.Millisecond)
	}
	if t.ExpiresAt != "" {
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05"} {
			if ts, err := time.Parse(layout, t.ExpiresAt); err == nil {
				return ts
			}
		}
	}
	if kind == "pat" {
		return now.Add(24 * time.Hour)
	}
	return now.Add(30 * 24 * time.Hour)
}

// exchangePAT 用个人令牌（pt-）换 job token（jt-，24h）。
func (c *client) exchangePAT(ctx context.Context, rc realmCfg, personal string) (*tokenResp, error) {
	if !strings.HasPrefix(personal, "pt-") {
		return nil, errors.New("qoder: personal_token 必须以 pt- 开头")
	}
	h := businessHeaders("", uaCampaign)
	h.Set("Content-Type", "application/json")
	var out tokenResp
	_, raw, err := c.do(ctx, http.MethodPost, pathJobExchange, h, map[string]string{"personal_token": personal}, &out)
	if err != nil {
		return nil, err
	}
	if out.access() == "" {
		return nil, fmt.Errorf("qoder: exchange 未返回 token: %s", snippet(raw))
	}
	return &out, nil
}

// pkce 是一次设备授权会话。
type pkce struct {
	verifier  string
	challenge string
	nonce     string
}

// newPKCE 生成 verifier(64 随机字符) / challenge(S256) / nonce。
// nonce 形态按区域：CN 带横线 uuid4；Intl 32-hex。
func newPKCE(rc realmCfg) (*pkce, error) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~"
	b := make([]byte, 64)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return nil, err
		}
		b[i] = alphabet[n.Int64()]
	}
	verifier := string(b)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	var nonce string
	var err error
	if rc.nonceHex {
		nonce, err = randomHex(16)
	} else {
		nonce, err = uuid4()
	}
	if err != nil {
		return nil, err
	}
	return &pkce{verifier: verifier, challenge: challenge, nonce: nonce}, nil
}

// uuid4 生成带横线的 RFC 4122 v4 UUID（CN 版 nonce 形态；Intl 版才是 32-hex）。
func uuid4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant 10
	h := hexEncode(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32], nil
}

// localMachineID 读取本机 Qoder CLI 的 machine_id（~/.qoder-cn/.auth/machine_id）；
// 不存在则生成一个随机 uuid4（不落盘——落盘是官方客户端的职责）。
func localMachineID() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return uuid4()
	}
	b, err := os.ReadFile(filepath.Join(home, ".qoder-cn", ".auth", "machine_id"))
	if err == nil && len(b) >= 8 {
		return strings.TrimSpace(string(b)), nil
	}
	return uuid4()
}

// randomHex 生成 n 字节的 hex 字符串。
func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hexEncode(b), nil
}

func hexEncode(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, len(b)*2)
	for i, v := range b {
		out[i*2] = digits[v>>4]
		out[i*2+1] = digits[v&0x0f]
	}
	return string(out)
}

// loginURL 构造浏览器授权页地址（用户打开并确认）。
// CN 带 machine_id 与 redirect_uri；Intl 两者都不发。
func (p *pkce) loginURL(rc realmCfg) string {
	u := rc.website + "/device/selectAccounts" +
		"?challenge=" + p.challenge +
		"&challenge_method=S256" +
		"&nonce=" + p.nonce +
		"&client_id=" + rc.clientID
	if rc.redirect == "" {
		return u
	}
	mid, err := localMachineID()
	if err != nil || mid == "" {
		mid, _ = uuid4()
	}
	return u + "&machine_id=" + mid + "&redirect_uri=" + rc.redirect
}

// pollDevice 轮询一次授权结果。404/202 = 用户尚未授权（返回 ok=false）。
func (c *client) pollDevice(ctx context.Context, p *pkce) (*tokenResp, bool, error) {
	h := businessHeaders("", uaCampaign)
	q := pathDevicePoll + "?nonce=" + p.nonce + "&verifier=" + p.verifier + "&challenge_method=S256"
	var out tokenResp
	code, raw, err := c.do(ctx, http.MethodGet, q, h, nil, &out)
	if err != nil {
		return nil, false, err
	}
	if code == http.StatusNotFound || code == http.StatusAccepted {
		return nil, false, nil
	}
	if code != http.StatusOK || out.access() == "" {
		return nil, false, fmt.Errorf("qoder: poll 返回 %d: %s", code, snippet(raw))
	}
	return &out, true, nil
}

// waitDevice 轮询直到授权完成或超时。
func (c *client) waitDevice(ctx context.Context, p *pkce) (*tokenResp, error) {
	deadline := time.Now().Add(loginTTL)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(loginPollGap):
		}
		out, ok, err := c.pollDevice(ctx, p)
		if err != nil {
			return nil, err
		}
		if ok {
			return out, nil
		}
	}
	return nil, errors.New("qoder: 授权超时（10 分钟内未确认）")
}

// snippet 截取响应前 200 字节。
func snippet(b []byte) string {
	if len(b) > 200 {
		b = b[:200]
	}
	return strings.TrimSpace(string(b))
}

// refreshTokens 续期：按 RT 前缀选端点（drt- → deviceToken，jrt- → jobToken）。
// refresh token 严格轮换：调用方必须把返回的新 RT 写回存储。
func (c *client) refreshTokens(ctx context.Context, rc realmCfg, refreshToken string) (*tokenResp, error) {
	path := pathDeviceRefresh
	if strings.HasPrefix(refreshToken, "jrt-") {
		path = pathJobRefresh
	}
	h := businessHeaders("", rc.uaBusiness)
	h.Set("Content-Type", "application/json")
	var out tokenResp
	code, raw, err := c.do(ctx, http.MethodPost, path, h, map[string]string{"refresh_token": refreshToken}, &out)
	if err != nil {
		return nil, err
	}
	if code == http.StatusUnauthorized || isSessionDead(raw) {
		return nil, errSessionDead
	}
	if out.access() == "" {
		return nil, fmt.Errorf("qoder: refresh 未返回 token（HTTP %d）: %s", code, snippet(raw))
	}
	return &out, nil
}
