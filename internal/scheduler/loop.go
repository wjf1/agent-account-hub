package scheduler

import (
	"context"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/store"
)

// Start 启动调度循环（幂等）。
func (s *Scheduler) Start(ctx context.Context) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	s.stop = make(chan struct{})
	s.mu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.loop(ctx)
	}()
}

// Stop 停止调度并等待在途任务结束。
func (s *Scheduler) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	ch := s.stop
	s.mu.Unlock()
	close(ch)
	s.wg.Wait()
}

// Running 返回调度器是否在运行。
func (s *Scheduler) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// loop 每 60 秒醒来一次，检查是否有到期任务。
func (s *Scheduler) loop(ctx context.Context) {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	s.onTick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stop:
			return
		case <-ticker.C:
			s.onTick(ctx)
		}
	}
}

// onTick 遍历账号，判定每个账号此刻是否有到期任务；顺带每小时清理过期快照。
func (s *Scheduler) onTick(ctx context.Context) {
	now := Now()
	s.maybePrune(now)
	s.maybeCron(ctx, now)
	if now.Minute() == 0 {
		s.cronConsumedGC(now)
		s.crons = cronEntries(s.cfg.Crons) // 整点重建（Reload 之外的兜底）
	}
	for _, acc := range s.st.List() {
		if !s.schedulable(acc) {
			continue
		}
		p, ok := s.reg.Get(acc.Platform)
		if !ok {
			continue
		}
		caps := p.Capabilities()
		checkinDispatched := false
		if hasTask(caps, core.TaskCheckin) {
			checkinDispatched = s.maybeCheckin(ctx, acc, now)
		}
		if hasTask(caps, core.TaskBalance) {
			s.maybeBalance(ctx, acc, now, checkinDispatched)
		}
	}
}

// snapshotRetention 是余额快照保留期。
const snapshotRetention = 30 * 24 * time.Hour

// maybePrune 每小时清理一次过期快照（PruneSnapshots 自带互斥，重复调用无害）。
func (s *Scheduler) maybePrune(now time.Time) {
	s.mu.Lock()
	due := now.Sub(s.lastPrune) >= time.Hour
	if due {
		s.lastPrune = now
	}
	s.mu.Unlock()
	if due {
		s.st.PruneSnapshots(now.Add(-snapshotRetention))
	}
}

// schedulable 判断账号是否可进入调度。
func (s *Scheduler) schedulable(acc *store.Account) bool {
	if !acc.Enabled || acc.SessionDead {
		return false
	}
	if !acc.CooldownUntil.IsZero() && Now().Before(acc.CooldownUntil) {
		return false
	}
	return true
}

func hasTask(c core.Capabilities, k core.TaskKind) bool {
	for _, t := range c.Tasks {
		if t == k {
			return true
		}
	}
	return false
}

// tryLock 尝试占用账号；已被占用则返回 false（保证单账号串行）。
func (s *Scheduler) tryLock(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inflight[id] {
		return false
	}
	s.inflight[id] = true
	return true
}

// unlock 释放账号。
func (s *Scheduler) unlock(id string) {
	s.mu.Lock()
	delete(s.inflight, id)
	s.mu.Unlock()
}

// dispatch 异步执行一个任务。
func (s *Scheduler) dispatch(ctx context.Context, acc *store.Account, kind core.TaskKind, reason string) {
	if !s.tryLock(acc.ID) {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.unlock(acc.ID)
		res, err := s.runner.RunTask(ctx, acc, kind)
		if err != nil {
			s.log.Warn("任务执行失败", "account", acc.Label, "kind", kind, "reason", reason, "err", err)
			return
		}
		s.log.Info("任务完成", "account", acc.Label, "kind", kind, "reason", reason, "status", res.Status, "msg", res.Message)
	}()
}
