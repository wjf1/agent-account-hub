//go:build windows

package doubao

import (
	"crypto/aes"
	"crypto/cipher"
	"fmt"
	"syscall"
	"unsafe"
)

// kernel32 用于 LocalFree 释放 CryptUnprotectData 输出缓冲。
var kernel32 = syscall.NewLazyDLL("kernel32.dll")

// unsafeBytes 从 WinAPI 指针构造只读视图。
func unsafeBytes(p *byte, n uint32) []byte {
	if p == nil || n == 0 {
		return nil
	}
	return unsafe.Slice(p, n)
}

// kernel32Free 释放 WinAPI 分配的缓冲。
func kernel32Free(p *byte) {
	h := kernel32.NewProc("LocalFree")
	_, _, _ = h.Call(uintptr(unsafe.Pointer(p)))
}

// gcmDecryptIV12 用 AES-256-GCM 解 `iv(12)‖ct‖tag(16)`（Chromium os_crypt 布局）。
func gcmDecryptIV12(key, body []byte) ([]byte, error) {
	if len(body) < 12+16 {
		return nil, fmt.Errorf("doubao: 密文体长度 %d 不足", len(body))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, 12)
	if err != nil {
		return nil, err
	}
	iv, ct := body[:12], body[12:]
	plain, err := gcm.Open(nil, iv, ct, nil)
	if err != nil {
		return nil, fmt.Errorf("doubao: GCM 解密失败: %w", err)
	}
	return plain, nil
}
