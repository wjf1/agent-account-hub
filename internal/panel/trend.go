package panel

import (
	"net/http"
	"time"

	"github.com/wjf1/agent-account-hub/internal/store"
)

// snapshots GET /api/accounts/{id}/snapshots：账号余额快照（时间升序）。
func (s *Server) snapshots(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.h.Store().Get(id); !ok {
		errJSON(w, http.StatusNotFound, "账号不存在")
		return
	}
	snaps := s.h.Store().Snapshots(id)
	type point struct {
		At    time.Time `json:"at"`
		Total float64   `json:"total"`
		From  string    `json:"from,omitempty"` // 来源账号（跨账号聚合时用）
	}
	pts := make([]point, 0, len(snaps))
	for _, sn := range snaps {
		pts = append(pts, point{At: sn.At, Total: sn.Total, From: sn.Account})
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "points": pts})
}

var _ = store.ErrNotFound
