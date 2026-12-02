// Package hub 是账号池网关的装配层：持有 Provider 注册表、存储、调度器，
// 实现 Runner（调度器 → Provider → 落盘），并负责从上游同步账号。
package hub

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/wjf1/agent-account-hub/internal/notify"
	"github.com/wjf1/agent-account-hub/internal/providers/custom"
	"github.com/wjf1/agent-account-hub/internal/scheduler"
)

// WorkBuddyConfig 是 WorkBuddy 代理适配器配置。
type WorkBuddyConfig struct {
	BaseURL string `json:"base_url"` // wb2api 地址，默认 http://127.0.0.1:7863
	APIKey  string `json:"api_key"`  // 与 wb2api config.json 的 api_key 一致
	// SyncEnabled 为 true 时自动从 wb2api 拉取账号进池（只读同步，不碰凭据）。
	SyncEnabled bool `json:"sync_enabled"`
	// Gap 覆盖多账号操作的最小间隔；0 用 provider 默认 3s。仅测试用（不落盘）。
	Gap time.Duration `json:"-"`
}

// DoubaoConfig 是豆包适配器配置。签到默认关闭（风控最严）。
type DoubaoConfig struct {
	Enabled        bool `json:"enabled"`         // 注册 provider（面板可见）
	CheckinEnabled bool `json:"checkin_enabled"` // 显式开启签到（个人账号）
}

// CustomService 是自定义签到服务定义（实为 custom.Service 的别名，
// 保证 config 形状与 Provider 侧单一事实来源）。
type CustomService = custom.Service

// Config 是 hub 总配置。
type Config struct {
	Listen    string               `json:"listen"` // 监听地址，默认 127.0.0.1:7870
	DataDir   string               `json:"data_dir"`
	PanelKey  string               `json:"panel_key"` // 面板 API Key；为空则只允许回环访问
	Scheduler scheduler.Config     `json:"scheduler"`
	WorkBuddy WorkBuddyConfig      `json:"workbuddy"`
	Webhook   notify.Config        `json:"webhook"`
	Doubao    DoubaoConfig         `json:"doubao"`
	Custom    []CustomService      `json:"custom_services"`
	Crons     []scheduler.CronSpec `json:"crons"`
}

// DefaultConfig 返回默认配置。
func DefaultConfig() Config {
	return Config{
		Listen:    "127.0.0.1:7870",
		DataDir:   "data",
		PanelKey:  "",
		Scheduler: scheduler.DefaultConfig(),
		WorkBuddy: WorkBuddyConfig{
			BaseURL:     "http://127.0.0.1:7863",
			SyncEnabled: true,
		},
	}
}

// LoadConfig 读取配置文件；不存在则写入默认配置。未知字段保留在 Extra。
func LoadConfig(path string) (Config, error) {
	cfg := DefaultConfig()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
				if out, merr := json.MarshalIndent(cfg, "", "  "); merr == nil {
					_ = os.WriteFile(path, out, 0o600)
				}
			}
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, err
	}
	if cfg.Listen == "" {
		cfg.Listen = DefaultConfig().Listen
	}
	if cfg.DataDir == "" {
		cfg.DataDir = DefaultConfig().DataDir
	}
	return cfg, nil
}

// Logger 构造默认日志器。
func Logger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
}
