// Package scheduler 负责按计划触发各账号的任务：每日签到、窗口补拉、余额刷新。
// 设计要点：
//   - 时点抖动：每日任务在计划时点上加随机偏移，避免全池同一秒打上游；
//   - 窗口补拉：Qoder 10:00 开窗，窗口内每 N 分钟补拉一次，只处理未签账号；
//   - 单账号串行：同一账号的任务不并发，避免 refresh token 竞争。
package scheduler

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
	"github.com/wjf1/agent-account-hub/internal/provider"
	"github.com/wjf1/agent-account-hub/internal/store"
)

// Config 是调度配置。
type Config struct {
	CheckinAt    string   `json:"checkin_at"` // 每日签到时点 "HH:MM"（东八区）；被 checkin_times 覆盖
	CheckinTimes []string `json:"checkin_times"`
	// Crons 是 cron 定时任务（到点对匹配平台/分组的账号执行 kind）；东八区。
	Crons              []CronSpec `json:"crons"`                // 多时段：按时点顺序逐个尝试，签上即止；空则退回单值
	BalanceAt          string     `json:"balance_at"`           // 每日余额刷新时点
	BalanceIntervalMin int        `json:"balance_interval_min"` // 余额刷新间隔（分钟），0=只刷一次
	JitterMax          int        `json:"jitter_max"`           // 时点抖动上限（分钟）
	CatchUpGapMin      int        `json:"catchup_gap_min"`      // 窗口补拉间隔（分钟）
	CatchUpRounds      int        `json:"catchup_rounds"`       // 窗口补拉最大轮数
}

// DefaultConfig 返回默认调度配置。
func DefaultConfig() Config {
	return Config{
		CheckinAt:          "00:05",
		BalanceAt:          "00:30",
		BalanceIntervalMin: 60,
		JitterMax:          20,
		CatchUpGapMin:      10,
		CatchUpRounds:      6,
	}
}

// EffectiveTimes 返回生效的签到时点列表（多值优先，回退单值）。
func (c Config) EffectiveTimes() []string {
	if len(c.CheckinTimes) > 0 {
		return c.CheckinTimes
	}
	return []string{c.CheckinAt}
}

// normalize 补齐未设置的字段。注意 0 对 JitterMax / BalanceIntervalMin /
// CatchUpGapMin / CatchUpRounds 是有意义的显式值（关闭抖动 / 只刷一次 / 不补拉），
// 因此只对负数补默认，不把 0 当未设置。
func (c Config) normalize() Config {
	d := DefaultConfig()
	if c.CheckinAt == "" {
		c.CheckinAt = d.CheckinAt
	}
	if c.BalanceAt == "" {
		c.BalanceAt = d.BalanceAt
	}
	if c.BalanceIntervalMin < 0 {
		c.BalanceIntervalMin = d.BalanceIntervalMin
	}
	if c.JitterMax < 0 {
		c.JitterMax = d.JitterMax
	}
	if c.CatchUpGapMin < 0 {
		c.CatchUpGapMin = d.CatchUpGapMin
	}
	if c.CatchUpRounds < 0 {
		c.CatchUpRounds = d.CatchUpRounds
	}
	return c
}

// Now 可被测试覆盖的时钟。
var Now = time.Now

// tzCST 是所有接入平台计算「今天」所用的东八区。
var tzCST = time.FixedZone("UTC+8", 8*60*60)

// Runner 是任务执行器（由 hub 层实现，负责调 Provider 并落盘）。
type Runner interface {
	RunTask(ctx context.Context, acc *store.Account, kind core.TaskKind) (*core.TaskResult, error)
}

// Scheduler 协调任务执行。
type Scheduler struct {
	cfg    Config
	reg    *provider.Registry
	st     *store.Store
	log    *slog.Logger
	runner Runner

	mu      sync.Mutex
	running bool
	stop    chan struct{}
	wg      sync.WaitGroup
	// 每账号的抖动偏移（分钟），首次调度时生成并保持稳定。
	jitter map[string]int
	// 每账号最后一个已发首轮的日期（东八区），防同日重复。
	firstDay map[string]string
	// 每账号最后一个已发补拉的日期 + 轮次。
	catchup map[string]catchupState
	// 每账号最后一次余额刷新时间。
	lastBalance map[string]time.Time
	// 上次快照清理时间。
	lastPrune time.Time
	// cron 任务解析缓存（Reload 重建）。
	crons []cronEntry
	// 多时段签到已消费的时点（id|day|slot → true）。
	consumed map[string]bool
	// 正在执行的账号，保证单账号串行。
	inflight map[string]bool
}

type catchupState struct {
	day   string
	round int
}

// New 创建调度器。
func New(cfg Config, reg *provider.Registry, st *store.Store, runner Runner, log *slog.Logger) *Scheduler {
	return &Scheduler{
		cfg:         cfg.normalize(),
		reg:         reg,
		st:          st,
		log:         log,
		runner:      runner,
		stop:        make(chan struct{}),
		jitter:      map[string]int{},
		firstDay:    map[string]string{},
		catchup:     map[string]catchupState{},
		lastBalance: map[string]time.Time{},
		lastPrune:   time.Now(),
		consumed:    map[string]bool{},
		inflight:    map[string]bool{},
	}
}

// Reload 热替换调度配置（保留 jitter / 已发标记等运行态；下次 onTick 生效）。
func (s *Scheduler) Reload(cfg Config) {
	s.mu.Lock()
	s.cfg = cfg.normalize()
	s.rebuildCrons()
	s.mu.Unlock()
}

// SetLogger 替换日志器。
func (s *Scheduler) SetLogger(l *slog.Logger) {
	s.mu.Lock()
	s.log = l
	s.mu.Unlock()
}
