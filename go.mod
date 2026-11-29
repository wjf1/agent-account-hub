module github.com/wjf1/agent-account-hub

go 1.27.0

// 工具链钉在含标准库安全补丁的最低版本（govulncheck 2026-11-29：1.27.0 存在
// GO-2026-66xx 系列 net/http 修复于 1.27.2+，GO-2026-6809 crypto/x509 修复于 1.27.3，
// GO-2026-6859 net/http 修复于 1.27.4）。
toolchain go1.27.4
