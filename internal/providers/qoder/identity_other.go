//go:build !windows

package qoder

import (
	"os/exec"
	"runtime"
)

// exeCmd 启动 runtime-info 进程（非 Windows）。
func exeCmd(exe string, args ...string) *exec.Cmd {
	return exec.Command(exe, args...)
}

// runtimeInfoSupportsAccountStdin：官方契约里 darwin 也支持；其余平台保守不发。
func runtimeInfoSupportsAccountStdin() bool { return runtime.GOOS == "darwin" }
