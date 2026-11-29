# HANDOFF — 接力开发文档

> 本文档供跨会话 / 跨 Agent 接力时快速建立上下文。新会话接手本项目时**先读本文件**，再按需查阅 `README.md` 与 `CHANGELOG.md`。

## 1. 项目概况与当前状态

- **定位**：多平台 AI 编程工具**账号池网关**——统一管理 WorkBuddy / Qoder / 豆包的账号，做积分签到、余额巡检、凭据保活与任务调度。**不做推理**，推理仍走各平台自己的网关。
- **当前版本**：`0.1.0`（`cmd/hub/main.go` 的 `version` 常量）。**未发 Tag**。
- **仓库**：`https://github.com/wjf1/agent-account-hub`（**PUBLIC**，MIT，已推 main；本地 `F:\AI\agent-account-hub`）。门面五件套齐（双语 description / 10 topics / LICENSE / 双语 README 互链）。
- **运行环境**：Windows 10.0.26200，Go **1.27.4**（`go.mod` 的 `toolchain` 钉死，含标准库安全补丁）。默认监听 `127.0.0.1:7870`。
- **生产状态**：**未部署**。P0 本地冒烟通过（13 账号同步 + 余额链路 + 浏览器走查）；P1-1 Qoder CN 适配器代码与测试完成，**真实验证阻塞在需要 Qoder 账号**（PAT 最简单）。上游 wb2api（`127.0.0.1:7863`）是生产实例，不受本仓库影响。
- **提交历史**：`a104d22` P0 骨架 → `63353eb` P1-1 Qoder CN。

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
  workbuddy/          代理模式：HTTP 调 wb2api /panel/api/*，不持有 WorkBuddy 凭据
  qoder/              中国版原生协议：const/client/auth/checkin/quota/run/qoder 六文件
  doubao/             预留目录，P3 填充
internal/scheduler/   scheduler.go（Config/状态）、loop.go（启停/主循环/dispatch）、plan.go（首轮+补拉+余额判定）
internal/store/       model.go / store.go（Open/flush）/ accounts.go（CRUD）/ crypto.go（AES-GCM + 原子写）
internal/hub/         config.go / hub.go（Runner 实现、SyncWorkBuddy）
internal/panel/       server.go（鉴权/视图）、routes.go（API）、embed.go、log.go（环形日志）、ring_handler.go、index.html、app.js
```

**数据流**：`wb2api overview → SyncWorkBuddy → store.Account` → 调度器 `onTick` → `dispatch` → `Hub.RunTask`（取 Provider → Run → RecordResult → RecordBalance）→ 面板读 store。

**单一事实来源**：
- 账号与运行态 = `data/accounts.json`（凭据 AES-GCM 密封，密钥 `data/master.key`）
- 余额快照 = `data/snapshots.json`（30 天滚动）
- 版本号 = `cmd/hub/main.go` 的 `version`
- 状态语义 = `core.Status` 七态，任何平台返回码必须映射到这里

**设计决策**：
- **WorkBuddy 走代理模式**而非自己调腾讯接口：凭据刷新只由 wb2api 一方负责，杜绝双进程抢刷 refresh token 双花失效。
- **推理与账号分离**：hub 不碰推理流量，magpie 的 wb2api provider 可保留也可移除，与 hub 无关。
- **调度器与 Hub 解耦**：调度器通过 `Runner` 接口调 Hub，测试用桩替换。

## 4. 最近一轮变更与交付成果（P1-2 Intl + P3 豆包 + 部署，2026-11-29 晚）

### 4.0 本轮总结（提交 b5d5d96）

| 交付 | 要点 |
|---|---|
| **计划任务** | `AgentAccountHub` 注册成功（SYSTEM / 开机延迟 30s / 失败重试 3×1min / State=Ready）。重启后 hub 自动接管。 |
| **Qoder Intl（P1-2）** | 单 Provider 双 region（凭据 Region 路由 base）。Intl 活动头带完整设备身份（`runtime-info.exe` 真指纹，env 码 Intl=3/CN=0，缓存 10 分钟，无客户端降级 os+hostname、绝不伪造）；授权 URL 无 redirect/machine_id、nonce 32-hex；quota 失败降级 `/api/v1/me/usage`。面板添加账号支持 `?region=global`。 |
| **豆包（P3）** | Cookie 协议（`sessionid` 必需）；额度百分比制（`%` 计价 + 会员到期）；保活探针 + Set-Cookie 滑动续期回写；**签到显式开关**（`doubao.checkin_enabled` 默认关）。`cmd/adddoubao` 入池。 |
| **真实验证状态** | Qoder CN 已真实打通；**Intl 与豆包均未打真实接口**（httptest 全覆盖），分别阻塞在需要国际版账号与用户提供 Cookie。 |

**测试**：8 包全绿（新增 doubao 6 例；qoder 补双 region 断言：nonce 形态 / CN 最小头无设备头 / Intl 降级与完整两形态）。

### 4.1 真实验证（2026-11-29 下午）

**真实链路验证**（提交 `698f1e4`）：
- 授权：用户浏览器确认 → poll 拿到 30 天 token（`dt-`，到期 2026-12-29）→ userinfo 取 uid。
- 额度：`/api/v2/quota/usage` 回读成功（体验版 0 Credits，构成 plan/gift 两桶）。
- 签到：campaigns 拿到 1 条活动但无可领——`act-202610[action=VIEW_DETAILS status=CLAIMABLE kind= amount=0 start=1792548000]`，即 **10 月历史活动，体验版账号当前无每日 Credits 档期**。结果归 `pending`，调度器次日 10:00 后窗口补拉自动验证真实 claim。
- 多平台同池：13 WorkBuddy + 1 Qoder = 14 账号同面板，平台筛选/行内签到/余额按钮真实点击走查 + 祖先链断言通过；WorkBuddy 13 账号当日已签全部正确归 `already`。

**协议修正**：
- PKCE nonce 从 Intl 形态（32-hex）修正为 CN 带横线 uuid4；授权 URL 补 `machine_id`（读 `~/.qoder-cn/.auth/machine_id`，缺则随机）。授权能成功说明服务端宽容，但按规范来。

**新增能力**：
- `cmd/addqoder` 入池 CLI：设备流（打印 URL → 轮询 → 入池 → 额度回读）/ `-pat` / `-token/-refresh` 三种方式。
- 签到排障增强：无可领活动时 RawCode 携带每条 campaign 的 `action/claimStatus/kind/amount/start` 摘要，一眼区分「无档期」与「被过滤」。
- `manual` 登录方式：F12 抓的 `dt-` token 直接入池。

**当前运行态**：hub 实例在 127.0.0.1:7870 运行（正式 data 目录），wb2api key 已配置同步。

### 4.1 上一轮（P1-1 代码与测试，2026-11-29）

| 文件 | 要点 |
|---|---|
| `providers/qoder/const.go` | 常量：CN base / client_id / 路径 / 最小头规格 / 会话死标记 |
| `providers/qoder/client.go` | HTTP 客户端（base 可注入测试）、活动平台最小头、`{"data":...}` 包裹兼容、四种 token 字段名归一 |
| `providers/qoder/auth.go` | PAT exchange（`pt-`→`jt-`）、PKCE 设备流（verifier64/S256/nonce + 授权 URL + 10min 轮询，404/202=pending）、refreshTokens（`drt-`→deviceToken / `jrt-`→jobToken） |
| `providers/qoder/checkin.go` | campaign 分类（UTC+8 10:00 轮次、VIEW_DETAILS 降级兼容、非 CREDITS 跳过）、claim 七态映射、空列表重试 2 次、claim 间隔 ≥1s |
| `providers/qoder/quota.go` | `/api/v2/quota/usage` 归一：userQuota+addOnQuota+可用 dedicatedPackages，永不过期占位（253402214400000）剔除 |
| `providers/qoder/qoder.go` | Provider 装配：per-account 串行锁、`ensureFresh`（到期前 2min 续期）、`CredentialSaver` 回调（RT 一次性消费，写回失败即上抛） |
| `providers/qoder/run.go` | Run/Balance/Refresh；401 → ensureFresh → 重放一次 |
| `internal/hub/hub.go` | `qoderSaver` 按 MakeID 定位 store.UpdateCredential；注册 qoder provider |

**测试数据**：`providers/qoder` 全绿（分类 / already / blocked / pending / quota 归一 / RT 轮换写回 / PAT 登录 / 授权 URL 形状）；全仓 6 包绿；gofmt / vet 干净。

**协议级避坑（移植自三个开源实现交叉核对，详见第 5 节 P1-1 条目）**：
1. 缺 UA 或 cosy-clienttype/version → 上游 **200 + 空活动列表**（不报错，最隐蔽）。
2. CN 版发全套 `cosy-machine*` 派生头 → 每日活动被整条过滤；**只发最小五头**。
3. RT 轮换一次性消费：同一调用里先 refresh 再用旧 RT 重试必失败；只读路径（reward 探测）绝不 refresh。
4. 「今天」按 **UTC+8 10:00 换轮次**，不是自然日；`startAt < 本轮起点` 的 CLAIMED 是昨天的。
5. 官方会把已领活动 `actionType` 降级成 `VIEW_DETAILS`，「已领」归类必须先于 actionType 过滤（判据：`CLAIMED + benefit.amount>0 + 本轮`）。

### 4.1 上一轮（P0，2026-11-29）

从零建立仓库并完成 P0 全部内容：

| 模块 | 文件 | 要点 |
|---|---|---|
| 领域模型 | `core/model.go` | 七态结果语义 + 任务类型 + 窗口模型 |
| Provider 契约 | `provider/provider.go` | 四方法接口 + 注册表 |
| 存储 | `store/*.go` | 凭据 AES-256-GCM 密封、临时文件+rename 原子写、按状态更新失败计数/冷却/会话死 |
| 调度器 | `scheduler/*.go` | 每日首轮 + 每账号稳定抖动 + 窗口补拉（最多 N 轮）+ 单账号串行 + 签到已发则跳过余额 |
| WorkBuddy 适配器 | `providers/workbuddy/` | Bearer api_key 鉴权；overview / 单号签到 / 单号余额 / 全池保活；上游文案→七态映射 |
| Hub | `hub/*.go` | Runner 实现 + 只读同步 wb2api 账号（保留本地备注与运行态）|
| 面板 | `panel/*` | 回环免鉴权 / 非回环强制 panel_key / CSP；5 KPI + 账号表 + 环形日志 |
| 日志 | `cmd/hub/log.go` + `panel/ring_handler.go` | slog 扇出到 stderr + 面板环形缓冲 |

**测试与验证数据**：
- `go test ./...`：**6 包全绿**（core / store / scheduler / panel / providers/workbuddy；hub 与 cmd 无测试文件）。
- `govulncheck`：**No vulnerabilities found**（1.27.0 时报 11 个标准库漏洞，钉 1.27.4 后清零）。
- `gofmt -l .`：干净。
- **真实冒烟**（临时实例 :7870，对接生产 wb2api）：同步 **13 个账号**；单号余额刷新返回 **3804 积分**（与 wb2api 面板一致）；真实浏览器点击第 2 行「余额」→ **2885 积分**，KPI 总额 3,804 → 6,689，祖先链断言通过。

**修复的真实缺陷**（测试驱动发现）：
1. `Config.normalize()` 把显式 `0` 当成未设置补成默认值，导致抖动不可控 → 改为只对负数补默认。
2. 同一 tick 内签到与余额争 `inflight` 锁，余额被静默丢弃 → 改为签到已发则跳过余额（Hub 在签到完成后顺手刷）。

**关键避坑**：
- `Write` 工具单次写入超过 ~250 行的文件，尾部会出现严重乱码（本会话发生 3 次：store.go ×2、scheduler.go ×1）。**新文件必须拆成 ≤200 行的小文件**。
- JSON 配置里的 Windows 路径 `\U` 会被当成转义序列 → `data_dir` 用正斜杠。
- Node 不认 `/f/...` POSIX 路径 → 用 `cygpath -w` 转换。

## 5. 接力开发指引与待办

### 下一步（按优先级）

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
- **不要在 Bash 里裸 `&` / nohup 起后台**：用工具的 `run_in_background`，否则 ZCode runtime 重启时 `taskkill /T` 会连带杀掉 host。
- **凭据**：`data/master.key` 与 `accounts.json` 绝不入库（`.gitignore`）；面板 API 响应不含凭据；日志不打印 token。
- **Windows 路径**：Go 代码里用 `filepath`；JSON 配置用正斜杠；传给 Node/Windows 原生程序前用 `cygpath -w`。
- **代理端口漂移**：Clash 混合端口在 7897/7900/7901 间变动，clone GitHub 前先 `curl -x` 探测哪个返回 200。
- **风控红线**：签到时点抖动；单账号连续失败即冷却；命中 403/11140 归 `blocked` 不重试；多账号操作间隔 ≥3s（`workbuddy.gap`）。
