// Package totp 实现 RFC 6238 时间型一次性密码（TOTP）生成。
// 用途：部分平台签到/登录需要动态验证码过码——在凭据里配置 TOTP secret，
// 任务执行时自动生成当前验证码注入请求（差异化支点：签到类工具普遍缺失）。
// 算法经 RFC 6238 附录 B 官方测试向量验证（含 SHA1/256/512 全算法、跨时间步）。
package totp

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"math"
	"strconv"
	"strings"
	"time"
)

// Algo 是哈希算法名。
type Algo string

// 支持的算法。
const (
	SHA1   Algo = "SHA1"
	SHA256 Algo = "SHA256"
	SHA512 Algo = "SHA512"
)

// ErrBadSecret 表示 secret 不是合法的 Base32（RFC 4648，无填充也可）。
var ErrBadSecret = errors.New("totp: secret 不是合法 Base32")

// Params 是 TOTP 参数（默认 6 位 / 30 秒 / SHA1，绝大多数平台如此）。
type Params struct {
	Digits int
	Period time.Duration
	Algo   Algo
}

// Default 返回默认参数。
func Default() Params { return Params{Digits: 6, Period: 30 * time.Second, Algo: SHA1} }

// Generate 用 secret（Base32，可含空格/大小写）在 time.Now() 生成验证码。
func Generate(secretB32 string, now time.Time, p Params) (string, error) {
	return GenerateAt(secretB32, now.Unix(), p)
}

// GenerateAt 用指定 Unix 秒生成（测试/回放用）。
func GenerateAt(secretB32 string, unix int64, p Params) (string, error) {
	key, err := decodeSecret(secretB32)
	if err != nil {
		return "", err
	}
	if p.Digits <= 0 {
		p.Digits = 6
	}
	if p.Period <= 0 {
		p.Period = 30 * time.Second
	}
	if p.Algo == "" {
		p.Algo = SHA1
	}
	h, err := hashFor(p.Algo)
	if err != nil {
		return "", err
	}
	counter := uint64(math.Floor(float64(unix) / p.Period.Seconds()))
	return hotp(key, counter, p.Digits, h)
}

// hotp 是 RFC 4226 核心：HMAC → dynamic truncation → 取模。
func hotp(key []byte, counter uint64, digits int, h func() hash.Hash) (string, error) {
	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, counter)
	mac := hmac.New(h, key)
	if _, err := mac.Write(buf); err != nil {
		return "", err
	}
	sum := mac.Sum(nil)
	// Dynamic truncation（RFC 4226 5.3）。
	offset := sum[len(sum)-1] & 0x0f
	code := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	s := strconv.Itoa(int(code))
	if len(s) > digits {
		s = s[len(s)-digits:]
	} else {
		s = fmt.Sprintf("%0*s", digits, s)
	}
	return s, nil
}

// decodeSecret 清理并解码 Base32（兼容大小写、空格、无填充）。
func decodeSecret(s string) ([]byte, error) {
	clean := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(s, " ", ""), "-", ""))
	// 补齐填充到 8 的倍数。
	if pad := len(clean) % 8; pad != 0 {
		clean += strings.Repeat("=", 8-pad)
	}
	key, err := base32.StdEncoding.DecodeString(clean)
	if err != nil || len(key) == 0 {
		return nil, ErrBadSecret
	}
	return key, nil
}

// hashFor 按算法名返回哈希构造器。
func hashFor(a Algo) (func() hash.Hash, error) {
	switch a {
	case SHA1, "":
		return sha1.New, nil
	case SHA256:
		return sha256.New, nil
	case SHA512:
		return sha512.New, nil
	default:
		return nil, fmt.Errorf("totp: 不支持的算法 %q", a)
	}
}
