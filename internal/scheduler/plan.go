package scheduler

import (
	"context"
	"math/rand"
	"strconv"
	"strings"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/store"
)

// parseHHMM 解析 "HH:MM" 为当日分钟数；解析失败返回 -1。
func parseHHMM(s string) int {
	parts := strings.SplitN(s, ":", 2)
	if len(parts) != 2 {
		return -1
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return -1
	}
	return h*60 + m
}

// jitterOf 返回账号的稳定抖动偏移（分钟），首次调用时随机生成。
func (s *Scheduler) jitterOf(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j, ok := s.jitter[id]; ok {
		return j
	}
	j := rand.Intn(s.cfg.JitterMax + 1)
	s.jitter[id] = j
	return j
}

// todayCST 返回 now 在东八区的日期键与当日分钟数。
func todayCST(now time.Time) (day string, minOfDay int) {
	local := now.In(tzCST)
	return local.Format("2006-01-02"), local.Hour()*60 + local.Minute()
}

// maybeCheckin 判定并触发签到：每日首轮（计划时点 + 稳定抖动）与窗口补拉。
// 返回本 tick 是否发出了签到任务。
func (s *Scheduler) maybeCheckin(ctx context.Context, acc *store.Account, now time.Time) bool {
	if len(s.cfg.CheckinTimes) > 1 {
		return s.maybeCheckinMulti(ctx, acc, now)
	}
	return s.maybeCheckinSingle(ctx, acc, now)
}

// maybeCheckinMulti 多时段语义：按 CheckinTimes 顺序逐个时点尝试（各自带稳定抖动），
// 签上即止（success / already 不再发后续时点）；blocked / session_dead 不再尝试。
func (s *Scheduler) maybeCheckinMulti(ctx context.Context, acc *store.Account, now time.Time) bool {
	day, minOfDay := todayCST(now)
	s.mu.Lock()
	if s.consumed == nil {
		s.consumed = map[string]bool{}
	}
	s.mu.Unlock()
	for i, ts := range s.cfg.EffectiveTimes() {
		t := parseHHMM(ts)
		if t < 0 {
			continue
		}
		fire := t + s.jitterOf(acc.ID+"|"+strconv.Itoa(i))
		if minOfDay < fire {
			continue
		}
		key := acc.ID + "|" + day + "|" + strconv.Itoa(i)
		if terminalOKOrBlocked(acc) {
			// 已达终态：当日剩余 slot 全部标记消费，不再向上游发请求。
			s.mu.Lock()
			for j := i; j < len(s.cfg.EffectiveTimes()); j++ {
				s.consumed[acc.ID+"|"+day+"|"+strconv.Itoa(j)] = true
			}
			s.mu.Unlock()
			return false
		}
		s.mu.Lock()
		done := s.consumed[key]
		s.mu.Unlock()
		if done {
			continue
		}
		s.mu.Lock()
		s.consumed[key] = true
		s.mu.Unlock()
		s.dispatch(ctx, acc, core.TaskCheckin, "slot-"+strconv.Itoa(i+1))
		return true
	}
	return false
}

// terminalOKOrBlocked 判断今日签到是否已达终态。
func terminalOKOrBlocked(acc *store.Account) bool {
	r, ok := acc.LastResult[core.TaskCheckin]
	if !ok {
		return false
	}
	return r.Status.IsTerminalOK() || r.Status == core.StatusBlocked || r.Status == core.StatusSessionDead
}

// maybeCheckinSingle 单值语义（首轮 + 窗口补拉，行为与历史版本一致）。
func (s *Scheduler) maybeCheckinSingle(ctx context.Context, acc *store.Account, now time.Time) bool {
	day, minOfDay := todayCST(now)
	target := parseHHMM(s.cfg.CheckinAt)
	if target < 0 {
		target = 0
	}
	fireAt := target + s.jitterOf(acc.ID)
	if minOfDay < fireAt {
		return false
	}

	s.mu.Lock()
	firstDone := s.firstDay[acc.ID] == day
	s.mu.Unlock()

	if !firstDone {
		s.mu.Lock()
		s.firstDay[acc.ID] = day
		s.mu.Unlock()
		s.dispatch(ctx, acc, core.TaskCheckin, "daily")
		return true
	}

	// 首轮已发过：若今日已签成功，不再补拉。
	if r, ok := acc.LastResult[core.TaskCheckin]; ok && r.Status.IsTerminalOK() {
		return false
	}
	// Blocked / SessionDead 不是「忘了签」，不补拉。
	if r, ok := acc.LastResult[core.TaskCheckin]; ok &&
		(r.Status == core.StatusBlocked || r.Status == core.StatusSessionDead) {
		return false
	}

	// 窗口补拉：距首轮至少 CatchUpGapMin，最多 CatchUpRounds 轮。
	s.mu.Lock()
	st := s.catchup[acc.ID]
	s.mu.Unlock()
	if st.day != day {
		st = catchupState{day: day}
	}
	if st.round >= s.cfg.CatchUpRounds {
		return false
	}
	earliest := fireAt + (st.round+1)*s.cfg.CatchUpGapMin
	if minOfDay < earliest {
		return false
	}
	st.round++
	s.mu.Lock()
	s.catchup[acc.ID] = st
	s.mu.Unlock()
	s.dispatch(ctx, acc, core.TaskCheckin, "catch-up")
	return true
}

// maybeBalance 判定并触发余额刷新：每日时点起，每 BalanceIntervalMin 一次。
// 签到任务完成时 Hub 会顺手刷一次余额，因此本 tick 若已发签到则不再单独发余额。
func (s *Scheduler) maybeBalance(ctx context.Context, acc *store.Account, now time.Time, checkinDispatched bool) {
	if checkinDispatched {
		return
	}
	_, minOfDay := todayCST(now)
	target := parseHHMM(s.cfg.BalanceAt)
	if target < 0 {
		target = 0
	}
	if minOfDay < target {
		return
	}
	s.mu.Lock()
	last, seen := s.lastBalance[acc.ID]
	s.mu.Unlock()
	if seen {
		if s.cfg.BalanceIntervalMin <= 0 {
			return // 0 = 每日只刷一次（BalanceAt 之后的第一个 tick 已消费）
		}
		if now.Sub(last) < time.Duration(s.cfg.BalanceIntervalMin)*time.Minute {
			return
		}
	}
	s.mu.Lock()
	s.lastBalance[acc.ID] = now
	s.mu.Unlock()
	s.dispatch(ctx, acc, core.TaskBalance, "balance")
}

// RunNow 立即对单账号执行一次任务（面板手动触发，绕过计划判定）。
func (s *Scheduler) RunNow(ctx context.Context, acc *store.Account, kind core.TaskKind) (*core.TaskResult, error) {
	if !s.tryLock(acc.ID) {
		return nil, ErrBusy
	}
	defer s.unlock(acc.ID)
	return s.runner.RunTask(ctx, acc, kind)
}
