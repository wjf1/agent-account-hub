//go:build windows

package doubao

import (
	"syscall"
	"testing"
	"unsafe"
)

// TestProbeSharedOpen 验证三共享标志能否绕开 Chromium 的文件锁（真实环境探针）。
func TestProbeSharedOpen(t *testing.T) {
	procCreateFileW := kernel32.NewProc("CreateFileW")
	for _, st := range cookieStores() {
		p := syscall.StringToUTF16Ptr(st.db)
		h, _, err := procCreateFileW.Call(
			uintptr(unsafe.Pointer(p)),
			0x80000000, // GENERIC_READ
			0x7,        // FILE_SHARE_READ|WRITE|DELETE
			0,
			3, // OPEN_EXISTING
			0, // 无特殊 flags
			0)
		if h == ^uintptr(0) || h == 0 {
			t.Logf("LOCKED  %s (%v)", st.db, err)
			continue
		}
		_ = syscall.CloseHandle(syscall.Handle(h))
		t.Logf("OK      %s", st.db)
	}
}
