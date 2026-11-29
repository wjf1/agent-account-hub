//go:build windows

package doubao

import "testing"

// TestProbeLocalStores 诊断本机候选 Cookie 库（真实环境探针，不做断言只打日志）。
func TestProbeLocalStores(t *testing.T) {
	stores := cookieStores()
	if len(stores) == 0 {
		t.Skip("本机无候选 Cookie 库")
	}
	for _, st := range stores {
		c, err := readSessionCookie(st)
		t.Logf("库=%s\n  → cookie=%q err=%v", st.db, c, err)
	}
}
