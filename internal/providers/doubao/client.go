package doubao

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/wjf1/agent-account-hub/internal/core"
)

// httpClient 是豆包 web 接口的 HTTP 客户端（base 可注入 httptest）。
type httpClient struct {
	base string
	hc   *http.Client
	// noRedirect 仅保活探针使用：30x 一律不跟随（跟随会把探活变成页面下载）。
	noRedirect bool
}

func (c *httpClient) do(ctx context.Context, method, path string, cookie string, body any, out any) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("User-Agent", uaDesktop)
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Referer", c.base+"/pc/agent-explore")
		req.Header.Set("Origin", c.base)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, raw, fmt.Errorf("doubao: 解析响应失败: %w", err)
		}
	}
	return resp.StatusCode, raw, nil
}

// parseCookie 解析 "a=1; b=2" 形态的 Cookie 串（空值键忽略）。
func parseCookie(raw string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(raw, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) == 2 && kv[0] != "" && kv[1] != "" {
			out[kv[0]] = kv[1]
		}
	}
	return out
}

// envelope 是豆包 web 接口的统一外壳。
type envelope struct {
	Code any    `json:"code"` // 数字或字符串都可能出现；缺失视为成功
	Msg  string `json:"msg"`
}

// codeOf 取业务码：缺失或 0 视为成功（返回空串）。
func codeOf(e *envelope) string {
	switch v := e.Code.(type) {
	case nil:
		return ""
	case float64:
		if v == 0 {
			return ""
		}
		return fmt.Sprintf("%d", int64(v))
	case string:
		return v
	default:
		return fmt.Sprintf("%v", v)
	}
}

// classify 把业务码 / HTTP 状态映射成七态结果。
func classify(kind core.TaskKind, httpCode int, bizCode, msg string) *core.TaskResult {
	raw := fmt.Sprintf("http=%d biz=%s", httpCode, bizCode)
	switch {
	case httpCode == http.StatusUnauthorized || bizCode == codeLoginInvalid:
		return mk(kind, core.StatusSessionDead, "登录态失效，请重新抓取 Cookie", raw)
	case httpCode == http.StatusTooManyRequests:
		return mk(kind, core.StatusRateLimited, "平台限流，稍后自动重试", raw)
	case bizCode == codeNoActivity:
		// 工作版/企业号无可领活动，或纯 HTTP 缺设备签名——不算故障，不重试。
		return mk(kind, core.StatusBlocked, "该账号无可参与的签到活动（工作版或需客户端签名）", raw)
	case bizCode != "":
		return mk(kind, core.StatusUnknown, "未知业务码: "+bizCode+"（"+msg+"）", raw)
	default:
		return mk(kind, core.StatusUnknown, fmt.Sprintf("HTTP %d: %s", httpCode, msg), raw)
	}
}

func mk(kind core.TaskKind, st core.Status, msg, raw string) *core.TaskResult {
	return &core.TaskResult{Kind: kind, Status: st, Message: msg, RawCode: raw, At: time.Now()}
}
