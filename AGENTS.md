# AGENTS.md — agent-account-hub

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
internal/core/        领域模型：Platform / Region / TaskKind / Status 七态 / Balance / Window
internal/provider/    Provider 接口与 Registry
internal/providers/   各平台适配器（workbuddy/ 代理模式；qoder/ doubao/ 预留）
internal/scheduler/   调度器（每日首轮 + 稳定抖动 + 窗口补拉 + 单账号串行）
internal/store/       存储（账号 / 快照，凭据 AES-256-GCM 密封，原子写）
internal/hub/         装配层（Runner 实现、从 wb2api 同步账号、配置）
internal/panel/       Web 面板（JSON API + go:embed 前端 + 环形日志）
```

## 代码风格约定

- **Go 标准风格**：gofmt 必须干净；注释写「为什么」不写「做什么」；导出符号必须有 doc comment。
- **错误不泄漏平台细节**：Provider 必须把平台返回码映射到 `core.Status`，调度器与面板不感知平台状态码。
- **凭据只存 `store`**：任何包不得把 Secret 写进日志、错误信息或 API 响应；面板视图 `accountView` 不含凭据字段。
- **原子写**：所有落盘走 `writeFileAtomic`（临时文件 + rename），禁止直接 `os.WriteFile` 覆盖已有数据文件。
- **前端**：原生 JS 单文件，无依赖、无构建链；`index.html` 的 `id` 全局唯一（`TestIndexHTMLUniqueIDs` 门禁）；不得有内联事件（CSP）。
- **长文件拆分**：单次写入超过 ~250 行的文件容易被截断损坏，新文件按职责拆成多个 ≤200 行的文件。
- **禁止在 bash 内联脚本里写反引号或 `$()`**：`node -e "..."` 双引号串里的反引号会被 bash 当命令替换执行、`$()` 被当参数展开——内容被静默吃空（本仓库已因此损坏过 app.js、server.go、config.go、CHANGELOG.md、提交信息共 5 处，其中几处当场没发现）。**凡是内容含反引号、`$(`、`'f'` 字面量的补丁一律写成 `scripts/*.cjs` 文件再 `node` 执行，用完删除**；提交信息同理——含反引号的 commit message 先写进文件再 `git commit -F`。改完必须 `node --check`（JS）/ `go build`（Go）/ 读回文件确认内容完整。
- **后台启动必须用绝对路径**：Bash 工具的 cwd 在命令间重置，`./aah.exe` 相对路径会找不到文件；`config.json` 的 `data_dir` 已固定为绝对路径 `F:/AI/agent-account-hub/data`，任何启动方式都不会再漂移。

## 测试要求

- 每个包至少有行为钉子测试；调度器用 `Now` 变量注入固定时钟，测试不得依赖真实时间。
- Provider 测试用 `httptest.Server` 模拟上游，**不得访问真实网络**。
- 前端改动必须过 `frontend_test.go` 三件套（id 唯一 / id 引用存在 / 无内联事件）。
- UI 交互改动交付前必须真实浏览器点击走查（chrome-devtools MCP）+ 祖先链断言。

## 提交与发布

- 分支 `main`；提交信息 Conventional Commits（`feat:` / `fix:` / `docs:` / `test:` / `chore:`）。
- 变更记录写 `CHANGELOG.md` 的 `[Unreleased]`（Keep a Changelog 六类）；功能变更同步修订 README。
- `HANDOFF.md` 第 4/5 模块（最近变更 / 待办）每次交付必须更新。
- 打 Tag 走四文档门禁（版本文件 `cmd/hub/main.go` 的 `version` 常量 / CHANGELOG / README / HANDOFF）。
