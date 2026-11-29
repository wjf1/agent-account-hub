// Package notify 提供任务结果与账号异常的 Webhook / 邮件通知。
// 设计约束：通知失败只记日志、绝不重试、绝不阻塞主流程——通知是副线，
// 不能让一次钉钉/服务器抖动影响签到本身。
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
)

// Config 是通知配置。
type Config struct {
	Enabled bool   `json:"enabled"`
	URL     string `json:"url"`    // 通用 JSON POST 接收端（钉钉/飞书自定义机器人均可适配）
	Secret  string `json:"secret"` // 放在 X-Notify-Secret 头，接收端自行校验；可为空
	// Format 决定接收端的消息包装：json（原样 Payload）/ dingtalk（钉钉机器人）/
	// feishu（飞书机器人）/ telegram（Telegram bot，URL 填完整 sendMessage 地址、
	// Secret 填 chat_id）。
	Format string `json:"format"`
	// CreditThresholds 是各平台的积分最低阈值（platform → 最低值）；
	// 余额刷新后低于阈值触发告警（每账号每日最多一次，防刷屏）。
	CreditThresholds map[string]float64 `json:"credit_thresholds"`
	// Email 是邮件通道（与 webhook 并行；Enabled 且配置完整才发送）。
	Email *EmailConfig `json:"email"`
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
	Event    string    `json:"event"` // task_done / credit_below_threshold
	Platform string    `json:"platform"`
	Account  string    `json:"account"` // label（人类可读）
	Kind     string    `json:"kind"`    // checkin / balance / keepalive
	Status   string    `json:"status"`
	Message  string    `json:"message"`
	At       time.Time `json:"at"`
}

// Notifier 推送任务结果。
type Notifier struct {
	mu  sync.Mutex
	cfg Config
	hc  *http.Client
	log *slog.Logger
}

// New 创建通知器；未启用时返回的实例所有方法为空操作。
func New(cfg Config, log *slog.Logger) *Notifier {
	return &Notifier{cfg: cfg, hc: &http.Client{Timeout: 5 * time.Second}, log: log}
}

// snapshot 返回配置副本（热更新安全读）。
func (n *Notifier) snapshot() Config {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.cfg
}

// UpdateConfig 热更新通知配置。
func (n *Notifier) UpdateConfig(cfg Config) {
	n.mu.Lock()
	n.cfg = cfg
	n.mu.Unlock()
}

// Enabled 返回 webhook 是否启用。
func (n *Notifier) Enabled() bool {
	c := n.snapshot()
	return c.Enabled && c.URL != ""
}

// TaskDone 推送一次任务结果：webhook（json/dingtalk/feishu/telegram 包装）
// 与邮件通道并行；仅在启用且（非 only_alert 或结果异常）时真正发送。
func (n *Notifier) TaskDone(platform core.Platform, label string, res *core.TaskResult) {
	cfg := n.snapshot()
	if res == nil {
		return
	}
	if webhookActive(cfg) && (!cfg.OnlyAlert || isAlerting(res.Status)) {
		p := Payload{
			Event:    "task_done",
			Platform: string(platform),
			Account:  label,
			Kind:     string(res.Kind),
			Status:   string(res.Status),
			Message:  res.Message,
			At:       res.At,
		}
		go n.sendWebhook(cfg, p) // 异步：不阻塞调度器
	}
	if emailActive(cfg.Email) && (!cfg.OnlyAlert || isAlerting(res.Status)) {
		p := Payload{
			Event:    "task_done",
			Platform: string(platform),
			Account:  label,
			Kind:     string(res.Kind),
			Status:   string(res.Status),
			Message:  res.Message,
			At:       res.At,
		}
		go n.sendEmail(cfg, p)
	}
}

// ThresholdAlert 推送额度低于阈值告警（webhook + 邮件并行）。
func (n *Notifier) ThresholdAlert(platform core.Platform, label string, total, threshold float64) {
	cfg := n.snapshot()
	p := Payload{
		Event:    "credit_below_threshold",
		Platform: string(platform),
		Account:  label,
		Kind:     "balance",
		Status:   "alert",
		Message:  "积分 " + floatStr(total) + " 低于阈值 " + floatStr(threshold),
		At:       time.Now(),
	}
	if webhookActive(cfg) {
		go n.sendWebhook(cfg, p)
	}
	if emailActive(cfg.Email) {
		go n.sendEmail(cfg, p)
	}
}

// webhookActive 判断 webhook 是否可用。
func webhookActive(cfg Config) bool { return cfg.Enabled && cfg.URL != "" }

// emailActive 判断邮件是否可用。
func emailActive(e *EmailConfig) bool {
	return e != nil && e.Enabled && e.Host != "" && e.User != "" && e.Pass != "" && e.To != ""
}

// floatStr 简洁数值格式。
func floatStr(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// isAlerting 判断状态是否值得告警。
func isAlerting(s core.Status) bool {
	switch s {
	case core.StatusSessionDead, core.StatusBlocked, core.StatusRateLimited, core.StatusUnknown:
		return true
	}
	return false
}

// sendWebhook 发送一条通知（按 Format 包装），失败只记日志。
func (n *Notifier) sendWebhook(cfg Config, p Payload) {
	body, berr := wrapBody(cfg, p)
	if berr != nil {
		n.log.Warn("webhook 消息包装失败", "err", berr)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.Format != "telegram" && cfg.Secret != "" {
		req.Header.Set("X-Notify-Secret", cfg.Secret)
	}
	resp, err := n.hc.Do(req)
	if err != nil {
		n.log.Warn("webhook 推送失败", "err", err)
		return
	}
	defer func() { drain(resp) }()
	if resp.StatusCode >= 300 {
		n.log.Warn("webhook 接收端返回异常状态", "status", resp.StatusCode)
	}
}

// wrapBody 按接收端格式包装消息。
func wrapBody(cfg Config, p Payload) ([]byte, error) {
	text := "[" + p.Platform + "] " + p.Account + " " + p.Kind + " " + p.Status + ": " + p.Message
	switch cfg.Format {
	case "dingtalk":
		return json.Marshal(map[string]any{"msgtype": "text", "text": map[string]string{"content": text}})
	case "feishu":
		return json.Marshal(map[string]any{"msg_type": "text", "content": map[string]string{"text": text}})
	case "telegram":
		return json.Marshal(map[string]any{"chat_id": cfg.Secret, "text": text})
	default: // json
		return json.Marshal(p)
	}
}

// drain 读掉并丢弃响应体（连接复用）。
func drain(resp *http.Response) {
	if resp != nil && resp.Body != nil {
		_, _ = io.Copy(io.Discard, resp.Body)
	}
}

var _ = fmt.Sprintf
