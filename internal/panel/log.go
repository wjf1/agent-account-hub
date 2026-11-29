package panel

import (
	"sync"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/hub"
)

// logEntry 是一条运行日志。
type logEntry struct {
	At    time.Time `json:"at"`
	Level string    `json:"level"`
	Msg   string    `json:"msg"`
}

// ringLog 是固定容量的内存日志环。
type ringLog struct {
	mu  sync.Mutex
	buf []logEntry
	cap int
}

func newRingLog(n int) *ringLog {
	return &ringLog{buf: make([]logEntry, 0, n), cap: n}
}

// add 追加一条日志，超出容量时丢弃最旧的。
func (r *ringLog) add(level, msg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf = append(r.buf, logEntry{At: time.Now(), Level: level, Msg: msg})
	if len(r.buf) > r.cap {
		r.buf = r.buf[len(r.buf)-r.cap:]
	}
}

// snapshot 返回日志副本（最新在前）。
func (r *ringLog) snapshot() []logEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]logEntry, len(r.buf))
	for i, e := range r.buf {
		out[len(r.buf)-1-i] = e
	}
	return out
}

// platformsOf 返回已注册平台的 ID 与能力。
func platformsOf(h *hub.Hub) []map[string]any {
	out := []map[string]any{}
	for _, p := range h.Registry().List() {
		c := p.Capabilities()
		tasks := make([]string, 0, len(c.Tasks))
		for _, t := range c.Tasks {
			tasks = append(tasks, string(t))
		}
		regions := make([]string, 0, len(c.Regions))
		for _, rr := range c.Regions {
			regions = append(regions, string(rr))
		}
		out = append(out, map[string]any{
			"id": string(p.ID()), "tasks": tasks, "regions": regions,
		})
	}
	return out
}

var _ = core.PlatformWorkBuddy
