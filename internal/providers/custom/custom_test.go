package custom

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
)

var svc = Service{
	Name:           "demo",
	Method:         http.MethodPost,
	URL:            "PLACEHOLDER",
	AuthStyle:      "bearer",
	SuccessKeyword: "\"ok\":true",
	CreditsPath:    "data.reward.points",
	FailKeywords:   []string{"未登录"},
}

func cred() *provider.Credential {
	return &provider.Credential{
		Platform: core.PlatformCustom, Region: core.RegionCN, AccountID: "demo:abc…xyz",
		Secret: map[string]string{"service": "demo", "credential": "secret-token"},
	}
}

func TestCheckinSuccessWithCredits(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-token" {
			t.Errorf("bearer 头错误: %q", r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"ok":true,"data":{"reward":{"points":50}}}`))
	}))
	defer srv.Close()
	p := New([]Service{withURL(srv.URL)})
	res, err := p.Run(context.Background(), cred(), core.TaskCheckin)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != core.StatusSuccess || res.Amount != 50 {
		t.Errorf("应 success/50，得 %s/%v (%s)", res.Status, res.Amount, res.Message)
	}
}

func TestCheckinFailKeywordBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"msg":"未登录"}`))
	}))
	defer srv.Close()
	p := New([]Service{withURL(srv.URL)})
	res, _ := p.Run(context.Background(), cred(), core.TaskCheckin)
	if res.Status != core.StatusBlocked {
		t.Errorf("命中 fail_keyword 应 blocked，得 %s", res.Status)
	}
}

func TestCheckinMissingKeywordUnknown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":false}`))
	}))
	defer srv.Close()
	p := New([]Service{withURL(srv.URL)})
	res, _ := p.Run(context.Background(), cred(), core.TaskCheckin)
	if res.Status != core.StatusUnknown {
		t.Errorf("缺成功关键字应 unknown，得 %s", res.Status)
	}
}

func TestCheckinAlreadyHint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"msg":"今日已签到"}`))
	}))
	defer srv.Close()
	p := New([]Service{withURL(srv.URL)})
	res, _ := p.Run(context.Background(), cred(), core.TaskCheckin)
	if res.Status != core.StatusAlready {
		t.Errorf("已签提示应 already，得 %s", res.Status)
	}
}

func TestLoginAndUnknownService(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	p := New([]Service{withURL(srv.URL)})
	c, err := p.Login(context.Background(), "service", map[string]string{"service": "demo", "credential": "tok"}, nil)
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if c.Secret["service"] != "demo" {
		t.Errorf("凭据缺服务名: %+v", c.Secret)
	}
	if _, err := p.Login(context.Background(), "service", map[string]string{"service": "nope", "credential": "x"}, nil); err == nil {
		t.Error("未定义服务应报错")
	}
}

func TestExtractPath(t *testing.T) {
	var raw = []byte(`{"a":{"b":[1,2,{"c":7}]}}`)
	if extractPath(raw, "a.b.2.c") != 7 {
		t.Errorf("点路径提取错误")
	}
	var obj = []byte(`{"data":{"points":12}}`)
	if extractPath(obj, "data.points") != 12 {
		t.Errorf("简单路径提取错误")
	}
}

func withURL(u string) Service {
	s := svc
	s.URL = u
	return s
}

var _ = json.Marshal
