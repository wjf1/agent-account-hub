package qoder

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// client 是 Qoder openapi 的 HTTP 客户端。
// baseURL 可注入以便 httptest；生产为 baseCN。
type client struct {
	base string
	hc   *http.Client
}

func newClient(base string) *client {
	if base == "" {
		base = baseCN
	}
	return &client{base: strings.TrimRight(base, "/"), hc: &http.Client{Timeout: 20 * time.Second}}
}

// campaignHeaders 构造活动平台「最小头」。
// 关键：CN 版只发这五个头；缺 UA 或 cosy 头会得到 200 + 空列表；
// 多发 cosy-machine* / X-Request-ID / Origin / Referer 反而被过滤。
func campaignHeaders(token string) http.Header {
	h := http.Header{}
	h.Set("Accept", "application/json")
	h.Set("User-Agent", uaCampaign)
	h.Set("Authorization", "Bearer "+token)
	h.Set("cosy-clienttype", clientType)
	h.Set("cosy-version", cosyVersion)
	return h
}

// businessHeaders 构造 openapi 业务头（quota / userinfo / refresh）。
func businessHeaders(token string) http.Header {
	h := http.Header{}
	h.Set("Accept", "application/json")
	h.Set("User-Agent", uaBusiness)
	if token != "" {
		h.Set("Authorization", "Bearer "+token)
	}
	return h
}

// do 发送请求并解析 JSON。code 401 交给调用方处理（可能要先 refresh 再重放）。
func (c *client) do(ctx context.Context, method, path string, header http.Header, body any, out any) (int, []byte, error) {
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
	for k, vs := range header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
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
		// 响应可能嵌在 {"data": {...}} 里：先按原样试，失败再试 data 包裹。
		if err := json.Unmarshal(raw, out); err != nil {
			var wrap struct {
				Data json.RawMessage `json:"data"`
			}
			if werr := json.Unmarshal(raw, &wrap); werr == nil && len(wrap.Data) > 0 {
				if derr := json.Unmarshal(wrap.Data, out); derr != nil {
					return resp.StatusCode, raw, fmt.Errorf("解析响应失败: %v / %v", err, derr)
				}
			} else {
				return resp.StatusCode, raw, fmt.Errorf("解析响应失败: %w", err)
			}
		}
	}
	return resp.StatusCode, raw, nil
}

// isSessionDead 判断响应体是否含会话死亡标记。
func isSessionDead(raw []byte) bool {
	s := string(raw)
	for _, m := range sessionDeadMarkers {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}

// firstString 从 map 里按候选 key 顺序取第一个非空字符串。
func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

// firstFloat 从 map 里按候选 key 顺序取第一个数值。
func firstFloat(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		switch v := m[k].(type) {
		case float64:
			return v
		case int:
			return float64(v)
		}
	}
	return 0
}
