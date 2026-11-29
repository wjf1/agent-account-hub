// Package notify 提供任务结果与账号异常的 Webhook 通知。
// 设计约束：通知失败只记日志、绝不重试、绝不阻塞主流程——通知是副线，
// 不能让一次钉钉/服务器抖动影响签到本身。
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
)

// Config 是 Webhook 配置。
type Config struct {
	Enabled bool   `json:"enabled"`
	URL     string `json:"url"`    // 通用 JSON POST 接收端（钉钉/飞书自定义机器人均可适配）
	Secret  string `json:"secret"` // 放在 X-Notify-Secret 头，接收端自行校验；可为空
	// OnlyAlert 为 true 时只推送异常（session_dead / blocked / rate_limited / unknown），
	// 不推送成功；为 false 时每次任务完成都推送。
	OnlyAlert bool `json:"only_alert"`
}

// DefaultConfig 返回默认配置（只报异常）。
func DefaultConfig() Config {
	return Config{Enabled: false, OnlyAlert: true}
}

// Payload 是推送给接收端的 JSON 形状。
type Payload struct {
	Event    string    `json:"event"` // task_done
	Platform string    `json:"platform"`
	Account  string    `json:"account"` // label（人类可读）
	Kind     string    `json:"kind"`    // checkin / balance / keepalive
	Status   string    `json:"status"`
	Message  string    `json:"message"`
	At       time.Time `json:"at"`
}

// Notifier 推送任务结果。
type Notifier struct {
	cfg Config
	hc  *http.Client
	log *slog.Logger
}

// New 创建通知器；未启用时返回的实例所有方法为空操作。
func New(cfg Config, log *slog.Logger) *Notifier {
	return &Notifier{cfg: cfg, hc: &http.Client{Timeout: 5 * time.Second}, log: log}
}

// Enabled 返回是否启用。
func (n *Notifier) Enabled() bool { return n.cfg.Enabled && n.cfg.URL != "" }

// TaskDone 推送一次任务结果。仅在启用且（非 only_alert 或结果异常）时真正发送。
func (n *Notifier) TaskDone(platform core.Platform, label string, res *core.TaskResult) {
	if !n.Enabled() || res == nil {
		return
	}
	if n.cfg.OnlyAlert && !isAlerting(res.Status) {
		return
	}
	p := Payload{
		Event:    "task_done",
		Platform: string(platform),
		Account:  label,
		Kind:     string(res.Kind),
		Status:   string(res.Status),
		Message:  res.Message,
		At:       res.At,
	}
	go n.send(p) // 异步：不阻塞调度器
}

// isAlerting 判断状态是否值得告警。
func isAlerting(s core.Status) bool {
	switch s {
	case core.StatusSessionDead, core.StatusBlocked, core.StatusRateLimited, core.StatusUnknown:
		return true
	}
	return false
}

// send 发送一条通知（带 secret 头），失败只记日志。
func (n *Notifier) send(p Payload) {
	body, err := json.Marshal(p)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.cfg.URL, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if n.cfg.Secret != "" {
		req.Header.Set("X-Notify-Secret", n.cfg.Secret)
	}
	resp, err := n.hc.Do(req)
	if err != nil {
		n.log.Warn("webhook 推送失败", "err", err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		n.log.Warn("webhook 接收端返回异常状态", "status", resp.StatusCode)
	}
}
