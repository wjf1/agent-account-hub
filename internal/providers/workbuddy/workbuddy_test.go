package workbuddy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
)

// fakeWB 模拟 wb2api 的三个接口。
func fakeWB(t *testing.T, key string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /panel/api/overview", func(w http.ResponseWriter, r *http.Request) {
		if key != "" && r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"ok":false,"error":"invalid_api_key"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version": "1.20.0", "auth_required": key != "",
			"accounts": []map[string]any{
				{"uid": "u1", "nickname": "甲", "credits": 100, "credits_total": 200, "realm": "cn", "checkin_done": true},
				{"uid": "u2", "nickname": "乙", "credits": 50, "realm": "cn"},
				{"uid": "u3", "nickname": "丙", "credits": 0, "realm": "global"},
			},
		})
	})
	mux.HandleFunc("POST /panel/api/accounts/{uid}/checkin", func(w http.ResponseWriter, r *http.Request) {
		uid := r.PathValue("uid")
		switch uid {
		case "u1":
			_, _ = w.Write([]byte(`{"ok":true,"checkin_done":true,"checkin_message":"今天已签到","credits":100}`))
		case "u2":
			_, _ = w.Write([]byte(`{"ok":true,"checkin_done":true,"checkin_message":"签到成功 +50","credits":100}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true,"checkin_done":false,"checkin_message":"risk forbidden 11140"}`))
		}
	})
	mux.HandleFunc("POST /panel/api/accounts/{uid}/balance", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"credits":123,"credits_total":456}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestListAccountsFiltersRealm(t *testing.T) {
	srv := fakeWB(t, "k")
	p := New(srv.URL, "k", core.RegionCN)
	creds, sts, err := p.ListAccounts(context.Background())
	if err != nil {
		t.Fatalf("ListAccounts: %v", err)
	}
	if len(creds) != 2 {
		t.Fatalf("CN realm 应有 2 个账号，得 %d", len(creds))
	}
	for _, c := range creds {
		if c.Region != core.RegionCN {
			t.Errorf("账号 %s region 应为 cn", c.AccountID)
		}
	}
	_ = sts
}

func TestUnauthorized(t *testing.T) {
	srv := fakeWB(t, "right")
	p := New(srv.URL, "wrong", core.RegionCN)
	_, _, err := p.ListAccounts(context.Background())
	if err != ErrUnauthorized {
		t.Errorf("错误 key 应返回 ErrUnauthorized，得 %v", err)
	}
}

func TestCheckinResultMapping(t *testing.T) {
	srv := fakeWB(t, "")
	p := New(srv.URL, "", core.RegionCN)
	ctx := context.Background()

	// u1: 已签到 → Already
	r, err := p.Run(ctx, &provider.Credential{AccountID: "u1"}, core.TaskCheckin)
	if err != nil {
		t.Fatalf("Run u1: %v", err)
	}
	if r.Status != core.StatusAlready {
		t.Errorf("u1 应为 Already，得 %s (%s)", r.Status, r.Message)
	}
	// u2: 新签到成功 → Success
	r, err = p.Run(ctx, &provider.Credential{AccountID: "u2"}, core.TaskCheckin)
	if err != nil {
		t.Fatalf("Run u2: %v", err)
	}
	if r.Status != core.StatusSuccess {
		t.Errorf("u2 应为 Success，得 %s", r.Status)
	}
	// 其他: 风控 → Blocked
	r, err = p.Run(ctx, &provider.Credential{AccountID: "zz"}, core.TaskCheckin)
	if err != nil {
		t.Fatalf("Run zz: %v", err)
	}
	if r.Status != core.StatusBlocked {
		t.Errorf("zz 应为 Blocked，得 %s (%s)", r.Status, r.Message)
	}
}

func TestBalance(t *testing.T) {
	srv := fakeWB(t, "")
	p := New(srv.URL, "", core.RegionCN)
	b, err := p.Balance(context.Background(), &provider.Credential{AccountID: "u1"})
	if err != nil {
		t.Fatalf("Balance: %v", err)
	}
	if b.Total != 100 || b.Currency != "积分" {
		t.Errorf("余额应为 100 积分，得 %+v", b)
	}
	if b.Detail["total"] != 200 {
		t.Errorf("detail.total 应为 200，得 %v", b.Detail)
	}
	if _, err := p.Balance(context.Background(), &provider.Credential{AccountID: "nope"}); err == nil {
		t.Error("不存在的账号应报错")
	}
}

func TestLoginNotSupported(t *testing.T) {
	p := New("http://127.0.0.1:1", "", core.RegionCN)
	_, err := p.Login(context.Background(), "oauth", nil, nil)
	if err == nil {
		t.Error("Login 应返回错误")
	}
}

func TestGatewayUnreachable(t *testing.T) {
	p := New("http://127.0.0.1:1", "", core.RegionCN)
	p.client.CloseIdleConnections()
	if _, _, err := p.ListAccounts(context.Background()); err == nil {
		t.Error("不可达应报错")
	}
}
