package qoder

import (
	"context"
	"errors"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
)

// Refresh 强制续期凭据（RT 轮换后返回新凭据，调用方必须落盘）。
func (p *Provider) Refresh(ctx context.Context, cred *provider.Credential) (*provider.Credential, error) {
	rt := cred.Secret[secRefresh]
	if rt == "" {
		return cred, nil // PAT 账号无 RT：跳过（过期即需重登）
	}
	lock := p.lockFor(cred.AccountID)
	lock.Lock()
	defer lock.Unlock()
	tr, err := p.clFor(cred.Region).refreshTokens(ctx, realmOf(cred.Region), rt)
	if err != nil {
		return nil, err
	}
	nc := credFromToken(tr, cred.Secret[secKind], cred.Region)
	nc.AccountID = cred.AccountID
	nc.Label = cred.Label
	nc.Device = cred.Device
	if cred.Secret[secPersonal] != "" {
		nc.Secret[secPersonal] = cred.Secret[secPersonal]
	}
	if p.saver != nil {
		if err := p.saver.SaveCredential(nc); err != nil {
			return nil, err
		}
	}
	return nc, nil
}

// Run 执行一次任务。
func (p *Provider) Run(ctx context.Context, cred *provider.Credential, task core.TaskKind) (*core.TaskResult, error) {
	if cred == nil || len(cred.Secret) == 0 {
		return nil, errors.New("qoder: 凭据为空")
	}
	switch task {
	case core.TaskCheckin, core.TaskKeepalive:
		return p.runCheckin(ctx, cred)
	case core.TaskBalance:
		b, err := p.Balance(ctx, cred)
		if err != nil {
			return nil, err
		}
		return &core.TaskResult{
			Kind: core.TaskBalance, Status: core.StatusSuccess,
			Message: "额度查询完成", Amount: b.Total, At: time.Now(),
		}, nil
	default:
		return nil, provider.ErrNotSupported
	}
}

// runCheckin 确保凭据新鲜后执行签到；401 时续期并重放一次。
func (p *Provider) runCheckin(ctx context.Context, cred *provider.Credential) (*core.TaskResult, error) {
	c, err := p.ensureFresh(ctx, cred)
	if err != nil {
		if errors.Is(err, errSessionDead) {
			return mkResult(core.StatusSessionDead, "凭据已失效，需重新授权", "refresh failed"), nil
		}
		return nil, err
	}
	res, err := p.clFor(c.Region).doCheckin(ctx, realmOf(c.Region), c.Secret[secAccess], time.Now())
	if err != nil {
		if errors.Is(err, errUnauthorized) {
			// RT 轮换后重放一次。
			c2, rerr := p.ensureFresh(ctx, cred)
			if rerr != nil {
				return mkResult(core.StatusSessionDead, "凭据已失效，需重新授权", "401"), nil
			}
			return p.clFor(c2.Region).doCheckin(ctx, realmOf(c2.Region), c2.Secret[secAccess], time.Now())
		}
		return nil, err
	}
	return res, nil
}

// Balance 查询额度；401 时续期重放一次。
func (p *Provider) Balance(ctx context.Context, cred *provider.Credential) (*core.Balance, error) {
	c, err := p.ensureFresh(ctx, cred)
	if err != nil {
		return nil, err
	}
	b, err := p.clFor(c.Region).doBalance(ctx, realmOf(c.Region), c.Secret[secAccess])
	if errors.Is(err, errUnauthorized) {
		c2, rerr := p.ensureFresh(ctx, cred)
		if rerr != nil {
			return nil, errSessionDead
		}
		return p.clFor(c2.Region).doBalance(ctx, realmOf(c2.Region), c2.Secret[secAccess])
	}
	return b, err
}
