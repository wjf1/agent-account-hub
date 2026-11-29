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
		// 形状来自 2026-11-29 真实响应探针（脱敏）：额度在 data.incentive_quota_section，
		// window_type=3，只有百分比与笔数，没有绝对额度值。
		_, _ = w.Write([]byte(`{"code":0,"msg":"","data":{
			"member_info":{"hasActiveSubscription":false,"usr_type":0},
			"current_subscription":{"status":0,"end_time":0,"display":{"short_name":"体验版"}},
			"enterprise_window_limit_section":{"entitlement_count":0,"window_limit_groups":[]},
			"incentive_quota_section":{"entitlement_count":6,"usage_exhausted":false,"window_limit_groups":[
				{"feature_group":"x","feature_group_name":"活动赠送额度","window_limits":[
					{"window_type":3,"used_percent":34,"end_time":1797328827159,"item_type":0}
				]}
			]}
		}}`))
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
	if b.Currency != "%" {
		t.Errorf("豆包应为百分比制，得 %q", b.Currency)
	}
	if b.Total != 66 { // 100 - 34（真实 used_percent）
		t.Errorf("剩余百分比应为 66，得 %v", b.Total)
	}
	// 该接口不给绝对额度值，只给笔数——钉死这一事实，防止再被当成积分。
	if b.Detail["entitlement_count"] != 6 {
		t.Errorf("额度笔数应为 6，得 %v", b.Detail["entitlement_count"])
	}
	if b.ExpiresAt.IsZero() {
		t.Error("应解析到最早到期的 window_limits.end_time")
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
