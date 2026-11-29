package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// lockStaleAfter 之后仍未释放的锁视为陈旧（进程崩溃残留），自动清理。
const lockStaleAfter = 5 * time.Minute

// ErrLocked 表示数据文件正被另一个进程写入。
var ErrLocked = errors.New("store: 数据文件正被另一进程写入")

// fileLock 是跨进程写锁（O_CREATE|O_EXCL 竞争 + 陈旧锁清理）。
// 保护 flushAccounts / flushSnapshots 的「读-改-写全量覆盖」窗口：
// hub 与 addqoder / adddoubao CLI 并发写同一 accounts.json 时防止互相覆盖。
type fileLock struct {
	path string
	f    *os.File
}

// acquireLock 获取 dir 下的写锁；默认等待至多 3 秒（20ms 轮询），陈旧锁自动清理。
func acquireLock(dir, name string) (*fileLock, error) {
	path := filepath.Join(dir, name)
	deadline := time.Now().Add(3 * time.Second)
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = fmt.Fprintf(f, "pid=%d at=%s\n", os.Getpid(), time.Now().Format(time.RFC3339))
			return &fileLock{path: path, f: f}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("store: 创建锁失败: %w", err)
		}
		// 已存在：检查是否陈旧。
		if st, serr := os.Stat(path); serr == nil && time.Since(st.ModTime()) > lockStaleAfter {
			_ = os.Remove(path)
			continue
		}
		if time.Now().After(deadline) {
			return nil, ErrLocked
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// release 释放并删除锁文件。
func (l *fileLock) release() {
	if l == nil {
		return
	}
	_ = l.f.Close()
	_ = os.Remove(l.path)
}
