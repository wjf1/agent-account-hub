package hub

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/notify"
	"github.com/wjf1/agent-account-hub/internal/provider"
	"github.com/wjf1/agent-account-hub/internal/providers/custom"
	"github.com/wjf1/agent-account-hub/internal/providers/doubao"
	"github.com/wjf1/agent-account-hub/internal/providers/qoder"
	"github.com/wjf1/agent-account-hub/internal/providers/workbuddy"
	"github.com/wjf1/agent-account-hub/internal/scheduler"
	"github.com/wjf1/agent-account-hub/internal/store"
)

// Hub 是装配根。
type Hub struct {
	cfg       Config
	reg       *provider.Registry
	st        *store.Store
	sched     *scheduler.Scheduler
	log       *slog.Logger
	wb        *workbuddy.Provider
	nm        *notify.Notifier
	thAlerted map[string]bool
	thMu      sync.Mutex
	batch     struct {
		mu   sync.Mutex
		seq  int
		cur  *batchState
		stop chan struct{}
	}
}

// New 装配 Hub：打开存储、注册 Provider、创建调度器（不启动）。
func New(cfg Config, log *slog.Logger) (*Hub, error) {
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	reg := provider.NewRegistry()
	wb := workbuddy.NewWithGap(cfg.WorkBuddy.BaseURL, cfg.WorkBuddy.APIKey, core.RegionCN, cfg.WorkBuddy.Gap)
	reg.Register(wb)
	qp := qoder.New("")
	reg.Register(qp)
	h := &Hub{cfg: cfg, reg: reg, st: st, log: log, wb: wb, nm: notify.New(cfg.Webhook, log), thAlerted: map[string]bool{}}
	if cfg.Doubao.Enabled {
		reg.Register(doubao.New("", cfg.Doubao.CheckinEnabled))
	}
	if len(cfg.Custom) > 0 {
		reg.Register(custom.New(cfg.Custom))
	}
	qp.SetSaver(qoderSaver{h: h})
	h.sched = scheduler.New(cfg.Scheduler, reg, st, h, log)
	return h, nil
}

// qoderSaver 把 RT 轮换后的新凭据按账号 ID 写回 store。
// RT 是一次性消费的：refresh 成功但写回失败等于烧掉凭据，所以这里错误必须上抛。
type qoderSaver struct{ h *Hub }

// SaveCredential 实现 qoder.CredentialSaver。
func (s qoderSaver) SaveCredential(cred *provider.Credential) error {
	id := store.MakeID(cred.Platform, cred.Region, cred.AccountID)
	return s.h.st.UpdateCredential(id, cred)
}

// Store 返回存储。
func (h *Hub) Store() *store.Store { return h.st }

// Registry 返回 Provider 注册表。
func (h *Hub) Registry() *provider.Registry { return h.reg }

// Gateway 返回 WorkBuddy 代理适配器（面板「网关」视图透传 wb2api 状态用）。
func (h *Hub) Gateway() *workbuddy.Provider { return h.wb }

// Scheduler 返回调度器。
func (h *Hub) Scheduler() *scheduler.Scheduler { return h.sched }

// SetLogger 替换日志器（面板环形缓冲挂上之后调用）。
func (h *Hub) SetLogger(l *slog.Logger) {
	h.log = l
	h.sched.SetLogger(l)
}

// Start 启动调度器；若开启同步则先从 wb2api 拉一次账号。
func (h *Hub) Start(ctx context.Context) {
	if h.cfg.WorkBuddy.SyncEnabled {
		if n, err := h.SyncWorkBuddy(ctx); err != nil {
			h.log.Warn("wb2api 账号同步失败", "err", err)
		} else {
			h.log.Info("wb2api 账号同步完成", "count", n)
		}
	}
	h.sched.Start(ctx)
}

// CurrentConfig 返回当前配置副本（面板编辑用）。
func (h *Hub) CurrentConfig() Config { return h.cfg }

// RenewAccount 强制续期账号凭据（qoder 真续期；代理/Cookie 模式由各 Provider 自行解释）。
func (h *Hub) RenewAccount(ctx context.Context, id string) (string, error) {
	acc, ok := h.st.Get(id)
	if !ok {
		return "", fmt.Errorf("账号不存在")
	}
	p, ok := h.reg.Get(acc.Platform)
	if !ok {
		return "", fmt.Errorf("未注册的平台 %s", acc.Platform)
	}
	nc, err := p.Refresh(ctx, acc.Credential)
	if err != nil {
		return "", err
	}
	if err := h.st.UpdateCredential(id, nc); err != nil {
		return "", err
	}
	return "续期完成", nil
}

// ReviveAccount 恢复会话死账号：workbuddy 转发 wb2api revive，其它平台仅清本地标记。
func (h *Hub) ReviveAccount(ctx context.Context, id string) (string, error) {
	acc, ok := h.st.Get(id)
	if !ok {
		return "", fmt.Errorf("账号不存在")
	}
	msg := "已恢复调度"
	if p, ok := h.reg.Get(acc.Platform); ok {
		if wb, isWB := p.(*workbuddy.Provider); isWB && acc.Credential != nil {
			if err := wb.Revive(ctx, acc.AccountID); err != nil {
				return "", fmt.Errorf("wb2api revive 失败: %w", err)
			}
			msg = "已触发 wb2api 复活并恢复调度"
		}
	}
	if err := h.st.Revive(id); err != nil {
		return "", err
	}
	return msg, nil
}

// SetLabel 更新账号备注。
func (h *Hub) SetLabel(id, label string) error {
	return h.st.SetLabel(id, label)
}

// Stop 停止调度器。
func (h *Hub) Stop() { h.sched.Stop() }

// SyncWorkBuddy 从 wb2api 拉取账号列表并 upsert 进本地池。
// 只同步元数据（uid / realm），不碰凭据；wb2api 侧已禁用的账号本地也禁用。
func (h *Hub) SyncWorkBuddy(ctx context.Context) (int, error) {
	creds, sts, err := h.wb.ListAccounts(ctx)
	if err != nil {
		return 0, err
	}
	byUID := map[string]bool{}
	for _, s := range sts {
		byUID[s.UID] = !s.Disabled && s.DeadKind != "banned"
	}
	n := 0
	for _, c := range creds {
		acc := &store.Account{
			Platform:   core.PlatformWorkBuddy,
			Region:     c.Region,
			AccountID:  c.AccountID,
			Label:      labelOf(sts, c.AccountID),
			Enabled:    byUID[c.AccountID],
			Credential: c,
		}
		// 已存在的账号保留本地运行态与备注。
		id := store.MakeID(acc.Platform, acc.Region, acc.AccountID)
		if old, ok := h.st.Get(id); ok {
			acc.Label = old.Label
			acc.Group = old.Group
			acc.Enabled = byUID[c.AccountID] && old.Enabled
			acc.LastResult = old.LastResult
			acc.LastBalance = old.LastBalance
			acc.BalanceAt = old.BalanceAt
			acc.SessionDead = old.SessionDead
			acc.ConsecutiveFails = old.ConsecutiveFails
			acc.CooldownUntil = old.CooldownUntil
			acc.CreatedAt = old.CreatedAt
		}
		if err := h.st.Upsert(acc); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func labelOf(sts []workbuddy.Status, uid string) string {
	for _, s := range sts {
		if s.UID == uid && s.Nickname != "" {
			return s.Nickname
		}
	}
	return uid
}

// RunTask 实现 scheduler.Runner：取 Provider → 执行 → 落盘。
func (h *Hub) RunTask(ctx context.Context, acc *store.Account, kind core.TaskKind) (*core.TaskResult, error) {
	p, ok := h.reg.Get(acc.Platform)
	if !ok {
		return nil, fmt.Errorf("hub: 未注册的平台 %s", acc.Platform)
	}
	// Provider 收到的是凭据副本（Secret 深拷贝），允许原地修改；
	// 尾部 diff 检测修改后显式落盘（doubao 保活回写 Cookie 的场景）。
	workingCred := *acc.Credential
	workingCred.Secret = maps.Clone(acc.Credential.Secret)
	acc.Credential = &workingCred
	// 凭据将到期时先续期。
	if acc.Credential != nil && acc.Credential.NeedsRefresh(time.Now()) {
		if nc, err := p.Refresh(ctx, acc.Credential); err == nil && nc != nil {
			_ = h.st.UpdateCredential(acc.ID, nc)
			acc.Credential = nc
		}
	}
	res, err := p.Run(ctx, acc.Credential, kind)
	if err != nil {
		fallback := &core.TaskResult{
			Kind: kind, Status: core.StatusUnknown,
			Message: "执行异常: " + err.Error(), At: time.Now(),
		}
		_ = h.st.RecordResult(acc.ID, *fallback)
		return fallback, err
	}
	if res == nil && err == nil {
		// 防御：Provider 返回空回执（历史上 doubao balance 出过），归类 unknown 而不是 panic。
		res = &core.TaskResult{Kind: kind, Status: core.StatusUnknown, Message: "Provider 返回空回执", At: time.Now()}
	}
	if err := h.st.RecordResult(acc.ID, *res); err != nil {
		h.log.Warn("落盘任务结果失败", "account", acc.ID, "err", err)
	}
	// Webhook：异常即报（配置 only_alert=false 时全量推送）。
	h.nm.TaskDone(acc.Platform, acc.Label, res)
	// 签到 / 余额任务完成后顺手刷一次余额快照。
	if !maps.Equal(workingCred.Secret, acc.Credential.Secret) {
		nc := *acc.Credential
		nc.Secret = workingCred.Secret
		if err := h.st.UpdateCredential(acc.ID, &nc); err != nil {
			h.log.Warn("凭据变更落盘失败", "account", acc.ID, "err", err)
		} else {
			acc.Credential = &nc
		}
	}
	if kind == core.TaskCheckin || kind == core.TaskBalance {
		if b, berr := p.Balance(ctx, acc.Credential); berr == nil && b != nil {
			_ = h.st.RecordBalance(acc.ID, *b, time.Now())
			// 额度阈值告警（每账号每日最多一次）。
			if th, ok := h.cfg.Webhook.CreditThresholds[string(acc.Platform)]; ok && b.Total < th {
				key := acc.ID + "|" + time.Now().Format("2006-01-02")
				h.thMu.Lock()
				done := h.thAlerted[key]
				if !done {
					h.thAlerted[key] = true
				}
				h.thMu.Unlock()
				if !done {
					h.nm.ThresholdAlert(acc.Platform, acc.Label, b.Total, th)
					h.log.Info("额度低于阈值已告警", "account", acc.Label, "total", b.Total, "threshold", th)
				}
			}
		}
	}
	return res, nil
}
