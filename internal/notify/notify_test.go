package notify

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"log/slog"
)

func mkResult(st core.Status) *core.TaskResult {
	return &core.TaskResult{Kind: core.TaskCheckin, Status: st, Message: "m", At: time.Now()}
}

func TestOnlyAlertFiltersSuccess(t *testing.T) {
	var mu sync.Mutex
	got := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got++
		mu.Unlock()
	}))
	defer srv.Close()

	n := New(Config{Enabled: true, URL: srv.URL, OnlyAlert: true}, slog.Default())
	n.TaskDone(core.PlatformQoder, "acc", mkResult(core.StatusSuccess))
	n.TaskDone(core.PlatformQoder, "acc", mkResult(core.StatusAlready))
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if got != 0 {
		t.Errorf("only_alert 模式下成功不应推送，得 %d", got)
	}
}

func TestAlertsPushed(t *testing.T) {
	var mu sync.Mutex
	var payloads []Payload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Notify-Secret") != "s3cret" {
			t.Errorf("缺少 secret 头")
		}
		var p Payload
		_ = json.NewDecoder(r.Body).Decode(&p)
		mu.Lock()
		payloads = append(payloads, p)
		mu.Unlock()
	}))
	defer srv.Close()

	n := New(Config{Enabled: true, URL: srv.URL, Secret: "s3cret", OnlyAlert: true}, slog.Default())
	n.TaskDone(core.PlatformWorkBuddy, "甲", mkResult(core.StatusSessionDead))
	n.TaskDone(core.PlatformQoder, "乙", mkResult(core.StatusBlocked))
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(payloads) != 2 {
		t.Fatalf("应推送 2 条异常，得 %d", len(payloads))
	}
	// 并发推送顺序不保证：按集合断言。
	seen := map[string]string{} // platform -> status
	for _, p := range payloads {
		seen[p.Platform] = p.Status
	}
	if seen["workbuddy"] != string(core.StatusSessionDead) {
		t.Errorf("workbuddy 应为 session_dead，得 %s", seen["workbuddy"])
	}
	if seen["qoder"] != string(core.StatusBlocked) {
		t.Errorf("qoder 应为 blocked，得 %s", seen["qoder"])
	}
}

func TestAllPushWhenNotOnlyAlert(t *testing.T) {
	var mu sync.Mutex
	got := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got++
		mu.Unlock()
	}))
	defer srv.Close()

	n := New(Config{Enabled: true, URL: srv.URL, OnlyAlert: false}, slog.Default())
	n.TaskDone(core.PlatformQoder, "acc", mkResult(core.StatusSuccess))
	n.TaskDone(core.PlatformQoder, "acc", mkResult(core.StatusPending))
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if got != 2 {
		t.Errorf("非 only_alert 模式应全量推送，得 %d", got)
	}
}

func TestDisabledNoop(t *testing.T) {
	n := New(Config{Enabled: false, URL: "http://127.0.0.1:1/x"}, slog.Default())
	n.TaskDone(core.PlatformQoder, "acc", mkResult(core.StatusSessionDead)) // 不应 panic 或阻塞
	if n.Enabled() {
		t.Error("disabled 应返回 Enabled=false")
	}
}
