package scheduler

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// cronExpr 是解析后的 5 字段 cron 表达式（分 时 日 月 周，东八区）。
// 语义与主流 cron 一致：字段支持数字、*、*/n 步进、a-b 区间、a,b,c 列表；
// 「日」与「周」同时受限（都非 *）时按 OR 匹配（标准行为），否则取 AND。
type cronExpr struct {
	minute  map[int]bool
	hour    map[int]bool
	dom     map[int]bool // day of month 1-31
	month   map[int]bool // 1-12
	dow     map[int]bool // day of week 0-6（0=周日）
	domStar bool
	dowStar bool
}

// ErrBadCron 是非法 cron 表达式。
var ErrBadCron = errors.New("scheduler: 非法 cron 表达式")

// ParseCron 解析 5 字段 cron。
func ParseCron(s string) (*cronExpr, error) {
	fields := strings.Fields(strings.TrimSpace(s))
	if len(fields) != 5 {
		return nil, ErrBadCron
	}
	minute, _, err := parseFieldStar(fields[0], 0, 59)
	if err != nil {
		return nil, err
	}
	hour, _, err := parseFieldStar(fields[1], 0, 23)
	if err != nil {
		return nil, err
	}
	dom, domStar, err := parseFieldStar(fields[2], 1, 31)
	if err != nil {
		return nil, err
	}
	mon, monStar, err := parseFieldStar(fields[3], 1, 12)
	if err != nil {
		return nil, err
	}
	if !monStar {
		// 月受限时 dom/dow 都按 AND 处理（简化：非跨月语义场景足够）。
	}
	dow, dowStar, err := parseFieldStar(fields[4], 0, 7) // 7=周日兼容，ParseCron 尾部映射为 0
	if err != nil {
		return nil, err
	}
	// 周字段兼容 7=周日。
	if dow[7] {
		dow[0] = true
		delete(dow, 7)
	}
	return &cronExpr{minute: minute, hour: hour, dom: dom, month: mon, dow: dow, domStar: domStar, dowStar: dowStar}, nil
}

// Matches 判断时刻 t 是否命中（调用方传东八区时刻）。
func (e *cronExpr) Matches(t time.Time) bool {
	if !e.minute[t.Minute()] || !e.hour[t.Hour()] || !e.month[int(t.Month())] {
		return false
	}
	dayMatch := e.dom[t.Day()]
	dowMatch := e.dow[int(t.Weekday())]
	switch {
	case e.domStar && e.dowStar:
		return true
	case e.domStar:
		return dowMatch
	case e.dowStar:
		return dayMatch
	default:
		return dayMatch || dowMatch // 标准行为：日与周同时受限取 OR
	}
}

// parseFieldStar 解析单字段并返回是否为纯 *。
func parseFieldStar(s string, lo, hi int) (map[int]bool, bool, error) {
	m := map[int]bool{}
	if s == "*" {
		for v := lo; v <= hi; v++ {
			m[v] = true
		}
		return m, true, nil
	}
	add := func(v int) error {
		if v < lo || v > hi {
			return ErrBadCron
		}
		m[v] = true
		return nil
	}
	for _, part := range strings.Split(s, ",") {
		if part == "" {
			return nil, false, ErrBadCron
		}
		// 步进：base/n（base 可为 *、数字、区间）。
		var base string
		var step int
		if i := strings.Index(part, "/"); i >= 0 {
			base = part[:i]
			n, err := strconv.Atoi(part[i+1:])
			if err != nil || n <= 0 {
				return nil, false, ErrBadCron
			}
			step = n
		} else {
			base = part
			step = 1
		}
		loV, hiV := lo, hi
		if base != "*" {
			if i := strings.Index(base, "-"); i > 0 {
				a, err1 := strconv.Atoi(base[:i])
				b, err2 := strconv.Atoi(base[i+1:])
				if err1 != nil || err2 != nil || a > b {
					return nil, false, ErrBadCron
				}
				loV, hiV = a, b
			} else {
				v, err := strconv.Atoi(base)
				if err != nil {
					return nil, false, ErrBadCron
				}
				loV, hiV = v, v
			}
		}
		for v := loV; v <= hiV; v += step {
			if err := add(v); err != nil {
				return nil, false, err
			}
		}
	}
	return m, false, nil
}
