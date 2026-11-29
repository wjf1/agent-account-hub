package panel

import (
	"strings"
	"testing"

	"github.com/wjf1/agent-account-hub/internal/hub"
	"github.com/wjf1/agent-account-hub/internal/notify"
)

// TestMaskConfigSecretsEmailPass 钉死 email.pass 的打码与回填行为
// （SMTP 密码是高敏感字段，此前遗漏打码）。
func TestMaskConfigSecretsEmailPass(t *testing.T) {
	old := &hub.Config{
		WorkBuddy: hub.WorkBuddyConfig{APIKey: "sk-real-key-123"},
		PanelKey:  "panel-real-456",
		Webhook: notify.Config{
			Secret: "hook-secret",
			Email: &notify.EmailConfig{
				Enabled: true,
				Host:    "smtp.ethereal.email:587",
				User:    "u@ethereal.email",
				Pass:    "smtp-real-pass-789",
				To:      "u@ethereal.email",
			},
		},
	}

	// 1) 打码：GET 场景（old=nil）。
	got := *old
	maskConfigSecrets(&got, nil)
	if !strings.Contains(got.WorkBuddy.APIKey, "…") {
		t.Errorf("api_key 应打码，得 %q", got.WorkBuddy.APIKey)
	}
	if !strings.Contains(got.PanelKey, "…") {
		t.Errorf("panel_key 应打码，得 %q", got.PanelKey)
	}
	if !strings.Contains(got.Webhook.Secret, "…") {
		t.Errorf("webhook.secret 应打码，得 %q", got.Webhook.Secret)
	}
	if got.Webhook.Email == nil || !strings.Contains(got.Webhook.Email.Pass, "…") {
		t.Errorf("email.pass 应打码，得 %+v", got.Webhook.Email)
	}

	// 2) 回填：保存场景（用户提交的是打码值，敏感字段回填原值）。
	submit := got
	refillConfigSecrets(&submit, old)
	if submit.WorkBuddy.APIKey != "sk-real-key-123" {
		t.Errorf("api_key 应回填原值，得 %q", submit.WorkBuddy.APIKey)
	}
	if submit.Webhook.Email.Pass != "smtp-real-pass-789" {
		t.Errorf("email.pass 应回填原值，得 %q", submit.Webhook.Email.Pass)
	}

	// 3) 用户提交非掩码新值 → 保留新值。
	submit2 := *old
	submit2.Webhook.Email.Pass = "new-pass-000"
	refillConfigSecrets(&submit2, old)
	if submit2.Webhook.Email.Pass != "new-pass-000" {
		t.Errorf("非掩码新值应保留，得 %q", submit2.Webhook.Email.Pass)
	}
}
