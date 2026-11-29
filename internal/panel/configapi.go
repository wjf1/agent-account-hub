package panel

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/wjf1/agent-account-hub/internal/hub"
)

// maskLen 掩码保留首尾长度。
const maskMark = "…"

// maskSecret 打码敏感值（保留前 4 后 4，中间 …）。
func maskSecret(s string) string {
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return strings.Repeat("*", len(s))
	}
	return s[:4] + maskMark + s[len(s)-4:]
}

// isMasked 判断值是否是掩码（保存时保留原值用）。
func isMasked(s string) bool { return strings.Contains(s, maskMark) }

// configGet GET /api/config：返回当前配置（敏感字段打码）+ 需重启字段说明。
func (s *Server) configGet(w http.ResponseWriter, r *http.Request) {
	cfg := s.h.CurrentConfig()
	cfg.WorkBuddy.APIKey = maskSecret(cfg.WorkBuddy.APIKey)
	cfg.PanelKey = maskSecret(cfg.PanelKey)
	cfg.Webhook.Secret = maskSecret(cfg.Webhook.Secret)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"config":         cfg,
		"hot_fields":     []string{"scheduler.*", "webhook.*", "workbuddy.*"},
		"restart_fields": []string{"listen", "panel_key", "data_dir", "doubao.*"},
	})
}

// configSave POST /api/config {"config": {...}}：掩码字段保留原值 → 热应用 → 写盘。
func (s *Server) configSave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Config hub.Config `json:"config"`
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil || json.Unmarshal(b, &body) != nil {
		errJSON(w, http.StatusBadRequest, "请求体非法（需 JSON config 对象）")
		return
	}
	old := s.h.CurrentConfig()
	// 掩码字段回填原值。
	if isMasked(body.Config.WorkBuddy.APIKey) {
		body.Config.WorkBuddy.APIKey = old.WorkBuddy.APIKey
	}
	if isMasked(body.Config.PanelKey) {
		body.Config.PanelKey = old.PanelKey
	}
	if isMasked(body.Config.Webhook.Secret) {
		body.Config.Webhook.Secret = old.Webhook.Secret
	}
	restart := s.h.ApplyConfig(body.Config)
	// 写盘持久化（与启动加载同一路径）。
	if out, merr := json.MarshalIndent(body.Config, "", "  "); merr == nil {
		if werr := os.WriteFile(s.cfgPath, out, 0o600); werr != nil {
			errJSON(w, http.StatusInternalServerError, "热应用成功但写盘失败: "+werr.Error())
			return
		}
	}
	s.logBuf.add("INFO", "配置已更新并热应用（需重启字段见返回）")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restart_required": restart})
}
