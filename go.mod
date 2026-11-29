module github.com/wjf1/agent-account-hub

go 1.27.0

// 工具链钉在含标准库安全补丁的最低版本（govulncheck 2026-11-29：1.27.0 存在
// GO-2026-66xx 系列 net/http 修复于 1.27.2+，GO-2026-6809 crypto/x509 修复于 1.27.3，
// GO-2026-6859 net/http 修复于 1.27.4）。
toolchain go1.27.4

require (
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/sys v0.49.0 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
	modernc.org/sqlite v1.63.0 // indirect
)
