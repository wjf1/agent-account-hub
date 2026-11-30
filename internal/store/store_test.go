package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func mkAcc(platform core.Platform, uid string) *Account {
	return &Account{
		Platform:  platform,
		Region:    core.RegionCN,
		AccountID: uid,
		Label:     "u-" + uid,
		Enabled:   true,
		Credential: &provider.Credential{
			Platform: platform, Region: core.RegionCN, AccountID: uid,
			Secret: map[string]string{"token": "secret-" + uid},
		},
	}
}

func TestUpsertAndGet(t *testing.T) {
	s := newTestStore(t)
	a := mkAcc(core.PlatformWorkBuddy, "uid-1")
	if err := s.Upsert(a); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if a.ID == "" {
		t.Fatal("Upsert 应自动生成 ID")
	}
	got, ok := s.Get(a.ID)
	if !ok {
		t.Fatal("Get 应能取到")
	}
	if got.AccountID != "uid-1" || got.Label != "u-uid-1" {
		t.Errorf("取回的账号不一致: %+v", got)
	}
}

func TestCredentialSealedOnDisk(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	a := mkAcc(core.PlatformWorkBuddy, "uid-secret")
	if err := s.Upsert(a); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "data", "accounts.json"))
	if err != nil {
		t.Fatalf("读取落盘文件: %v", err)
	}
	if contains(raw, "secret-uid-secret") {
		t.Fatal("凭据明文出现在落盘文件中")
	}
	// 重新打开后凭据应能解密还原。
	s2, err := Open(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatalf("重新 Open: %v", err)
	}
	got, ok := s2.Get(a.ID)
	if !ok {
		t.Fatal("重新打开后账号应存在")
	}
	if got.Credential == nil || got.Credential.Secret["token"] != "secret-uid-secret" {
		t.Errorf("重新打开后凭据未正确还原: %+v", got.Credential)
	}
}

func contains(b []byte, s string) bool {
	return len(b) >= len(s) && (func() bool {
		for i := 0; i+len(s) <= len(b); i++ {
			if string(b[i:i+len(s)]) == s {
				return true
			}
		}
		return false
	})()
}

func TestRecordResultStateTransitions(t *testing.T) {
	s := newTestStore(t)
	a := mkAcc(core.PlatformWorkBuddy, "uid-r")
	if err := s.Upsert(a); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	// 成功：清零失败计数。
	_ = s.RecordResult(a.ID, core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusSuccess})
	got, _ := s.Get(a.ID)
	if got.ConsecutiveFails != 0 {
		t.Errorf("成功后 ConsecutiveFails 应为 0，得 %d", got.ConsecutiveFails)
	}
	// 限流：进入软冷却，带 RetryAfter 时冷却到墙钟为止。
	_ = s.RecordResult(a.ID, core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusRateLimited, RetryAfter: 5 * time.Minute})
	got, _ = s.Get(a.ID)
	if got.CooldownUntil.Before(time.Now()) {
		t.Error("限流后 CooldownUntil 应在未来")
	}
	if got.Status() != "cooldown" {
		t.Errorf("限流后状态应为 cooldown，得 %s", got.Status())
	}
	if got.CooldownKind != CooldownSoft {
		t.Errorf("限流应产生 soft 冷却，得 %q", got.CooldownKind)
	}
	// 恢复证据隔离：余额任务成功不解除限流冷却（限流只能到期自然恢复）。
	_ = s.RecordResult(a.ID, core.TaskResult{Kind: core.TaskBalance, Status: core.StatusSuccess})
	got, _ = s.Get(a.ID)
	if got.CooldownKind != CooldownSoft || got.CooldownUntil.Before(time.Now()) {
		t.Errorf("余额成功不应解除限流冷却，得 kind=%q until=%v", got.CooldownKind, got.CooldownUntil)
	}
	// 会话失效：一次不杀号，连续 3 次才判死。
	_ = s.RecordResult(a.ID, core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusSessionDead})
	got, _ = s.Get(a.ID)
	if got.SessionDead {
		t.Error("一次 SessionDead 不应判死（历史误判：13 个号全部 refresh 成功）")
	}
	if got.SessionDeadFails != 1 {
		t.Errorf("SessionDeadFails 应为 1，得 %d", got.SessionDeadFails)
	}
	_ = s.RecordResult(a.ID, core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusSessionDead})
	_ = s.RecordResult(a.ID, core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusSessionDead})
	got, _ = s.Get(a.ID)
	if !got.SessionDead {
		t.Error("连续 3 次 SessionDead 应判死")
	}
	// 重新登录后清除。
	_ = s.UpdateCredential(a.ID, a.Credential)
	got, _ = s.Get(a.ID)
	if got.SessionDead {
		t.Error("UpdateCredential 应清除 SessionDead")
	}
	if got.SessionDeadFails != 0 {
		t.Errorf("UpdateCredential 应清零 SessionDeadFails，得 %d", got.SessionDeadFails)
	}
}

// TestSoftCooldownNoEscalationWhileCooling 钉死「冷却中再被限流不翻倍」：
// 补拉探测在冷却期间又吃到 429，不应递增 streak / 延长冷却（对标项目里
// 「全池被推到 2h 封顶」的元凶）。
func TestSoftCooldownNoEscalationWhileCooling(t *testing.T) {
	s := newTestStore(t)
	a := mkAcc(core.PlatformWorkBuddy, "uid-soft")
	_ = s.Upsert(a)
	// 第一次限流（无 RetryAfter）：soft 30m，streak=1。
	_ = s.RecordResult(a.ID, core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusRateLimited})
	got, _ := s.Get(a.ID)
	first := got.CooldownUntil
	if got.SoftStreak != 1 || got.CooldownKind != CooldownSoft {
		t.Fatalf("首次限流应 streak=1 soft，得 streak=%d kind=%q", got.SoftStreak, got.CooldownKind)
	}
	// 冷却中再次限流：不递增、不延长。
	_ = s.RecordResult(a.ID, core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusRateLimited})
	got, _ = s.Get(a.ID)
	if got.SoftStreak != 1 {
		t.Errorf("冷却中再限流不应递增 streak，得 %d", got.SoftStreak)
	}
	if got.CooldownUntil.After(first) {
		t.Errorf("冷却中再限流不应延长冷却：%v → %v", first, got.CooldownUntil)
	}
}

// TestRetryAfterOverridesBackoff 钉死「有重置墙钟就用墙钟，不指数堆加」。
func TestRetryAfterOverridesBackoff(t *testing.T) {
	s := newTestStore(t)
	a := mkAcc(core.PlatformWorkBuddy, "uid-ra")
	_ = s.Upsert(a)
	_ = s.RecordResult(a.ID, core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusRateLimited, RetryAfter: 10 * time.Minute})
	got, _ := s.Get(a.ID)
	if got.SoftStreak != 0 {
		t.Errorf("有 RetryAfter 时不应递增 streak，得 %d", got.SoftStreak)
	}
	// 冷却过期后再来一次带 RetryAfter 的限流：仍是 10m 封顶，不会翻倍。
	a2, _ := s.Get(a.ID)
	a2.CooldownUntil = time.Now().Add(-time.Second)
	a2.CooldownKind = ""
	_ = s.Upsert(a2)
	_ = s.RecordResult(a.ID, core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusRateLimited, RetryAfter: 10 * time.Minute})
	got, _ = s.Get(a.ID)
	remain := time.Until(got.CooldownUntil)
	if remain > 11*time.Minute || remain < 9*time.Minute {
		t.Errorf("RetryAfter 应精确采用墙钟（约 10m），得 %v", remain)
	}
}

// TestBreakerExponential 熔断：连续未知失败 3 次后指数退避 30m×2^n，封顶 6h。
func TestBreakerExponential(t *testing.T) {
	s := newTestStore(t)
	a := mkAcc(core.PlatformWorkBuddy, "uid-br")
	_ = s.Upsert(a)
	for i := 0; i < 3; i++ {
		_ = s.RecordResult(a.ID, core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusUnknown})
	}
	got, _ := s.Get(a.ID)
	if got.CooldownKind != CooldownBreaker {
		t.Fatalf("连续 3 次未知失败应熔断，得 %q", got.CooldownKind)
	}
	// 成功可解除熔断（与 soft 不同：熔断由成功或到期恢复）。
	_ = s.RecordResult(a.ID, core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusSuccess})
	got, _ = s.Get(a.ID)
	if got.CooldownKind != "" {
		t.Errorf("成功应解除熔断，得 %q", got.CooldownKind)
	}
}

func TestRecordBalanceAndSnapshots(t *testing.T) {
	s := newTestStore(t)
	a := mkAcc(core.PlatformWorkBuddy, "uid-b")
	_ = s.Upsert(a)
	now := time.Now()
	if err := s.RecordBalance(a.ID, core.Balance{Total: 100, Currency: "积分"}, now); err != nil {
		t.Fatalf("RecordBalance: %v", err)
	}
	if err := s.RecordBalance(a.ID, core.Balance{Total: 150, Currency: "积分"}, now.Add(time.Hour)); err != nil {
		t.Fatalf("RecordBalance: %v", err)
	}
	snaps := s.Snapshots(a.ID)
	if len(snaps) != 2 || snaps[0].Total != 100 || snaps[1].Total != 150 {
		t.Errorf("快照数量或顺序错误: %+v", snaps)
	}
	got, _ := s.Get(a.ID)
	if got.LastBalance == nil || got.LastBalance.Total != 150 {
		t.Errorf("LastBalance 应为 150，得 %+v", got.LastBalance)
	}
}

func TestListSortedByCreditsDesc(t *testing.T) {
	s := newTestStore(t)
	for _, u := range []string{"a", "b", "c"} {
		_ = s.Upsert(mkAcc(core.PlatformWorkBuddy, u))
	}
	list := s.List()
	if len(list) != 3 {
		t.Fatalf("应有 3 个账号，得 %d", len(list))
	}
	_ = s.RecordBalance(list[0].ID, core.Balance{Total: 10}, time.Now())
	_ = s.RecordBalance(list[2].ID, core.Balance{Total: 999}, time.Now())
	sorted := s.List()
	if sorted[0].LastBalance == nil || sorted[0].LastBalance.Total != 999 {
		t.Errorf("积分最高的应排第一，得 %+v", sorted[0].LastBalance)
	}
}

func TestRemove(t *testing.T) {
	s := newTestStore(t)
	a := mkAcc(core.PlatformWorkBuddy, "uid-x")
	_ = s.Upsert(a)
	if err := s.Remove(a.ID); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, ok := s.Get(a.ID); ok {
		t.Error("删除后不应取到")
	}
	if err := s.Remove(a.ID); err == nil {
		t.Error("重复删除应返回 ErrNotFound")
	}
}
