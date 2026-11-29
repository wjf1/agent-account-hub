package qoder

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// deviceIdentity 是官方 runtime-info 输出的机器身份（机器级，与 uid 无关）。
type deviceIdentity struct {
	MachineToken string `json:"machineToken"`
	MachineType  string `json:"machineType"`
	MachineCode  string `json:"machineCode"`
}

// identityCache 缓存 runtime-info 结果 10 分钟（单次执行 3-4 秒，频繁拉起不可接受）。
var identityCache struct {
	mu    sync.Mutex
	ident *deviceIdentity
	at    time.Time
}

const identityTTL = 10 * time.Minute

// runtimeInfoExe 按优先级查找官方 runtime-info.exe：
// 1) QODER_UMID_EXE 环境变量；2) %LOCALAPPDATA%\Programs\Qoder*\resources\umid\。
func runtimeInfoExe() string {
	if p := os.Getenv("QODER_UMID_EXE"); p != "" {
		if fileExists(p) {
			return p
		}
		return ""
	}
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return ""
	}
	// 目录形如 Programs\Qoder\...、Programs\Qoder CN\...；versions 子目录层级不定，用 Walk。
	hits, _ := filepath.Glob(filepath.Join(local, "Programs", "Qoder*", "resources", "umid", "runtime-info.exe"))
	if len(hits) > 0 {
		return hits[0]
	}
	// 深一层：.qoder-versions\<ver>\resources\umid\。
	pattern := filepath.Join(local, "Programs", "Qoder*", ".qoder-versions", "*", "resources", "umid", "runtime-info.exe")
	hits, _ = filepath.Glob(pattern)
	if len(hits) > 0 {
		return hits[0]
	}
	return ""
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// loadDeviceIdentity 执行官方 runtime-info（带缓存）。失败返回 nil（调用方降级）。
// 关键约束：env 码必须按区域（Intl=3 / CN=0），给错码派生另一套身份，
// 上游会静默不下发每日活动；cwd 必须是 exe 所在目录（依赖同目录 sgsdk.dll）。
func loadDeviceIdentity(envCode string) *deviceIdentity {
	identityCache.mu.Lock()
	defer identityCache.mu.Unlock()
	if identityCache.ident != nil && time.Since(identityCache.at) < identityTTL {
		return identityCache.ident
	}
	exe := runtimeInfoExe()
	if exe == "" {
		return nil
	}
	ident := runRuntimeInfo(exe, envCode)
	if ident != nil {
		identityCache.ident = ident
		identityCache.at = time.Now()
	}
	return ident
}

// runRuntimeInfo 执行一次 runtime-info（不读缓存）。
func runRuntimeInfo(exe, envCode string) *deviceIdentity {
	cmd := exeCmd(exe, envCode)
	cmd.Dir = filepath.Dir(exe)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = nil
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil
	}
	if err := cmd.Start(); err != nil {
		return nil
	}
	// 官方契约：win32/darwin 下经 stdin 喂 {"account":"<uid>"}\n（此处机器级身份，account 传空对象）。
	_, _ = stdin.Write([]byte(`{"account":""}` + "\n"))
	_ = stdin.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(40 * time.Second):
		_ = cmd.Process.Kill()
		return nil
	}
	var out deviceIdentity
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		return nil
	}
	if out.MachineToken == "" && out.MachineCode == "" {
		return nil
	}
	return &out
}
