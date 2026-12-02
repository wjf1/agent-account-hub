package panel

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/wjf1/agent-account-hub/internal/providers/workbuddy"
)

// gatewayTimeout 透传请求的上下文超时：wb2api 侧 request_logs 要读 JSONL 归档、
// usage 要聚合窗口，单次封顶 15s；客户端断开时随 r.Context() 取消。
const gatewayTimeout = 15 * time.Second

// gatewayOverview 透传 wb2api 池状态（整个池，含 global 账号与调度信息，不做 realm 过滤）。
func (s *Server) gatewayOverview(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), gatewayTimeout)
	defer cancel()
	raw, err := s.h.Gateway().GatewayOverview(ctx)
	if err != nil {
		s.gatewayErr(w, err)
		return
	}
	writeRaw(w, raw)
}

// gatewayLogs 透传 wb2api 最近请求归档；limit 默认 100、上限 500（wb2api 侧硬上限 1000）。
func (s *Server) gatewayLogs(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 500 {
		limit = 500
	}
	ctx, cancel := context.WithTimeout(r.Context(), gatewayTimeout)
	defer cancel()
	raw, err := s.h.Gateway().RequestLogs(ctx, limit)
	if err != nil {
		s.gatewayErr(w, err)
		return
	}
	writeRaw(w, raw)
}

// gatewayUsage 透传 wb2api 用量聚合；hours 默认 72、0=全部历史、上限 1440（60 天）。
func (s *Server) gatewayUsage(w http.ResponseWriter, r *http.Request) {
	hours := 72
	if v := r.URL.Query().Get("hours"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			hours = n
		}
	}
	if hours > 1440 {
		hours = 1440
	}
	ctx, cancel := context.WithTimeout(r.Context(), gatewayTimeout)
	defer cancel()
	raw, err := s.h.Gateway().Usage(ctx, hours)
	if err != nil {
		s.gatewayErr(w, err)
		return
	}
	writeRaw(w, raw)
}

// gatewayErr 把 wb2api 侧错误映射成 502；api_key 错误附带配置提示。
// 不把上游响应体原样透出，避免 wb2api 侧错误信息里的细节越过 hub 的鉴权边界。
func (s *Server) gatewayErr(w http.ResponseWriter, err error) {
	msg := "wb2api 请求失败"
	switch {
	case errors.Is(err, workbuddy.ErrUnauthorized):
		msg = "wb2api 拒绝访问：请检查 config.workbuddy.api_key"
	case errors.Is(err, workbuddy.ErrGatewayUnreachable):
		msg = "wb2api 不可达：请确认已启动并检查 config.workbuddy.base_url"
	}
	writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": msg})
}

// writeRaw 把 wb2api 原样 JSON 透传给前端（不反序列化、不裁剪字段）。
func writeRaw(w http.ResponseWriter, raw []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}
