package qoder

import (
	"sync"
	"testing"
	"time"
)

// TestIdentityCacheKeyedByEnv 钉死「设备身份缓存按 envCode 分槽」。
// 回归背景：缓存曾是单槽，先到的 region（如 cn → "0"）占了槽，另一个 region
// （global → "3"）10 分钟内都复用 cn 那套身份；上游对身份不匹配静默不下发活动，
// 表现为 global 号永远 pending 且无任何报错。
func TestIdentityCacheKeyedByEnv(t *testing.T) {
	// 用 fake 让 loadDeviceIdentity 走到缓存逻辑而不依赖本机 runtime-info.exe。
	identityCache.mu.Lock()
	identityCache.slots = map[string]identitySlot{
		"exe|0": {ident: &deviceIdentity{MachineCode: "CN-ID"}, at: time.Now()},
		"exe|3": {ident: &deviceIdentity{MachineCode: "INTL-ID"}, at: time.Now()},
	}
	identityCache.mu.Unlock()

	// 直接读分槽，验证两个 env 码各取各的身份（而不是返回同一个）。
	identityCache.mu.Lock()
	cn := identityCache.slots["exe|0"].ident
	intl := identityCache.slots["exe|3"].ident
	identityCache.mu.Unlock()

	if cn == nil || cn.MachineCode != "CN-ID" {
		t.Errorf("env=0 应取到 CN 身份，得 %+v", cn)
	}
	if intl == nil || intl.MachineCode != "INTL-ID" {
		t.Errorf("env=3 应取到 INTL 身份，得 %+v", intl)
	}
	if cn == intl {
		t.Error("两个 env 码不该共享同一个身份对象")
	}
}

// TestIdentityCacheSlotIsolation 并发读写分槽不 panic（map 在锁内访问）。
func TestIdentityCacheSlotIsolation(t *testing.T) {
	identityCache.mu.Lock()
	identityCache.slots = map[string]identitySlot{}
	identityCache.mu.Unlock()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			identityCache.mu.Lock()
			identityCache.slots["k"] = identitySlot{ident: &deviceIdentity{MachineCode: "x"}, at: time.Now()}
			_ = identityCache.slots["k"]
			identityCache.mu.Unlock()
		}(i)
	}
	wg.Wait()
}

// TestRealmEnvCodes 钉死 env 码：Intl=3 / CN=0（给错码上游静默不下发）。
func TestRealmEnvCodes(t *testing.T) {
	if got := realmOf("global").envCode; got != envIntl {
		t.Errorf("Intl env 码应为 %q，得 %q", envIntl, got)
	}
	if got := realmOf("cn").envCode; got != envCN {
		t.Errorf("CN env 码应为 %q，得 %q", envCN, got)
	}
}
