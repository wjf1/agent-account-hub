package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/notify"
	"github.com/wjf1/agent-account-hub/internal/store"
)

// TestWorkBuddyThresholdAlert 钉死「网关账号积分纳入阈值告警」这条链路：
// WorkBuddy 账号走代理模式，Balance() 读 wb2api overview 的 credits；余额任务
// 完成后低于 webhook.credit_thresholds[workbuddy] 要发 credit_below_threshold，
// 且每账号每日最多一次。
//
// 背景：与 WorkBuddy2API 的合并需求文档把「额度状态无法联动」列为痛点；实际
// 这条联动在代理模式里已经成立（hub 不持有凭据，积分来源就是网关），本测试
// 防止后续重构把它弄丢。
func TestWorkBuddyThresholdAlert(t *testing.T) {
	// 假 wb2api：账号 u1 只有 5 积分（低于阈值 50），u2 积分充足。
	var credits atomic.Int64
	credits.Store(5)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/panel/api/overview":
			_, _ = w.Write([]byte(`{"version":"t","accounts":[
				{"uid":"u1","nickname":"低分号","credits":` + itoa(credits.Load()) + `,"realm":"cn"},
				{"uid":"u2","nickname":"高分号","credits":9999,"realm":"cn"}]}`))
		case "/panel/api/accounts/u1/balance":
			_, _ = w.Write([]byte(`{"ok":true,"credits":` + itoa(credits.Load()) + `,"credits_total":100}`))
		case "/panel/api/accounts/u2/balance":
			_, _ = w.Write([]byte(`{"ok":true,"credits":9999,"credits_total":9999}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(up.Close)

	// 假 webhook 接收端，记录收到的所有事件。
	var alerts atomic.Int64
	var gotPlatform, gotAccount atomic.Value
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p notify.Payload
		_ = json.NewDecoder(r.Body).Decode(&p)
		if p.Event == "credit_below_threshold" {
			alerts.Add(1)
			gotPlatform.Store(p.Platform)
			gotAccount.Store(p.Account)
		}
		w.WriteHeader(200)
	}))
	t.Cleanup(hook.Close)

	cfg := DefaultConfig()
	cfg.DataDir = t.TempDir()
	cfg.WorkBuddy.BaseURL = up.URL
	cfg.WorkBuddy.SyncEnabled = false
	// gap 传极小值跳过 provider 的 3s 等待（NewWithGap 把 <=0 视为默认，故给 1ns）。
	cfg.WorkBuddy.Gap = time.Nanosecond
	cfg.Webhook = notify.Config{
		Enabled: true, URL: hook.URL, Format: "json", OnlyAlert: true,
		CreditThresholds: map[string]float64{"workbuddy": 50},
	}
	h, err := New(cfg, Logger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	if n, err := h.SyncWorkBuddy(ctx); err != nil || n != 2 {
		t.Fatalf("SyncWorkBuddy: n=%d err=%v", n, err)
	}

	runBalance := func(uid string) {
		t.Helper()
		id := store.MakeID(core.PlatformWorkBuddy, core.RegionCN, uid)
		acc, ok := h.Store().Get(id)
		if !ok {
			t.Fatalf("账号 %s 不在池中", uid)
		}
		if _, err := h.RunTask(ctx, acc, core.TaskBalance); err != nil {
			t.Fatalf("RunTask(balance) %s: %v", uid, err)
		}
	}

	runBalance("u1")
	runBalance("u2")
	// 同日再跑一次 u1：不应重复告警。
	runBalance("u1")

	// ThresholdAlert 是 goroutine 异步发送，等一会儿再断言。
	deadline := time.Now().Add(3 * time.Second)
	for alerts.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := alerts.Load(); got != 1 {
		t.Errorf("应恰好告警 1 次（低分号一次、高分号不告、同日不重复），得 %d", got)
	}
	if p, _ := gotPlatform.Load().(string); p != "workbuddy" {
		t.Errorf("告警平台应为 workbuddy，得 %q", p)
	}
	if a, _ := gotAccount.Load().(string); a != "低分号" {
		t.Errorf("告警账号应为低分号，得 %q", a)
	}

	// 积分回到阈值以上后余额任务不再告警，且余额快照已落盘。
	credits.Store(500)
	runBalance("u1")
	time.Sleep(150 * time.Millisecond)
	if got := alerts.Load(); got != 1 {
		t.Errorf("积分恢复后不应再告警，得 %d", got)
	}
	acc, _ := h.Store().Get(store.MakeID(core.PlatformWorkBuddy, core.RegionCN, "u1"))
	if acc.LastBalance == nil || acc.LastBalance.Total != 500 {
		t.Errorf("余额快照应更新为 500，得 %+v", acc.LastBalance)
	}
	if len(h.Store().Snapshots(acc.ID)) < 3 {
		t.Errorf("应累计 ≥3 条快照，得 %d", len(h.Store().Snapshots(acc.ID)))
	}
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
