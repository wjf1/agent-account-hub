//go:build windows

package doubao

import (
	"bytes"
	"database/sql"
	"encoding/base64"

	"encoding/json"
	"errors"
	"fmt"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// sessionCookieNames 是判定登录态 / 续期所需的 Cookie 字段。
var sessionCookieNames = map[string]bool{
	"sessionid": true, "sessionid_ss": true, "sid_guard": true,
	"sid_tt": true, "uid_tt": true,
}

// crypt32 / DPAPI：解 Chromium os_crypt 的密钥。
var (
	crypt32                = syscall.NewLazyDLL("crypt32.dll")
	procCryptUnprotectData = crypt32.NewProc("CryptUnprotectData")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

// dpapiUnprotect 调 CryptUnprotectData（CurrentUser 作用域，无附加熵）。
func dpapiUnprotect(blob []byte) ([]byte, error) {
	if len(blob) == 0 {
		return nil, errors.New("doubao: DPAPI 输入为空")
	}
	in := dataBlob{cbData: uint32(len(blob)), pbData: &blob[0]}
	var out dataBlob
	r, _, err := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, fmt.Errorf("doubao: CryptUnprotectData 失败: %v", err)
	}
	defer localFree(out.pbData)
	return unsafeSlice(out.pbData, out.cbData), nil
}

func localFree(p *byte) {
	if p != nil {
		kernel32Free(p)
	}
}

// unsafeSlice 从 WinAPI 返回的指针 + 长度构造字节切片（复制后释放）。
func unsafeSlice(p *byte, n uint32) []byte {
	if p == nil || n == 0 {
		return nil
	}
	out := make([]byte, n)
	copy(out, unsafeBytes(p, n))
	return out
}

// importLocal 从本机候选 Cookie 库自动发现豆包登录态。
// 被运行中的程序独占锁定的库归入提示信息（Windows 无法绕过共享检查）。
func importLocal() *ImportResult {
	var accounts []string
	var locked []string
	for _, st := range cookieStores() {
		cookie, err := readSessionCookie(st)
		if err != nil {
			if strings.Contains(err.Error(), "being used by another process") {
				locked = append(locked, shortStore(st.db))
			}
			continue
		}
		if cookie != "" {
			accounts = append(accounts, cookie)
		}
	}
	res := &ImportResult{Cookies: accounts}
	switch {
	case len(accounts) > 0:
		res.Message = fmt.Sprintf("发现 %d 个豆包登录态", len(accounts))
	case len(locked) > 0:
		res.Message = "候选库被运行中的程序锁定（" + strings.Join(locked, "、") +
			"）。推荐：在 Edge 浏览器打开 www.doubao.com 登录豆包后回来点「从本机自动导入」" +
			"（Edge 未运行时其 Cookie 库可自由读取）；或关闭列出的程序后重试。"
	default:
		res.Message = "本机候选 Cookie 库（豆包客户端 / Chrome / Edge / Brave）中没有豆包登录态；"
	}
	return res
}

// shortStore 从库路径提取可读名（豆包/Chrome/Edge/Brave + Profile）。
func shortStore(db string) string {
	d := filepath.Dir(filepath.Dir(db)) // .../Default/Network
	prof := filepath.Base(d)
	app := "?"
	up := strings.ToLower(db)
	switch {
	case strings.Contains(up, "doubao"):
		app = "豆包客户端"
	case strings.Contains(up, "chrome"):
		app = "Chrome"
	case strings.Contains(up, "edge"):
		app = "Edge"
	case strings.Contains(up, "brave"):
		app = "Brave"
	}
	return app + "(" + prof + ")"
}

// readSessionCookie 从单个库读取豆包 sessionid 集合，拼成 Cookie 串。
func readSessionCookie(st cookieStore) (string, error) {
	key, err := osCryptKey(st.localState)
	if err != nil {
		return "", err
	}
	dbPath, cleanup, err := copyToTemp(st.db)
	if err != nil {
		return "", err
	}
	defer cleanup()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return "", err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT name, value, hex(encrypted_value) FROM cookies WHERE host_key LIKE '%doubao.com'`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var name, value, evHex string
		if err := rows.Scan(&name, &value, &evHex); err != nil {
			continue
		}
		if !sessionCookieNames[name] {
			continue
		}
		plain := value
		if plain == "" && evHex != "" {
			enc, hexErr := fromHex(evHex)
			if hexErr != nil {
				continue
			}
			p, decErr := decryptCookieValue(enc, key)
			if decErr != nil {
				continue // v20 App-Bound 等不可解的条目直接跳过
			}
			plain = p
		}
		if plain != "" && got[name] == "" {
			got[name] = plain
		}
	}
	if got["sessionid"] == "" && got["sessionid_ss"] == "" {
		return "", nil
	}
	parts := make([]string, 0, len(got))
	for k, v := range got {
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, "; "), nil
}

// osCryptKey 从 Local State 解出 32 字节 AES 密钥。
func osCryptKey(localStatePath string) ([]byte, error) {
	b, err := os.ReadFile(localStatePath)
	if err != nil {
		return nil, fmt.Errorf("doubao: 读 Local State: %w", err)
	}
	var ls struct {
		OSCrypt struct {
			EncryptedKey string `json:"encrypted_key"`
		} `json:"os_crypt"`
	}
	if err := json.Unmarshal(b, &ls); err != nil || ls.OSCrypt.EncryptedKey == "" {
		// 兜底：粗糙字符串抓取（部分客户端的 Local State 结构有偏差）。
		return keyFromRaw(b)
	}
	raw, err := base64.StdEncoding.DecodeString(ls.OSCrypt.EncryptedKey)
	if err != nil {
		return nil, err
	}
	return dpapiKey(raw)
}

// keyFromRaw 在字节流里抓 encrypted_key 值再走 base64+DPAPI。
func keyFromRaw(b []byte) ([]byte, error) {
	marker := `"encrypted_key":"`
	i := bytes.Index(b, []byte(marker))
	if i < 0 {
		return nil, errors.New("doubao: Local State 无 encrypted_key")
	}
	rest := b[i+len(marker):]
	j := bytes.IndexByte(rest, '"')
	if j < 0 {
		return nil, errors.New("doubao: encrypted_key 截断")
	}
	raw, err := base64.StdEncoding.DecodeString(string(rest[:j]))
	if err != nil {
		return nil, err
	}
	return dpapiKey(raw)
}

// dpapiKey 校验 DPAPI 前缀并解出 32 字节密钥。
func dpapiKey(raw []byte) ([]byte, error) {
	if len(raw) < 5 || !bytes.Equal(raw[:5], []byte("DPAPI")) {
		return nil, errors.New("doubao: encrypted_key 无 DPAPI 前缀")
	}
	key, err := dpapiUnprotect(raw[5:])
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("doubao: 解出的密钥长度 %d 非 32", len(key))
	}
	return key, nil
}

// decryptCookieValue 解 Chromium os_crypt v10：`v10` + iv(12) + AES-256-GCM(ct‖tag16)。
// v20（App-Bound）直接不支持——返回明确错误由调用方跳过。
func decryptCookieValue(enc, key []byte) (string, error) {
	if len(enc) < 3 || !bytes.Equal(enc[:3], []byte("v10")) {
		return "", errors.New("doubao: 非 v10 加密条目（可能 v20 App-Bound）")
	}
	plain, err := gcmDecryptIV12(key, enc[3:])
	if err != nil {
		return "", err
	}
	return stripHostHash(plain), nil
}

// stripHostHash 剥离 SQLite meta.version>=24 时明文前的 32 字节 host 哈希。
// 策略：剥掉前 32 字节后若整个剩余部分可打印则采用，否则按无前缀处理。
func stripHostHash(plain []byte) string {
	if len(plain) > 32 {
		rest := plain[32:]
		if printable(rest) {
			return string(rest)
		}
	}
	if printable(plain) {
		return string(plain)
	}
	return ""
}

func printable(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

// copyToTemp 把被客户端锁住的库拷到临时文件，返回 (路径, 清理函数, 错误)。
func copyToTemp(src string) (string, func(), error) {
	b, err := os.ReadFile(src)
	if err != nil {
		return "", nil, fmt.Errorf("doubao: 读 Cookies 库（客户端可能占用）: %w", err)
	}
	tmp, err := os.CreateTemp("", "aah-cookies-*.db")
	if err != nil {
		return "", nil, err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return "", nil, err
	}
	if err := tmp.Close(); err != nil {
		return "", nil, err
	}
	// WAL/SHM 伴生文件一并尝试拷贝（未 checkpoint 的最新数据在里面）。
	for _, ext := range []string{"-wal", "-shm"} {
		if sb, err := os.ReadFile(src + ext); err == nil {
			_ = os.WriteFile(tmp.Name()+ext, sb, 0o600)
		}
	}
	cleanup := func() {
		_ = os.Remove(tmp.Name())
		_ = os.Remove(tmp.Name() + "-wal")
		_ = os.Remove(tmp.Name() + "-shm")
	}
	return tmp.Name(), cleanup, nil
}

// fromHex 解 SQLite hex() 输出。
func fromHex(s string) ([]byte, error) {
	if len(s)%2 != 0 {
		return nil, errors.New("doubao: hex 长度异常")
	}
	out := make([]byte, len(s)/2)
	for i := 0; i < len(out); i++ {
		hi, lo := hexNibble(s[i*2]), hexNibble(s[i*2+1])
		if hi < 0 || lo < 0 {
			return nil, errors.New("doubao: hex 字符非法")
		}
		out[i] = byte(hi<<4 | lo)
	}
	return out, nil
}

func hexNibble(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}
