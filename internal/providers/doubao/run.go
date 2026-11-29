package doubao

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
)

// Run 执行一次任务。
func (p *Provider) Run(ctx context.Context, cred *provider.Credential, task core.TaskKind) (*core.TaskResult, error) {
	view, err := viewOf(cred)
	if err != nil {
		return nil, err
	}
	var res *core.TaskResult
	switch task {
	case core.TaskBalance:
		_, res, err = p.quotaSummary(ctx, view)
	case core.TaskKeepalive:
		res, err = p.keepalive(ctx, view)
	case core.TaskCheckin:
		if !p.checkin {
			return nil, provider.ErrNotSupported
		}
		res, err = p.checkinOnce(ctx, view)
	default:
		return nil, provider.ErrNotSupported
	}
	if err != nil {
		return nil, err
	}
	// 保活回写的 Cookie 落回 Secret（凭据更新由 Hub 的 UpdateCredential 语义处理——
	// 这里直接改 Secret 并标记；Hub 在 RunTask 后无需感知）。
	if view.cookieNew != "" && cred.Secret != nil {
		cred.Secret[secCookie] = view.cookieNew
		cred.Secret[secRenewed] = time.Now().Format(time.RFC3339)
	} else if task == core.TaskKeepalive && cred.Secret != nil {
		cred.Secret[secRenewed] = time.Now().Format(time.RFC3339)
	}
	return res, nil
}

// Balance 查询额度（豆包为百分比制）。
func (p *Provider) Balance(ctx context.Context, cred *provider.Credential) (*core.Balance, error) {
	view, err := viewOf(cred)
	if err != nil {
		return nil, err
	}
	b, res, err := p.quotaSummary(ctx, view)
	if err != nil {
		return nil, err
	}
	if res != nil {
		if res.Status == core.StatusSessionDead {
			return nil, errSessionDead
		}
		return nil, errors.New("doubao: " + res.Message)
	}
	return b, nil
}

// errSessionDead 表示 Cookie 失效。
var errSessionDead = errors.New("doubao: Cookie 失效")

// viewOf 构造运行视图。
func viewOf(cred *provider.Credential) (*credentialView, error) {
	if cred == nil || cred.Secret[secCookie] == "" {
		return nil, errors.New("doubao: 凭据缺少 cookie（请重新登录）")
	}
	return &credentialView{cookie: cred.Secret[secCookie]}, nil
}

var _ = strings.TrimSpace
