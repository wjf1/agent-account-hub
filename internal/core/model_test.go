package core

import "testing"

func TestStatusSemantics(t *testing.T) {
	cases := []struct {
		s        Status
		retry    bool
		terminal bool
	}{
		{StatusSuccess, false, true},
		{StatusAlready, false, true},
		{StatusBlocked, false, false},
		{StatusRateLimited, true, false},
		{StatusPending, true, false},
		{StatusSessionDead, false, false},
		{StatusUnknown, true, false},
	}
	for _, c := range cases {
		if got := c.s.ShouldRetry(); got != c.retry {
			t.Errorf("%s ShouldRetry = %v, want %v", c.s, got, c.retry)
		}
		if got := c.s.IsTerminalOK(); got != c.terminal {
			t.Errorf("%s IsTerminalOK = %v, want %v", c.s, got, c.terminal)
		}
	}
}

func TestWindowContains(t *testing.T) {
	// 零值窗口表示全天。
	var all Window
	if !all.Contains(0) || !all.Contains(1439) {
		t.Error("零值窗口应全天开放")
	}
	// Qoder 10:00–11:00。
	w := Window{OpenMin: 600, CloseMin: 660}
	if w.Contains(599) {
		t.Error("09:59 不应在窗口内")
	}
	if !w.Contains(600) || !w.Contains(659) {
		t.Error("10:00–10:59 应在窗口内")
	}
	if w.Contains(660) {
		t.Error("11:00 不应在窗口内（含开不含闭）")
	}
}
