package scheduler

import (
	"context"
	"strings"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
)

// CronSpec 是一个 cron 定时任务定义（hub.Config.Crons 的元素）。
type CronSpec struct {
	Name     string `json:"name"`     // 任务名（唯一键）
	Expr     string `json:"expr"`     // 5 字段 cron：分 时 日 月 周（东八区）
	Kind     string `json:"kind"`     // checkin / balance / keepalive
	Platform string `json:"platform"` // 空 = 全部平台
	Group    string `json:"group"`    // 空 = 全部分组
	Enabled  bool   `json:"enabled"`
}

// cronEntry 是运行态 cron 任务（解析结果缓存）。
type cronEntry struct {
	spec CronSpec
	expr *cronExpr
	err  error
}

// rebuildCrons 从配置重建解析缓存（New / Reload 时调用，调用方持锁或启动期）。
func (s *Scheduler) rebuildCrons() {
	s.crons = cronEntries(s.cfg.Crons)
}

// cronEntries 解析全部启用的任务。
func cronEntries(specs []CronSpec) []cronEntry {
	out := make([]cronEntry, 0, len(specs))
	for _, sp := range specs {
		if !sp.Enabled || sp.Expr == "" {
			continue
		}
		e := cronEntry{spec: sp}
		e.expr, e.err = ParseCron(sp.Expr)
		out = append(out, e)
	}
	return out
}

// maybeCron 每分钟检查各 cron 任务：命中且本分钟未消费 → 对匹配账号 dispatch。
func (s *Scheduler) maybeCron(ctx context.Context, now time.Time) {
	if len(s.crons) == 0 {
		return
	}
	minKey := now.In(tzCST).Format("2006-01-02 15:04")
	for _, ce := range s.crons {
		if ce.err != nil {
			continue
		}
		if !ce.expr.Matches(now.In(tzCST)) {
			continue
		}
		key := "cron:" + ce.spec.Name + "|" + minKey
		s.mu.Lock()
		done := s.consumed[key]
		if !done {
			s.consumed[key] = true
		}
		s.mu.Unlock()
		if done {
			continue
		}
		kind := core.TaskKind(ce.spec.Kind)
		switch kind {
		case core.TaskCheckin, core.TaskBalance, core.TaskKeepalive:
		default:
			continue
		}
		n := 0
		for _, acc := range s.st.List() {
			if !s.schedulable(acc) {
				continue
			}
			if ce.spec.Platform != "" && string(acc.Platform) != ce.spec.Platform {
				continue
			}
			if ce.spec.Group != "" && acc.Group != ce.spec.Group {
				continue
			}
			s.dispatch(ctx, acc, kind, "cron-"+ce.spec.Name)
			n++
		}
		s.log.Info("cron 任务触发", "name", ce.spec.Name, "accounts", n)
	}
}

// cronConsumedGC 清理过期的分钟级去重键（键含日期，非今天的都删）。
func (s *Scheduler) cronConsumedGC(now time.Time) {
	today := now.In(tzCST).Format("2006-01-02")
	s.mu.Lock()
	for k := range s.consumed {
		if !strings.Contains(k, today) {
			delete(s.consumed, k)
		}
	}
	s.mu.Unlock()
}
