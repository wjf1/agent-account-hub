// Package custom 实现「自定义签到服务」适配器：服务定义写在 config，
// 凭据在面板粘贴，无需写代码即可接入长尾平台的 HTTP 签到接口。
// 模式源自 luoyechenfei/ai-checkin 的自定义平台设计。
package custom

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
	"github.com/wjf1/agent-account-hub/internal/totp"
)

// Service 是一个自定义签到服务定义（config.custom_services 的元素）。
type Service struct {
	Name           string            `json:"name"`            // 服务名（唯一键）
	Method         string            `json:"method"`          // GET / POST，默认 POST
	URL            string            `json:"url"`             // 签到接口地址（必须 https 或 http）
	Headers        map[string]string `json:"headers"`         // 额外请求头；值可含 {{credential}} 占位
	Body           string            `json:"body"`            // 请求体原文；可含 {{credential}} 占位
	AuthStyle      string            `json:"auth_style"`      // bearer / cookie / none：自动注入对应头
	SuccessKeyword string            `json:"success_keyword"` // 响应包含才算成功；空则 2xx 即成功
	FailKeywords   []string          `json:"fail_keywords"`   // 命中任一即 blocked（如「未登录」）
	CreditsPath    string            `json:"credits_path"`    // 积分字段点路径（如 data.reward.points），空则不取
}

// Provider 实现自定义服务适配器。
type Provider struct {
	services []Service
	hc       *http.Client
}

// New 创建适配器。
func New(services []Service) *Provider {
	return &Provider{services: services, hc: &http.Client{Timeout: 20 * time.Second}}
}

// ID 返回平台标识。
func (p *Provider) ID() core.Platform { return core.PlatformCustom }

// Capabilities：只有签到；额度概念由各服务自定，不暴露 balance。
func (p *Provider) Capabilities() core.Capabilities {
	return core.Capabilities{
		Tasks:   []core.TaskKind{core.TaskCheckin},
		Regions: []core.Region{core.RegionCN},
	}
}

// Services 返回服务名列表（面板下拉用）。
func (p *Provider) Services() []string {
	out := make([]string, 0, len(p.services))
	for _, s := range p.services {
		out = append(out, s.Name)
	}
	return out
}

// service 按 name 取定义。
func (p *Provider) service(name string) (*Service, error) {
	for i := range p.services {
		if p.services[i].Name == name {
			return &p.services[i], nil
		}
	}
	return nil, fmt.Errorf("custom: 服务 %q 未在 config.custom_services 定义", name)
}

// Login kind="service"：input{"service": 服务名, "credential": 凭据原文}。
// 凭据原样密封存储，发送时按服务的 auth_style / 占位符注入。
func (p *Provider) Login(ctx context.Context, kind string, input map[string]string, _ func(string) (string, error)) (*provider.Credential, error) {
	if kind != "service" {
		return nil, errors.New("custom: 仅支持 service 登录")
	}
	name := input["service"]
	cred := strings.TrimSpace(input["credential"])
	if _, err := p.service(name); err != nil {
		return nil, err
	}
	if cred == "" {
		return nil, errors.New("custom: 缺少凭据")
	}
	secret := map[string]string{
		"service":    name,
		"credential": cred,
	}
	if tp := strings.TrimSpace(input["totp_secret"]); tp != "" {
		secret["totp_secret"] = tp // Base32；任务执行时自动生成 {{totp}} 动态过码
	}
	return &provider.Credential{
		Platform:  core.PlatformCustom,
		Region:    core.RegionCN,
		AccountID: name + ":" + mask(cred),
		Secret:    secret,
	}, nil
}

// Refresh 无意义（凭据无轮换），原样返回。
func (p *Provider) Refresh(ctx context.Context, cred *provider.Credential) (*provider.Credential, error) {
	return cred, nil
}

// Run 执行签到。
func (p *Provider) Run(ctx context.Context, cred *provider.Credential, task core.TaskKind) (*core.TaskResult, error) {
	if task != core.TaskCheckin {
		return nil, provider.ErrNotSupported
	}
	name := cred.Secret["service"]
	svc, err := p.service(name)
	if err != nil {
		return nil, err
	}
	credText := cred.Secret["credential"]
	totpCode := ""
	if tp := cred.Secret["totp_secret"]; tp != "" {
		code, terr := totp.Generate(tp, time.Now(), totp.Default())
		if terr != nil {
			return &core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusUnknown,
				Message: "TOTP 生成失败: " + terr.Error(), At: time.Now()}, nil
		}
		totpCode = code
	}
	method := svc.Method
	if method == "" {
		method = http.MethodPost
	}
	// 构造请求。
	var body io.Reader
	if svc.Body != "" {
		body = strings.NewReader(expandPlaceholders(svc.Body, credText, totpCode))
	}
	req, err := http.NewRequestWithContext(ctx, method, svc.URL, body)
	if err != nil {
		return nil, err
	}
	for k, v := range svc.Headers {
		req.Header.Set(k, expandPlaceholders(v, credText, totpCode))
	}
	switch svc.AuthStyle {
	case "bearer":
		req.Header.Set("Authorization", "Bearer "+credText)
	case "cookie":
		req.Header.Set("Cookie", credText)
	}
	if svc.Body != "" && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	text := string(raw)
	// 判定顺序：fail_keywords → 非 2xx → success_keyword。
	for _, fk := range svc.FailKeywords {
		if fk != "" && strings.Contains(text, fk) {
			return &core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusBlocked,
				Message: "平台拒绝（命中关键词 " + fk + "）", RawCode: snippetOf(text), At: time.Now()}, nil
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusUnknown,
			Message: fmt.Sprintf("HTTP %d", resp.StatusCode), RawCode: snippetOf(text), At: time.Now()}, nil
	}
	if svc.SuccessKeyword != "" && !strings.Contains(text, svc.SuccessKeyword) {
		// 常见幂等：响应里带「已」类提示时归 already。
		if strings.Contains(text, "已签到") || strings.Contains(text, "already") {
			return &core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusAlready,
				Message: "今日已签到（响应含已签提示）", RawCode: snippetOf(text), At: time.Now()}, nil
		}
		return &core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusUnknown,
			Message: "响应未包含成功关键字「" + svc.SuccessKeyword + "」", RawCode: snippetOf(text), At: time.Now()}, nil
	}
	amount := 0.0
	if svc.CreditsPath != "" {
		amount = extractPath(raw, svc.CreditsPath)
	}
	res := &core.TaskResult{Kind: core.TaskCheckin, Status: core.StatusSuccess,
		Message: "签到成功", RawCode: snippetOf(text), At: time.Now()}
	if amount > 0 {
		res.Amount = amount
		res.Message = fmt.Sprintf("签到成功 +%.0f", amount)
	}
	return res, nil
}

// Balance 自定义服务无统一额度概念，返回零值（Hub 忽略错误时不会记录）。
func (p *Provider) Balance(ctx context.Context, cred *provider.Credential) (*core.Balance, error) {
	return &core.Balance{Currency: "自定义"}, nil
}

// extractPath 按点路径从 JSON 提取数值（最多 6 层）。
func extractPath(raw []byte, path string) float64 {
	var cur any
	if err := json.Unmarshal(raw, &cur); err != nil {
		return 0
	}
	segs := strings.Split(path, ".")
	if len(segs) > 6 {
		return 0
	}
	for _, seg := range segs {
		switch node := cur.(type) {
		case map[string]any:
			var ok bool
			cur, ok = node[seg]
			if !ok {
				return 0
			}
		case []any:
			idx := 0
			digits := true
			for _, c := range seg {
				if c < '0' || c > '9' {
					digits = false
					break
				}
				idx = idx*10 + int(c-'0')
			}
			if !digits || idx >= len(node) {
				return 0
			}
			cur = node[idx]
		default:
			return 0
		}
	}
	if f, ok := cur.(float64); ok {
		return f
	}
	return 0
}

// expandPlaceholders 展开凭据与 TOTP 动态码占位。
func expandPlaceholders(s, credText, totpCode string) string {
	s = strings.ReplaceAll(s, "{{credential}}", credText)
	if totpCode != "" {
		s = strings.ReplaceAll(s, "{{totp}}", totpCode)
	}
	return s
}

// mask 凭据打码（首尾 3 位）。
func mask(s string) string {
	if len(s) <= 6 {
		return strings.Repeat("*", len(s))
	}
	return s[:3] + "…" + s[len(s)-3:]
}

// snippetOf 响应摘要（前 120 字节，压缩空白）。
func snippetOf(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 120 {
		s = s[:120]
	}
	return s
}
