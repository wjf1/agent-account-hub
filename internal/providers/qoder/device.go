package qoder

import (
	"context"
	"errors"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
)

// DeviceSession 是一次进行中的设备授权会话（面板两段式 API 用）。
type DeviceSession struct {
	pk      *pkce
	rc      realmCfg
	Created time.Time
}

// Expired 判断会话是否超过授权有效期。
func (s *DeviceSession) Expired() bool {
	return time.Since(s.Created) > loginTTL
}

// StartDevice 发起设备授权：返回会话与授权 URL，不阻塞。
// region 为 cn / global（空按 cn）。
// 调用方随后按固定间隔调 PollDevice 直到 done 或会话过期。
func (p *Provider) StartDevice(region core.Region) (*DeviceSession, string, error) {
	rc := realmOf(region)
	pk, err := newPKCE(rc)
	if err != nil {
		return nil, "", err
	}
	return &DeviceSession{pk: pk, rc: rc, Created: time.Now()}, pk.loginURL(rc), nil
}

// PollDevice 轮询一次授权结果。
//   - done=true：返回已补全 uid 的凭据（调用方必须落盘）。
//   - done=false：用户尚未确认，继续轮询。
//   - 会话过期返回错误。
func (p *Provider) PollDevice(ctx context.Context, s *DeviceSession) (*provider.Credential, bool, error) {
	if s.Expired() {
		return nil, false, errSessionExpired
	}
	tr, ok, err := p.clFor(regionOfCfg(s.rc)).pollDevice(ctx, s.pk)
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, nil
	}
	cred := credFromToken(tr, "device", regionOfCfg(s.rc))
	if uid := p.fetchUID(ctx, s.rc, cred.Secret[secAccess]); uid != "" {
		cred.AccountID = uid
		cred.Secret[secUID] = uid
	}
	return cred, true, nil
}

// regionOfCfg 把 realmCfg 还原成 Region。
func regionOfCfg(rc realmCfg) core.Region {
	if rc.base == baseIntl {
		return core.RegionGlobal
	}
	return core.RegionCN
}

// errSessionExpired 表示授权会话超时（与凭据失效 errSessionDead 区分开）。
var errSessionExpired = errors.New("qoder: 授权会话已过期（10 分钟），请重新发起")
