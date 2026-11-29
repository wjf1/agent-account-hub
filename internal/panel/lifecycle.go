package panel

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/wjf1/agent-account-hub/internal/core"
)

// renew POST /api/accounts/{id}/renew：强制续期凭据。
func (s *Server) renew(w http.ResponseWriter, r *http.Request) {
	msg, err := s.h.RenewAccount(r.Context(), r.PathValue("id"))
	if err != nil {
		errJSON(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

// revive POST /api/accounts/{id}/revive：恢复会话死账号。
func (s *Server) revive(w http.ResponseWriter, r *http.Request) {
	msg, err := s.h.ReviveAccount(r.Context(), r.PathValue("id"))
	if err != nil {
		errJSON(w, http.StatusBadGateway, err.Error())
		return
	}
	s.logBuf.add("INFO", "账号已复活 ["+r.PathValue("id")+"] "+msg)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

// setLabel PATCH /api/accounts/{id}/label {"label": "..."}：更新备注。
func (s *Server) setLabel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Label string `json:"label"`
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 4<<10))
	if err != nil || json.Unmarshal(b, &body) != nil {
		errJSON(w, http.StatusBadRequest, "请求体非法")
		return
	}
	label := trimLabel(body.Label)
	if label == "" {
		errJSON(w, http.StatusBadRequest, "备注不能为空")
		return
	}
	if err := s.h.SetLabel(r.PathValue("id"), label); err != nil {
		errJSON(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// trimLabel 截断超长备注（防御性）。
func trimLabel(s string) string {
	b := []byte(s)
	if len(b) > 60 {
		b = b[:60]
	}
	return string(b)
}

var _ = core.TaskCheckin
