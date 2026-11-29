package main

import (
	"context"
	"log/slog"
)

// multiHandler 把一条日志扇出到多个 Handler。
type multiHandler struct {
	hs []slog.Handler
}

// Enabled 任一启用即启用。
func (m multiHandler) Enabled(ctx context.Context, l slog.Level) bool {
	for _, h := range m.hs {
		if h.Enabled(ctx, l) {
			return true
		}
	}
	return false
}

// Handle 依次写每个 Handler。
func (m multiHandler) Handle(ctx context.Context, r slog.Record) error {
	var first error
	for _, h := range m.hs {
		if err := h.Handle(ctx, r.Clone()); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// WithAttrs 透传属性。
func (m multiHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	out := multiHandler{hs: make([]slog.Handler, len(m.hs))}
	for i, h := range m.hs {
		out.hs[i] = h.WithAttrs(attrs)
	}
	return out
}

// WithGroup 透传分组。
func (m multiHandler) WithGroup(name string) slog.Handler {
	out := multiHandler{hs: make([]slog.Handler, len(m.hs))}
	for i, h := range m.hs {
		out.hs[i] = h.WithGroup(name)
	}
	return out
}
