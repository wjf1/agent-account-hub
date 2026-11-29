package panel

import (
	"context"
	"log/slog"
)

// ringHandler 是把 slog 记录写进环形缓冲的 Handler。
type ringHandler struct {
	ring  *ringLog
	attrs []slog.Attr
}

// newRingHandler 创建桥接 Handler。
func newRingHandler(ring *ringLog) *ringHandler { return &ringHandler{ring: ring} }

// Enabled 总是启用。
func (h *ringHandler) Enabled(_ context.Context, _ slog.Level) bool { return true }

// WithAttrs 追加属性。
func (h *ringHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &ringHandler{ring: h.ring, attrs: append(h.attrs[:len(h.attrs):len(h.attrs)], attrs...)}
}

// WithGroup 忽略分组。
func (h *ringHandler) WithGroup(_ string) slog.Handler { return h }

// Handle 格式化一条记录并写入环。
func (h *ringHandler) Handle(_ context.Context, r slog.Record) error {
	msg := r.Message
	// 把关键属性内联进消息，面板一眼能看懂。
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "account" || a.Key == "kind" || a.Key == "status" || a.Key == "reason" || a.Key == "count" {
			msg += " [" + a.Key + "=" + a.Value.String() + "]"
		}
		return true
	})
	for _, a := range h.attrs {
		if a.Key == "account" {
			msg += " [account=" + a.Value.String() + "]"
		}
	}
	level := "INFO"
	if r.Level >= slog.LevelError {
		level = "ERROR"
	} else if r.Level >= slog.LevelWarn {
		level = "WARN"
	}
	h.ring.add(level, msg)
	return nil
}
