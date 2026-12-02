# 代码标准 — agent-account-hub

> 表格形式：**规则 | 评审者看什么**。从 `LESSONS.md` 晋升来的稳定约束都放这里。
> AGENTS.md 只引用本文件，不重复内容。

## Go

| 规则 | 评审者看什么 |
|---|---|
| `gofmt -l .` 必须为空 | CI 门禁；任何未格式化的 `diff` |
| 导出符号必须有 doc comment，注释写「为什么」不写「做什么」 | 函数签名上方是否有 `// Xxx ...`；注释是否在解释动机而非复述代码 |
| 错误不泄漏平台细节 | Provider 必须把平台返回码映射到 `core.Status`；grep `scheduler/` 与 `panel/` 里是否出现平台状态码字面量 |
| 单次写入文件 ≤ ~200 行 | 新文件行数；超了按职责拆分（长文件易被截断损坏） |
| 定时 / 间隔字段以 0 表示"关闭"时，解析处必须有显式判断 | grep 配置解析里对 `*_interval_min` 等字段的零值处理 |
| 手动触发的任务用独立 context | 面板 handler 里 `RunNow` / `StartBatch` 是否透传了 `r.Context()` |

## 存储

| 规则 | 评审者看什么 |
|---|---|
| 凭据只存 `store` | 任何包不得把 `Secret` 写进日志、错误信息或 API 响应；`accountView` 不含凭据字段 |
| Provider 收到的凭据必须是深拷贝 | `RunTask` 里 `maps.Clone(Secret)`；Provider 内不得原地改写共享 map |
| 所有落盘走 `writeFileAtomic`（临时文件 + rename） | grep `os.WriteFile` 是否直接覆盖已有数据文件 |
| 跨进程写 `accounts.json` / `snapshots.json` 必须持文件锁，陈旧锁 5 分钟清理 | `store/lock.go` |
| 配置视图与运行时对象之间深拷贝 | GET 配置的打码不能污染运行时；`Email.Clone` |

## 前端

| 规则 | 评审者看什么 |
|---|---|
| 原生 JS 单文件，无依赖、无构建链 | `app.js` 里是否出现 `import` / `require` / 外链 CDN |
| `index.html` 的 `id` 全局唯一 | `TestIndexHTMLUniqueIDs` 门禁 |
| 不得有内联事件处理器 | `TestNoInlineHandlers`（CSP 会拦截） |
| `api()` 封装返回 `{status, json}` | `Promise.all` 里每一路都要 `.then(r => r.json)` |
| DOM 断言必须验证祖先链 | `closest('#容器')` / `contains()`，不能只凭 `getElementById` 的存在性 |
| 遮挡断言前 `scrollIntoView` | `elementsFromPoint` 对视口外元素返回空数组 |
| UI 交互改动交付前真实浏览器点击走查 | 脚本断言与真实点击矛盾时**相信真实点击** |
| 静态资源走内容指纹缓存 | `index.html` 始终 `no-cache`；js/css 带 `?v=` 匹配时 `immutable`，过期指纹必须回 `no-cache` |

## 工具链

| 规则 | 评审者看什么 |
|---|---|
| 禁止在 bash 内联脚本里写反引号、`$()`、`'f'` 字面量 | 含上述字符的补丁写成 `scripts/*.cjs` 再 `node` 执行；commit message 含反引号先写文件再 `-F` |
| 后台启动用绝对路径 | Bash 工具的 cwd 在命令间重置 |
| UI 走查用隔离实例 | 临时端口 7970 + 临时 `data_dir` + `sync_enabled:false`；wb2api（:7863）是生产只读不碰 |
| 前端是 `go:embed`，改完必须 `go build` 再走查 | 否则浏览器跑的是旧代码 |
| `net.SplitHostPort` 的空 host 按非回环处理 | `":7870"` 等价绑定所有接口 |
