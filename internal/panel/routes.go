package panel

import (
	"net/http"
	"time"

	"context"
	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/version"
)

// routes 注册路由。
func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.healthz)
	s.mux.HandleFunc("GET /{$}", s.index)
	s.mux.HandleFunc("GET /app.js", s.appJS)
	s.mux.HandleFunc("GET /api/overview", s.overview)
	s.mux.HandleFunc("GET /api/accounts", s.listAccounts)
	s.mux.HandleFunc("POST /api/accounts/{id}/enable", s.enable)
	s.mux.HandleFunc("POST /api/accounts/{id}/disable", s.disable)
	s.mux.HandleFunc("POST /api/accounts/{id}/run/{kind}", s.runTask)
	s.mux.HandleFunc("POST /api/accounts/{id}/renew", s.renew)
	s.mux.HandleFunc("POST /api/accounts/{id}/revive", s.revive)
	s.mux.HandleFunc("PATCH /api/accounts/{id}/label", s.setLabel)
	s.mux.HandleFunc("GET /api/accounts/{id}/snapshots", s.snapshots)
	s.mux.HandleFunc("POST /api/qoder/device/start", s.qoderStart)
	s.mux.HandleFunc("GET /api/qoder/device/poll", s.qoderPoll)
	s.mux.HandleFunc("POST /api/doubao/login", s.doubaoLogin)
	s.mux.HandleFunc("POST /api/doubao/import-local", s.doubaoImportLocal)
	s.mux.HandleFunc("POST /api/batch/start", s.batchStart)
	s.mux.HandleFunc("POST /api/batch/stop", s.batchStop)
	s.mux.HandleFunc("GET /api/batch/status", s.batchStatus)
	s.mux.HandleFunc("GET /api/config", s.configGet)
	s.mux.HandleFunc("POST /api/config", s.configSave)
	s.mux.HandleFunc("GET /api/custom/services", s.customServices)
	s.mux.HandleFunc("POST /api/custom/login", s.customLogin)
	s.mux.HandleFunc("POST /api/sync", s.sync)
	s.mux.HandleFunc("GET /api/history", s.apiHistory)
	s.mux.HandleFunc("GET /api/stats", s.apiStats)
	s.mux.HandleFunc("GET /api/export/history.csv", s.historyExport)
	s.mux.HandleFunc("PATCH /api/accounts/{id}/group", s.setGroup)
	s.mux.HandleFunc("GET /api/logs", s.logs)
	s.mux.HandleFunc("GET /api/gateway/overview", s.gatewayOverview)
	s.mux.HandleFunc("GET /api/gateway/logs", s.gatewayLogs)
	s.mux.HandleFunc("GET /api/gateway/usage", s.gatewayUsage)
}

// healthz 探活。
func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": version.Version, "time": time.Now()})
}

// index 返回页面。html 本身始终 no-cache（它是版本的入口，必须每次拿到最新引用），
// 里面引用的 js/css 由 versionedPage 注入 ?v= 指纹后走 immutable 缓存。
func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(versionedPage())
}

// appJS 返回脚本（带内容指纹缓存，见 assets.go）。
func (s *Server) appJS(w http.ResponseWriter, r *http.Request) {
	serveAsset(w, r, "app.js", "application/javascript; charset=utf-8")
}

// overview 返回 KPI 与账号列表。
func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	accs := s.h.Store().List()
	var ready, dead, checked, cooldown int
	var credits float64
	for _, a := range accs {
		switch a.Status() {
		case "ready":
			ready++
		case "session_dead":
			dead++
		case "cooldown":
			cooldown++
		}
		if a.LastBalance != nil && a.LastBalance.Currency != "%" {
			credits += a.LastBalance.Total
		}
		if res, ok := a.LastResult[core.TaskCheckin]; ok && res.Status.IsTerminalOK() && sameDay(res.At) {
			checked++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"version": version.Version,
		"kpi": map[string]any{
			"total": len(accs), "ready": ready, "session_dead": dead,
			"cooldown": cooldown, "checked_today": checked, "credits": credits,
		},
		"platforms": platformsOf(s.h),
		"scheduler": s.h.Scheduler().Running(),
		"time":      time.Now(),
	})
}

// listAccounts 返回账号列表。
func (s *Server) listAccounts(w http.ResponseWriter, r *http.Request) {
	accs := s.h.Store().List()
	out := make([]accountView, 0, len(accs))
	q := r.URL.Query().Get("platform")
	for _, a := range accs {
		if q != "" && string(a.Platform) != q {
			continue
		}
		out = append(out, toView(a))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "accounts": out})
}

// enable 启用账号。
func (s *Server) enable(w http.ResponseWriter, r *http.Request) {
	if err := s.h.Store().SetEnabled(r.PathValue("id"), true); err != nil {
		errJSON(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// disable 停用账号。
func (s *Server) disable(w http.ResponseWriter, r *http.Request) {
	if err := s.h.Store().SetEnabled(r.PathValue("id"), false); err != nil {
		errJSON(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// runTask 手动触发一次任务。
func (s *Server) runTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	kind := core.TaskKind(r.PathValue("kind"))
	acc, ok := s.h.Store().Get(id)
	if !ok {
		errJSON(w, http.StatusNotFound, "账号不存在")
		return
	}
	switch kind {
	case core.TaskCheckin, core.TaskBalance, core.TaskKeepalive:
	default:
		errJSON(w, http.StatusBadRequest, "不支持的任务类型")
		return
	}
	// 手动触发的任务用独立生命周期：续期类操作中途断开连接不应取消上游调用
	//（qoder RT 是一次性消费的，取消等于烧凭据）。
	taskCtx, taskCancel := context.WithCancel(context.Background())
	defer taskCancel()
	res, err := s.h.Scheduler().RunNow(taskCtx, acc, kind)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
}

// sync 触发一次 wb2api 账号同步。
func (s *Server) sync(w http.ResponseWriter, r *http.Request) {
	n, err := s.h.SyncWorkBuddy(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "synced": n})
}

// logs 返回环形日志。
func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "logs": s.logBuf.snapshot()})
}

// sameDay 判断 t 是否在今天（东八区）。
func sameDay(t time.Time) bool {
	tz := time.FixedZone("UTC+8", 8*60*60)
	now := time.Now().In(tz)
	return t.In(tz).Format("2006-01-02") == now.Format("2006-01-02")
}
