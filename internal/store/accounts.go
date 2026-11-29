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
	a.ConsecutiveFails = 0
	a.CooldownUntil = time.Time{}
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
	switch res.Status {
	case core.StatusSuccess, core.StatusAlready:
		a.ConsecutiveFails = 0
		a.CooldownUntil = time.Time{}
	case core.StatusSessionDead:
		a.SessionDead = true
		a.ConsecutiveFails++
	case core.StatusRateLimited:
		a.ConsecutiveFails++
		cool := res.RetryAfter
		if cool <= 0 {
			cool = 30 * time.Minute
		}
		a.CooldownUntil = time.Now().Add(cool)
	case core.StatusBlocked:
		// 平台明确拒绝：不计失败（不是我们的错），今日不再重试由调度器处理。
	case core.StatusUnknown:
		a.ConsecutiveFails++
		if a.ConsecutiveFails >= 3 {
			a.CooldownUntil = time.Now().Add(time.Duration(a.ConsecutiveFails) * 30 * time.Minute)
		}
	}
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
	a.ConsecutiveFails = 0
	a.CooldownUntil = time.Time{}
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
