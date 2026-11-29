package doubao

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
)

func newFake(t *testing.T, checkin bool) (*Provider, *httptest.Server) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /alice/commerce/sale/subscription/quota/summary/", func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Cookie"), "sessionid=") {
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{"code":710012001,"msg":"login invalid"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{
			"current_subscription":{"status":1,"end_time":1799000000000,"display":{"short_name":"Pro"}},
			"window_limit_section":{"window_limit_groups":[
				{"feature_group_name":"对话","window_limits":[{"window_type":1,"used_percent":30}]},
				{"feature_group_name":"图像","window_limits":[{"window_type":1,"used_percent":10}]}
			]}}}`))
	})
	var checked bool
	mux.HandleFunc("POST /alice/ug/campaign/v3/detail/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"data":{"tasks":[{"task_kind":"daily_signin",
			"daily_checkin":{"checked_in_today":` + boolJSON(checked) + `,"continuous_days":2,"reward":{"reward_amount":200}}}]}}`))
	})
	mux.HandleFunc("POST /alice/ug/campaign/landing/checkin", func(w http.ResponseWriter, r *http.Request) {
		checked = true // 领取后回读应确认
		_, _ = w.Write([]byte(`{"code":0,"data":{"idempotent":false,"reward_amount":200}}`))
	})
	mux.HandleFunc("GET /info/v2/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "sessionid=newsid; Path=/")
		_, _ = w.Write([]byte("<html>spa</html>"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return New(srv.URL, checkin), srv
}

func mkCred() *provider.Credential {
	return &provider.Credential{
		Platform: core.PlatformDoubao, Region: core.RegionCN, AccountID: "abcd…wxyz",
		Secret: map[string]string{secCookie: "sessionid=abcdwxyz; sessionid_ss=abcdwxyz", secSession: "abcdwxyz"},
	}
}

func TestLoginValidatesCookie(t *testing.T) {
	p, _ := newFake(t, false)
	if _, err := p.Login(context.Background(), "cookie", map[string]string{"cookie": "foo=1"}, nil); err == nil {
		t.Error("缺 sessionid 应报错")
	}
	cred, err := p.Login(context.Background(), "cookie", map[string]string{"cookie": "sessionid=abc12345xyz; a=b"}, nil)
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if cred.AccountID == "" || !strings.Contains(cred.Secret[secCookie], "sessionid=abc12345xyz") {
		t.Errorf("凭据错误: %+v", cred)
	}
	if strings.Contains(cred.AccountID, "abc12345xyz") && len(cred.AccountID) > 12 {
		t.Errorf("AccountID 应打码，得 %s", cred.AccountID)
	}
	if _, err := p.Login(context.Background(), "oauth", nil, nil); err == nil {
		t.Error("非 cookie 方式应报错")
	}
}

func TestBalancePercentAndExpiry(t *testing.T) {
	p, _ := newFake(t, false)
	b, err := p.Balance(context.Background(), mkCred())
	if err != nil {
		t.Fatalf("Balance: %v", err)
	}
	if b.Total != 80 { // (100-30 + 100-10) / 2
		t.Errorf("剩余百分比应为 80，得 %v", b.Total)
	}
	if b.ExpiresAt.IsZero() {
		t.Error("应解析到会员到期时间")
	}
}

func TestBalanceSessionDead(t *testing.T) {
	p, _ := newFake(t, false)
	dead := mkCred()
	dead.Secret[secCookie] = "foo=1" // 桩对无 sessionid 返回 710012001
	if _, err := p.Balance(context.Background(), dead); err == nil {
		t.Error("登录失效应报错")
	}
}

func TestCheckinFlow(t *testing.T) {
	p, _ := newFake(t, true)
	found := false
	for _, k := range p.Capabilities().Tasks {
		if k == core.TaskCheckin {
			found = true
		}
	}
	if !found {
		t.Fatal("显式开启后 Capabilities 应含 checkin")
	}
	res, err := p.Run(context.Background(), mkCred(), core.TaskCheckin)
	if err != nil {
		t.Fatalf("Run checkin: %v", err)
	}
	if res.Status != core.StatusSuccess || res.Amount != 0 {
		t.Errorf("应签到成功，得 %s (%s)", res.Status, res.Message)
	}
	// 未开启签到时应拒绝。
	pOff, _ := newFake(t, false)
	if _, err := pOff.Run(context.Background(), mkCred(), core.TaskCheckin); err == nil {
		t.Error("未开启签到应返回 ErrNotSupported")
	}
}

func TestKeepaliveMergesSetCookie(t *testing.T) {
	p, _ := newFake(t, false)
	cred := mkCred()
	res, err := p.Run(context.Background(), cred, core.TaskKeepalive)
	if err != nil {
		t.Fatalf("Run keepalive: %v", err)
	}
	if res.Status != core.StatusSuccess {
		t.Errorf("保活应成功，得 %s", res.Status)
	}
	if !strings.Contains(cred.Secret[secCookie], "sessionid=newsid") {
		t.Errorf("Set-Cookie 的 sessionid 应回写凭据，得 %s", cred.Secret[secCookie])
	}
	if cred.Secret[secRenewed] == "" {
		t.Error("保活后应记录 renewed_at")
	}
}

func TestParseCookie(t *testing.T) {
	m := parseCookie("a=1; b=2=3; ; c=")
	if m["a"] != "1" || m["b"] != "2=3" || len(m) != 2 {
		t.Errorf("解析错误: %v", m)
	}
}

// boolJSON 布尔转 JSON 字面量。
func boolJSON(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
