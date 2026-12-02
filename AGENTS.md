# AGENTS.md — agent-account-hub

> 本文件是**索引**。改代码前按下面的指针读完对应文件，不要只看这里。

## 改代码前必读

| 要改什么 | 先读 |
|---|---|
| 任何代码 | `LESSONS.md`（真实踩过的坑，三段式：规则 → 证据 → Seen N×） |
| 任何代码 | `docs/code-standards.md`（稳定约束，表格：规则 \| 评审者看什么） |
| 架构 / 最近变更 / 待办 | `HANDOFF.md`（新会话接手第一份读这个） |
| 版本历史 | `CHANGELOG.md` |

## 项目概览

`agent-account-hub` 是**多平台 AI 编程工具账号池网关**：统一管理 WorkBuddy / Qoder / 豆包等平台的账号，做积分签到、余额巡检、凭据保活与任务调度。**它不是推理网关**——推理仍走各自的 API 网关（如 wb2api :7863），hub 只管账号与积分。

核心抽象：`provider.Provider` 接口（`Login / Refresh / Run / Balance`）+ `core.TaskResult` 七态结果语义（`success / already / blocked / rate_limited / pending / session_dead / unknown`）。新增平台 = 实现接口 + 注册，不动调度器与面板。

## 构建与测试命令

```bash
go build ./...                 # 编译
go vet ./...                    # 静态检查
go test ./... -count=1          # 全量测试（Windows 无 gcc，不要加 -race）
gofmt -l .                      # 格式检查（CI 门禁，必须为空）
go run ./cmd/hub -config config.json   # 本地运行
go run ./cmd/hub -version               # 版本号
```

工具链由 `go.mod` 的 `toolchain` 指令钉在 **go1.27.4**（含标准库安全补丁），首次构建会自动下载。发布前跑 `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` 必须为 `No vulnerabilities found`。

## 目录结构

```
cmd/hub/              入口（main.go 装配、log.go 多路日志）
cmd/addqoder|adddoubao/  CLI 入池工具
internal/core/        领域模型：Platform / Region / TaskKind / Status 七态 / Balance / Window
internal/provider/    Provider 接口与 Registry
internal/providers/   各平台适配器（workbuddy/ 代理模式 + 网关透传；qoder/ doubao/ custom/）
internal/scheduler/   调度器（每日首轮 + 稳定抖动 + 窗口补拉 + cron 编排 + 单账号串行）
internal/store/       存储（账号 / 快照 / 历史，凭据 AES-256-GCM 密封，原子写，文件锁）
internal/hub/         装配层（Runner 实现、从 wb2api 同步账号、阈值告警、配置）
internal/panel/       Web 面板（JSON API + go:embed 前端 + 网关透传 + 环形日志 + 内容指纹缓存）
internal/notify/      通知（webhook / 钉钉 / 飞书 / Telegram / SMTP）
internal/totp/        RFC 6238 动态码
```

## 测试要求

- 每个包至少有行为钉子测试；调度器用 `Now` 变量注入固定时钟，测试不得依赖真实时间。
- Provider 测试用 `httptest.Server` 模拟上游，**不得访问真实网络**。
- 前端改动必须过 `frontend_test.go` 三件套 + `assets_test.go`（指纹缓存）。
- UI 交互改动交付前必须真实浏览器点击走查（chrome-devtools MCP）+ 祖先链断言，详见 `docs/code-standards.md` §前端。

## 提交与发布

- 分支 `main`；提交信息 Conventional Commits（`feat:` / `fix:` / `docs:` / `test:` / `chore:`）。正文写清跑了什么测试、哪个测试在无此改动时失败。
- 变更记录写 `CHANGELOG.md` 的 `[Unreleased]`（Keep a Changelog 六类）；功能变更同步修订 README（双语）。
- `HANDOFF.md` 第 4/5 模块（最近变更 / 待办）每次交付必须更新。
- 打 Tag 走四文档门禁（版本文件 `internal/version/version.go` 的 `Version` 常量 / CHANGELOG / README / HANDOFF）。
- **新踩的坑写进 `LESSONS.md`**（三段式 + Seen 计数），重复 3 天以上的晋升到 `docs/code-standards.md`。
