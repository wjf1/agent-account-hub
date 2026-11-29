// 一次性补丁：前端历史弹窗 / 分组 / 导出。用后即删。
const fs = require('fs');
const B = '\x60';

// ---------- index.html ----------
let h = fs.readFileSync('internal/panel/index.html', 'utf8');
if (!h.includes('btnHistory')) {
  h = h.replace(
    '<button id="btnCredits" class="xs">积分总览</button>',
    '<button id="btnCredits" class="xs">积分总览</button>\n        <button id="btnHistory" class="xs">历史</button>\n        <a id="btnExport" class="xs" href="/api/export/history.csv?days=30" style="text-decoration:none">导出CSV</a>'
  );
  // 表头加分组列
  h = h.replace(
    '<th>账号</th><th>状态</th>',
    '<th>账号</th><th>分组</th><th>状态</th>'
  );
  // 历史弹窗
  h = h.replace(
    '<div id="toast"></div>',
    `<div id="histVeil" class="veil" role="dialog" aria-modal="true" aria-labelledby="histTitle">
  <div class="box" style="min-width:680px">
    <button class="close" id="histClose" aria-label="关闭">✕</button>
    <h3 id="histTitle">历史记录</h3>
    <div style="display:flex;gap:8px;margin:8px 0">
      <select id="histDays"><option value="1">今天</option><option value="7" selected>近 7 天</option><option value="30">近 30 天</option><option value="90">近 90 天</option></select>
      <select id="histKind"><option value="">全部类型</option><option value="checkin">签到</option><option value="balance">余额</option><option value="keepalive">保活</option></select>
      <select id="histAccount"><option value="">全部账号</option></select>
    </div>
    <div id="histBox" style="max-height:420px;overflow:auto"></div>
  </div>
</div>
<div id="toast"></div>`
  );
  // 样式
  h = h.replace(
    '.legend .seg{width:12px;height:10px;border-radius:2px;margin:0 4px 0 12px}',
    `.legend .seg{width:12px;height:10px;border-radius:2px;margin:0 4px 0 12px}
.gtag{display:inline-block;padding:1px 7px;border-radius:4px;font-size:11px;background:#f0f2f5;color:var(--ink-2);border:1px solid var(--line)}
.hist-row{display:flex;gap:10px;padding:5px 0;border-bottom:1px solid var(--line);font-size:13px;font-variant-numeric:tabular-nums}
.hist-row .ht{width:130px;color:var(--ink-3);flex:none}
.hist-row .hl{width:170px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;flex:none}`
  );
  fs.writeFileSync('internal/panel/index.html', h);
  console.log('index.html patched');
}

// ---------- app.js ----------
let j = fs.readFileSync('internal/panel/app.js', 'utf8');
if (!j.includes('showHistory')) {
  // 行内：分组显示 + 「分组」按钮（账号列 title 后加 tag，操作列加按钮）
  j = j.replace(
    "        '<td title=\"" + "\\"",
    "        XPLACEHOLDERX" // 不会命中，仅占位
  );
  // 账号列后插分组列（colspan 8→9）
  j = j.replace(
    "body.innerHTML = '<tr><td colspan=\"8\" class=\"empty\">",
    "body.innerHTML = '<tr><td colspan=\"9\" class=\"empty\">"
  );
  j = j.replace(
    "        '<td title=\"" + "esc(a.account_id)" + "\">'",
    "X"
  );
  // 直接逐段替换（不依赖转义）：
  j = j.replace(
    "        '<td title=' + q(a.account_id) + '>'",
    "X"
  );
  // 用更稳的方式：在 statusHtml 行前插分组列 —— 定位行
  j = j.replace(
    "        '<td>' + statusHtml(a) + '</td>' +",
    "        '<td>' + (a.group ? '<span class=\"gtag\">' + esc(a.group) + '</span>' : '<span class=\"res-mute\">–</span>') + '</td>' +\n        '<td>' + statusHtml(a) + '</td>' +"
  );
  // 操作列加「分组」
  j = j.replace(
    "          '<button class=\"xs\" data-act=\"renew\" data-id=\"' + esc(a.id) + '\">续期</button> ' +",
    "          '<button class=\"xs\" data-act=\"renew\" data-id=\"' + esc(a.id) + '\">续期</button> ' +\n          '<button class=\"xs\" data-act=\"group\" data-id=\"' + esc(a.id) + '\">分组</button> ' +"
  );
  // doAction 加 group
  j = j.replace(
    "    else if (act === 'label') return editLabel(id);",
    "    else if (act === 'label') return editLabel(id);\n    else if (act === 'group') return editGroup(id);"
  );
  // editGroup（插在 editLabel 后）
  j = j.replace(
    "  // ---- 积分总览（构成 + 到期日历） ----",
    `  function editGroup(id) {
    var cur = '';
    state.accounts.forEach(function (a) { if (a.id === id) cur = a.group || ''; });
    var next = window.prompt('设置分组（留空取消，空格清空分组）：', cur);
    if (next === null) return;
    next = next.trim();
    api('PATCH', '/api/accounts/' + encodeURIComponent(id) + '/group', { group: next }).then(function (r) {
      toast(r.json.ok ? '分组已更新' : (r.json.error || '失败'));
      loadAll();
    }).catch(function (e) { toast(e.message); });
  }

  // ---- 历史记录 ----
  var histLoaded = false;
  function showHistory() {
    $('histVeil').classList.add('show');
    if (!histLoaded) {
      // 账号下拉填充
      var sel = $('histAccount');
      state.accounts.forEach(function (a) {
        var o = document.createElement('option');
        o.value = a.id; o.textContent = a.label || a.account_id;
        sel.appendChild(o);
      });
      histLoaded = true;
    }
    loadHistory();
  }
  function loadHistory() {
    var days = $('histDays').value, kind = $('histKind').value, acc = $('histAccount').value;
    var qs = 'days=' + days + (kind ? '&kind=' + kind : '') + (acc ? '&account=' + encodeURIComponent(acc) : '');
    $('histBox').innerHTML = '<div class="empty">加载中…</div>';
    api('GET', '/api/history?' + qs).then(function (r) {
      var recs = r.json.records || [];
      $('histBox').innerHTML = recs.length
        ? recs.map(function (rec) {
            var cls = rec.status === 'success' || rec.status === 'already' ? 'res-ok'
              : rec.status === 'blocked' || rec.status === 'session_dead' ? 'res-bad'
              : 'res-warn';
            return '<div class="hist-row"><span class="ht">' + esc(fmtTime(rec.at)) + '</span>' +
              '<span class="hl">' + esc(rec.label || rec.account) + '</span>' +
              '<span>' + esc(rec.kind) + '</span>' +
              '<span class="' + cls + '">' + esc(rec.message || rec.status) + '</span></div>';
          }).join('')
        : '<div class="empty">所选范围内没有记录</div>';
    }).catch(function (e) { $('histBox').textContent = e.message; });
  }
  $('btnHistory').addEventListener('click', showHistory);
  $('histClose').addEventListener('click', function () { $('histVeil').classList.remove('show'); });
  $('histDays').addEventListener('change', loadHistory);
  $('histKind').addEventListener('change', loadHistory);
  $('histAccount').addEventListener('change', loadHistory);

  // ---- 积分总览（构成 + 到期日历） ----`
  );
  fs.writeFileSync('internal/panel/app.js', j);
  console.log('app.js patched');
}
