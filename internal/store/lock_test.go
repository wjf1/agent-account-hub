package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileLockExclusive(t *testing.T) {
	dir := t.TempDir()
	l1, err := acquireLock(dir, "test.lock")
	if err != nil {
		t.Fatalf("首次获取失败: %v", err)
	}
	if _, err := acquireLock(dir, "test.lock"); !errors.Is(err, ErrLocked) {
		t.Errorf("持有期间二次获取应返回 ErrLocked，得 %v", err)
	}
	l1.release()
	l2, err := acquireLock(dir, "test.lock")
	if err != nil {
		t.Fatalf("释放后应可重新获取: %v", err)
	}
	l2.release()
	if _, err := os.Stat(filepath.Join(dir, "test.lock")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("释放后锁文件应被删除，err=%v", err)
	}
}

func TestFileLockStaleCleanup(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "stale.lock")
	// 伪造 10 分钟前的陈旧锁。
	old := time.Now().Add(-lockStaleAfter - 5*time.Minute)
	if err := os.WriteFile(p, []byte("pid=dead"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	l, err := acquireLock(dir, "stale.lock")
	if err != nil {
		t.Fatalf("陈旧锁应被自动清理并获取成功: %v", err)
	}
	l.release()
}

func TestFileLockNilReleaseSafe(t *testing.T) {
	var l *fileLock
	l.release() // 不应 panic
}
