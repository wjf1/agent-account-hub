[English](README.en.md) | 简体中文

# agent-account-hub · 多平台 AI 编程工具账号池网关

> 统一管理 WorkBuddy / Qoder / 豆包等 AI 编程工具的账号池：积分签到、余额巡检、凭据保活、任务调度。**只管账号与积分，不做推理**——推理仍走各平台自己的网关。

![版本](https://img.shields.io/badge/version-0.2.0-blue) ![Go](https://img.shields.io/badge/Go-1.27.4-00ADD8) ![License](https://img.shields.io/badge/License-MIT-green)

多平台账号池网关 · 统一签到 / 积分 / 保活 · 单二进制 · Web 面板

![面板截图](docs/panel.png)

## 目录

- [为什么做这个](#为什么做这个)
- [功能特性](#功能特性)
- [架构](#架构)
- [快速开始](#快速开始)
- [配置](#配置)
- [API](#api)
- [风控红线](#风控红线)
- [Roadmap](#roadmap)
- [FAQ](#faq)
- [Contributing](#contributing)
- [License](#license)

## 为什么做这个

GitHub 上「多平台签到」要么是桌面切号器（Rust/Tauri，MIT 或非商用），要么是推理网关附属的签到（Agent2API），要么是小众纯签到脚本。**「Go 单二进制 + Web 面板 + 积分多维看板 + 推理与账号分离 + Provider 可扩展」这个组合没有现成的**。

设计上的三个关键决定：

1. **推理与账号分离**——hub 不碰推理流量。magpie / wb2api 的链路不动，hub 只做账号侧。
2. **WorkBuddy 走代理模式**——通过 HTTP 调已部署的 wb2api 管理接口，不自己持有 WorkBuddy 凭据。凭据刷新只由 wb2api 一方负责，杜绝两个进程抢刷同一个 refresh token 导致的双花失效。
3. **Provider 可扩展**——新增平台 = 实现四方法接口 + 注册，不动调度器与面板。

## 功能特性

- ✅ **Provider 契约**：`Login / Refresh / Run / Balance` 四方法接口，`Registry` 注册。
- ✅ **统一结果语义**：七态（`success / already / blocked / rate_limited / pending / session_dead / unknown`），面板只认这七种。
- ✅ **调度器**：每日首轮 + 每账号稳定随机抖动；窗口补拉（只处理未签账号）；余额定时刷新；单账号任务串行。
- ✅ **WorkBuddy 接入**：代理模式，从 wb2api 只读同步账号，签到 / 余额 / 保活透传。
- ✅ **Web 面板**：KPI 总览、账号池表（平台筛选 / 状态 / 积分条 / 行内操作）、全部签到、同步、环形日志。
- ✅ **凭据加密**：AES-256-GCM 密封落盘，原子写，密钥不入库。
- ✅ **零依赖**：纯 Go 标准库，单二进制，前端 go:embed。
- 🚧 Qoder（P1）/ 豆包（P3）适配器——协议已调研，待实现。

## 架构

```
客户端 ──► wb2api :7863（推理网关，不变）

┌────────────── agent-account-hub（:7870 回环）──────────────┐
│  Provider 层（Go interface，每平台一个包）                    │
│  ┌────────────┬──────────────┬──────────────┐             │
│  │ workbuddy  │ qoder (P1)   │ doubao (P3)  │             │
│  │ HTTP 调 wb2api│ 原生协议   │ Cookie 协议  │             │
│  └────────────┴──────────────┴──────────────┘             │
│  统一任务模型：Checkin / Claim / Keepalive / Balance / Growth│
│  调度器：每日首轮 + 稳定抖动 · 窗口补拉 · 单账号串行          │
│  存储：accounts.json（凭据 AES-GCM）+ snapshots.json（30 天）│
│  面板：KPI + 账号池 + 日志                                   │
└────────────────────────────────────────────────────────────┘
```

## 快速开始

**前提**：Go 1.27.4+（`go.mod` 的 `toolchain` 会自动下载）；若要接入 WorkBuddy，需已部署 [wb2api](https://github.com/wjf1/workbuddy2api-panel)（默认 `127.0.0.1:7863`）。

```bash
# 1. 克隆并构建
git clone https://github.com/wjf1/agent-account-hub.git
cd agent-account-hub
go build -o aah.exe ./cmd/hub

# 2. 配置（填入 wb2api 的 api_key）
cp config.example.json config.json

# 3. 运行
./aah.exe -config config.json
# 面板：http://127.0.0.1:7870/
```

启动后 hub 会自动从 wb2api 同步账号进池。点「余额」可刷新单个账号积分，点「全部签到」触发全池签到。

## 配置

`config.json` 字段：

| 字段 | 默认 | 说明 |
|---|---|---|
| `listen` | `127.0.0.1:7870` | 监听地址。**建议保持回环**；非回环必须配 `panel_key` |
| `data_dir` | `data` | 数据目录（`accounts.json` / `snapshots.json` / `master.key`）。**JSON 里用正斜杠** |
| `panel_key` | 空 | 面板 API Key；非回环监听时必填 |
| `scheduler.checkin_at` | `00:05` | 每日签到时点（东八区，`HH:MM`） |
| `scheduler.jitter_max` | `20` | 时点抖动上限（分钟）；`0` 关闭抖动 |
| `scheduler.catchup_gap_min` | `10` | 窗口补拉间隔（分钟） |
| `scheduler.catchup_rounds` | `6` | 窗口补拉最大轮数；`0` 关闭补拉 |
| `scheduler.balance_at` | `00:30` | 每日余额刷新起点 |
| `scheduler.balance_interval_min` | `60` | 余额刷新间隔（分钟）；`0` 只刷一次 |
| `workbuddy.base_url` | `http://127.0.0.1:7863` | wb2api 地址 |
| `workbuddy.api_key` | 空 | 与 wb2api `config.json` 的 `api_key` 一致 |
| `workbuddy.sync_enabled` | `true` | 启动时自动从 wb2api 同步账号 |

## API

所有 `/api/*` 返回 JSON；鉴权见上表 `panel_key`。

| Method | Path | 说明 |
|---|---|---|
| GET | `/healthz` | 探活（免鉴权） |
| GET | `/api/overview` | KPI + 平台列表 + 调度器状态 |
| GET | `/api/accounts?platform=workbuddy` | 账号列表（不含凭据） |
| POST | `/api/accounts/{id}/run/{checkin\|balance\|keepalive}` | 手动触发任务 |
| POST | `/api/accounts/{id}/enable` / `disable` | 启用 / 停用 |
| POST | `/api/sync` | 从 wb2api 同步账号 |
| GET | `/api/logs` | 环形日志（最新在前） |

## 风控红线

- **签到时点随机抖动**，避免全池同一秒打上游。
- **多账号操作间隔 ≥3s**（WorkBuddy 适配器内置）。
- **单账号连续失败即冷却**；命中 403 / 11140 归 `blocked` 不重试；`session_dead` 停止调度直到重登。
- **凭据只落本机**，面板默认回环，API 响应不含凭据。
- 本工具仅用于管理**本人有权使用的账号**，使用前请阅读各平台服务条款；封号 / 积分清零等后果自负。

## Roadmap

- **P1** Qoder（中国版 / 国际版）：PKCE 登录、campaign 活动领取、额度、refresh token 轮换续期。
- **P2** 任务中心（跨平台待办聚合）、积分趋势图、Webhook 通知、账号标签。
- **P3** 豆包：额度巡检 + 保活（签到可选，风控最严）。

## FAQ

**Q：为什么 WorkBuddy 不直接调腾讯接口，而要经过 wb2api？**
A：凭据刷新只能有一方负责。hub 和 wb2api 各刷一次同一个 refresh token，会让 token 轮换错位导致账号掉线。代理模式把刷新权收口在 wb2api。

**Q：面板打开是空白 / 401？**
A：如果 `listen` 不是回环地址，必须配 `panel_key` 并在面板右上角输入；回环地址免鉴权。

**Q：签到没触发？**
A：看「运行日志」与账号状态。`cooldown` 表示限流冷却中，`session_dead` 表示凭据失效需重登，`blocked` 表示平台明确拒绝（不重试）。

## Contributing

欢迎 Issue 与 PR。开发约定见 [AGENTS.md](AGENTS.md)，当前进展与待办见 [HANDOFF.md](HANDOFF.md)。

## License

[MIT](LICENSE) © 2026 wjf1
