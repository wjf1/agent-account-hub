package panel

import (
	"encoding/json"
	"net/http"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/hub"
	"github.com/wjf1/agent-account-hub/internal/store"
)

// batchStart POST /api/batch/start {"kind":"checkin"|"balance"}：对全部启用的
// 非会话死账号启动串行批量任务。已在跑时返回 409。
func (s *Server) batchStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind     string `json:"kind"`
		Platform string `json:"platform,omitempty"`
		Group    string `json:"group,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		errJSON(w, http.StatusBadRequest, "请求体非法")
		return
	}
	switch body.Kind {
	case string(core.TaskCheckin), string(core.TaskBalance):
	default:
		errJSON(w, http.StatusBadRequest, "kind 仅支持 checkin / balance")
		return
	}
	var ids []string
	for _, a := range s.h.Store().List() {
		if a.Enabled && !a.SessionDead && s.supportsKind(a, core.TaskKind(body.Kind)) {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) == 0 {
		errJSON(w, http.StatusBadRequest, "没有可执行任务的账号")
		return
	}
	seq, total, ok, err := s.h.StartBatchFiltered(body.Kind, ids, hub.BatchOpts{Platform: body.Platform, Group: body.Group})
	if err != nil {
		errJSON(w, http.StatusBadRequest, err.Error())
		return
	}
	if !ok {
		errJSON(w, http.StatusConflict, "已有批量任务在执行")
		return
	}
	s.logBuf.add("INFO", "批量任务已启动 [kind="+body.Kind+" count="+itoa(total)+"]")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "seq": seq, "total": total})
}

// batchStop POST /api/batch/stop：请求停止当前批次。
func (s *Server) batchStop(w http.ResponseWriter, r *http.Request) {
	if !s.h.StopBatch() {
		errJSON(w, http.StatusConflict, "没有正在执行的批量任务")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// batchStatus GET /api/batch/status：当前批次进度。
func (s *Server) batchStatus(w http.ResponseWriter, r *http.Request) {
	st, ok := s.h.BatchStatus()
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "running": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "running": st.Running, "batch": st})
}

// itoa 避免 strconv 导入蔓延的小工具。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// supportsKind 判断账号所属平台是否声明支持该任务（豆包工作版无签到，不应进签到批次）。
func (s *Server) supportsKind(a *store.Account, kind core.TaskKind) bool {
	p, ok := s.h.Registry().Get(a.Platform)
	if !ok {
		return false
	}
	for _, t := range p.Capabilities().Tasks {
		if t == kind {
			return true
		}
	}
	return false
}
