package panel

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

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

// trimLabel 截断超长备注（防御性）；按 rune 截断避免中文被截成非法 UTF-8。
func trimLabel(s string) string {
	runes := []rune(s)
	if len(runes) > 30 {
		runes = runes[:30]
	}
	return strings.TrimSpace(string(runes))
}

var _ = core.TaskCheckin

// apiHistory GET /api/history?days=7&account=&kind=：历史记录（时间倒序）。
func (s *Server) apiHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	days := atoiDefault(q.Get("days"), 7)
	recs := s.h.Store().ListHistory(days, q.Get("account"), q.Get("kind"))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "records": recs, "count": len(recs)})
}

// historyExport GET /api/export/history.csv：CSV 导出。
func (s *Server) historyExport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	days := atoiDefault(q.Get("days"), 30)
	recs := s.h.Store().ListHistory(days, q.Get("account"), q.Get("kind"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=history.csv")
	_, _ = w.Write([]byte("\xef\xbb\xbf"))
	_, _ = w.Write([]byte("time,label,platform,kind,status,message\n"))
	for _, rec := range recs {
		line := rec.At.Format("2006-01-02 15:04:05") + "," +
			csvCell(rec.Label) + "," + string(rec.Platform) + "," + string(rec.Kind) + "," +
			string(rec.Status) + "," + csvCell(rec.Message) + "\n"
		_, _ = w.Write([]byte(line))
	}
}

// setGroup PATCH /api/accounts/{id}/group。
func (s *Server) setGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Group string `json:"group"`
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 4<<10))
	if err != nil || json.Unmarshal(b, &body) != nil {
		errJSON(w, http.StatusBadRequest, "请求体非法")
		return
	}
	if err := s.h.Store().SetGroup(r.PathValue("id"), strings.TrimSpace(body.Group)); err != nil {
		errJSON(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// atoiDefault 字符串转 int，失败用默认值。
func atoiDefault(s string, def int) int {
	if s == "" {
		return def
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return def
		}
		n = n*10 + int(c-'0')
	}
	if n == 0 {
		return def
	}
	return n
}

// csvCell CSV 单元格转义。
func csvCell(s string) string {
	if strings.ContainsAny(s, ",\"\n") {
		return "\"" + strings.ReplaceAll(s, "\"", "\"\"") + "\""
	}
	return s
}

// apiStats GET /api/stats?days=7：按平台×类型的成功率统计。
func (s *Server) apiStats(w http.ResponseWriter, r *http.Request) {
	days := atoiDefault(r.URL.Query().Get("days"), 7)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "days": days, "stats": s.h.Store().HistoryStats(days)})
}
