//go:build !windows

package qoder

import "os/exec"

// exeCmd 启动 runtime-info 进程（非 Windows）。
func exeCmd(exe, envCode string) *exec.Cmd {
	return exec.Command(exe, envCode)
}
