面板与账号管理的小步快跑版本：历史记录 / 成功率统计 / 阈值告警 / 邮件通道 / cron 编排 / 分组 / 在线配置 / TOTP 过码，以及一系列实测暴露的缺陷修复。

### 新增

- **签到/任务历史记录**：每次执行落结构化记录（时间/账号/类型/状态/消息），滚动保留 90 天；`GET /api/history` 按天/账号/类型筛选；面板「历史」弹窗
- **签到成功率统计**：`GET /api/stats`（按平台×类型），历史弹窗顶部统计徽章（≥90% 绿 / ≥60% 橙 / 其余红）
- **额度阈值告警**：`webhook.credit_thresholds`（platform → 最低分），余额刷新后低于阈值告警，每账号每日一次去重
- **邮件通知通道**：`webhook.email` SMTP 配置（465 隐式 TLS 手写握手 / 587 STARTTLS），与 webhook 并行异步发送；**Ethereal 实测 33 封发送 0 失败**
- **cron 定时任务编排**：`scheduler.crons`（5 字段表达式，`*/n` / 区间 / 列表 / 7=周日；东八区），到点对匹配平台/分组的账号执行任务——类青龙面板
- **账号分组**：`Group` 字段 + 行内「分组」按钮 + 表格分组列；批量任务支持按平台/分组过滤
- **config 在线编辑**：`GET/POST /api/config`（敏感值打码回填），`scheduler.*` / `webhook.*` / `workbuddy.*` 热生效，需重启字段明确提示；面板「设置」JSON 弹窗
- **TOTP 动态过码**（差异化支点 2）：`internal/totp` 实现 RFC 6238（SHA1/256/512），**RFC 附录 B 全部 18 条官方测试向量验证通过**；自定义平台凭据可选 `totp_secret`，签到自动生成动态码注入 `{{totp}}` 占位符
- **版本信息展示**：`/api/overview` 与 `/healthz` 返回版本号（SSOT = `internal/version` 包），面板标题栏显示运行版本徽章
- **CSV 导出**：`GET /api/export/history.csv`（UTF-8 BOM，Excel 兼容）
- **README 双语同步**：功能清单 / API 表 / Roadmap 对齐全部能力；config.example.json 补 crons/email 示例

### 修复

- 豆包 balance 空回执导致 `hub.RunTask` 解引用 panic（进程退出）
- `ThresholdAlert` 漏发邮件通道；邮件发送成功无日志（实测不可观测）
- **面板热应用写盘路径随 cwd 漂移**（panel.New 改收绝对 cfgPath，热应用永远落正确文件——data_dir 同类坑的第二处）
- 批量任务误用 HTTP 请求 context 导致批次瞬间假完成
- 非 Windows 构建的未使用 import 与测试文件缺 build tag（Linux CI 失败）
- `StartBatchFiltered` 返回过滤后的 total 而非候选全集数量

### 安全

- 工具链保持 go1.27.4（govulncheck 无漏洞）；凭据 AES-256-GCM 密封 + 原子写不变

### 风控与合规

- 签到抖动 / 账号间隔 / blocked 不重试 / 失效停调度等红线不变；仅支持管理本人有权使用的账号

**全文变更记录见 [CHANGELOG.md](https://github.com/wjf1/agent-account-hub/blob/main/CHANGELOG.md)。**
