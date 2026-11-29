package doubao

import (
	"io"
	"net/http"
	"strings"
	"time"
)

// sharedClient 共享连接池。
var sharedClient = &http.Client{Timeout: 20 * time.Second}

// ImportResult 是本机导入的 structured 结果。
type ImportResult struct {
	Cookies []string // 发现的 Cookie 串（可能多个账号）
	Message string   // 人类可读状态（含锁定提示）
}

// credentialView 是一次任务执行期间的 Cookie 运行视图：
// cookie 为当前值，cookieNew 由保活回写（Run 落到 Secret）。
type credentialView struct {
	cookie    string
	cookieNew string
}

// drain 读掉并丢弃响应体（连接复用）。
func drain(resp *http.Response) {
	if resp != nil && resp.Body != nil {
		_, _ = io.Copy(io.Discard, resp.Body)
	}
}

// mergeSetCookies 把响应 Set-Cookie 合并进原 Cookie 串，返回新串。
// 只接受 sessionid / sessionid_ss / sid_guard / sid_tt / uid_tt 这些滑动续期字段，
// 其它一概忽略，避免把整站跟踪 Cookie 全部拉进凭据。
func mergeSetCookies(orig string, cookies []*http.Cookie) string {
	if len(cookies) == 0 {
		return orig
	}
	keep := map[string]bool{
		"sessionid": true, "sessionid_ss": true,
		"sid_guard": true, "sid_tt": true, "uid_tt": true,
	}
	m := parseCookie(orig)
	changed := false
	for _, c := range cookies {
		if keep[c.Name] && c.Value != "" && m[c.Name] != c.Value {
			m[c.Name] = c.Value
			changed = true
		}
	}
	if !changed {
		return orig
	}
	parts := make([]string, 0, len(m))
	for k, v := range m {
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, "; ")
}

var _ = time.Now
