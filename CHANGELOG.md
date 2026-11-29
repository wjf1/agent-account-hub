# Changelog

本文件记录本项目所有值得注意的变更，格式遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

## [Unreleased]

### 新增
- **Qoder 国际版适配器（P1-2）**：单 Provider 双 region（凭据自带 Region 路由 base）。CN 保持最小头；Intl 活动头带完整设备身份——必须来自官方 `runtime-info.exe` 真指纹（env 码 Intl=3/CN=0，找 `QODER_UMID_EXE` 或 `%LOCALAPPDATA%\Programs\Qoder*\resources\umid\`，缓存 10 分钟，无客户端降级为 os+hostname，绝不伪造 token/code）；Intl 授权 URL 无 redirect_uri/machine_id、nonce 为 32-hex（CN 带横线 uuid4）；Intl 额度 `/api/v2/quota/usage` 非 200 时降级 `/api/v1/me/usage`（snake_case）。面板「添加账号」支持 `?region=global`。
- **豆包适配器（P3）**：Cookie 协议（必需 `sessionid`/`sessionid_ss`）；额度 `/alice/commerce/sale/subscription/quota/summary/`（百分比制，`%` 计价 + 会员到期时间）；保活 `GET /info/v2/` 只读探针 + Set-Cookie 滑动续期回写（仅 sessionid 族字段）；**签到为显式配置开关**（`doubao.checkin_enabled`，默认关——工作版无此玩法且平台风控最严），签到走 v3 状态判定 → landing 领取 → 回读确认三层。`710012001`→session_dead；`710010702`→blocked（不算故障）；429→rate_limited。
- **`cmd/adddoubao` 入池工具**：贴 Cookie 入池 + 额度回读验证。
- **hub 配置段 `doubao`**（`enabled` / `checkin_enabled`）。

### 修复
- Intl 活动头的 hostname 在「有真指纹」分支内才设置，降级形态（os+hostname）缺 hostname——已修为 os+hostname 无条件、身份三件只在有真指纹时补。
- Qoder 测试补齐双 region 断言（CN nonce 带横线 / Intl 32-hex、CN 最小头不含 cosy-machine*、Intl 降级与完整两形态）。

### 新增（本轮稍早）
- **Webhook 通知**：任务完成推送（默认 `only_alert` 只报异常：session_dead / blocked / rate_limited / unknown）；通用 JSON POST + `X-Notify-Secret` 头；异步发送、失败仅记日志，绝不阻塞签到主流程。
- **部署脚本**：`start.cmd`（纯 ASCII，避开中文 .ps1 编码坑）。
- **README 双语与截图**：中文主版插入面板实拍图，新增英文版 `README.en.md`，首行管道互链。
- **面板「添加账号」入口**：设备授权两段式（start 返回授权链接 + poll 轮询入池），弹窗支持 Esc / ✕，会话 10 分钟自动过期。
- **积分趋势弹窗**：账号行「趋势」按钮 → snapshots API → 自绘 SVG 折线（tooltip / 空态）。
- **CI workflow**：ubuntu + windows 双矩阵 build/vet/gofmt/全量测试 + 独立 govulncheck。
- **`cmd/addqoder` 入池工具**：设备授权流 / `-pat` / `-token`（手动贴 token）三种方式。
- **真实环境验证（2026-11-29）**：PKCE 设备授权流全链路打通（30 天 token → userinfo → quota → campaigns）；多平台同池实测 14 账号（13 WorkBuddy + 1 Qoder）面板走查通过。
- **签到排障增强**：无可领活动时 RawCode 携带每条 campaign 判定字段摘要。

### 修复（本轮稍早）
- CI windows 矩阵 Gofmt 步骤失败：runner 默认 shell 是 pwsh，步骤显式 `shell: bash`。
- PKCE nonce 修正为 CN 带横线 uuid4（原误用 Intl 32-hex）；授权 URL 补 machine_id。

### 新增（更早）
- **面板「添加账号」入口（P2）**：右上角「添加账号」→ 设备授权两段式（`POST /api/qoder/device/start` 返回授权链接 + `GET /api/qoder/device/poll` 轮询），确认后自动入池刷新列表；弹窗支持 Esc / ✕ 关闭，授权会话 10 分钟自动过期。
- **积分趋势弹窗（P2）**：账号行新增「趋势」按钮，`GET /api/accounts/{id}/snapshots` 返回快照序列，面板自绘 SVG 折线（悬停 tooltip、空态提示）；快照随每次余额刷新自动积累。
- **CI workflow（P2）**：`ubuntu + windows` 双矩阵跑 build / vet / gofmt 门禁 / 全量测试，另有独立 govulncheck 任务；Go 版本跟随 `go.mod` 的 toolchain。
- **qoder 非阻塞设备流**：`StartDevice / PollDevice` 两段式方法，供面板与后续集成使用（与阻塞式 `Login(kind="device")` 并存）。

### 新增（更早）
- **`cmd/addqoder` 入池工具**：`-config` 设备授权流（打印授权 URL → 浏览器确认 → 自动轮询入池 → 额度回读验证）、`-pat`、`-token/-refresh`（手动贴 token）三种方式。
- **Qoder `manual` 登录方式**：浏览器 F12 抓的 `dt-` token 直接入池（可选 `-refresh`，过期默认 30 天）。
- **真实环境验证（2026-11-29）**：PKCE 设备授权流全链路打通——授权确认 → poll 拿 30 天 token → userinfo 取 uid → quota/usage 额度回读 → campaigns 签到查询；多平台同池实测 14 账号（13 WorkBuddy + 1 Qoder）面板展示与行内操作正常（真实点击走查 + 祖先链断言）。
- **签到排障增强**：无可领活动时把每条 campaign 的 `actionType/claimStatus/benefit.kind/amount/startAt` 摘要写进 `RawCode`，可直接区分「无档期」与「被过滤」。

### 修复
- PKCE nonce 用了国际版形态（32-hex），CN 版应为带横线的 uuid4——已修正。
- 授权 URL 补上 `machine_id`（优先读本机 `~/.qoder-cn/.auth/machine_id`，缺则随机生成）。

### 已知限制
- 体验版 Qoder 账号实测当前无每日 Credits 活动下发（列表仅一条 10 月历史活动，`actionType=VIEW_DETAILS` 且无 benefit）；真实 `claim` 待有活动档期时由窗口补拉自动验证。

### 新增
- **Qoder 中国版适配器（P1-1）**：
  - 登录：PAT 换 jobToken（`pt-` → `jt-`，24h）与 PKCE 设备授权流（浏览器授权 URL + 10 分钟轮询）两种方式。
  - 签到：`/sash/api/v1/me/campaigns` 活动分类与领取；「今天」按东八区 10:00 换轮次判定（昨天的 CLAIMED 不算今日已签）；兼容官方把已领活动 `actionType` 降级成 `VIEW_DETAILS` 的表现；非 `CREDITS` 类活动（券/兑换码）跳过。
  - 请求头：活动平台走「最小头」（`Accept / UA:Qoder / Bearer / cosy-clienttype:10 / cosy-version:0.4.8`）；缺 UA 或 cosy 头上游会静默返回空列表（已钉测试）。
  - refresh token 严格轮换：per-account 串行锁 + `CredentialSaver` 回调强制落盘（RT 一次性消费，refresh 成功但写回失败视为烧凭据并上抛）。
  - 额度：`/api/v2/quota/usage` 归一（`userQuota + addOnQuota + dedicatedPackages`；不可用包与永不过期占位剔除；最早到期时间进 `Balance.ExpiresAt`）。
  - 结果映射：`replayed` → `already`；`SAME_PERSON_ALREADY_CLAIMED` / `REDEMPTION_CODE_OUT_OF_STOCK` → `blocked`；`TOKEN_EXPIRE` / `12153` → `session_dead`；401 自动续期并重放一次。
  - hub 注册 qoder provider，RT 回写经 `qoderSaver` 按 ID 定位 store。

## [0.1.0] - 2026-11-29

首个可用版本（P0）。多平台账号池网关骨架 + WorkBuddy 代理接入。

### 新增
- **Provider 契约**：`provider.Provider` 接口（`Login / Refresh / Run / Balance`）+ `Registry`，新增平台只需实现接口并注册。
- **统一结果语义**：`core.Status` 七态（`success / already / blocked / rate_limited / pending / session_dead / unknown`），各平台返回码必须映射到此，调度器与面板不感知平台细节。
- **存储层**：账号与余额快照本地持久化；凭据 `Secret` 用 AES-256-GCM 密封（密钥 `data/master.key`，0600）；所有落盘走临时文件 + rename 原子替换；按任务状态自动更新失败计数 / 冷却截止 / 会话死标记。
- **调度器**：每日首轮（计划时点 + 每账号稳定随机抖动）；窗口补拉（最多 N 轮，只处理未签账号，`blocked` / `session_dead` 不补拉）；余额定时刷新；单账号任务串行（`inflight` 锁）；签到已发的 tick 跳过余额（签到完成后 Hub 顺手刷）。
- **WorkBuddy 代理适配器**：通过 HTTP 调用已部署的 wb2api 管理接口（`/panel/api/*`，Bearer api_key）读取账号池、触发签到、刷新余额、全池保活；不持有 WorkBuddy 凭据，杜绝双进程抢刷 refresh token；按 realm 过滤（cn / global），global 无签到体系只支持余额与保活；多账号操作间隔 ≥3s。
- **Hub 装配层**：`Runner` 实现（取 Provider → 执行 → 落盘 → 刷余额快照）；只读同步 wb2api 账号进池（保留本地备注与运行态，wb2api 侧禁用的账号本地也禁用）；凭据将到期时自动先续期。
- **Web 面板**：5 项 KPI（账号总数 / 可用 / 今日已签 / 积分总额 / 登录失效）；账号池表（平台筛选、状态、积分条、今日签到、行内签到 / 余额 / 启停）；全部签到；同步 wb2api；环形运行日志（最新在前）；30 秒自动刷新。
- **面板鉴权**：监听回环时免鉴权；非回环或配置 `panel_key` 时强制 `Authorization: Bearer`（SHA-256 常量时间比较）；非回环且未配 key 拒绝所有 API。响应带 `X-Content-Type-Options / X-Frame-Options / Referrer-Policy / CSP`。
- **日志**：slog 多路扇出到 stderr 与面板环形缓冲，关键属性（account / kind / status / count）内联进消息。
- **工程文档**：`AGENTS.md` / `HANDOFF.md` / `CHANGELOG.md` / `README.md` / `LICENSE`（MIT）。

### 修复
- 调度器 `Config.normalize()` 不再把显式 `0`（关闭抖动 / 只刷一次 / 不补拉）当成未设置补成默认值。
- 同一 tick 内签到与余额任务争抢 `inflight` 锁导致余额被静默丢弃。

### 安全
- 工具链由 `go.mod` 的 `toolchain` 钉在 **go1.27.4**：govulncheck 在 1.27.0 下报 11 个标准库漏洞（GO-2026-6605/6607/6608/6610/6611/6612/6613/6617、GO-2026-6809、GO-2026-6859 等），钉版本后 `No vulnerabilities found`。
- 前端 `id` 全局唯一性、`app.js` 引用的 `id` 存在性、无内联事件处理器三项作为测试门禁（`frontend_test.go`）。

[Unreleased]: https://github.com/wjf1/agent-account-hub/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/wjf1/agent-account-hub/releases/tag/v0.1.0
