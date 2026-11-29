// 一次性补丁：邮件通道 + stats API + 批量过滤。用后即删。
const fs = require('fs');
const B = '\x60';

// 1) notify：EmailConfig + 邮件发送
let n = fs.readFileSync('internal/notify/notify.go', 'utf8');
if (!n.includes('EmailConfig')) {
  // EmailConfig 定义（新文件 email.go 承载发送逻辑；Config 字段加进 notify.go）
  n = n.replace(
    '\tCreditThresholds map[string]float64 ' + B + 'json:"credit_thresholds"' + B,
    '\tCreditThresholds map[string]float64 ' + B + 'json:"credit_thresholds"' + B + '\n' +
    '\t// Email 是邮件通道（与 webhook 并行；Enabled 且配置完整才发送）。\n' +
    '\tEmail *EmailConfig ' + B + 'json:"email"' + B
  );
  n = n.replace(
    '\tgo n.sendWith(cfg, p) // 异步：不阻塞调度器',
    '\tgo n.sendWith(cfg, p) // 异步：不阻塞调度器\n' +
    '\tif e := cfg.Email; e != nil && e.Enabled {\n' +
    '\t\tgo n.sendEmail(cfg, p) // 邮件通道并行\n' +
    '\t}'
  );
  fs.writeFileSync('internal/notify/notify.go', n);
  console.log('notify email field added');
}

// email.go：EmailConfig + sendEmail
let em = fs.readFileSync('internal/notify/email.go', 'utf8');
if (!em) {
  em = [
    'package notify',
    '',
    'import (',
    '\t"encoding/json"',
    '\t"fmt"',
    '\t"net/smtp"',
    '\t"strings"',
    '\t"time"',
    '',
    '\t"github.com/wjf1/agent-account-hub/internal/core"',
    ')',
    '',
    '// EmailConfig 是 SMTP 邮件通道配置。',
    'type EmailConfig struct {',
    '\tEnabled bool   ' + B + 'json:"enabled"' + B,
    '\tHost    string ' + B + 'json:"host"' + B + '  // 如 smtp.qq.com:465 或 smtp.gmail.com:587',
    '\tUser    string ' + B + 'json:"user"',
    '\tPass    string ' + B + 'json:"pass"',
    '\tTo      string ' + B + 'json:"to"' + B + '   // 收件人，多个逗号分隔',
    '',
    '// complete 校验配置完整性。',
    'func (e *EmailConfig) complete() bool {',
    '\treturn e != nil && e.Enabled && e.Host != "" && e.User != "" && e.Pass != "" && e.To != ""',
    '}',
    '',
    '// sendEmail 发送告警邮件（失败只记日志，不重试）。',
    'func (n *Notifier) sendEmail(cfg Config, p Payload) {',
    '\te := cfg.Email',
    '\tif !e.complete() {',
    '\t\treturn',
    '\t}',
    '\tsubject := "[agent-account-hub] " + p.Platform + " " + p.Account + " " + p.Status',
    '\tbody := time.Now().Format("2006-01-02 15:04:05") + "\\n平台: " + p.Platform +',
    '\t\t"\\n账号: " + p.Account + "\\n任务: " + p.Kind + "\\n状态: " + p.Status +',
    '\t\t"\\n详情: " + p.Message',
    '\tmsg := strings.Join([]string{',
    '\t\t"From: " + e.User,',
    '\t\t"To: " + e.To,',
    '\t\t"Subject: " + subject,',
    '\t\t"MIME-Version: 1.0",',
    '\t\t"Content-Type: text/plain; charset=UTF-8",',
    '\t\t"",',
    '\t\tbody,',
    '\t}, "\\r\\n")',
    '\ttos := strings.Split(e.To, ",")',
    '\tfor i := range tos {',
    '\t\ttos[i] = strings.TrimSpace(tos[i])',
    '\t}',
    '\t// host 需带端口（smtp.Sendable 按此协商 STARTTLS；465 隐式 TLS 用 EmailHost 拆分处理）。',
    '\tvar auth smtp.Auth',
    '\tvar addr string',
    '\tif strings.HasSuffix(e.Host, ":465") {',
    '\t\taddr = strings.TrimSuffix(e.Host, ":465")',
    '\t\tauth = smtp.PlainAuth("", e.User, e.Pass, addr)',
    '\t\tif err := sendSSL(addr, e.User, e.Pass, e.User, tos, []byte(msg)); err != nil {',
    '\t\t\tn.log.Warn("邮件发送失败(SSL)", "err", err)',
    '\t\t}',
    '\t\treturn',
    '\t}',
    '\taddr = e.Host',
    '\tauth = smtp.PlainAuth("", e.User, e.Pass, hostOnly(addr))',
    '\tif err := smtp.SendMail(addr, auth, e.User, tos, []byte(msg)); err != nil {',
    '\t\tn.log.Warn("邮件发送失败", "err", err)',
    '\t}',
    '}',
    '',
    '// hostOnly 去掉端口保留主机名（PlainAuth 的 domain 参数）。',
    'func hostOnly(hostPort string) string {',
    '\tif i := strings.LastIndex(hostPort, ":"); i >= 0 {',
    '\t\treturn hostPort[:i]',
    '\t}',
    '\treturn hostPort',
    '}',
    '',
    '// sendSSL 465 端口的隐式 TLS 发送（net/smtp 不内置）。',
    'func sendSSL(addr, user, pass, from string, tos []string, msg []byte) error {',
    '\tconn, err := tlsDial(addr)',
    '\tif err != nil {',
    '\t\treturn err',
    '\t}',
    '\tclient, err := smtp.NewClient(conn, addr)',
    '\tif err != nil {',
    '\t\t_ = conn.Close()',
    '\t\treturn err',
    '\t}',
    '\tdefer client.Close()',
    '\tauth := smtp.PlainAuth("", user, pass, addr)',
    '\tif ok, _ := client.Extension("AUTH"); ok {',
    '\t\tif err = client.Auth(auth); err != nil {',
    '\t\t\treturn fmt.Errorf("auth: %w", err)',
    '\t\t}',
    '\t}',
    '\tif err = client.Mail(from); err != nil {',
    '\t\treturn err',
    '\t}',
    '\tfor _, to := range tos {',
    '\t\tif err = client.Rcpt(to); err != nil {',
    '\t\t\treturn err',
    '\t\t}',
    '\t}',
    '\tw, err := client.Data()',
    '\tif err != nil {',
    '\t\treturn err',
    '\t}',
    '\tif _, err = w.Write(msg); err != nil {',
    '\t\t_ = w.Close()',
    '\t\treturn err',
    '\t}',
    '\tif err = w.Close(); err != nil {',
    '\t\treturn err',
    '\t}',
    '\treturn client.Quit()',
    '}',
    '',
    '// JSON 序列化引用（避免 unused import 检查噪音）。',
    'var _ = json.Marshal',
    'var _ = core.PlatformWorkBuddy',
  ].join('\n');
  fs.writeFileSync('internal/notify/email.go', em);
  console.log('email.go written');
}

// 2) stats API
let lc = fs.readFileSync('internal/panel/lifecycle.go', 'utf8');
if (!lc.includes('apiStats')) {
  lc += [
    '',
    '// apiStats GET /api/stats?days=7：按平台×类型的成功率统计。',
    'func (s *Server) apiStats(w http.ResponseWriter, r *http.Request) {',
    '\tdays := atoiDefault(r.URL.Query().Get("days"), 7)',
    '\twriteJSON(w, http.StatusOK, map[string]any{"ok": true, "days": days, "stats": s.h.Store().HistoryStats(days)})',
    '}',
  ].join('\n');
  fs.writeFileSync('internal/panel/lifecycle.go', lc);
  console.log('stats api added');
}

// 3) 批量过滤：hub.StartBatch 加 opts
let b = fs.readFileSync('internal/hub/batch.go', 'utf8');
if (!b.includes('batchOpts')) {
  b = b.replace(
    '// StartBatch 启动一批任务；已有批次在跑时返回 false。\n// 批量生命周期独立于 HTTP 请求（后台 goroutine 用 Background），停止只经 StopBatch。\nfunc (h *Hub) StartBatch(kind string, ids []string) (int, bool) {',
    '// BatchOpts 是批量任务的过滤条件（空 = 全部）。\ntype BatchOpts struct {\n\tPlatform string `json:"platform,omitempty"`\n\tGroup    string `json:"group,omitempty"`\n}\n\n// StartBatch 启动一批任务；已有批次在跑时返回 false。\n// 批量生命周期独立于 HTTP 请求（后台 goroutine 用 Background），停止只经 StopBatch。\nfunc (h *Hub) StartBatch(kind string, ids []string) (int, bool) {\n\treturn h.StartBatchFiltered(kind, ids, BatchOpts{})\n}\n\n// StartBatchFiltered 按平台/分组过滤后启动（ids 是候选全集）。\nfunc (h *Hub) StartBatchFiltered(kind string, ids []string, opts BatchOpts) (int, bool) {'
  );
  b = b.replace(
    '\th.batch.seq++\n\titems := make([]batchItem, 0, len(ids))\n\tfor _, id := range ids {',
    '\th.batch.seq++\n\titems := make([]batchItem, 0, len(ids))\n\tfor _, id := range ids {\n\t\ta, ok := h.st.Get(id)\n\t\tif ok {\n\t\t\tif opts.Platform != "" && string(a.Platform) != opts.Platform {\n\t\t\t\tcontinue\n\t\t\t}\n\t\t\tif opts.Group != "" && a.Group != opts.Group {\n\t\t\t\tcontinue\n\t\t\t}\n\t\t}'
  );
  fs.writeFileSync('internal/hub/batch.go', b);
  console.log('batch filter added');
}
let bp = fs.readFileSync('internal/panel/batch.go', 'utf8');
if (!bp.includes('Platform `json')) {
  bp = bp.replace(
    '\tvar body struct {\n\t\tKind string `json:"kind"`\n\t}',
    '\tvar body struct {\n\t\tKind     string `json:"kind"`\n\t\tPlatform string `json:"platform,omitempty"`\n\t\tGroup    string `json:"group,omitempty"`\n\t}'
  );
  bp = bp.replace(
    '\tseq, ok := s.h.StartBatch(body.Kind, ids)',
    '\tseq, ok := s.h.StartBatchFiltered(body.Kind, ids, hub.BatchOpts{Platform: body.Platform, Group: body.Group})'
  );
  bp = bp.replace(
    '\t"github.com/wjf1/agent-account-hub/internal/core"',
    '\t"github.com/wjf1/agent-account-hub/internal/core"\n\t"github.com/wjf1/agent-account-hub/internal/hub"'
  );
  fs.writeFileSync('internal/panel/batch.go', bp);
  console.log('batch handler patched');
}

// 4) stats route
let r = fs.readFileSync('internal/panel/routes.go', 'utf8');
if (!r.includes('/api/stats')) {
  r = r.replace(
    '\ts.mux.HandleFunc("GET /api/history", s.apiHistory)',
    '\ts.mux.HandleFunc("GET /api/history", s.apiHistory)\n\ts.mux.HandleFunc("GET /api/stats", s.apiStats)'
  );
  fs.writeFileSync('internal/panel/routes.go', r);
  console.log('stats route added');
}

// 5) 前端：历史弹窗顶部统计 + 全部按钮传当前平台筛选
let j = fs.readFileSync('internal/panel/app.js', 'utf8');
if (!j.includes('loadStats')) {
  j = j.replace(
    "  function loadHistory() {",
    "  function loadStats() {\n" +
    "    api('GET', '/api/stats?days=' + $('histDays').value).then(function (r) {\n" +
    "      var stats = r.json.stats || [];\n" +
    "      $('histStats').innerHTML = stats.length\n" +
    "        ? stats.map(function (s) {\n" +
    "            var pct = Math.round(s.rate * 100);\n" +
    "            var cls = pct >= 90 ? 'res-ok' : pct >= 60 ? 'res-warn' : 'res-bad';\n" +
    "            return '<span class=\"gtag\">' + esc(s.platform) + ' ' + esc(s.kind) + ' ' + pct + '%（' + s.ok + '/' + s.total + '）</span> ';\n" +
    "          }).join('')\n" +
    "        : '<span class=\"res-mute\">暂无统计</span>';\n" +
    "    }).catch(function () {});\n" +
    "  }\n" +
    "  function loadHistory() {"
  );
  j = j.replace(
    "      histLoaded = true;\n    }\n    loadHistory();",
    "      histLoaded = true;\n    }\n    loadHistory();\n    loadStats();"
  );
  j = j.replace(
    "  $('histDays').addEventListener('change', loadHistory);",
    "  $('histDays').addEventListener('change', function () { loadHistory(); loadStats(); });"
  );
  // startBatch 传当前平台筛选
  j = j.replace(
    "    api('POST', '/api/batch/start', { kind: kind }).then(function (r) {",
    "    var payload = { kind: kind };\n" +
    "    if (state.filter) payload.platform = state.filter;\n" +
    "    api('POST', '/api/batch/start', payload).then(function (r) {"
  );
  fs.writeFileSync('internal/panel/app.js', j);
  console.log('frontend patched');
}

// 6) index.html：histStats 容器
let h = fs.readFileSync('internal/panel/index.html', 'utf8');
if (!h.includes('histStats')) {
  h = h.replace(
    '    <div id="histBox" style="max-height:420px;overflow:auto"></div>',
    '    <div id="histStats" style="margin:6px 0"></div>\n    <div id="histBox" style="max-height:420px;overflow:auto"></div>'
  );
  fs.writeFileSync('internal/panel/index.html', h);
  console.log('histStats container added');
}
