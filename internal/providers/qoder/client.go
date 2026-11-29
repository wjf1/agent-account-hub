package qoder

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// client 是 Qoder openapi 的 HTTP 客户端。
// baseURL 可注入以便 httptest；生产按 realm 取 realmCfg(r).base。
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

// campaignHeaders 构造活动平台请求头。
// CN 最小头：Accept / UA:Qoder / Bearer / cosy-clienttype:10 / cosy-version:0.4.8。
//   - 缺 UA 或 cosy 头会返回 200 + 空活动列表（不报错）；
//   - CN 发全套 cosy-machine* 派生头反而被过滤。
//
// Intl 完整头：额外带设备身份六头；身份必须来自官方 runtime-info 真指纹，
// 拿不到时降级为只发 os + hostname（qoder2api-hub 的回退策略），
// 绝不伪造 machinetoken/machinecode。
func campaignHeaders(token string, rc realmCfg, ident *deviceIdentity) http.Header {
	h := http.Header{}
	h.Set("Accept", "application/json")
	h.Set("User-Agent", uaCampaign)
	h.Set("Authorization", "Bearer "+token)
	h.Set("cosy-clienttype", clientType)
	h.Set("cosy-version", cosyVersion)
	if !rc.fullDevice {
		return h
	}
	// Intl：os + hostname 无条件携带（降级形态），身份三件只在有真指纹时补。
	h.Set("cosy-machineos", machineOS())
	h.Set("cosy-machinehostname", machineHostname())
	if ident != nil {
		h.Set("cosy-machineid", deriveMachineID(ident.MachineCode))
		h.Set("cosy-machinetoken", ident.MachineToken)
		h.Set("cosy-machinetype", ident.MachineType)
		h.Set("cosy-machinecode", ident.MachineCode)
	}
	return h
}

// machineOS 与 machineHostname 在本机稳定派生（非账号派生）。
func machineOS() string {
	return "x86_64_win32"
}

func machineHostname() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		return "DESKTOP-LOCAL"
	}
	return host
}

// deriveMachineID 从真实 machineCode 派生 UUID 形态的 machineid 头。
// 仅做格式包装（真实值来自官方 runtime-info），不是凭空伪造。
func deriveMachineID(machineCode string) string {
	if machineCode == "" {
		return ""
	}
	h := sha256Hex(machineCode)[:32]
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// sha256Hex 十六进制摘要。
func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hexEncode(sum[:])
}

// businessHeaders 构造 openapi 业务头（quota / userinfo / refresh），UA 按 realm。
func businessHeaders(token, ua string) http.Header {
	h := http.Header{}
	h.Set("Accept", "application/json")
	h.Set("User-Agent", ua)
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
