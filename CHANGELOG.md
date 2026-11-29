# Changelog

本文件记录本项目所有值得注意的变更，格式遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

## [Unreleased]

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
