package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
)

// historyRetention 是签到/任务历史记录的保留期。
const historyRetention = 90 * 24 * time.Hour

// HistoryRecord 是一次任务执行的历史行（append-only，按天可查）。
type HistoryRecord struct {
	At       time.Time     `json:"at"`
	Account  string        `json:"account"` // 账号 ID
	Label    string        `json:"label"`   // 备注快照
	Platform core.Platform `json:"platform"`
	Kind     core.TaskKind `json:"kind"`   // checkin / balance / keepalive
	Reason   string        `json:"reason"` // daily / catch-up / slot-N / manual / balance
	Status   core.Status   `json:"status"`
	Message  string        `json:"message"`
}

// historyStore 是历史记录的内存态（落盘 history.json，滚动保留 90 天）。
type historyStore struct {
	mu      sync.Mutex
	records []HistoryRecord
	dir     string
}

// loadHistory 从磁盘加载。
func loadHistory(dir string) *historyStore {
	h := &historyStore{dir: dir}
	if b, err := os.ReadFile(filepath.Join(dir, "history.json")); err == nil {
		_ = json.Unmarshal(b, &h.records)
	}
	return h
}

// append 追加一条并按保留期裁剪落盘。
func (h *historyStore) append(rec HistoryRecord) error {
	h.mu.Lock()
	h.records = append(h.records, rec)
	cutoff := time.Now().Add(-historyRetention)
	kept := h.records[:0]
	for _, r := range h.records {
		if r.At.After(cutoff) {
			kept = append(kept, r)
		}
	}
	h.records = kept
	b, err := json.Marshal(h.records)
	h.mu.Unlock()
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(h.dir, "history.json"), b, 0o600)
}

// RecordHistory 追加一条历史（Store 公开写路径内部调用；错误不阻塞主流程）。
func (s *Store) recordHistory(rec HistoryRecord) {
	if s.hist == nil {
		return
	}
	_ = s.hist.append(rec)
}

// ListHistory 按过滤条件返回历史（时间倒序，最多 500 条）。
// days<=0 表示不限；account / kind 为空表示不限。
func (s *Store) ListHistory(days int, account string, kind string) []HistoryRecord {
	if s.hist == nil {
		return nil
	}
	s.hist.mu.Lock()
	defer s.hist.mu.Unlock()
	var cutoff time.Time
	if days > 0 {
		cutoff = time.Now().AddDate(0, 0, -days)
	}
	out := make([]HistoryRecord, 0, 64)
	for i := len(s.hist.records) - 1; i >= 0 && len(out) < 500; i-- {
		r := s.hist.records[i]
		if !cutoff.IsZero() && r.At.Before(cutoff) {
			continue
		}
		if account != "" && r.Account != account {
			continue
		}
		if kind != "" && string(r.Kind) != kind {
			continue
		}
		out = append(out, r)
	}
	return out
}
