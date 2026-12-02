package workbuddy

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
)

// GatewayOverview 透传 wb2api 的 /panel/api/overview 原始 JSON。
// 与 ListAccounts 不同，这里不做 realm 过滤、不做字段裁剪：面板「网关」视图
// 需要看到整个池（含 global 账号与调度状态），由前端决定展示什么。
func (p *Provider) GatewayOverview(ctx context.Context) (json.RawMessage, error) {
	return p.raw(ctx, "/panel/api/overview")
}

// RequestLogs 透传 /panel/api/request_logs。limit 由调用方给出（wb2api 侧上限 1000）。
func (p *Provider) RequestLogs(ctx context.Context, limit int) (json.RawMessage, error) {
	path := "/panel/api/request_logs"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	return p.raw(ctx, path)
}

// Usage 透传 /panel/api/usage。hours<=0 表示全部历史（wb2api 语义 hours=0），
// >0 为滚动窗口小时数（wb2api 侧上限 1440）。
func (p *Provider) Usage(ctx context.Context, hours int) (json.RawMessage, error) {
	return p.raw(ctx, "/panel/api/usage?hours="+strconv.Itoa(hours))
}

// raw 发 GET 并把响应体原样返回。Unmarshal 到 json.RawMessage 等于字节级拷贝，
// 复用 do() 的鉴权 / 超时 / 状态码处理，hub 侧不复制 wb2api 的字段契约。
func (p *Provider) raw(ctx context.Context, path string) (json.RawMessage, error) {
	var buf json.RawMessage
	if err := p.do(ctx, http.MethodGet, path, nil, &buf); err != nil {
		return nil, err
	}
	return buf, nil
}
