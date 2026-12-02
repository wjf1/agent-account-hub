package workbuddy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wjf1/agent-account-hub/internal/core"
)

// TestGatewayPassthrough 钉死三个透传方法：路径、查询参数、原样返回（不解析不裁剪）。
func TestGatewayPassthrough(t *testing.T) {
	var gotLogs, gotUsage string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /panel/api/overview", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"x","accounts":[{"uid":"u9","realm":"global","extra_field":1}]}`))
	})
	mux.HandleFunc("GET /panel/api/request_logs", func(w http.ResponseWriter, r *http.Request) {
		gotLogs = r.URL.Query().Get("limit")
		_, _ = w.Write([]byte(`{"entries":[{"t":1}],"limit":7}`))
	})
	mux.HandleFunc("GET /panel/api/usage", func(w http.ResponseWriter, r *http.Request) {
		gotUsage = r.URL.Query().Get("hours")
		_, _ = w.Write([]byte(`{"totals":{"requests":3}}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	p := New(srv.URL, "", core.RegionCN)
	ctx := context.Background()

	// overview：gateway 视图不做 realm 过滤，global 账号也要透出。
	raw, err := p.GatewayOverview(ctx)
	if err != nil {
		t.Fatalf("GatewayOverview: %v", err)
	}
	var ov struct {
		Accounts []map[string]any `json:"accounts"`
	}
	if err := json.Unmarshal(raw, &ov); err != nil {
		t.Fatalf("overview 非合法 JSON: %v", err)
	}
	if len(ov.Accounts) != 1 || ov.Accounts[0]["uid"] != "u9" {
		t.Errorf("overview 应透传 global 账号，得 %v", ov.Accounts)
	}
	if _, ok := ov.Accounts[0]["extra_field"]; !ok {
		t.Error("overview 未知字段应保留，不应被裁剪")
	}

	raw, err = p.RequestLogs(ctx, 7)
	if err != nil {
		t.Fatalf("RequestLogs: %v", err)
	}
	if gotLogs != "7" {
		t.Errorf("limit 应透传 7，得 %q", gotLogs)
	}
	if string(raw) != `{"entries":[{"t":1}],"limit":7}` {
		t.Errorf("响应体应原样返回，得 %s", raw)
	}

	if _, err := p.Usage(ctx, 0); err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if gotUsage != "0" {
		t.Errorf("hours=0 应原样透传（wb2api 语义=全部历史），得 %q", gotUsage)
	}
}

// TestGatewayUnauthorized 钉死 api_key 错误被归类为 ErrUnauthorized（面板据此给配置提示）。
func TestGatewayUnauthorized(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	p := New(srv.URL, "wrong", core.RegionCN)

	_, err := p.Usage(context.Background(), 72)
	if err != ErrUnauthorized {
		t.Errorf("401 应返回 ErrUnauthorized，得 %v", err)
	}
}
