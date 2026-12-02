# Changelog

本文件记录本项目所有值得注意的变更，格式遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

## [Unreleased]

## [0.3.0] - 2026-12-02

### 新增
- **网关卡片按模型 / 按账号聚合**：新增两张表，展示 `usage.by_model` / `by_account` 的请求数、
  失败数、Token、积分消耗、平均延迟、前缀缓存命中率（按请求数降序取前 8）。解决「哪个模型在
  烧积分」「哪个号在扛流量」要开 wb2api 面板才看得到的问题。
- `LESSONS.md` 新增「外部字段的量纲别靠猜」：透传字段第一次展示时必须读对端赋值处确认量纲
  ——本轮 `cache_hit_rate` 按 0-1 乘 100，实际已是百分数，真实数据跑出 `9141%` 才发现。
- **静态资源内容指纹缓存**（参照 magpie 的 `revalidated` 中间件）：`index.html` 始终 `no-cache`，其中引用的 `app.js` 注入 `?v=<sha256 前 6 字节>`；带匹配指纹的请求回 `immutable` 一年，无指纹走 ETag 协商（`304`），过期指纹强制回 `no-cache`。真实浏览器验证二次加载 `transferSize=0`（改造前每次全量下载 37KB），并根除升级后「半新半旧界面」的启发式缓存风险。
- `LESSONS.md`：踩坑记录三段式（规则 → 证据 → `Seen N×`），首批 11 条；重复 3 天以上的晋升到 `docs/code-standards.md`（表格：规则 | 评审者看什么）。`AGENTS.md` 瘦身为索引，不再内嵌风格约定与避坑。
- **网关视图**：面板顶部新增「网关」卡片，透传 wb2api 的池状态 / 用量聚合 / 最近请求（`GET /api/gateway/overview|usage?hours=N|logs?limit=N`），在 hub 一个入口内即可查看网关侧账号健康、积分消耗、请求成功率与延迟，不必再开 wb2api 面板。上游错误统一映射 502 且不透出原始错误体（`api_key` 错误附带配置提示）。
- `workbuddy.NewWithGap` 构造函数与 `hub.Config.WorkBuddy.Gap`（`json:"-"`，仅测试用）：跳过代理模式 3s 多账号间隔，hub 包测试从 9.5s 降到 0.3s。

### 修复
- `config.example.json` 的 `email` 段误放顶层（schema 要求 `webhook.email`）——照抄示例邮件永远不生效；补回缺失的 `crons` 段与 `webhook.format` / `credit_thresholds` 字段。

### 文档
- README 双语配置表补齐 `webhook.*` / `scheduler.crons` / `doubao.*` / `custom_services` 说明（英文版新增 Configuration 节）。
- HANDOFF 补记「与 WorkBuddy2API 合并可行性」结论：不做代码级合并，保持两进程联邦（hub 为运营面板、wb2api 为网关宿主），并记录阈值告警链路已被测试钉死。

## [0.2.2] - 2026-11-29

### 新增
- **cron 定时任务编排**：`scheduler.crons` 定义任意时间表（5 字段 cron：分 时 日 月 周，支持 */n 步进、a-b 区间、a,b 列表、7=周日；东八区），到点对匹配平台/分组的账号执行 checkin/balance/keepalive；本分钟去重 + 整点重建解析缓存。
- **TOTP 动态过码**（差异化支点 2）：`internal/totp` 实现 RFC 6238（SHA1/256/512，零依赖），RFC 附录 B 全部 18 条官方测试向量验证通过；自定义平台凭据可选 `totp_secret`，签到自动生成动态码注入 `{{totp}}` 占位符。

### 修复
- **并发崩溃风险**：豆包保活原地改写共享 Secret map，与落盘序列化并发可触发运行时 fatal——改为凭据深拷贝隔离 + 变更显式落盘。
- **鉴权边角**：`":7870"` 空 host 被误判「仅回环」导致全网卡免鉴权——改按非回环处理。
- **请求放大**：`balance_interval_min=0` 实际每分钟刷一次（每天 N×1440 次上游请求）——改为每日只刷一次；多时段签到补「签上即止」。
- **数据丢失**：账号分组从不落盘，重启即丢——补齐磁盘搬运与同步保留。
- **配置安全**：≤8 字符密钥掩码无标记、保存会把真实密码冲掉；GET 配置通过共享指针污染运行时 SMTP 密码；新密码被误判为掩码回填旧值——掩码/回填职责拆分 + Email 克隆；`configSave` 改原子写。
- **凭据安全**：手动任务用请求 context，qoder RT 一次性消费中途取消等于烧凭据——改独立生命周期。
- **前端**：自定义服务表单 ASI 截断导致不可用；`totp_secret` 被后端静默丢弃；导出 CSV 在配置 panel_key 后 401；`loadAll` 无错误处理；授权轮询重入泄漏；批量执行中按钮未禁用；积分条分母兜底等卫生项。

## [0.2.1] - 2026-11-29

### 新增
- **签到成功率统计**：`GET /api/stats?days=N`（按平台×类型：总数/成功/失败/成功率），历史弹窗顶部统计徽章。
- **邮件通知通道**：`webhook.email` SMTP 配置（465 隐式 TLS 手写握手 / 587 STARTTLS 走 net/smtp），与 webhook 并行异步发送；**Ethereal 实测 33 封发送 0 失败**。
- **批量任务过滤**：`POST /api/batch/start` 支持 `platform` / `group` 参数，面板「全部签到/余额」跟随当前平台筛选。
- **账号分组**：`Group` 字段 + 行内「分组」按钮（PATCH /group）+ 账号表分组列。
- **签到/任务历史记录**：90 天滚动 + `GET /api/history` 按天/账号/类型筛选 + 面板「历史」弹窗。
- **额度阈值告警**：`webhook.credit_thresholds`（platform→最低分），余额刷新后低于阈值告警（每账号每日一次去重）。
- **CSV 导出**：`GET /api/export/history.csv`（UTF-8 BOM）。
- **版本信息展示**：`/api/overview` 与 `/healthz` 返回 version，面板标题栏显示运行版本徽章。

### 修复
- 豆包 balance 空回执导致 `hub.RunTask` 解引用 panic（进程退出）。
- `ThresholdAlert` 漏发邮件通道；邮件发送成功无日志（实测不可观测）。
- 面板热应用写盘路径随 cwd 漂移（panel.New 改收绝对 cfgPath）。
- 非 Windows 构建的未使用 import 与测试文件缺 build tag（Linux vet 失败）。

### 文档
- README 双语同步全部能力；config.example.json 补 crons/email 示例段。

## [0.2.0] - 2026-11-29

### 新增
- **config 在线编辑**：面板「设置」弹窗 JSON 编辑 + `GET/POST /api/config`；敏感值（api_key / panel_key / webhook.secret）打码显示、保存时原值保留；`scheduler.*` / `webhook.*` / `workbuddy.*` 热生效（调度器 Reload 保留运行态、通知器热换配置、wb2api 地址/key 热更新），`listen / panel_key / data_dir / doubao.*` 返回需重启清单。
- **多时段签到**：`scheduler.checkin_times` 数组——按时点顺序逐个尝试（各自稳定抖动），签上即止；单值 `checkin_at` 行为不变（首轮 + 窗口补拉）。
- **通知模板**：`webhook.format` 支持 `json`（原样）/ `dingtalk`（钉钉机器人）/ `feishu`（飞书机器人）/ `telegram`（bot sendMessage，Secret 填 chat_id）。
- **自定义平台适配器**：`config.custom_services` 定义长尾平台 HTTP 签到（method/url/headers/body + `{{credential}}` 占位 + auth_style + success_keyword + fail_keywords → blocked + credits_path 点路径取积分，支持数组索引）；面板「添加账号 → 自定义服务」下拉选服务贴凭据即可入池。
- **死号复活**：`session_dead` 账号行内「复活」按钮——WorkBuddy 转发 wb2api `/revive` 后清本地标记，其它平台清标记恢复调度。

### 新增（本轮稍早）
- **凭据列 + 一键续期**：账号表「凭据」列（形态 + 剩余天数，≤3 天警示）；「续期」按钮（qoder RT 真实轮换，实测 +30 天）。
- **积分总览弹窗**：套餐/赠送/其它堆叠构成条 + 60 天内到期日历。
- **备注编辑**：行内「备注」→ PATCH label。
- **Webhook 通知**（见上轮）：only_alert 异常即报。
- **部署脚本 / README 双语与截图**（见上轮）。

- **Qoder 国际版适配器（P1-2）**：单 Provider 双 region；Intl 完整设备头（官方 runtime-info 真指纹，env 码按区，无客户端降级 os+hostname 不伪造）；授权 URL 无 redirect/machine_id、nonce 32-hex；quota 非 200 降级 `/api/v1/me/usage`。
- **豆包适配器（P3）**：Cookie 协议（sessionid 必需）；额度百分比制 + 会员到期；保活探针 + Set-Cookie 滑动续期回写；签到显式开关（默认关，工作版无此玩法）；710012001→session_dead、710010702→blocked。
- **本机 Cookie 自动导入（豆包）**：扫描豆包客户端 / Chrome / Edge / Brave（DPAPI + AES-GCM v10；v20 App-Bound 跳过；独占锁识别并引导 Edge 登录）。
- **`cmd/addqoder` / `cmd/adddoubao` 入池工具**。
- **真实环境验证**：PKCE 设备流全链路（CN + Intl 双区入池）、多平台同池 15 账号面板走查、qoder CN 真实续期 +30 天。
- **签到排障增强**：无可领活动时 RawCode 携带 campaign 判定字段摘要。
### 修复
- 批量任务接收 HTTP 请求 context 导致 handler 返回后批次瞬间假完成——批量生命周期改为独立 Background。
- Intl 活动头降级形态缺 hostname；`extractPath` 支持数组索引段。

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

[Unreleased]: https://github.com/wjf1/agent-account-hub/compare/v0.2.2...HEAD
[0.2.2]: https://github.com/wjf1/agent-account-hub/compare/v0.2.1...v0.2.2
[0.2.1]: https://github.com/wjf1/agent-account-hub/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/wjf1/agent-account-hub/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/wjf1/agent-account-hub/releases/tag/v0.1.0
