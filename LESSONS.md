# LESSONS.md — agent-account-hub

> 本文件记录**真实踩过的坑**，每条三段式：**加粗规则** + 为什么（证据）+ `Seen N×`（重复发现次数）。
> 规则被 3 天以上重复发现、或已变成稳定约束的，晋升进 `docs/code-standards.md`，这里只留索引。
> 格式参照 yetone/magpie 的 `LESSONS.md`（"Fix the class, not the sample"）。
>
> `<!-- reviewed-through: 工作区未提交 -->`

## 复现报告者的精确场景再宣布修复

**前端"数据到了但不显示"必须用网络面板 + 页面内实际加载的源码定位，不能靠 curl 直打接口通过就宣布修好。**
`api()` 封装返回的是 `{status, json}` 而不是 json 本身；网关卡片首版 `Promise.all` 里 usage / logs 两路漏了 `.then(r => r.json)`，三路 fetch 全部 200、curl 直打正常，但 DOM 永远显示 `–`。真实点击「刷新」后 DOM 仍是 `–`，与 curl 结果矛盾——相信真实结果，读页面内 `/app.js` 源码才发现。**自动化断言全绿 + 真实点击不对 = 相信真实点击。**
`Seen 2×`（2026-12-01 网关卡片；更早 workbuddy2api-panel 1.13.1~1.13.3 的 `expList` id 重名事故同构）→ 已晋升 code-standards「前端」。

## 视口外元素的遮挡断言

**`document.elementsFromPoint` 对视口外元素返回空数组，取 `stack[0].contains` 直接崩。**
遮挡断言前必须 `el.scrollIntoView({block:'center'})`，否则 `top` 是 `undefined`。
`Seen 1×`（2026-12-01 网关卡片走查，断言脚本当场崩）。

## 外部字段的量纲别靠猜

**展示透传字段前，先从对端源码确认量纲（0-1 还是 0-100、毫秒还是秒），不要看数字"像"什么就乘。**
网关卡片的缓存命中率按 `r.cache_hit_rate * 100` 写，而 wb2api 的 `usage.Agg` 计算是
`float64(CacheHitTokens) / float64(total) * 100`——已经是百分数。用真实数据跑渲染才发现
91.41 会显示成 `9141%`；单元测试里造 `0.914` 的假数据永远发现不了。
`Seen 1×`（2026-12-02 网关聚合表）。规则：透传字段第一次展示时，去读对端的赋值处，不要从字段名推断。

## Bash 内联脚本吃内容

**禁止在 bash 内联脚本（`node -e`、`sed -i` 等）里写反引号、`$()`、`'f'` 字面量。**
双引号串里的反引号会被 bash 当命令替换执行、`$()` 被当参数展开——内容被**静默**吃空，不报错。
本仓库已因此损坏过 `app.js`、`server.go`、`config.go`、`CHANGELOG.md`、提交信息共 5 处，其中几处当场没发现。
规则：内容含上述字符的补丁一律写成 `scripts/*.cjs` 文件再 `node` 执行，用完删除；含反引号的 commit message 先写进文件再 `git commit -F`。改完必须 `node --check` / `go build` / 读回文件确认内容完整。
`Seen 5×`（跨多个文件，最高频）→ 已晋升 code-standards「工具链」。

## 手动任务不能用请求 context

**调度器外的手动触发任务（面板按钮 / API）必须用独立生命周期的 context，不能透传 HTTP 请求的 `r.Context()`。**
qoder 的 refresh token 是一次性消费的：请求中途客户端断开 → context 取消 → 上游调用被取消 → RT 已被消费但没写回 → 凭据烧掉。
同理 `Hub.StartBatch` 严禁接收 `r.Context()`（批量队列 3s 间隔跑几分钟，连接早断了）。
`Seen 2×`（2026-11-29 两处独立修复：`runTask` handler 与 `StartBatch`）。

## 共享 map 的原地改写

**Provider 收到的凭据必须是深拷贝，不能原地改写共享的 `Secret` map。**
豆包保活回写 Set-Cookie 时原地改 map，与落盘序列化并发 → 运行时 fatal（Go 的 concurrent map writes 不可恢复）。
`RunTask` 现在统一 `maps.Clone(Secret)`，尾部 diff 检测修改后显式落盘。
`Seen 1×`（2026-11-29）→ 已晋升 code-standards「存储」。

## 空 host 等价绑定所有接口

**`listen: ":7870"`（空 host）必须按非回环处理，否则全网卡免鉴权。**
`net.SplitHostPort(":7870")` 的 host 是空串，`== "127.0.0.1"` 判断不命中，`loopOnly` 为 false——但实际绑定了 0.0.0.0。
`Seen 1×`（2026-11-29，v0.2.2 修复）。

## 定时器与"每分钟"的单位陷阱

**`balance_interval_min=0` 的语义是"禁用"，不是"每 0 分钟"。**
早期实现把 0 当间隔 0 → 每分钟刷一次 → 每天 N×1440 次上游请求（请求放大 + 风控风险）。
`Seen 1×`（2026-11-29，v0.2.2 修复）。规则：任何以 0 为"关闭"语义的间隔字段，解析处必须有显式判断。

## 官方测试向量要从原文整体复制

**RFC 附录的测试向量不要手抄。**
RFC 6238 附录 B 手抄漏了 `T=1111111109` 行导致向量错位——实现无错，对照原文校正后 18 条全过。
`Seen 1×`（2026-11-29，TOTP）。

## 配置打码与回填的职责分离

**GET 配置的打码值和 POST 回填的旧值必须是两套职责，GET 不能污染运行时指针。**
v0.2.2 修了一组相关 bug：≤8 字符密钥掩码无标记；保存把真实密码冲掉；GET 通过共享指针污染运行时 SMTP 密码；新密码被误判为掩码回填旧值。
`Seen 1×`（2026-11-29）。规则：配置视图与运行时对象之间必须深拷贝（`Email.Clone`）。

## 并发刷新同一个 refresh token

**同一个账号的 refresh token 刷新权只能有一个进程持有，跨进程用文件锁。**
hub 与 CLI 工具（`cmd/addqoder`）并发时 `accounts.json` flush 窗口竞态；WorkBuddy 侧则靠"代理模式不持凭据"从架构上杜绝（刷新权归 wb2api 单方）。
`Seen 2×`（2026-11-29 文件锁；WorkBuddy 代理模式设计时）→ 已晋升 code-standards「存储」。

## 文件锁的陈旧锁清理

**文件锁必须有过期时间，否则进程被 kill -9 后永久死锁。**
`store/lock.go`：陈旧锁 5 分钟自动清理。
`Seen 1×`（2026-11-29）。

---

## 已晋升到 code-standards 的（索引）

- 前端：`api()` 封装返回 `{status, json}`；真实点击优先于脚本断言 → `docs/code-standards.md` §前端
- 工具链：bash 内联脚本禁反引号 / `$()` → `docs/code-standards.md` §工具链
- 存储：凭据深拷贝、原子写、跨进程锁 → `docs/code-standards.md` §存储
