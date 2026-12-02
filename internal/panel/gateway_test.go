package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wjf1/agent-account-hub/internal/hub"
)

// newGatewayTestServer 起一个 hub（指向假 wb2api）并返回面板 Handler 与假上游记录器。
func newGatewayTestServer(t *testing.T, upstream *httptest.Server) (http.Handler, *hub.Hub) {
	t.Helper()
	cfg := hub.DefaultConfig()
	cfg.DataDir = t.TempDir()
	cfg.WorkBuddy.BaseURL = upstream.URL
	cfg.WorkBuddy.SyncEnabled = false
	h, err := hub.New(cfg, hub.Logger())
	if err != nil {
		t.Fatalf("hub.New: %v", err)
	}
	return New(h, "", "127.0.0.1:7870", "").Handler(), h
}

// TestGatewayRoutesPassthrough 钉死三条 /api/gateway/* 路由：原样透传、limit/hours 夹紧。
func TestGatewayRoutesPassthrough(t *testing.T) {
	var gotLimit, gotHours string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/panel/api/overview":
			_, _ = w.Write([]byte(`{"version":"1.24.0-panel","total":2,"healthy":1}`))
		case "/panel/api/request_logs":
			gotLimit = r.URL.Query().Get("limit")
			_, _ = w.Write([]byte(`{"entries":[],"limit":1}`))
		case "/panel/api/usage":
			gotHours = r.URL.Query().Get("hours")
			_, _ = w.Write([]byte(`{"totals":{"requests":9}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(up.Close)
	handler, _ := newGatewayTestServer(t, up)

	do := func(path string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec.Code, rec.Body.String()
	}

	// overview 原样透传，不被 hub 重新包装成 {ok:...}。
	code, body := do("/api/gateway/overview")
	if code != 200 || !strings.Contains(body, `"version":"1.24.0-panel"`) {
		t.Errorf("overview: code=%d body=%s", code, body)
	}
	if strings.Contains(body, `"ok"`) {
		t.Errorf("overview 不应被 hub 包一层 ok 字段，得 %s", body)
	}

	// limit 超上限被夹到 500。
	code, _ = do("/api/gateway/logs?limit=9999")
	if code != 200 || gotLimit != "500" {
		t.Errorf("logs limit 应夹到 500，得 %q (code %d)", gotLimit, code)
	}

	// hours 默认 72；超上限夹到 1440。
	_, _ = do("/api/gateway/usage")
	if gotHours != "72" {
		t.Errorf("hours 默认应为 72，得 %q", gotHours)
	}
	_, _ = do("/api/gateway/usage?hours=99999")
	if gotHours != "1440" {
		t.Errorf("hours 应夹到 1440，得 %q", gotHours)
	}
}

// TestGatewayErrorMapping 钉死上游不可达 / 401 时回 502 且不泄漏上游原始错误体。
func TestGatewayErrorMapping(t *testing.T) {
	// 1) 401：api_key 错。
	up401 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"ok":false,"error":"invalid_api_key secret-leak-canary"}`))
	}))
	t.Cleanup(up401.Close)
	handler401, _ := newGatewayTestServer(t, up401)
	rec := httptest.NewRecorder()
	handler401.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/gateway/usage", nil))
	if rec.Code != http.StatusBadGateway {
		t.Errorf("401 应映射 502，得 %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret-leak-canary") {
		t.Errorf("不应透出上游错误体，得 %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "api_key") {
		t.Errorf("401 应附带 api_key 配置提示，得 %s", rec.Body.String())
	}
	var ej map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &ej); err != nil || ej["ok"] != false {
		t.Errorf("错误体应为 {ok:false,...}，得 %s", rec.Body.String())
	}

	// 2) 上游已关闭：不可达。
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	cfg := hub.DefaultConfig()
	cfg.DataDir = t.TempDir()
	cfg.WorkBuddy.BaseURL = closed.URL
	h, err := hub.New(cfg, hub.Logger())
	if err != nil {
		t.Fatalf("hub.New: %v", err)
	}
	rec2 := httptest.NewRecorder()
	New(h, "", "127.0.0.1:7870", "").Handler().ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/gateway/overview", nil))
	if rec2.Code != http.StatusBadGateway || !strings.Contains(rec2.Body.String(), "不可达") {
		t.Errorf("不可达应 502 且提示不可达，得 code=%d body=%s", rec2.Code, rec2.Body.String())
	}
}
