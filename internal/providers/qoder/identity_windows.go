//go:build windows

package qoder

import (
	"os/exec"
	"syscall"
)

// exeCmd 启动 runtime-info 进程；Windows 下隐藏控制台窗口。
func exeCmd(exe, envCode string) *exec.Cmd {
	cmd := exec.Command(exe, envCode)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
	return cmd
}
