# HANDOFF — 接力开发文档

> 本文档供跨会话 / 跨 Agent 接力时快速建立上下文。新会话接手本项目时**先读本文件**，再按需查阅 `README.md` 与 `CHANGELOG.md`。

## 1. 项目概况与当前状态

- **定位**：多平台 AI 编程工具**账号池网关**——统一管理 WorkBuddy / Qoder / 豆包的账号，做积分签到、余额巡检、凭据保活与任务调度。**不做推理**，推理仍走各平台自己的网关。
- **当前版本**：`0.1.0`（`cmd/hub/main.go` 的 `version` 常量）。**未发 Tag**，P0 刚完成首次本地验证。
- **仓库**：`F:\AI\agent-account-hub`（本地，**尚未 git init / 推 GitHub**）。目标仓库 `wjf1/agent-account-hub`。
- **运行环境**：Windows 10.0.26200，Go **1.27.4**（`go.mod` 的 `toolchain` 钉死，含标准库安全补丁）。默认监听 `127.0.0.1:7870`。
- **生产状态**：**未部署**。冒烟用的临时实例已关闭。上游 wb2api（`127.0.0.1:7863`，`F:\AI\wb2api-panel-v1.13.0-windows-amd64\`）是生产实例，不受本仓库影响。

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
  qoder/ doubao/      预留目录，P1/P3 填充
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

## 4. 最近一轮变更与交付成果（P0，2026-11-29）

### 4.0 本轮总结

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

**P1-1 Qoder CN 适配器**（协议细节已完整调研，见 `_upstream-ref/`）：
- 登录：PKCE S256 + 浏览器授权 + 轮询 `GET /api/v1/deviceToken/poll?nonce=&verifier=&challenge_method=S256`（404/202 = pending，200 = `{token, refresh_token, expires_in(ms)}`）。**不是 RFC 8628 设备码**。CN `client_id=1c5e33e1-364d-4ce6-b02c-acaa81274a5c`，`redirect_uri=qoder-work-cn://`，base `https://openapi.qoder.com.cn`。
- PAT 换 token：`POST /api/v1/jobToken/exchange {"personal_token":"pt-..."}` → `{token: jt-, refresh_token: jrt-, expires_in}`。
- 续期：`POST /api/v1/deviceToken/refresh`（drt-）或 `/jobToken/refresh`（jrt-），**refresh token 严格轮换，必须立即写回并串行化**；只读探测路径绝不 refresh。触发：本地 `expiresAt` 剩余 <2 分钟或 HTTP 401。
- 签到：`GET /sash/api/v1/me/campaigns` → 找 `actionType=CLAIM_BENEFIT && claimStatus=CLAIMABLE && benefit.kind∈{"",CREDITS}` → `POST .../{id}/claim` body `{}`。「今天」按 **UTC+8 10:00 换轮次**判定。
- 请求头：CN **最小头**（`Accept / User-Agent: Qoder / Authorization / cosy-clienttype: 10 / cosy-version: 0.4.8`），**不发** `cosy-machine*` 与 `X-Request-ID/Origin/Referer`；缺 UA 或 cosy-clienttype/version 会 **200 + 空列表**（最隐蔽的坑）。
- 额度：`GET /api/v2/quota/usage`（camelCase：`userQuota/addOnQuota/dedicatedResourcePackages`）或 `/api/v1/me/usage`（snake_case）。
- 状态映射：`CLAIMED`/`replayed:true` → already；`BLOCKED+SAME_PERSON_ALREADY_CLAIMED` → blocked（6h 冷却）；`REDEMPTION_CODE_OUT_OF_STOCK` → 次日再试；`TOKEN_EXPIRE`/`12153` → session_dead。
- 移植参考：`_upstream-ref/workbuddy2api-trae-qoder-minimax-panel/internal/ideauth/qoder_checkin.go`（Go，1531 行）、`_upstream-ref/qoder2api-hub/qoder_accounts.py`。

**P1-2 Qoder Intl**：完整设备头（`cosy-machineid/machinetoken/machinetype/machinecode/machineos/machinehostname`），**必须用官方 `runtime-info.exe` 真指纹**（env 码 Intl=3 / CN=0，给错码每日活动静默消失），派生身份只用于 `X-Machine-ID/X-Session-ID`。base `openapi.qoder.sh`，`client_id=e883ade2-e6e3-4d6d-adf7-f92ceff5fdcb`，不发 redirect_uri。Intl 的 `quota/usage` 不稳定，需候选路径矩阵探测。

**P2**：任务中心（跨平台待办聚合）、积分趋势图（`store.Snapshots` 已有数据）、Webhook 通知、面板「标签/备注编辑」。

**P3 豆包**：Cookie 协议（`sessionid`），签到 `POST /alice/ug/campaign/landing/checkin {"scene":"pc_incentive_task_mvp_v3"}`，**仅个人账号有签到，工作版无**；纯 HTTP 对部分账号返回 710010702 需 CDP 浏览器）。**风险最高**（TraeWorkAssistant 作者账号被封），默认只做额度巡检 + 保活（`POST /alice/commerce/sale/subscription/quota/summary/`）。参考 `_upstream-ref/dsh-checkin-all/lib/providers/doubao.js`。

**发布前待办**：
- `git init` + 推 `wjf1/agent-account-hub`（MIT）。
- 补 `README.md` 中英双语 + 截图（`docs/` 目录）。
- GitHub 门面五件套（description / topics / LICENSE / README / homepage 无）。
- CI：`go test` + `gofmt -l` + `govulncheck`。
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
