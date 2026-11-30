package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
)

// Store 是磁盘存储。
type Store struct {
	mu        sync.RWMutex
	dir       string
	key       []byte
	accounts  map[string]*Account
	snapshots map[string][]Snapshot
	hist      *historyStore
}

// Open 打开 dir 下的存储；不存在则初始化。master.key 不存在时生成新密钥（0600）。
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("store: mkdir: %w", err)
	}
	key, err := loadOrCreateKey(filepath.Join(dir, "master.key"))
	if err != nil {
		return nil, err
	}
	s := &Store{
		dir:       dir,
		key:       key,
		accounts:  map[string]*Account{},
		snapshots: map[string][]Snapshot{},
	}
	if err := s.loadAccounts(); err != nil {
		return nil, err
	}
	if err := s.loadSnapshots(); err != nil {
		return nil, err
	}
	s.hist = loadHistory(dir)
	return s, nil
}

// Dir 返回存储目录。
func (s *Store) Dir() string { return s.dir }

// Close 释放资源。
func (s *Store) Close() error { return nil }

// MakeID 生成账号的内部稳定 ID。
func MakeID(p core.Platform, r core.Region, accountID string) string {
	sum := sha256.Sum256([]byte(string(p) + ":" + string(r) + ":" + accountID))
	return hex.EncodeToString(sum[:8])
}

// loadAccounts 读取 accounts.json 并解密凭据。
func (s *Store) loadAccounts() error {
	b, err := os.ReadFile(filepath.Join(s.dir, "accounts.json"))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("store: read accounts: %w", err)
	}
	var disk struct {
		Accounts []diskAccount `json:"accounts"`
	}
	if err := json.Unmarshal(b, &disk); err != nil {
		return fmt.Errorf("store: parse accounts: %w", err)
	}
	for i := range disk.Accounts {
		da := &disk.Accounts[i]
		cred, err := s.decryptCredential(&da.Credential, da.Platform, da.Region, da.AccountID)
		if err != nil {
			// 单个账号解密失败不拖垮存储：清空凭据并标记需重登。
			da.SessionDead = true
			cred = &provider.Credential{
				Platform:  da.Platform,
				Region:    da.Region,
				AccountID: da.AccountID,
				Secret:    map[string]string{},
			}
		}
		s.accounts[da.ID] = &Account{
			ID:               da.ID,
			Platform:         da.Platform,
			Region:           da.Region,
			AccountID:        da.AccountID,
			Label:            da.Label,
			Group:            da.Group,
			Enabled:          da.Enabled,
			CreatedAt:        da.CreatedAt,
			UpdatedAt:        da.UpdatedAt,
			Credential:       cred,
			LastResult:       da.LastResult,
			LastBalance:      da.LastBalance,
			BalanceAt:        da.BalanceAt,
			ConsecutiveFails: da.ConsecutiveFails,
			CooldownUntil:    da.CooldownUntil,
			SessionDead:      da.SessionDead,
		}
	}
	return nil
}

// loadSnapshots 读取 snapshots.json。
func (s *Store) loadSnapshots() error {
	b, err := os.ReadFile(filepath.Join(s.dir, "snapshots.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("store: read snapshots: %w", err)
	}
	var m map[string][]Snapshot
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf("store: parse snapshots: %w", err)
	}
	s.snapshots = m
	return nil
}

// flushAccounts 把内存账号落盘（调用方须持锁）。
func (s *Store) flushAccounts() error {
	lk, err := acquireLock(s.dir, "accounts.lock")
	if err != nil {
		return err
	}
	defer lk.release()
	out := struct {
		Accounts []diskAccount `json:"accounts"`
	}{Accounts: make([]diskAccount, 0, len(s.accounts))}
	for _, a := range s.accounts {
		sc, err := s.sealCredential(a.Credential)
		if err != nil {
			return err
		}
		out.Accounts = append(out.Accounts, diskAccount{
			ID:               a.ID,
			Platform:         a.Platform,
			Region:           a.Region,
			AccountID:        a.AccountID,
			Label:            a.Label,
			Group:            a.Group,
			Enabled:          a.Enabled,
			CreatedAt:        a.CreatedAt,
			UpdatedAt:        a.UpdatedAt,
			Credential:       sc,
			LastResult:       a.LastResult,
			LastBalance:      a.LastBalance,
			BalanceAt:        a.BalanceAt,
			ConsecutiveFails: a.ConsecutiveFails,
			CooldownUntil:    a.CooldownUntil,
			CooldownKind:     a.CooldownKind,
			SoftStreak:       a.SoftStreak,
			SessionDead:      a.SessionDead,
			SessionDeadFails: a.SessionDeadFails,
		})
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(s.dir, "accounts.json"), b, 0o600)
}

// flushSnapshots 把快照落盘（调用方须持锁）。
func (s *Store) flushSnapshots() error {
	lk, err := acquireLock(s.dir, "snapshots.lock")
	if err != nil {
		return err
	}
	defer lk.release()
	b, err := json.Marshal(s.snapshots)
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(s.dir, "snapshots.json"), b, 0o600)
}

// PruneSnapshots 删除保留期之前的快照。
func (s *Store) PruneSnapshots(before time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, list := range s.snapshots {
		kept := list[:0]
		for _, sn := range list {
			if sn.At.After(before) {
				kept = append(kept, sn)
			}
		}
		s.snapshots[id] = kept
	}
	_ = s.flushSnapshots()
}
