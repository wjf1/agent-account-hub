//go:build windows

package qoder

import (
	"os/exec"
	"syscall"
)

// exeCmd 启动 runtime-info 进程；Windows 下隐藏控制台窗口。
func exeCmd(exe string, args ...string) *exec.Cmd {
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
	return cmd
}

// runtimeInfoSupportsAccountStdin：官方 runtime-info 在 Windows 上支持 --account-stdin。
func runtimeInfoSupportsAccountStdin() bool { return true }
