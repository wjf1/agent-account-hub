package panel

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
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
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return s[:1] + maskMark // 短值也含 maskMark，保证 isMasked 回填判定成立
	}
	return s[:4] + maskMark + s[len(s)-4:]
}

// isMasked 判断值是否是掩码（保存时保留原值用）。
func isMasked(s string) bool { return strings.Contains(s, maskMark) }

// writeFileAtomic 面板侧原子写（临时文件 + rename）。
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".cfg-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// configGet GET /api/config：返回当前配置（敏感字段打码）+ 需重启字段说明。
func (s *Server) configGet(w http.ResponseWriter, r *http.Request) {
	cfg := s.h.CurrentConfig()
	maskConfigSecrets(&cfg, nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"config":         cfg,
		"hot_fields":     []string{"scheduler.*", "webhook.*", "workbuddy.*"},
		"restart_fields": []string{"listen", "panel_key", "data_dir", "doubao.*"},
	})
}

// maskConfigSecrets 打码 cfg 中的敏感字段（GET 响应用）。
// 注意：Email 是共享指针，必须克隆后再打码，否则会把 Hub 运行时的真实 SMTP
// 密码替换成掩码值（之后邮件通道全部失败）。
func maskConfigSecrets(cfg *hub.Config, old *hub.Config) {
	cfg.WorkBuddy.APIKey = maskSecret(cfg.WorkBuddy.APIKey)
	cfg.PanelKey = maskSecret(cfg.PanelKey)
	cfg.Webhook.Secret = maskSecret(cfg.Webhook.Secret)
	if cfg.Webhook.Email != nil {
		e := *cfg.Webhook.Email
		e.Pass = maskSecret(e.Pass)
		cfg.Webhook.Email = &e
	}
}

// refillConfigSecrets 把「已是掩码」的字段回填为 old 的原值（POST 保存用）：
// 用户提交的打码 JSON 不能把真实密码冲掉；非掩码的新值则保留。
func refillConfigSecrets(cfg *hub.Config, old *hub.Config) {
	if isMasked(cfg.WorkBuddy.APIKey) {
		cfg.WorkBuddy.APIKey = old.WorkBuddy.APIKey
	}
	if isMasked(cfg.PanelKey) {
		cfg.PanelKey = old.PanelKey
	}
	if isMasked(cfg.Webhook.Secret) {
		cfg.Webhook.Secret = old.Webhook.Secret
	}
	if cfg.Webhook.Email != nil && isMasked(cfg.Webhook.Email.Pass) {
		if old.Webhook.Email != nil {
			cfg.Webhook.Email.Pass = old.Webhook.Email.Pass
		}
	}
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
	refillConfigSecrets(&body.Config, &old)
	restart := s.h.ApplyConfig(body.Config)
	// 写盘持久化（与启动加载同一路径）。
	if out, merr := json.MarshalIndent(body.Config, "", "  "); merr == nil {
		if werr := writeFileAtomic(s.cfgPath, out, 0o600); werr != nil {
			errJSON(w, http.StatusInternalServerError, "热应用成功但写盘失败: "+werr.Error())
			return
		}
	}
	s.logBuf.add("INFO", "配置已更新并热应用（需重启字段见返回）")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restart_required": restart})
}
