// Package core 定义账号池网关的领域模型：平台、账号、统一任务与结果语义。
// 所有 Provider 必须把自己的平台返回码映射到本包的 Status 枚举，
// 调度器与面板只认这里定义的状态，不感知任何平台细节。
package core

import "time"

// Platform 标识一个接入的 AI 工具平台。
type Platform string

const (
	PlatformWorkBuddy Platform = "workbuddy"
	PlatformQoder     Platform = "qoder"
	PlatformDoubao    Platform = "doubao"
	PlatformCustom    Platform = "custom" // 自定义签到服务（config.custom_services）
)

// Region 标识平台的地域版本。同一平台的不同地域在接口基址、
// 请求头策略与设备身份上均有差异，Provider 必须按 region 分支。
type Region string

const (
	RegionCN     Region = "cn"
	RegionGlobal Region = "global"
)

// TaskKind 是统一任务类型。各平台按自身能力声明支持哪些任务；
// 不支持的任务在 Provider 能力表里标记为 false，调度器不会触发。
type TaskKind string

const (
	TaskCheckin   TaskKind = "checkin"   // 每日签到 / 活动领取
	TaskClaim     TaskKind = "claim"     // 额外活动领取（如 Qoder 10:00 登录奖励）
	TaskKeepalive TaskKind = "keepalive" // 凭据保活 / 续期
	TaskBalance   TaskKind = "balance"   // 余额 / 额度查询
	TaskGrowth    TaskKind = "growth"    // 成长任务（仅支持的平台）
)

// Status 是统一的任务结果语义（七态）。
//   - Success:  本次调用完成了任务（新签到成功 / 新领取成功）
//   - Already:  平台回执今日已完成，无需重复
//   - Blocked:  平台明确拒绝（同人已领 / 设备受限 / 资格不符），不重试
//   - RateLimited: 平台限流，按 RetryAfter 冷却后可重试
//   - Pending:  平台已受理但未回读到结果，需在回读窗口内只读确认
//   - SessionDead: 凭据失效，需重新登录，不重试
//   - Unknown:   无法归类，记录原始响应，按退避有限重试
type Status string

const (
	StatusSuccess     Status = "success"
	StatusAlready     Status = "already"
	StatusBlocked     Status = "blocked"
	StatusRateLimited Status = "rate_limited"
	StatusPending     Status = "pending"
	StatusSessionDead Status = "session_dead"
	StatusUnknown     Status = "unknown"
)

// ShouldRetry 判断该状态是否值得调度器退避重试。
func (s Status) ShouldRetry() bool {
	return s == StatusRateLimited || s == StatusUnknown || s == StatusPending
}

// IsTerminalOK 判断该状态是否算「今日目标达成」（已签或已领）。
func (s Status) IsTerminalOK() bool {
	return s == StatusSuccess || s == StatusAlready
}

// Balance 是统一的余额 / 额度快照。
type Balance struct {
	// Total 是可用于推理的积分总额（各平台口径不同，Provider 负责归一）。
	Total float64 `json:"total"`
	// Currency 标注积分单位（WorkBuddy "积分" / Qoder "Credits" / 豆包 "额度"）。
	Currency string `json:"currency"`
	// ExpiresAt 是最早一批积分的到期时间；零值表示平台无到期概念。
	ExpiresAt time.Time `json:"expires_at,omitempty"`
	// Detail 保留平台原始构成（套餐基础 / 赠送 / 购买），面板展开显示。
	Detail map[string]float64 `json:"detail,omitempty"`
}

// TaskResult 是一次任务执行的统一回执。
type TaskResult struct {
	Kind       TaskKind      `json:"kind"`
	Status     Status        `json:"status"`
	Message    string        `json:"message"`               // 人类可读摘要（中文）
	RawCode    string        `json:"raw_code,omitempty"`    // 平台原始状态码 / 业务码，排障用
	RetryAfter time.Duration `json:"retry_after,omitempty"` // RateLimited 时的建议冷却
	Amount     float64       `json:"amount,omitempty"`      // 本次获得积分（Success 时有意义）
	At         time.Time     `json:"at"`
}

// Capabilities 声明平台支持的任务类型与地域。
type Capabilities struct {
	Tasks   []TaskKind `json:"tasks"`
	Regions []Region   `json:"regions"`
	// CheckinWindow 是签到 / 活动开放窗口（平台本地时区），零值表示全天可签。
	// Qoder 每日 10:00 开窗，11:00 后不再补拉。
	CheckinWindow Window `json:"checkin_window"`
}

// Window 是每日开放窗口 [Open, Close)，使用平台本地时区的时分。
type Window struct {
	OpenMin  int `json:"open_min"`  // 距 00:00 的分钟数，如 10:00 = 600
	CloseMin int `json:"close_min"` // 含开不含闭；1440 表示到当日结束
}

// Contains 判断时刻 t（按平台时区折算到当日分钟）是否在窗口内。
func (w Window) Contains(minOfDay int) bool {
	if w.OpenMin == 0 && w.CloseMin == 0 {
		return true
	}
	return minOfDay >= w.OpenMin && minOfDay < w.CloseMin
}
