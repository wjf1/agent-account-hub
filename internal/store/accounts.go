package store

import (
	"errors"
	"sort"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
)

// ErrNotFound 表示账号不存在。
var ErrNotFound = errors.New("store: account not found")

// Upsert 新增或更新账号并落盘。ID 为空时自动生成。
func (s *Store) Upsert(acc *Account) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if acc.Credential == nil {
		acc.Credential = &provider.Credential{
			Platform: acc.Platform, Region: acc.Region, AccountID: acc.AccountID, Secret: map[string]string{},
		}
	}
	if acc.ID == "" {
		acc.ID = MakeID(acc.Platform, acc.Region, acc.AccountID)
	}
	now := time.Now()
	if old, ok := s.accounts[acc.ID]; ok {
		acc.CreatedAt = old.CreatedAt
		if acc.LastResult == nil {
			acc.LastResult = old.LastResult
		}
		if acc.LastBalance == nil {
			acc.LastBalance = old.LastBalance
			acc.BalanceAt = old.BalanceAt
		}
	}
	if acc.CreatedAt.IsZero() {
		acc.CreatedAt = now
	}
	acc.UpdatedAt = now
	s.accounts[acc.ID] = acc
	return s.flushAccounts()
}

// Get 按 ID 取账号副本。
func (s *Store) Get(id string) (*Account, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.accounts[id]
	if !ok {
		return nil, false
	}
	cp := *a
	return &cp, true
}

// List 返回全部账号副本，按平台、积分降序、ID 排序。
func (s *Store) List() []*Account {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Account, 0, len(s.accounts))
	for _, a := range s.accounts {
		cp := *a
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Platform != out[j].Platform {
			return out[i].Platform < out[j].Platform
		}
		ci, cj := creditsOf(out[i]), creditsOf(out[j])
		if ci != cj {
			return ci > cj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// creditsOf 读取账号积分（无快照时为 0）。
func creditsOf(a *Account) float64 {
	if a.LastBalance == nil {
		return 0
	}
	return a.LastBalance.Total
}

// Remove 删除账号。
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.accounts[id]; !ok {
		return ErrNotFound
	}
	delete(s.accounts, id)
	delete(s.snapshots, id)
	if err := s.flushAccounts(); err != nil {
		return err
	}
	return s.flushSnapshots()
}

// SetEnabled 启用 / 停用账号。
func (s *Store) SetEnabled(id string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[id]
	if !ok {
		return ErrNotFound
	}
	a.Enabled = enabled
	a.UpdatedAt = time.Now()
	return s.flushAccounts()
}

// SetGroup 更新账号分组（空串=未分组）。
func (s *Store) SetGroup(id, group string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[id]
	if !ok {
		return ErrNotFound
	}
	a.Group = group
	a.UpdatedAt = time.Now()
	return s.flushAccounts()
}

// SetLabel 更新账号备注名。
func (s *Store) SetLabel(id, label string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[id]
	if !ok {
		return ErrNotFound
	}
	a.Label = label
	a.UpdatedAt = time.Now()
	return s.flushAccounts()
}

// Revive 清除会话死标记并恢复调度（配合上游 revive 使用）。
func (s *Store) Revive(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[id]
	if !ok {
		return ErrNotFound
	}
	a.SessionDead = false
	a.SessionDeadFails = 0
	a.ConsecutiveFails = 0
	a.CooldownUntil = time.Time{}
	a.CooldownKind = ""
	a.SoftStreak = 0
	a.UpdatedAt = time.Now()
	return s.flushAccounts()
}

// RecordResult 写入一次任务回执，并按状态更新失败计数 / 冷却 / 会话死标记。
func (s *Store) RecordResult(id string, res core.TaskResult) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[id]
	if !ok {
		return ErrNotFound
	}
	if a.LastResult == nil {
		a.LastResult = map[core.TaskKind]core.TaskResult{}
	}
	a.LastResult[res.Kind] = res
	a.UpdatedAt = time.Now()
	s.recordHistory(HistoryRecord{
		At: res.At, Account: a.ID, Label: a.Label, Platform: a.Platform,
		Kind: res.Kind, Reason: res.RawCode, Status: res.Status, Message: res.Message,
	})
	applyResult(a, res)
	return s.flushAccounts()
}

// UpdateCredential 更新凭据（续期 / 重登后）并清除会话死标记。
func (s *Store) UpdateCredential(id string, cred *provider.Credential) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[id]
	if !ok {
		return ErrNotFound
	}
	a.Credential = cred
	a.SessionDead = false
	a.SessionDeadFails = 0
	a.ConsecutiveFails = 0
	a.CooldownUntil = time.Time{}
	a.CooldownKind = ""
	a.SoftStreak = 0
	a.UpdatedAt = time.Now()
	return s.flushAccounts()
}

// RecordBalance 写入余额快照。
func (s *Store) RecordBalance(id string, b core.Balance, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[id]
	if !ok {
		return ErrNotFound
	}
	cp := b
	a.LastBalance = &cp
	a.BalanceAt = at
	a.UpdatedAt = time.Now()
	s.snapshots[id] = append(s.snapshots[id], Snapshot{At: at, Account: id, Total: b.Total, Detail: b.Detail})
	if err := s.flushAccounts(); err != nil {
		return err
	}
	return s.flushSnapshots()
}

// Snapshots 返回某账号的快照（时间升序）。
func (s *Store) Snapshots(id string) []Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	src := s.snapshots[id]
	out := make([]Snapshot, len(src))
	copy(out, src)
	return out
}

// 冷却种类常量（见 Account.CooldownKind 注释）。
const (
	CooldownSoft    = "soft"
	CooldownBreaker = "breaker"
	CooldownHard    = "hard"
)

// sessionDeadThreshold 是会话失效连续多少次才判死。
// 对标项目经验：一次即杀导致过 13 个号全部误判（事后全部 refresh 成功）。
const sessionDeadThreshold = 3

// breakerThreshold / 指数退避参数（未知失败熔断）。
const (
	breakerThreshold = 3
	breakerBase      = 30 * time.Minute
	breakerMax       = 6 * time.Hour
	softBase         = 30 * time.Minute
	softMax          = 2 * time.Hour
)

// applyResult 是账号状态机的唯一写入口：按回执状态更新失败计数 / 冷却 / 会话死标记。
// 四条规则（融合自对标项目的 applyErrorPolicy 与 NoteSessionDead）：
//  1. 有重置墙钟（RetryAfter）时限流冷却到墙钟为止，封顶 2h，绝不指数堆加；
//  2. 已在软冷却中再被限流不递增 streak（防止补拉探测把冷却越堆越厚）；
//  3. 恢复证据隔离：soft 只能到期恢复，余额/签到成功不解除；hard/breaker 可被成功解除；
//  4. 会话失效连续 N 次才判死，任一成功即清零。
func applyResult(a *Account, res core.TaskResult) {
	now := time.Now()
	switch res.Status {
	case core.StatusSuccess, core.StatusAlready:
		a.ConsecutiveFails = 0
		a.SessionDeadFails = 0
		// 只解除 hard 与 breaker；soft（限流）必须到期自然恢复。
		if a.CooldownKind != CooldownSoft {
			a.CooldownUntil = time.Time{}
			a.CooldownKind = ""
		}
	case core.StatusSessionDead:
		a.ConsecutiveFails++
		a.SessionDeadFails++
		if a.SessionDeadFails >= sessionDeadThreshold {
			a.SessionDead = true
		}
	case core.StatusRateLimited:
		a.ConsecutiveFails++
		// 已在软冷却中再被限流：不递增、不延长（规则 2）。
		if a.CooldownKind == CooldownSoft && now.Before(a.CooldownUntil) {
			return
		}
		var cool time.Duration
		if res.RetryAfter > 0 {
			// 规则 1：有重置墙钟就用墙钟，封顶 2h，不动 streak。
			cool = minDur(res.RetryAfter, softMax)
		} else {
			a.SoftStreak++
			cool = minDur(softBase<<(a.SoftStreak-1), softMax)
		}
		a.CooldownUntil = now.Add(cool)
		a.CooldownKind = CooldownSoft
	case core.StatusBlocked:
		// 平台明确拒绝：不计失败（不是我们的错），今日不再重试由调度器处理。
	case core.StatusUnknown:
		a.ConsecutiveFails++
		if a.ConsecutiveFails >= breakerThreshold {
			exp := a.ConsecutiveFails - breakerThreshold
			cool := minDur(breakerBase<<(exp), breakerMax)
			a.CooldownUntil = now.Add(cool)
			a.CooldownKind = CooldownBreaker
		}
	}
}

// minDur 取较小者（防溢出：移位前先夹住指数）。
func minDur(a, b time.Duration) time.Duration {
	if a > b || a <= 0 {
		return b
	}
	return a
}
