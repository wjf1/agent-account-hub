package notify

import (
	"crypto/tls"
	"net/smtp"
	"strings"
	"time"
)

// EmailConfig 是 SMTP 邮件通道配置。
type EmailConfig struct {
	Enabled bool   `json:"enabled"`
	Host    string `json:"host"` // 如 smtp.qq.com:465（隐式 TLS）或 smtp.gmail.com:587（STARTTLS）
	User    string `json:"user"`
	Pass    string `json:"pass"`
	To      string `json:"to"` // 收件人，多个逗号分隔
}

// complete 校验配置完整性。
func (e *EmailConfig) complete() bool {
	return e != nil && e.Enabled && e.Host != "" && e.User != "" && e.Pass != "" && e.To != ""
}

// sendEmail 发送告警邮件（失败只记日志，不重试）。
func (n *Notifier) sendEmail(cfg Config, p Payload) {
	e := cfg.Email
	if !e.complete() {
		return
	}
	subject := "[agent-account-hub] " + p.Platform + " " + p.Account + " " + p.Status
	body := time.Now().Format("2006-01-02 15:04:05") + "\n平台: " + p.Platform +
		"\n账号: " + p.Account + "\n任务: " + p.Kind + "\n状态: " + p.Status +
		"\n详情: " + p.Message
	msg := strings.Join([]string{
		"From: " + e.User,
		"To: " + e.To,
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		body,
	}, "\r\n")
	tos := strings.Split(e.To, ",")
	for i := range tos {
		tos[i] = strings.TrimSpace(tos[i])
	}
	if strings.HasSuffix(e.Host, ":465") {
		// 隐式 TLS（net/smtp 不内置，手写握手）。
		addr := strings.TrimSuffix(e.Host, ":465")
		conn, err := tls.Dial("tcp", e.Host, nil)
		if err != nil {
			n.log.Warn("邮件发送失败(SSL 连接)", "err", err)
			return
		}
		client, cerr := smtp.NewClient(conn, addr)
		if cerr != nil {
			_ = conn.Close()
			n.log.Warn("邮件发送失败(SSL 握手)", "err", cerr)
			return
		}
		defer client.Close()
		if aok, _ := client.Extension("AUTH"); aok {
			if err := client.Auth(smtp.PlainAuth("", e.User, e.Pass, addr)); err != nil {
				n.log.Warn("邮件认证失败", "err", err)
				return
			}
		}
		if err := sendBody(client, e.User, tos, msg); err != nil {
			n.log.Warn("邮件发送失败(SSL)", "err", err)
		} else {
			n.log.Info("邮件已发送", "to", e.To, "subject", subject)
		}
		return
	}
	// STARTTLS / 明文（由 net/smtp 协商）。
	auth := smtp.PlainAuth("", e.User, e.Pass, hostOnly(e.Host))
	if err := smtp.SendMail(e.Host, auth, e.User, tos, []byte(msg)); err != nil {
		n.log.Warn("邮件发送失败", "err", err)
	} else {
		n.log.Info("邮件已发送", "to", e.To, "subject", subject)
	}
}

// sendBody 走已建立的 client 完成 MAIL FROM → RCPT → DATA。
func sendBody(client *smtp.Client, from string, tos []string, msg string) error {
	if err := client.Mail(from); err != nil {
		return err
	}
	for _, to := range tos {
		if err := client.Rcpt(to); err != nil {
			return err
		}
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err = w.Write([]byte(msg)); err != nil {
		_ = w.Close()
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

// hostOnly 去掉端口保留主机名（PlainAuth 的 domain 参数）。
func hostOnly(hostPort string) string {
	if i := strings.LastIndex(hostPort, ":"); i >= 0 {
		return hostPort[:i]
	}
	return hostPort
}
