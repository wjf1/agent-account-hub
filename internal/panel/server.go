// Package panel 是 Web 管理面板：JSON API + 内嵌静态页面。
// 鉴权：监听回环时免鉴权；非回环或配置了 panel_key 时必须 Bearer 匹配。
package panel

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/hub"
	"github.com/wjf1/agent-account-hub/internal/store"
)

// Server 是面板服务。
type Server struct {
	h        *hub.Hub
	key      string
	loopOnly bool
	mux      *http.ServeMux
	logBuf   *ringLog
	cfgPath  string
}

// New 创建面板服务。
func New(h *hub.Hub, panelKey, listen, cfgPath string) *Server {
	s := &Server{h: h, key: panelKey, logBuf: newRingLog(500), cfgPath: cfgPath}
	_, port, _ := net.SplitHostPort(listen)
	host, _, _ := net.SplitHostPort(listen)
	// 空 host（":7870"）等价绑定所有接口，必须按非回环处理，否则全网卡免鉴权。
	if host == "127.0.0.1" || host == "localhost" || host == "::1" {
		s.loopOnly = true
	}
	_ = port
	s.mux = http.NewServeMux()
	s.routes()
	return s
}

// LogHandler 返回写入环形缓冲的 slog.Handler，供上层挂到日志器。
func (s *Server) LogHandler() slog.Handler { return newRingHandler(s.logBuf) }

// Handler 返回路由器。
func (s *Server) Handler() http.Handler { return s.withAuth(s.mux) }

// writeJSON 输出 JSON。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// errJSON 输出错误。
func errJSON(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}

// withAuth 鉴权中间件：静态页面与 /healthz 免鉴权。
func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'")
		p := r.URL.Path
		if p == "/healthz" || p == "/" || p == "/app.js" || strings.HasPrefix(p, "/static/") {
			next.ServeHTTP(w, r)
			return
		}
		if s.key == "" && s.loopOnly {
			next.ServeHTTP(w, r)
			return
		}
		if s.key == "" {
			// 非回环且未配 key：拒绝所有 API。
			errJSON(w, http.StatusForbidden, "panel_key 未配置，非回环访问被拒绝")
			return
		}
		got := bearer(r)
		if got == "" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="agent-account-hub"`)
			errJSON(w, http.StatusUnauthorized, "missing_api_key")
			return
		}
		want := sha256.Sum256([]byte(s.key))
		have := sha256.Sum256([]byte(got))
		if subtle.ConstantTimeCompare(want[:], have[:]) != 1 {
			errJSON(w, http.StatusUnauthorized, "invalid_api_key")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// bearer 从 Authorization 头取 Bearer token。
func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// accountView 是面板的账号视图（不含凭据）。
type accountView struct {
	ID            string                            `json:"id"`
	Platform      core.Platform                     `json:"platform"`
	Region        core.Region                       `json:"region"`
	AccountID     string                            `json:"account_id"`
	Label         string                            `json:"label"`
	Enabled       bool                              `json:"enabled"`
	Status        string                            `json:"status"`
	SessionDead   bool                              `json:"session_dead"`
	Credits       float64                           `json:"credits"`
	ExpiresAt     *time.Time                        `json:"expires_at,omitempty"`
	Checkin       *core.TaskResult                  `json:"checkin,omitempty"`
	LastBalance   *core.Balance                     `json:"last_balance,omitempty"`
	BalanceAt     *time.Time                        `json:"balance_at,omitempty"`
	CooldownTo    *time.Time                        `json:"cooldown_until,omitempty"`
	Fails         int                               `json:"consecutive_fails"`
	CredExpiresAt *time.Time                        `json:"cred_expires_at,omitempty"`
	CredKind      string                            `json:"cred_kind,omitempty"`
	Group         string                            `json:"group,omitempty"`
	CooldownKind  string                            `json:"cooldown_kind,omitempty"`
	CooldownLeft  int64                             `json:"cooldown_remaining_sec,omitempty"`
	LastResults   map[core.TaskKind]core.TaskResult `json:"last_results,omitempty"`
}

// credKind 返回凭据形态的人类可读标签。
func credKind(a *store.Account) string {
	switch a.Platform {
	case core.PlatformWorkBuddy:
		return "代理模式"
	case core.PlatformDoubao:
		return "Cookie 保活"
	}
	if a.Credential == nil {
		return ""
	}
	return a.Credential.Secret["kind"]
}

func toView(a *store.Account) accountView {
	v := accountView{
		ID: a.ID, Platform: a.Platform, Region: a.Region, AccountID: a.AccountID,
		Label: a.Label, Enabled: a.Enabled, Status: a.Status(),
		SessionDead: a.SessionDead, Fails: a.ConsecutiveFails,
		LastResults: a.LastResult,
		CredKind:    credKind(a),
		Group:       a.Group,
	}
	if a.Credential != nil && !a.Credential.ExpiresAt.IsZero() {
		t := a.Credential.ExpiresAt
		v.CredExpiresAt = &t
	}
	if a.LastBalance != nil {
		v.Credits = a.LastBalance.Total
		v.LastBalance = a.LastBalance
		if !a.LastBalance.ExpiresAt.IsZero() {
			t := a.LastBalance.ExpiresAt
			v.ExpiresAt = &t
		}
	}
	if !a.BalanceAt.IsZero() {
		t := a.BalanceAt
		v.BalanceAt = &t
	}
	if !a.CooldownUntil.IsZero() {
		t := a.CooldownUntil
		v.CooldownTo = &t
		if secs := int64(time.Until(t).Seconds()); secs > 0 {
			v.CooldownKind = a.CooldownKind
			v.CooldownLeft = secs
		}
	}
	if r, ok := a.LastResult[core.TaskCheckin]; ok {
		v.Checkin = &r
	}
	return v
}
