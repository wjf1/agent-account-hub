// 一次性补丁：阈值告警 + history/group/导出 API + 账号 Group 字段。用后即删。
const fs = require('fs');
const B = '\x60';

// 1) notify.Config 加 CreditThresholds + ThresholdAlert
let n = fs.readFileSync('internal/notify/notify.go', 'utf8');
if (!n.includes('CreditThresholds')) {
  n = n.replace(
    '\tFormat string ' + B + 'json:"format"' + B,
    '\tFormat string ' + B + 'json:"format"' + B + '\n' +
    '\t// CreditThresholds 是各平台的积分最低阈值（platform → 最低值）；\n' +
    '\t// 余额刷新后低于阈值触发告警（每账号每日最多一次，防刷屏）。\n' +
    '\tCreditThresholds map[string]float64 ' + B + 'json:"credit_thresholds"' + B
  );
  // ThresholdAlert 方法
  n = n.replace(
    '// isAlerting 判断状态是否值得告警。',
    '// ThresholdAlert 推送额度低于阈值告警。\nfunc (n *Notifier) ThresholdAlert(platform core.Platform, label string, total, threshold float64) {\n\tcfg := n.snapshot()\n\tif !cfg.Enabled || cfg.URL == "" {\n\t\treturn\n\t}\n\tgo n.sendWith(cfg, Payload{\n\t\tEvent: "credit_below_threshold", Platform: string(platform), Account: label,\n\t\tKind: "balance", Status: "alert",\n\t\tMessage: "积分 " + floatStr(total) + " 低于阈值 " + floatStr(threshold), At: time.Now(),\n\t})\n}\n\n// floatStr 简洁数值格式。\nfunc floatStr(f float64) string {\n\treturn strconv.FormatFloat(f, 'f', -1, 64)\n}\n\n// isAlerting 判断状态是否值得告警。'
  );
  n = n.replace('\t"net/http"\n\t"sync"', '\t"net/http"\n\t"strconv"\n\t"sync"');
  fs.writeFileSync('internal/notify/notify.go', n);
  console.log('notify thresholds added');
}

// 2) store Account 加 Group + SetGroup
let m = fs.readFileSync('internal/store/model.go', 'utf8');
if (!m.includes('Group ')) {
  m = m.replace(
    '\tLabel     string        ' + B + 'json:"label"' + B,
    '\tLabel     string        ' + B + 'json:"label"' + B + '\n\tGroup     string        ' + B + 'json:"group,omitempty"' + B
  );
  fs.writeFileSync('internal/store/model.go', m);
  console.log('account Group added');
}
let ac = fs.readFileSync('internal/store/accounts.go', 'utf8');
if (!ac.includes('func (s *Store) SetGroup')) {
  ac = ac.replace(
    '// SetLabel 更新账号备注名。',
    '// SetGroup 更新账号分组（空串=未分组）。\nfunc (s *Store) SetGroup(id, group string) error {\n\ts.mu.Lock()\n\tdefer s.mu.Unlock()\n\ta, ok := s.accounts[id]\n\tif !ok {\n\t\treturn ErrNotFound\n\t}\n\ta.Group = group\n\ta.UpdatedAt = time.Now()\n\treturn s.flushAccounts()\n}\n\n// SetLabel 更新账号备注名。'
  );
  fs.writeFileSync('internal/store/accounts.go', ac);
  console.log('SetGroup added');
}

// 3) panel：history/导出/分组 API
let p = fs.readFileSync('internal/panel/lifecycle.go', 'utf8');
if (!p.includes('apiHistory')) {
  p += `
// apiHistory GET /api/history?days=7&account=&kind=：历史记录（时间倒序）。
func (s *Server) apiHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	days := atoiDefault(q.Get("days"), 7)
	recs := s.h.Store().ListHistory(days, q.Get("account"), q.Get("kind"))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "records": recs, "count": len(recs)})
}

// historyExport GET /api/export/history.csv：CSV 导出。
func (s *Server) historyExport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	days := atoiDefault(q.Get("days"), 30)
	recs := s.h.Store().ListHistory(days, q.Get("account"), q.Get("kind"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=history.csv")
	// UTF-8 BOM 让 Excel 正确识别中文。
	_, _ = w.Write([]byte("\\xef\\xbb\\xbf"))
	_, _ = w.Write([]byte("time,label,platform,kind,status,message\\n"))
	for _, rec := range recs {
		line := rec.At.Format("2006-01-02 15:04:05") + "," +
			csvCell(rec.Label) + "," + string(rec.Platform) + "," + string(rec.Kind) + "," +
			string(rec.Status) + "," + csvCell(rec.Message) + "\\n"
		_, _ = w.Write([]byte(line))
	}
}

// setGroup PATCH /api/accounts/{id}/group {"group": "..."}。
func (s *Server) setGroup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Group string `json:"group"`
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 4<<10))
	if err != nil || json.Unmarshal(b, &body) != nil {
		errJSON(w, http.StatusBadRequest, "请求体非法")
		return
	}
	if err := s.h.Store().SetGroup(r.PathValue("id"), strings.TrimSpace(body.Group)); err != nil {
		errJSON(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// atoiDefault 字符串转 int，失败用默认值。
func atoiDefault(s string, def int) int {
	if s == "" {
		return def
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return def
		}
		n = n*10 + int(c-'0')
	}
	if n == 0 {
		return def
	}
	return n
}

// csvCell CSV 单元格转义（含逗号/引号/换行时加引号）。
func csvCell(s string) string {
	if strings.ContainsAny(s, ",\\"\\n") {
		return "\\"" + strings.ReplaceAll(s, "\\"", "\\"\\"") + "\\""
	}
	return s
}
`;
  fs.writeFileSync('internal/panel/lifecycle.go', p);
  console.log('lifecycle api added');
}

// 4) accountView 加 Group
let sv = fs.readFileSync('internal/panel/server.go', 'utf8');
if (!sv.includes('Group ')) {
  sv = sv.replace(
    '\tCredKind    string                        ' + B + 'json:"cred_kind,omitempty"' + B,
    '\tCredKind    string                        ' + B + 'json:"cred_kind,omitempty"' + B + '\n' +
    '\tGroup       string                        ' + B + 'json:"group,omitempty"' + B
  );
  sv = sv.replace(
    '\t\tCredKind:    credKind(a),',
    '\t\tCredKind:    credKind(a),\n\t\tGroup:       a.Group,'
  );
  fs.writeFileSync('internal/panel/server.go', sv);
  console.log('view Group added');
}

// 5) routes
let r = fs.readFileSync('internal/panel/routes.go', 'utf8');
if (!r.includes('/api/history')) {
  r = r.replace(
    '\ts.mux.HandleFunc("GET /api/logs", s.logs)',
    '\ts.mux.HandleFunc("GET /api/history", s.apiHistory)\n' +
    '\ts.mux.HandleFunc("GET /api/export/history.csv", s.historyExport)\n' +
    '\ts.mux.HandleFunc("PATCH /api/accounts/{id}/group", s.setGroup)\n' +
    '\ts.mux.HandleFunc("GET /api/logs", s.logs)'
  );
  fs.writeFileSync('internal/panel/routes.go', r);
  console.log('routes added');
}

// 6) lifecycle.go 需要 strings import
let lc = fs.readFileSync('internal/panel/lifecycle.go', 'utf8');
if (!lc.includes('"strings"')) {
  lc = lc.replace('\t"net/http"', '\t"net/http"\n\t"strings"');
  fs.writeFileSync('internal/panel/lifecycle.go', lc);
  console.log('strings import added');
}
