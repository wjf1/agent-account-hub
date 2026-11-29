//go:build !windows

package doubao

import "errors"

// importLocal 非 Windows 暂不支持本机 Cookie 自动发现（Chromium 密钥链路不同）。
func importLocal() *ImportResult {
	return &ImportResult{Message: "本机自动导入仅支持 Windows，请在面板手动粘贴 Cookie"}
}
