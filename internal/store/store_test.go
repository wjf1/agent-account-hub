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
	// 限流：进入冷却。
	_ = s.RecordResult(a.ID, core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusRateLimited, RetryAfter: 5 * time.Minute})
	got, _ = s.Get(a.ID)
	if got.CooldownUntil.Before(time.Now()) {
		t.Error("限流后 CooldownUntil 应在未来")
	}
	if got.Status() != "cooldown" {
		t.Errorf("限流后状态应为 cooldown，得 %s", got.Status())
	}
	// 会话死：标记且不再调度。
	_ = s.RecordResult(a.ID, core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusSessionDead})
	got, _ = s.Get(a.ID)
	if !got.SessionDead {
		t.Error("SessionDead 应被标记")
	}
	// 重新登录后清除。
	_ = s.UpdateCredential(a.ID, a.Credential)
	got, _ = s.Get(a.ID)
	if got.SessionDead {
		t.Error("UpdateCredential 应清除 SessionDead")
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
