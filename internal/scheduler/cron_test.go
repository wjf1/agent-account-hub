package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
)

func ts(y int, mon time.Month, d, hh, mm int) time.Time {
	return time.Date(y, mon, d, hh, mm, 0, 0, tzCST)
}

func TestParseCron(t *testing.T) {
	e, err := ParseCron("30 9 * * *")
	if err != nil {
		t.Fatalf("每日 09:30 解析失败: %v", err)
	}
	if !e.Matches(ts(2026, time.December, 1, 9, 30)) {
		t.Error("09:30 应命中")
	}
	if e.Matches(ts(2026, time.December, 1, 9, 31)) {
		t.Error("09:31 不应命中")
	}
	// 步进
	e2, _ := ParseCron("*/15 * * * *")
	if !e2.Matches(ts(2026, time.December, 1, 10, 45)) {
		t.Error("10:45 应命中 */15")
	}
	if e2.Matches(ts(2026, time.December, 1, 10, 44)) {
		t.Error("10:44 不应命中 */15")
	}
	// 区间（时）+ 列表（周）
	e3, _ := ParseCron("0 8-10 * * 1,3,5")
	if !e3.Matches(ts(2026, time.December, 2, 9, 0)) { // 周三
		t.Error("周三 09:00 应命中")
	}
	if e3.Matches(ts(2026, time.December, 3, 9, 0)) { // 周四
		t.Error("周四不应命中")
	}
	// 7=周日兼容
	e4, err := ParseCron("0 0 * * 7")
	if err != nil {
		t.Fatalf("7=周日解析失败: %v", err)
	}
	if !e4.Matches(ts(2026, time.December, 6, 0, 0)) { // 周日
		t.Error("周日应命中（7 兼容）")
	}
	// 非法
	if _, err := ParseCron("99 9 * * *"); err == nil {
		t.Error("分钟 99 应报错")
	}
	if _, err := ParseCron("0 9 * *"); err == nil {
		t.Error("4 字段应报错")
	}
}

func TestCronDispatchFiltered(t *testing.T) {
	defer fixedClock(9, 30)()
	s, st, rr, _ := newTestSched(t, Config{CheckinAt: "23:00", JitterMax: 0, BalanceIntervalMin: 0})
	a1 := mkStoreAcc("wb1")
	a2 := mkStoreAcc("wb2")
	a2.Group = "备用组"
	_ = st.Upsert(a1)
	_ = st.Upsert(a2)
	s.mu.Lock()
	s.cfg.Crons = []CronSpec{{
		Name: "每日保活", Expr: "30 9 * * *", Kind: "keepalive", Group: "备用组", Enabled: true,
	}}
	s.rebuildCrons()
	s.mu.Unlock()

	s.onTick(context.Background())
	s.wg.Wait()

	if got := rr.count(a2.ID, core.TaskKeepalive); got != 1 {
		t.Errorf("a2 应触发 keepalive 1 次，得 %d", got)
	}
	if got := rr.count(a1.ID, core.TaskKeepalive); got != 0 {
		t.Errorf("a1 不在备用组不应触发，得 %d", got)
	}
	// 同分钟再 tick：consumed 去重，不重复触发。
	s.onTick(context.Background())
	s.wg.Wait()
	if got := rr.count(a2.ID, core.TaskKeepalive); got != 1 {
		t.Errorf("同分钟去重后不应再触发，得 %d", got)
	}
}
