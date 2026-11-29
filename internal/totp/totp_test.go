package totp

import (
	"encoding/base32"
	"testing"
	"time"
)

// TestRFC6238Vectors 用 RFC 6238 附录 B 的官方测试向量验证算法合规性。
// secret 用 RFC 6238 附录 B 的三档 ASCII 串动态 base32 编码（避免手抄长度出错）。
func TestRFC6238Vectors(t *testing.T) {
	enc := base32.StdEncoding.WithPadding(base32.NoPadding)
	sec1 := enc.EncodeToString([]byte("12345678901234567890"))
	sec256 := enc.EncodeToString([]byte("12345678901234567890123456789012"))
	sec512 := enc.EncodeToString([]byte("1234567890123456789012345678901234567890123456789012345678901234"))

	cases := []struct {
		name   string
		secret string
		algo   Algo
		unix   int64
		want8  string // RFC 向量是 8 位
	}{
		{"SHA1 T59", sec1, SHA1, 59, "94287082"},
		{"SHA1 T1111111109", sec1, SHA1, 1111111109, "07081804"},
		{"SHA1 T1111111111", sec1, SHA1, 1111111111, "14050471"},
		{"SHA1 T1234567890", sec1, SHA1, 1234567890, "89005924"},
		{"SHA1 T2000000000", sec1, SHA1, 2000000000, "69279037"},
		{"SHA1 T20000000000", sec1, SHA1, 20000000000, "65353130"},
		{"SHA256 T59", sec256, SHA256, 59, "46119246"},
		{"SHA256 T1111111109", sec256, SHA256, 1111111109, "68084774"},
		{"SHA256 T1111111111", sec256, SHA256, 1111111111, "67062674"},
		{"SHA256 T1234567890", sec256, SHA256, 1234567890, "91819424"},
		{"SHA256 T2000000000", sec256, SHA256, 2000000000, "90698825"},
		{"SHA256 T20000000000", sec256, SHA256, 20000000000, "77737706"},
		{"SHA512 T59", sec512, SHA512, 59, "90693936"},
		{"SHA512 T1111111109", sec512, SHA512, 1111111109, "25091201"},
		{"SHA512 T1111111111", sec512, SHA512, 1111111111, "99943326"},
		{"SHA512 T1234567890", sec512, SHA512, 1234567890, "93441116"},
		{"SHA512 T2000000000", sec512, SHA512, 2000000000, "38618901"},
		{"SHA512 T20000000000", sec512, SHA512, 20000000000, "47863826"},
	}
	for _, c := range cases {
		p := Params{Digits: 8, Period: 30 * time.Second, Algo: c.algo}
		got, err := GenerateAt(c.secret, c.unix, p)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got != c.want8 {
			t.Errorf("%s: 应为 %s，得 %s", c.name, c.want8, got)
		}
	}
}

func TestDefault6Digits(t *testing.T) {
	// 默认参数（6 位/30s/SHA1）：RFC 向量截断到 6 位也应稳定（非空、6 位）。
	got, err := Generate("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", time.Unix(59, 0), Default())
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(got) != 6 {
		t.Errorf("默认应 6 位，得 %q", got)
	}
	// 已知截断：8 位 94287082 → 6 位取后 6 位。
	if got != "287082" {
		t.Errorf("6 位截断应为 287082，得 %s", got)
	}
}

func TestDecodeSecretTolerant(t *testing.T) {
	// 小写 / 空格 / 连字符都应兼容（用户从 App 里抄出来的常见形态）。
	a, err1 := decodeSecret("gezd gnbv gy3t qojq gezd gnbv gy3t qojq")
	b, err2 := decodeSecret("GEZD-GNBV-GY3T-QOJQ-GEZD-GNBV-GY3T-QOJQ")
	if err1 != nil || err2 != nil {
		t.Fatalf("解码失败: %v / %v", err1, err2)
	}
	if string(a) != "12345678901234567890" || string(b) != string(a) {
		t.Errorf("解码结果不一致")
	}
	if _, err := decodeSecret("!!!"); err == nil {
		t.Error("非法 Base32 应报错")
	}
}
