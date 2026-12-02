# HANDOFF — 接力开发文档

> 本文档供跨会话 / 跨 Agent 接力时快速建立上下文。新会话接手本项目时**先读本文件**，再按需查阅 `README.md` 与 `CHANGELOG.md`。

## 1. 项目概况与当前状态

- **定位**：多平台 AI 编程工具**账号池网关**——统一管理 WorkBuddy / Qoder / 豆包的账号，做积分签到、余额巡检、凭据保活与任务调度。**不做推理**，推理仍走各平台自己的网关。
- **当前版本**：`0.3.0`（2026-12-02 **网关视图与工程基建版**：①**网关视图**——面板新增「网关」卡片，只读透传 wb2api 的池状态 / 用量聚合 / 最近请求，含按模型与按账号聚合表（请求/失败/Token/积分/延迟/缓存命中率）；②**静态资源内容指纹缓存**——ETag + `?v=` + immutable，根除升级后半新半旧界面；③**LESSONS.md 三段式 12 条 + docs/code-standards.md 四张表**，AGENTS.md 瘦身为索引；④**阈值告警链路钉子测试**（hub 包首个测试）。11 包全绿。详见 §4。上一版 `0.2.2`（SSOT = `internal/version` 包，面板与 API 同步显示；tag `v0.2.2`）。
- **仓库**：`https://github.com/wjf1/agent-account-hub`（**PUBLIC**，MIT，已推 main；本地 `F:\AI\agent-account-hub`）。门面五件套齐（双语 description / 10 topics / LICENSE / 双语 README 互链）。
- **运行环境**：Windows 10.0.26200，Go **1.27.4**（`go.mod` 的 `toolchain` 钉死，含标准库安全补丁）。默认监听 `127.0.0.1:7870`。
- **生产状态**：**未部署**。P0 本地冒烟通过（13 账号同步 + 余额链路 + 浏览器走查）；P1-1 Qoder CN 适配器代码与测试完成，**真实验证阻塞在需要 Qoder 账号**（PAT 最简单）。上游 wb2api（`127.0.0.1:7863`）是生产实例，不受本仓库影响。
- **提交历史**：`a104d22` P0 → `63353eb` P1-1 → `698f1e4` 真实验证 → `ee419ee`/`1b43db1` P2 → `b5d5d96`/`4e4e7aa` P1-2+P3 → `82f759e` panic 修复 → **`v0.2.0` 首个发布**。

## 2. 技术栈与运行基线

- **语言**：Go 1.27.4，零第三方依赖（纯标准库）。
- **前端**：原生 JS 单文件（`internal/panel/app.js`）+ HTML，`go:embed` 打进二进制，**无 Node 构建链**。
- **常用命令**：见 `AGENTS.md`「构建与测试命令」。核心三条：`go test ./... -count=1` / `gofmt -l .` / `go run golang.org/x/vuln/cmd/govulncheck@latest ./...`。
- **测试环境注意**：Windows 无 gcc，**不要加 `-race`**（CI Linux 可跑）。

## 3. 核心架构与文件拓扑

```
cmd/hub/              main.go（装配 + HTTP 服务 + 信号处理）、log.go（多路 slog Handler）
internal/core/        model.go：Platform / Region / TaskKind / Status 七态 / Balance / TaskResult / Window
internal/provider/    provider.go：Provider 接口（Login/Refresh/Run/Balance）+ Registry
internal/providers/
  workbuddy/          代理模式：HTTP 调 wb2api /panel/api/*，不持有 WorkBuddy 凭据；gateway.go 透传 overview/usage/request_logs
  qoder/              中国版 + 国际版原生协议：PKCE 设备授权 / PAT、campaign 签到、额度归一、真指纹设备身份
  doubao/             Cookie 协议：额度巡检、保活滑动续期、签到显式开关、本机 Cookie 导入（DPAPI）
  custom/             配置驱动的通用 HTTP 签到适配器（{{credential}} / {{totp}} 占位）
internal/scheduler/   scheduler.go（Config/状态）、loop.go（启停/主循环/dispatch）、plan.go（首轮+补拉+余额判定）、cron*.go
internal/store/       model.go / store.go（Open/flush）/ accounts.go（CRUD）/ crypto.go（AES-GCM + 原子写）/ lock.go
internal/hub/         config.go / hub.go（Runner 实现、SyncWorkBuddy、阈值告警）/ threshold_test.go
internal/panel/       server.go（鉴权/视图）、routes.go（API）、gateway.go（wb2api 透传）、embed.go、log.go、index.html、app.js
```

**数据流**：`wb2api overview → SyncWorkBuddy → store.Account` → 调度器 `onTick` → `dispatch` → `Hub.RunTask`（取 Provider → Run → RecordResult → RecordBalance → 阈值告警）→ 面板读 store。面板「网关」卡片另走 `panel/gateway.go → workbuddy.gateway.go → wb2api` 只读透传。

**单一事实来源**：
- 账号与运行态 = `data/accounts.json`（凭据 AES-GCM 密封，密钥 `data/master.key`）
- 余额快照 = `data/snapshots.json`（30 天滚动）
- 版本号 = `internal/version/version.go` 的 `Version` 常量
- 状态语义 = `core.Status` 七态，任何平台返回码必须映射到这里

**设计决策**：
- **WorkBuddy 走代理模式**而非自己调腾讯接口：凭据刷新只由 wb2api 一方负责，杜绝双进程抢刷 refresh token 双花失效。
- **推理与账号分离**：hub 不碰推理流量，magpie 的 wb2api provider 可保留也可移除，与 hub 无关。
- **调度器与 Hub 解耦**：调度器通过 `Runner` 接口调 Hub，测试用桩替换。

## 4. 最近一轮变更与交付成果（对照 magpie 的工程实践补齐，2026-12-01 晚）

### 4.0 本轮总结

静态分析 `yetone/magpie`（44.2k★，Go + 原生 JS 零构建链，与 hub 同路）后提炼的第一梯队中 hub 侧的两项：

| 交付 | 要点 |
|---|---|
| 内容指纹缓存 | `panel/assets.go`：ETag=sha256 前 12 字节 + `?v=` 前 6 字节注入；匹配 `immutable` 一年 / 无指纹协商 `304` / 过期指纹强制 `no-cache`。真实浏览器验证二次加载 `transferSize=0`（改造前每次全量下载 37KB） |
| `LESSONS.md` + `docs/code-standards.md` | 11 条三段式踩坑记录（首批素材来自 AGENTS.md 原 4 条无结构避坑 + HANDOFF 踩坑记录 + v0.2.2 的修复项）；code-standards 四张表（Go / 存储 / 前端 / 工具链）。`AGENTS.md` 瘦身为索引 |

**验证**：11 包全绿，gofmt / vet 干净。

### 4.1 上一轮（网关视图，2026-12-01）

起因是评估《Agent Account Hub × WorkBuddy2API 合并需求框架》（飞书）。文档在「代码未提供」前提下建议做代码级合并；对照两个仓库代码后结论是**不做合并、深化联邦**：

| 文档断言 | 代码事实 |
|---|---|
| 资产割裂，额度无法联动 | hub 的 workbuddy provider 已是 wb2api 的客户端（代理模式、不持凭据），`Balance()` 直接读网关 overview |
| 路由与故障转移是合并最大增量 | wb2api `internal/pool/pick.go` + `handler_chat.go` 已有加权选号 / 请求级轮换 / 按错误码冷却 |
| 以 A 为主体并入 B 凭据 | A ≈1 万行 Go，B ≈7.4 万行；B 的 `auth.Auth` 被 `pool.entry` 状态机深度耦合，凭据回写必须归 B 单方 |

**本轮交付**（只改 hub 仓库，wb2api 未动）：

| 交付 | 要点 |
|---|---|
| 网关透传 API | `workbuddy/gateway.go`：`GatewayOverview / RequestLogs / Usage` 三个方法复用 `do()` 的鉴权与超时；`panel/gateway.go`：`GET /api/gateway/{overview,logs,usage}`，`limit` 夹 500、`hours` 夹 1440，上游错误映射 502 且不透出原始错误体 |
| 面板网关卡片 | `#gwCard`：状态条（账号/健康/已签到/积分）+ 用量卡（请求/失败/Token/积分消耗/平均延迟，24h/72h/7d/全部切换）+ 池内账号表 + 最近 30 条请求表 + 「打开 wb2api 面板」外链（地址取自 `config.workbuddy.base_url`） |
| 阈值告警钉子测试 | `hub/threshold_test.go`（hub 包首个测试）：假 wb2api + 假 webhook 端到端断言「WorkBuddy 账号余额低于阈值 → 发 `credit_below_threshold` → 同日不重复 → 恢复后不告 → 快照落盘」 |
| 测试加速 | `workbuddy.NewWithGap` + `WorkBuddyConfig.Gap`（`json:"-"`）跳过 3s 间隔 |

**验证**：11 包测试全绿（新增 6 例：provider 透传 2 / panel 路由 2 / hub 阈值 1 / 401 映射 1）；真实浏览器走查（7970 临时实例指向生产 wb2api）——13 账号渲染、用量数字随窗口切换正确变化（72h 801 请求 → 24h 94 请求）、「刷新」真实点击生效、外链真实点击打开 `7863/panel/`；祖先链 + `elementsFromPoint` 遮挡 + 6 个 id 唯一性断言全过。

**踩坑记录**：
- `api()` 封装返回 `{status, json}` 而非 json 本身——`Promise.all` 里 usage/logs 两路漏了 `.then(r => r.json)`，导致网关卡片首版用量列全显示 `–`。**真实点击「刷新」后 DOM 仍是 `–`，而 curl 直接打接口是通的**——这正是「脚本断言全绿、真实点击不对」的反向案例；靠网络面板确认 200 + 读页面内实际加载的 `app.js` 源码才定位。
- `elementsFromPoint` 对视口外元素返回空数组，`.contains` 直接崩——遮挡断言前必须 `scrollIntoView`。
- 完整踩坑清单已迁入 `LESSONS.md`（三段式），稳定约束在 `docs/code-standards.md`。

### 4.2 P3 完整版（2026-11-29 深夜，提交 5d55225 + 5480de3 + 434859b）

对比 13 个同类仓库后的改进路线，P2.5 四缺陷修复 + P3 全部落地：

| 交付 | 要点 |
|---|---|
| 快照清理接线 | PruneSnapshots 死代码 → 调度器每小时清理（保留 30 天） |
| 文件锁 | accounts/snapshots flush 写盘窗口跨进程锁（hub 与 CLI 并发竞态根治，陈旧锁 5 分钟自动清理） |
| 批量队列 | 全部签到/余额队列化：串行 3s 间隔、进度条、停止、面板刷新恢复；修掉 r.Context() 假完成 bug |
| Dockerfile | 多阶段非 root 镜像 + compose + HEALTHCHECK |
| 凭据列 + 续期 | 形态标签 + 剩余天数（≤3 天警示）+ 一键续期；**qoder CN 实测 RT 轮换 +30 天** |
| 积分总览 | 构成堆叠条（套餐/赠送/其它）+ 60 天到期日历 |
| 备注编辑 | 行内 PATCH label |
| 死号复活 | workbuddy 转发 wb2api /revive；其它平台清标记 |
| config 在线编辑 | GET/POST /api/config（敏感值打码回填）；scheduler/webhook/workbuddy 热生效；面板「设置」JSON 弹窗 |
| 多时段签到 | checkin_times 逐时点尝试（签上即止）；单值保持原语义 |
| 通知模板 | format=json/dingtalk/feishu/telegram |
| 自定义平台 | config.custom_services 定义 HTTP 签到（{{credential}} 占位 / auth_style / success-fail keywords / credits_path 含数组索引）；面板贴凭据入池；6 例测试 |
| Qoder Intl / 豆包 | Intl（runtime-info 真指纹 + quota 降级）；豆包（Cookie + 本机自动导入 DPAPI + 保活滑动续期 + 签到显式开关） |

**验证**：9 包测试全绿（新增 custom 6 例）；真实走查——设置热应用、批量进度条推进/停止、凭据列/续期/备注/总览、qoder Intl 设备授权入池、自动导入锁定引导。**qoder CN 真实 claim 待明日 10:00 窗口补拉自动验证**（hub 常驻）。豆包待用户 Edge 登录后一键导入。

**踩坑记录**：bash 内联 node -e 多次吃掉 `$()`/反引号（app.js/server.go/config.go 各坏过一次）——一律改用 Write 脚本文件 + node 执行；Hub.StartBatch 严禁接收 HTTP r.Context()。

### 4.3 更早轮次

- P1-1 真实验证（2026-11-29 下午）：PKCE 设备授权全链路 + 多平台同池实测。
- P1-1 代码（2026-11-29 午）：qoder 包协议级实现与测试。
- P0（2026-11-29 晨）：仓库骨架 + WorkBuddy 代理 + 面板骨架。

## 4.5 对照需求文档的优化轮（2026-11-29 深夜）

对照《多 agent 账户登录管理平台 · 需求梳理与竞品调研》飞书文档完成差距分析与补齐：
- 已达标 10 项（凭据加密/失效标记/额度采集/汇总看板/定时签到/状态回传/一键执行+进度/失败通知/单用户/失败降级人工介入）；
- 补齐 4 项：**签到/任务历史**（90 天滚动 + 按天/账号/类型筛选 + 面板弹窗）、**额度阈值告警**（credit_thresholds + 每日去重）、**账号分组**、**CSV 导出**；
- 修复：doubao balance 空回执 panic（RunTask 解引用 nil）；Esc 关闭历史弹窗接线；
- 未做（文档 P2 或下轮）：邮件通知通道、cron 表达式、任务模板、TOTP 过码、多用户、浏览器自动化引擎、签到成功率统计。

### 4.5.2 cron 定时任务编排（2026-11-29 深夜，第二批补齐后）

- `scheduler.CronSpec`：name/expr/kind/platform/group/enabled；自写 5 字段解析器（零依赖）支持 */n、a-b、a,b 列表、7=周日兼容；到点对匹配账号 dispatch（走单账号串行锁与通知钩子），本分钟去重 + 整点重建缓存；7 例测试（解析/匹配/分组过滤/去重）。
- 配置示例：`"crons": [{"name":"夜间保活","expr":"30 3 * * *","kind":"keepalive","group":"备用组","enabled":true}]`。

### 4.5.1 剩余差距第二批（2026-11-29 深夜）

- **签到成功率统计**：`HistoryStats`（按平台×类型，OK=success+already）+ `GET /api/stats` + 历史弹窗顶部徽章（≥90% 绿 / ≥60% 橙 / 其余红）。
- **邮件通道**：`webhook.email` SMTP（host 带端口；465 隐式 TLS 手写握手 / 587 STARTTLS 走 net/smtp）；与 webhook 并行异步发。
- **批量过滤**：`StartBatchFiltered` 支持 platform/group 参数（Total 取过滤后数量）；面板全部签到/余额跟随当前平台筛选。
- 剩余未做：邮件实测（需 SMTP 账号）、cron 表达式、任务模板、TOTP、浏览器自动化引擎、多用户。

### 4.5.3 TOTP 过码（2026-11-29 深夜，差异化支点 2 落地）

- `internal/totp`：RFC 6238 生成器（SHA1/256/512、Digits/Period 可调），**RFC 附录 B 全部 18 条官方向量验证通过**；Base32 解码兼容小写/空格/连字符/无填充。
- custom 适配器：凭据可选 `totp_secret`，headers/body 的 `{{totp}}` 占位符自动替换为当前 6 位动态码（30s 窗口）。
- 踩坑记录：RFC 附录 B 手抄漏了 T=1111111109 行导致向量错位（实现无错），对照 RFC 原文校正——官方向量务必从原文整体复制。

## 5. 接力开发指引与待办

### 与 WorkBuddy2API 的关系（本轮结论，接手前必读）

- **不做代码级合并**。两个仓库各 ~1 万 / ~7.4 万行 Go，wb2api 没有 provider 抽象（上游域名/头族/错误码硬编码在 `internal/upstream/`），凭据 `auths/*.json` 由 wb2api 独占回写。合并的真实收益（单一控制台、额度联动、故障转移）中后两者本来就有，前者已由「网关卡片」近似达成。
- **wb2api 侧的待办与本仓库无关但影响联合排期**：其工作区有一批未提交改动（Anthropic 缓存命中修复 + 未跟踪的 `internal/updater/` 一键更新 760 行），已部署生产未打 tag。任何跨仓库动作都应等它落地发版。
- 若将来真要让 Qoder / 豆包也变成可调用的模型能力，那是 wb2api 自己的「抽 provider 接口」重构（从 `*upstream.Client` 具体类型抽出 `ChatStream/Refresh/FetchModels/Classify`），不是合并需求。
- wb2api 凭据明文落盘，hub 的 `store/crypto.go` `sealCredential` 可直接移植过去——这是「凭据安全底线」真正该盯的点。

### 下一步（按优先级）

**P1 网关视图增强**（本轮已交付聚合表）：
- 网关卡片目前只读；可加「同步 wb2api」按钮联动（复用 `POST /api/sync`）、池内账号行点击跳转 wb2api 对应账号。
- 已加「按模型 / 按账号」聚合表（`usage.by_model` / `by_account`，按请求数降序前 8，含缓存命中率）。
- 可选：聚合表行点击 → 用 `usage` 的 `from/to` 参数下钻到该模型/账号的时序图。
**P1-1 收尾：Qoder CN 真实验证（阻塞在需要账号）**：
- 代码与测试已完成（见 §4.0），但从未打过真实接口。
- 最快路径：用户在 Qoder 网页版生成 PAT（`pt-` 开头）→ 面板/API 调 `Login(kind="pat")` → 真实 claim 一次 → 核对额度回读。
- 验证通过后再做 **P1-2 Intl**（完整设备头，**必须用官方 `runtime-info.exe` 真指纹**（env 码 Intl=3 / CN=0，给错码每日活动静默消失），派生身份只用于 `X-Machine-ID/X-Session-ID`。base `openapi.qoder.sh`，`client_id=e883ade2-e6e3-4d6d-adf7-f92ceff5fdcb`，不发 redirect_uri。Intl 的 `quota/usage` 不稳定，需候选路径矩阵探测）。

**P2**：面板「添加 Qoder 账号」入口（调 Login）、任务中心（跨平台待办聚合）、积分趋势图（`store.Snapshots` 已有数据）、Webhook 通知、CI（go test + gofmt + govulncheck）。

**P3 豆包**：Cookie 协议（`sessionid`），签到 `POST /alice/ug/campaign/landing/checkin {"scene":"pc_incentive_task_mvp_v3"}`，**仅个人账号有签到，工作版无**；纯 HTTP 对部分账号返回 710010702 需 CDP 浏览器）。**风险最高**（TraeWorkAssistant 作者账号被封），默认只做额度巡检 + 保活（`POST /alice/commerce/sale/subscription/quota/summary/`）。参考 `_upstream-ref/dsh-checkin-all/lib/providers/doubao.js`。

**发布前待办**：
- 面板截图（`docs/`）+ README 引用。
- CI workflow：`go test` + `gofmt -l` + `govulncheck`。
- 计划任务开机自启（参考 wb2api 的 `start-gateway.cmd` 模式）。

### 接手切入点

P1 从 `internal/providers/qoder/` 开始，照 `workbuddy/workbuddy.go` 的结构写：先 `Login`（PAT 换 token 最简单）→ `Balance` → `Run(checkin)` → `Refresh`。每步配 `httptest` 测试。写完在 `hub.go` 的 `New()` 里 `reg.Register(qoder.New(...))`。

## 6. 关键避坑与运行约束

- **服务启停需用户确认**：本仓库的实例是测试进程可自行启停；**wb2api（:7863）是生产**，停/起前必须征得用户书面确认。
- **走查实例隔离**：UI 走查用临时端口（7970）+ 临时 `data_dir` + `sync_enabled:false` 起独立实例，不要占用 7870 生产实例；走查用的 `api_key` 从生产 `config.json` 读，不要打印完整值。
- **前端是 `go:embed`**：改 `app.js` / `index.html` 后必须 `go build` 重打二进制再走查，浏览器 `ignoreCache` 重载——否则走查的是旧代码。
- **不要在 Bash 里裸 `&` / nohup 起后台**：用工具的 `run_in_background`，否则 ZCode runtime 重启时 `taskkill /T` 会连带杀掉 host。
- **凭据**：`data/master.key` 与 `accounts.json` 绝不入库（`.gitignore`）；面板 API 响应不含凭据；日志不打印 token。
- **Windows 路径**：Go 代码里用 `filepath`；JSON 配置用正斜杠；传给 Node/Windows 原生程序前用 `cygpath -w`。
- **代理端口漂移**：Clash 混合端口在 7897/7900/7901 间变动，clone GitHub 前先 `curl -x` 探测哪个返回 200。
- **风控红线**：签到时点抖动；单账号连续失败即冷却；命中 403/11140 归 `blocked` 不重试；多账号操作间隔 ≥3s（`workbuddy.gap`）。
