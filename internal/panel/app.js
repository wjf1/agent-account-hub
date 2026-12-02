/* Agent Account Hub 面板脚本。无依赖，原生 DOM。 */
(function () {
  'use strict';
  var $ = function (id) { return document.getElementById(id); };
  var KEY = 'aah_panel_key';
  var state = { accounts: [], filter: '' };

  function key() { return localStorage.getItem(KEY) || ''; }
  function headers() {
    var h = { 'Accept': 'application/json' };
    if (key()) h['Authorization'] = 'Bearer ' + key();
    return h;
  }

  function toast(msg) {
    var t = $('toast');
    t.textContent = msg;
    t.classList.add('show');
    clearTimeout(t._tm);
    t._tm = setTimeout(function () { t.classList.remove('show'); }, 2200);
  }

  function api(method, path, body) {
    return fetch(path, {
      method: method, headers: headers(),
      body: body ? JSON.stringify(body) : undefined
    }).then(function (r) {
      if (r.status === 401) { $('keyBar').classList.add('show'); throw new Error('API Key 无效'); }
      return r.json().then(function (j) { return { status: r.status, json: j }; });
    });
  }

  function esc(s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }

  function fmtNum(n) {
    if (n == null || isNaN(n)) return '–';
    if (n >= 10000) return (n / 10000).toFixed(1) + '万';
    return Math.round(n).toLocaleString();
  }

  function fmtTime(t) {
    if (!t) return '–';
    var d = new Date(t);
    if (isNaN(d)) return '–';
    var pad = function (n) { return (n < 10 ? '0' : '') + n; };
    return pad(d.getMonth() + 1) + '-' + pad(d.getDate()) + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes());
  }

  function platformTag(p) {
    var name = p === 'workbuddy' ? 'WorkBuddy' : p === 'qoder' ? 'Qoder' : p;
    return '<span class="tag ' + (p === 'workbuddy' ? 'wb' : 'qd') + '">' + esc(name) + '</span>';
  }

  // cooldownLabel 把冷却种类 + 剩余时长变成可读文案（用户需要知道是限流还是熔断）。
  function cooldownLabel(a) {
    var kind = a.cooldown_kind;
    var name = kind === 'soft' ? '限流冷却' : kind === 'breaker' ? '异常熔断' : kind === 'hard' ? '额度耗尽' : '冷却';
    var sec = a.cooldown_remaining_sec;
    if (!sec || sec <= 0) return name;
    var left = sec >= 3600 ? Math.floor(sec / 3600) + 'h' + Math.floor((sec % 3600) / 60) + 'm' : Math.ceil(sec / 60) + 'm';
    return name + ' · ' + left;
  }

  function statusHtml(a) {
    var s = a.status, label;
    if (s === 'ready') label = '可用';
    else if (s === 'cooldown') label = cooldownLabel(a);
    else if (s === 'session_dead') label = '登录失效';
    else if (s === 'disabled') label = '已停用';
    else label = s;
    return '<span class="st ' + esc(s) + '"><i></i>' + esc(label) + '</span>';
  }

  function checkinHtml(a) {
    var r = a.checkin;
    if (!r) return '<span class="res-mute">未签到</span>';
    var cls = r.status === 'success' || r.status === 'already' ? 'res-ok'
      : r.status === 'blocked' || r.status === 'session_dead' ? 'res-bad'
      : r.status === 'rate_limited' || r.status === 'pending' ? 'res-warn' : 'res-mute';
    var short = r.status === 'success' ? '已签到' : r.status === 'already' ? '已签到' : esc(r.message || r.status);
    return '<span class="' + cls + '" title="' + esc(r.message || '') + '">' + short + '</span>';
  }

  function credHtml(a) {
    var kind = a.cred_kind ? esc(a.cred_kind) : '–';
    var days = '';
    if (a.cred_expires_at) {
      var d = Math.ceil((new Date(a.cred_expires_at) - Date.now()) / 86400000);
      days = d <= 0 ? '<span class="res-bad">已到期</span>'
        : d <= 3 ? '<span class="res-warn">' + d + '天</span>'
        : '<span class="res-mute">' + d + '天</span>';
    }
    return '<span title="凭据形态">' + kind + '</span> ' + days;
  }

  function renderAccounts() {
    var list = state.accounts.filter(function (a) {
      return !state.filter || a.platform === state.filter;
    });
    $('accCount').textContent = list.length + ' 个账号';
    var body = $('accBody');
    if (!list.length) {
      body.innerHTML = '<tr><td colspan="9" class="empty">没有账号。点击右上角「同步 wb2api」从网关拉取。</td></tr>';
      return;
    }
    var html = '';
    list.forEach(function (a) {
      // 百分比制平台（豆包）：积分列显示「剩余 N%」而不是误导性的「0」。
      var isPercent = a.last_balance && a.last_balance.currency === '%';
      var pct = isPercent ? Math.max(0, Math.min(100, Math.round(a.credits))) : 0;
      var denom = a.last_balance && a.last_balance.detail && a.last_balance.detail.total > 0
        ? a.last_balance.detail.total : a.credits;
      if (!isPercent && denom > 0) pct = Math.min(100, Math.round(a.credits / denom * 100));
      html += '<tr data-id="' + esc(a.id) + '">' +
        '<td>' + platformTag(a.platform) + '</td>' +
        '<td title="' + esc(a.account_id) + '">' + esc(a.label || a.account_id) + '</td>' +
        '<td>' + (a.group ? '<span class="gtag">' + esc(a.group) + '</span>' : '<span class="res-mute">–</span>') + '</td>' +
        '<td>' + statusHtml(a) + '</td>' +
        '<td class="num">' + (isPercent ? '剩余 ' + fmtNum(a.credits) + '%' : fmtNum(a.credits)) + '<div class="bar"><b style="width:' + pct + '%"></b></div></td>' +
        '<td>' + checkinHtml(a) + '</td>' +
        '<td class="mute">' + fmtTime(a.balance_at) + '</td>' +
        '<td class="mute">' + credHtml(a) + '</td>' +
        '<td>' +
          '<button class="xs" data-act="checkin" data-id="' + esc(a.id) + '">签到</button> ' +
          '<button class="xs" data-act="balance" data-id="' + esc(a.id) + '">余额</button> ' +
          '<button class="xs" data-act="trend" data-id="' + esc(a.id) + '">趋势</button> ' +
          '<button class="xs" data-act="renew" data-id="' + esc(a.id) + '">续期</button> ' +
          '<button class="xs" data-act="group" data-id="' + esc(a.id) + '">分组</button> ' +
          '<button class="xs" data-act="label" data-id="' + esc(a.id) + '">备注</button> ' +
          (a.status === 'session_dead'
            ? '<button class="xs" data-act="revive" data-id="' + esc(a.id) + '">复活</button> '
            : '') +
          (a.enabled
            ? '<button class="xs" data-act="disable" data-id="' + esc(a.id) + '">停用</button>'
            : '<button class="xs" data-act="enable" data-id="' + esc(a.id) + '">启用</button>') +
        '</td></tr>';
    });
    body.innerHTML = html;
  }

  function renderOverview(j) {
    var k = j.kpi || {};
    if (j.version) { var vb = document.getElementById("verBadge"); vb.textContent = "v" + j.version; vb.title = "当前运行版本"; }
    $('kTotal').textContent = k.total || 0;
    $('kReady').textContent = k.ready || 0;
    $('kChecked').textContent = k.checked_today || 0;
    $('kCredits').textContent = fmtNum(k.credits);
    $('kDead').textContent = k.session_dead || 0;
    $('schedTag').textContent = j.scheduler ? '调度中' : '调度器已停';
    $('schedTag').style.color = j.scheduler ? 'var(--ok)' : 'var(--bad)';
    var sel = $('fPlatform');
    (j.platforms || []).forEach(function (p) {
      var exists = Array.prototype.some.call(sel.options, function (o) { return o.value === p.id; });
      if (!exists) {
        var o = document.createElement('option');
        o.value = p.id; o.textContent = p.id;
        sel.appendChild(o);
      }
    });
  }

  function renderLogs(j) {
    var box = $('logBox');
    var logs = j.logs || [];
    if (!logs.length) { box.innerHTML = '<div class="empty">暂无日志</div>'; return; }
    box.innerHTML = logs.map(function (e) {
      var cls = e.level === 'WARN' ? 'lv-warn' : e.level === 'ERROR' ? 'lv-err' : '';
      return '<div class="' + cls + '">' + esc(fmtTime(e.at)) + ' ' + esc(e.msg) + '</div>';
    }).join('');
  }

  function loadAll() {
    var fail = function (e) { console.warn('刷新失败', e.message); };
    api('GET', '/api/overview').then(function (r) { renderOverview(r.json); }).catch(fail);
    api('GET', '/api/accounts').then(function (r) {
      state.accounts = r.json.accounts || [];
      renderAccounts();
    }).catch(fail);
    api('GET', '/api/logs').then(function (r) { renderLogs(r.json); }).catch(fail);
    loadGateway();
  }

  function doAction(act, id) {
    var p;
    if (act === 'checkin') p = api('POST', '/api/accounts/' + encodeURIComponent(id) + '/run/checkin');
    else if (act === 'balance') p = api('POST', '/api/accounts/' + encodeURIComponent(id) + '/run/balance');
    else if (act === 'enable') p = api('POST', '/api/accounts/' + encodeURIComponent(id) + '/enable');
    else if (act === 'disable') p = api('POST', '/api/accounts/' + encodeURIComponent(id) + '/disable');
    else if (act === 'trend') return showTrend(id);
    else if (act === 'renew') p = api('POST', '/api/accounts/' + encodeURIComponent(id) + '/renew');
    else if (act === 'revive') p = api('POST', '/api/accounts/' + encodeURIComponent(id) + '/revive');
    else if (act === 'label') return editLabel(id);
    else if (act === 'group') return editGroup(id);
    else return;
    p.then(function (r) {
      var j = r.json;
      if (j.ok && j.result) toast(j.result.message || '完成');
      else if (j.ok && j.message) toast(j.message);
      else if (j.ok) toast('完成');
      else toast(j.error || '失败');
      loadAll();
    }).catch(function (e) { toast(e.message); });
  }

  function editLabel(id) {
    var cur = '';
    state.accounts.forEach(function (a) { if (a.id === id) cur = a.label || ''; });
    var next = window.prompt('修改备注名（留空取消）：', cur);
    if (next === null) return;
    next = next.trim();
    if (!next || next === cur) return;
    api('PATCH', '/api/accounts/' + encodeURIComponent(id) + '/label', { label: next }).then(function (r) {
      toast(r.json.ok ? '备注已更新' : (r.json.error || '失败'));
      loadAll();
    }).catch(function (e) { toast(e.message); });
  }

  function editGroup(id) {
    var cur = '';
    state.accounts.forEach(function (a) { if (a.id === id) cur = a.group || ''; });
    var next = window.prompt('设置分组（留空取消，空串清空分组）：', cur);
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
    {
      var sel = $('histAccount');
      var prev = sel.value;
      sel.innerHTML = '<option value="">全部账号</option>';
      state.accounts.forEach(function (a) {
        var o = document.createElement('option');
        o.value = a.id; o.textContent = a.label || a.account_id;
        sel.appendChild(o);
      });
      sel.value = prev;
    }
    loadHistory();
    loadStats();
  }
  function loadStats() {
    api('GET', '/api/stats?days=' + $('histDays').value).then(function (r) {
      var stats = r.json.stats || [];
      $('histStats').innerHTML = stats.length
        ? stats.map(function (s) {
            var pct = Math.round(s.rate * 100);
            var cls = pct >= 90 ? 'res-ok' : pct >= 60 ? 'res-warn' : 'res-bad';
            return '<span class="gtag">' + esc(s.platform) + ' ' + esc(s.kind) + ' ' + pct + '%（' + s.ok + '/' + s.total + '）</span> ';
          }).join('')
        : '<span class="res-mute">暂无统计</span>';
    }).catch(function () {});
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
  $('btnExport').addEventListener('click', function () {
    var days = $('histVeil').classList.contains('show') ? $('histDays').value : 30;
    fetch('/api/export/history.csv?days=' + days, { headers: headers() }).then(function (r) {
      if (!r.ok) throw new Error('导出失败 HTTP ' + r.status);
      return r.blob();
    }).then(function (blob) {
      var a = document.createElement('a');
      a.href = URL.createObjectURL(blob);
      a.download = 'history-' + days + 'd.csv';
      document.body.appendChild(a);
      a.click();
      a.remove();
    }).catch(function (e) { toast(e.message); });
  });
  $('histClose').addEventListener('click', function () { $('histVeil').classList.remove('show'); });
  $('histDays').addEventListener('change', function () { loadHistory(); loadStats(); });
  $('histKind').addEventListener('change', loadHistory);
  $('histAccount').addEventListener('change', loadHistory);

  // ---- 积分总览（构成 + 到期日历） ----
  function showCredits() {
    $('creditsVeil').classList.add('show');
    renderCredits(state.accounts);
  }
  function renderCredits(list) {
    var box = $('creditsBody');
    var rows = list.filter(function (a) { return a.credits > 0 || a.last_balance; });
    if (!rows.length) {
      box.innerHTML = '<div class="empty">暂无余额数据——点各行的「余额」或「全部余额」积累。</div>';
      $('creditCal').innerHTML = '';
      return;
    }
    // 构成堆叠条：plan / gift / 其它（expiring 在 detail 里的标出来）。
    var bars = rows.map(function (a) {
      var d = (a.last_balance && a.last_balance.detail) || {};
      var hasComposition = d.plan !== undefined || d.gift !== undefined;
      var plan = hasComposition ? (d.plan || 0) : 0;
      var gift = hasComposition ? (d.gift || 0) : 0;
      var other = hasComposition ? Math.max(0, a.credits - plan - gift) : a.credits;
      var total = Math.max(a.credits, 1);
      function seg(v, cls) {
        var w = Math.round(v / total * 100);
        return v > 0 ? '<span class="seg ' + cls + '" style="width:' + w + '%" title="' + esc(v + '') + '"></span>' : '';
      }
      return '<div class="crow"><span class="clabel" title="' + esc(a.id) + '">' + esc(a.label || a.account_id) + '</span>' +
        '<div class="cstack">' + seg(plan, 'seg-plan') + seg(gift, 'seg-gift') + seg(other, 'seg-other') + '</div>' +
        '<span class="cnum">' + fmtNum(a.credits) + '</span></div>';
    }).join('');
    box.innerHTML = '<div class="legend"><span class="seg seg-plan"></span>套餐 <span class="seg seg-gift"></span>赠送 <span class="seg seg-other"></span>其它/无构成</div>' + bars;
    // 到期日历：按最早到期排序，未来 60 天内的列出。
    var cal = rows.filter(function (a) { return a.expires_at; })
      .sort(function (x, y) { return new Date(x.expires_at) - new Date(y.expires_at); });
    if (!cal.length) {
      $('creditCal').innerHTML = '<div class="add-hint">当前平台数据无到期时间。</div>';
      return;
    }
    $('creditCal').innerHTML = '<div class="add-hint">积分到期（未来 60 天）：</div>' + cal.map(function (a) {
      var days = Math.ceil((new Date(a.expires_at) - Date.now()) / 86400000);
      if (isNaN(days) || days > 60) return '';
      var cls = days <= 7 ? 'res-bad' : days <= 14 ? 'res-warn' : 'res-mute';
      return '<div class="crow"><span class="clabel">' + esc(a.label || a.account_id) + '</span>' +
        '<span class="' + cls + '">' + esc(fmtTime(a.expires_at)) + '（' + days + ' 天）</span></div>';
    }).join('') || '<div class="add-hint">未来 60 天内无到期。</div>';
  }
  $('btnCredits').addEventListener('click', showCredits);
  $('creditsClose').addEventListener('click', function () { $('creditsVeil').classList.remove('show'); });

  $('accBody').addEventListener('click', function (ev) {
    var b = ev.target.closest('button[data-act]');
    if (b) doAction(b.dataset.act, b.dataset.id);
  });

  $('fPlatform').addEventListener('change', function () {
    state.filter = this.value;
    renderAccounts();
  });

  $('btnRefresh').addEventListener('click', loadAll);

  $('btnSync').addEventListener('click', function () {
    api('POST', '/api/sync').then(function (r) {
      toast(r.json.ok ? '已同步 ' + r.json.synced + ' 个账号' : (r.json.error || '同步失败'));
      loadAll();
    }).catch(function (e) { toast(e.message); });
  });

  // ---- 批量任务（全部签到 / 全部余额） ----
  var batchTimer = null;
  function startBatch(kind) {
    var payload = { kind: kind };
    if (state.filter) payload.platform = state.filter;
    api('POST', '/api/batch/start', payload).then(function (r) {
      if (!r.json.ok) { toast(r.json.error || '启动失败'); return; }
      $('batchBar').style.display = '';
      $('batchFill').style.width = '0%';
      $('batchText').textContent = (kind === 'checkin' ? '全部签到' : '全部余额') + '：0/' + r.json.total;
      pollBatch();
    }).catch(function (e) { toast(e.message); });
  }
  function pollBatch() {
    if (batchTimer) clearTimeout(batchTimer);
    batchTimer = setTimeout(function () {
      api('GET', '/api/batch/status').then(function (r) {
        var j = r.json;
        if (!j.ok || !j.batch) {
          $('batchBar').style.display = 'none';
          loadAll();
          return;
        }
        var b = j.batch;
        var pct = b.total ? Math.round(b.done / b.total * 100) : 0;
        $('batchFill').style.width = pct + '%';
        $('batchText').textContent = (b.kind === 'checkin' ? '全部签到' : '全部余额') +
          '：' + b.done + '/' + b.total + (b.running ? '（当前：' + currentItem(b) + '）' : '（已完成）');
        var busy = b.running;
        $('btnCheckinAll').disabled = busy;
        $('btnBalanceAll').disabled = busy;
        if (busy) { pollBatch(); return; }
        $('btnCheckinAll').disabled = false;
        $('btnBalanceAll').disabled = false;
        $('batchText').textContent += '，即将刷新列表…';
        $('btnCheckinAll').disabled = false;
        $('btnBalanceAll').disabled = false;
        loadAll();
        batchTimer = setTimeout(function () {
          $('batchBar').style.display = 'none';
        }, 3000);
      }).catch(function () { batchTimer = setTimeout(pollBatch, 4000); });
    }, 1500);
  }
  function currentItem(b) {
    for (var i = 0; i < b.items.length; i++) {
      if (b.items[i].status === 'running') return b.items[i].label;
    }
    return '';
  }
  $('btnCheckinAll').addEventListener('click', function () { startBatch('checkin'); });
  $('btnBalanceAll').addEventListener('click', function () { startBatch('balance'); });
  $('batchStop').addEventListener('click', function () {
    api('POST', '/api/batch/stop').then(function (r) {
      toast(r.json.ok ? '已请求停止' : (r.json.error || '停止失败'));
    }).catch(function (e) { toast(e.message); });
  });

  $('keySave').addEventListener('click', function () {
    localStorage.setItem(KEY, $('keyInput').value.trim());
    $('keyBar').classList.remove('show');
    loadAll();
  });

  // ---- 添加账号（Qoder 设备授权两段式 / 豆包 Cookie） ----
  var addPollTm = null;
  function addStart() {
    if (addPollTm) { clearTimeout(addPollTm); addPollTm = null; }
    $('addVeil').classList.add('show');
    var platform = $('addPlatform').value;
    if (platform === 'doubao') {
      renderDoubaoForm();
      return;
    }
    if (platform === 'custom') {
      renderCustomForm();
      return;
    }
    var region = platform === 'qoder-global' ? 'global' : 'cn';
    $('addBody').textContent = '正在发起' + (region === 'global' ? '国际版' : '中国版') + '授权…';
    api('POST', '/api/qoder/device/start?region=' + region).then(function (r) {
      var j = r.json;
      if (!j.ok) { $('addBody').textContent = j.error || '发起失败'; return; }
      if (!/^https:\/\//.test(j.url || '')) { $('addBody').textContent = '授权地址异常，请重试'; return; }
      $('addBody').innerHTML =
        '1. 打开授权页（用已登录 Qoder ' + (region === 'global' ? '国际版' : '中国版') + ' 的浏览器）并确认：<a class="link" target="_blank" rel="noopener" href="' + esc(j.url) + '">' + esc(j.url) + '</a>' +
        '2. 确认后本页自动完成入池：<span class="spin"></span>等待授权确认…';
      pollAdd(j.session);
    }).catch(function (e) {
      $('addBody').textContent = e.message;
    });
  }
  function renderDoubaoForm() {
    $('addBody').innerHTML =
      '<div class="add-hint">推荐：点「从本机自动导入」，会扫描本机豆包客户端 / Chrome / Edge / Brave 的 Cookie 库（需在其中任一端登录过豆包）。也可以手动粘贴。</div>' +
      '<button id="addImportBtn">🔍 从本机自动导入</button>' +
      '<div id="addImportState" class="state"></div>' +
      '<div class="add-hint" style="margin-top:12px">手动粘贴（F12 → Network → 任意请求 → 复制整串 Cookie，必须含 <code>sessionid</code>）：</div>' +
      '<textarea id="addCookie" placeholder="sessionid=...; sessionid_ss=...; ..."></textarea>' +
      '<button id="addCookieSubmit">校验并入池</button>' +
      '<div id="addCookieState" class="state"></div>';
    document.getElementById('addCookieSubmit').addEventListener('click', addDoubao);
    document.getElementById('addImportBtn').addEventListener('click', importDoubaoLocal);
  }
  function importDoubaoLocal() {
    var state = document.getElementById('addImportState');
    state.innerHTML = '<span class="spin"></span>扫描本机 Cookie 库…';
    api('POST', '/api/doubao/import-local').then(function (r) {
      var j = r.json;
      if (j.ok && j.imported > 0) {
        toast('已导入 ' + j.imported + ' 个豆包账号');
        addClose();
        loadAll();
        return;
      }
      state.textContent = (j.message || j.error || '未发现登录态');
    }).catch(function (e) { state.textContent = e.message; });
  }
  function renderCustomForm() {
    $('addBody').innerHTML = '<div class="add-hint">服务列表来自 config.json 的 custom_services 段。</div>' +
      '<select id="addCustomSvc" style="width:100%;margin:6px 0"><option value="">加载中…</option></select>' +
      '<textarea id="addCustomCred" placeholder="凭据（Bearer token 或 Cookie 串，按服务的 auth_style 注入）" style="width:100%;min-height:80px"></textarea>' +
      '<div class="add-hint">可选：TOTP secret（Base32，服务开启两步验证时填，签到自动生成动态码 {{totp}}）</div>' +
      '<input id="addCustomTotp" placeholder="JBSWY3DPEHPK3PXP（可留空）" style="width:100%;margin:4px 0;padding:6px 8px;border:1px solid var(--line);border-radius:6px;font:12px var(--mono)">' +
      '<button id="addCustomSubmit">校验并入池</button><div id="addCustomState" class="state"></div>';
    api('GET', '/api/custom/services').then(function (r) {
      var sel = document.getElementById('addCustomSvc');
      sel.innerHTML = '';
      (r.json.services || []).forEach(function (name) {
        var o = document.createElement('option');
        o.value = name; o.textContent = name;
        sel.appendChild(o);
      });
      if (!sel.options.length) sel.innerHTML = '<option value="">（config.custom_services 为空）</option>';
    });
    document.getElementById('addCustomSubmit').addEventListener('click', function () {
      var svc = document.getElementById('addCustomSvc').value;
      var credText = document.getElementById('addCustomCred').value.trim();
      var totp = document.getElementById('addCustomTotp').value.trim();
      var st = document.getElementById('addCustomState');
      if (!svc || !credText) { st.textContent = '请选择服务并粘贴凭据'; return; }
      st.textContent = '校验中…';
      var payload = { service: svc, credential: credText };
      if (totp) payload.totp_secret = totp;
      api('POST', '/api/custom/login', payload).then(function (r) {
        var j = r.json;
        if (j.ok) { toast('已入池: ' + (j.account_id || '')); addClose(); loadAll(); }
        else st.textContent = j.error || '失败';
      }).catch(function (e) { st.textContent = e.message; });
    });
  }

  function addDoubao() {
    var cookie = document.getElementById('addCookie').value.trim();
    var state = document.getElementById('addCookieState');
    if (!cookie) { state.textContent = '请先粘贴 Cookie'; return; }
    state.textContent = '校验中…';
    api('POST', '/api/doubao/login', { cookie: cookie }).then(function (r) {
      var j = r.json;
      if (j.ok) {
        toast('豆包账号已入池: ' + (j.account_id || ''));
        addClose();
        loadAll();
      } else {
        state.textContent = j.error || '入池失败';
      }
    }).catch(function (e) { state.textContent = e.message; });
  }
  function pollAdd(session) {
    addPollTm = setTimeout(function () {
      api('GET', '/api/qoder/device/poll?session=' + encodeURIComponent(session)).then(function (r) {
        var j = r.json;
        if (j.done) {
          toast('Qoder 账号已入池: ' + (j.account_id || ''));
          addClose();
          loadAll();
          return;
        }
        if (j.ok === false) {
          $('addBody').textContent = j.error || '授权失败，请关闭后重试';
          return;
        }
        pollAdd(session);
      }).catch(function () { pollAdd(session); });
    }, 3000);
  }
  function addClose() {
    if (addPollTm) { clearTimeout(addPollTm); addPollTm = null; }
    $('addVeil').classList.remove('show');
  }
  $('btnAdd').addEventListener('click', addStart);
  $('addClose').addEventListener('click', addClose);
  // 平台切换时重渲染表单。
  $('addPlatform').addEventListener('change', addStart);

  // ---- 积分趋势 ----
  function showTrend(id) {
    $('trendVeil').classList.add('show');
    $('trendBox').innerHTML = '<div class="state">加载中…</div>';
    $('trendTip').textContent = '';
    api('GET', '/api/accounts/' + encodeURIComponent(id) + '/snapshots').then(function (r) {
      renderTrend(r.json.points || []);
    }).catch(function (e) {
      $('trendBox').textContent = e.message;
    });
  }
  function renderTrend(pts) {
    var W = 500, H = 200, padL = 46, padR = 14, padT = 12, padB = 26;
    if (!pts.length) {
      $('trendBox').innerHTML = '<div class="state">暂无快照数据——余额刷新（每小时）会自动积累，晚些再看。</div>';
      return;
    }
    var xs = pts.map(function (p) { return new Date(p.at).getTime(); });
    var x0 = Math.min.apply(null, xs), x1 = Math.max.apply(null, xs);
    var y1 = Math.max.apply(null, pts.map(function (p) { return p.total; })) * 1.1 || 1;
    if (x1 === x0) { x1 = x0 + 1; }
    function px(t) { return padL + (t - x0) / (x1 - x0) * (W - padL - padR); }
    function py(v) { return padT + (1 - v / y1) * (H - padT - padB); }
    var path = pts.map(function (p, i) {
      return (i ? 'L' : 'M') + px(xs[i]).toFixed(1) + ',' + py(p.total).toFixed(1);
    }).join(' ');
    var dots = pts.map(function (p, i) {
      return '<circle cx="' + px(xs[i]).toFixed(1) + '" cy="' + py(p.total).toFixed(1) + '" r="2.5" fill="var(--brand)"><title>' +
        esc(fmtTime(p.at)) + ' · ' + esc(p.total) + '</title></circle>';
    }).join('');
    var yTicks = '';
    for (var i = 0; i <= 2; i++) {
      var v = y1 * i / 2;
      yTicks += '<text x="' + (padL - 6) + '" y="' + (py(v) + 4).toFixed(1) + '" text-anchor="end" font-size="10" fill="var(--ink-3)">' +
        fmtNum(v) + '</text><line x1="' + padL + '" y1="' + py(v).toFixed(1) + '" x2="' + (W - padR) + '" y2="' + py(v).toFixed(1) +
        '" stroke="var(--line)" stroke-width="1"/>';
    }
    var xFirst = '<text x="' + padL + '" y="' + (H - 8) + '" font-size="10" fill="var(--ink-3)">' + esc(fmtTime(pts[0].at)) + '</text>';
    var xLast = '<text x="' + (W - padR) + '" y="' + (H - 8) + '" text-anchor="end" font-size="10" fill="var(--ink-3)">' + esc(fmtTime(pts[pts.length - 1].at)) + '</text>';
    $('trendBox').innerHTML = '<svg viewBox="0 0 ' + W + ' ' + H + '" role="img" aria-label="积分趋势折线图">' +
      yTicks + '<path d="' + path + '" fill="none" stroke="var(--brand)" stroke-width="1.5"/>' + dots + xFirst + xLast + '</svg>';
    $('trendTip').textContent = pts.length + ' 个快照 · 最新 ' + pts[pts.length - 1].total + ' 分';
  }
  $('trendClose').addEventListener('click', function () { $('trendVeil').classList.remove('show'); });

  // ---- 设置（config 在线编辑） ----
  $('btnConfig').addEventListener('click', function () {
    $('cfgVeil').classList.add('show');
    $('cfgState').textContent = '加载中…';
    api('GET', '/api/config').then(function (r) {
      if (!r.json.ok) { $('cfgState').textContent = r.json.error || '加载失败'; return; }
      $('cfgText').value = JSON.stringify(r.json.config, null, 2);
      $('cfgState').textContent = '';
    }).catch(function (e) { $('cfgState').textContent = e.message; });
  });
  $('cfgClose').addEventListener('click', function () { $('cfgVeil').classList.remove('show'); });
  $('cfgSave').addEventListener('click', function () {
    var cfgText = $('cfgText').value;
    var cfgObj;
    try { cfgObj = JSON.parse(cfgText); }
    catch (e) { $('cfgState').textContent = 'JSON 解析失败: ' + e.message; return; }
    $('cfgState').textContent = '保存中…';
    api('POST', '/api/config', { config: cfgObj }).then(function (r) {
      var j = r.json;
      if (!j.ok) { $('cfgState').textContent = j.error || '保存失败'; return; }
      $('cfgState').textContent = j.restart_required && j.restart_required.length
        ? '已保存并热应用。以下字段需重启生效：' + j.restart_required.join('、')
        : '已保存并全部热应用。';
      $('cfgState').className = 'state res-ok';
    }).catch(function (e) { $('cfgState').textContent = e.message; });
  });

  // Esc 关闭弹窗。
  document.addEventListener('keydown', function (ev) {
    if (ev.key === 'Escape') { addClose(); $('trendVeil').classList.remove('show'); $('creditsVeil').classList.remove('show'); $('cfgVeil').classList.remove('show'); $('histVeil').classList.remove('show'); }
  });

  if (key()) $('keyInput').value = key();

  // ---- 网关（wb2api）视图：透传 overview / usage / request_logs ----
  var GW_LOGS = 30;
  function loadGateway() {
    var hours = $('gwHours').value || '72';
    // 三路并发；任一失败不拖垮其它两路，整体离线时显示原因。
    Promise.all([
      api('GET', '/api/gateway/overview').then(function (r) { return r.json; }),
      api('GET', '/api/gateway/usage?hours=' + hours).then(function (r) { return r.json; }).catch(function () { return null; }),
      api('GET', '/api/gateway/logs?limit=' + GW_LOGS).then(function (r) { return r.json; }).catch(function () { return null; })
    ]).then(function (rs) {
      // overview 失败走 catch 分支（r.json 解析失败或 502）。
      if (rs[0] && rs[0].ok === false) throw new Error(rs[0].error || 'wb2api 不可用');
      renderGateway(rs[0], rs[1], rs[2]);
    }).catch(function (e) {
      $('gwState').textContent = e.message || 'wb2api 不可达';
      $('gwState').className = 'gw-bad';
      $('gwBody').innerHTML = '<div class="empty">' + esc(e.message) + '</div>';
    });
  }
  function fmtMs(ms) {
    if (ms == null || isNaN(ms)) return '–';
    return ms >= 10000 ? (ms / 1000).toFixed(1) + 's' : Math.round(ms).toLocaleString() + 'ms';
  }
  // gwAggTable 渲染一张 by_model / by_account 聚合表（数据来自 usage 接口的 KeyedAgg 数组）。
  // 只列窗口内有请求的行，按请求数降序取前 8；空数据返回空串（不占版面）。
  function gwAggTable(title, rows, nameOf) {
    if (!rows || !rows.length) return '';
    var list = rows.filter(function (r) { return (r.requests || 0) > 0; })
      .sort(function (a, b) { return (b.requests || 0) - (a.requests || 0); })
      .slice(0, 8);
    if (!list.length) return '';
    return '<div class="gw-sub">' + esc(title) + '（按请求数，前 ' + list.length + '）</div>' +
      '<table><thead><tr><th>名称</th><th class="num">请求</th><th class="num">失败</th>' +
      '<th class="num">Token</th><th class="num">积分</th><th class="num">平均延迟</th><th class="num">缓存命中</th></tr></thead><tbody>' +
      list.map(function (r) {
        var errPct = r.requests > 0 ? (r.errors || 0) / r.requests : 0;
        return '<tr><td class="max">' + esc(nameOf(r)) + '</td>' +
          '<td class="num">' + fmtNum(r.requests) + '</td>' +
          '<td class="num' + (errPct > 0 ? ' gw-bad' : '') + '">' + fmtNum(r.errors || 0) + '</td>' +
          '<td class="num">' + fmtNum(r.total_tokens) + '</td>' +
          '<td class="num">' + fmtNum(r.credits) + '</td>' +
          '<td class="num">' + fmtMs(r.avg_latency_ms) + '</td>' +
          '<td class="num">' + (r.cache_hit_rate > 0 ? r.cache_hit_rate.toFixed(0) + '%' : '–') + '</td></tr>';
      }).join('') + '</tbody></table>';
  }
  function renderGateway(ov, usage, logs) {
    var accs = (ov && ov.accounts) || [];
    var healthy = typeof (ov && ov.healthy) === 'number' ? ov.healthy
      : accs.filter(function (a) { return !a.disabled && !a.dead_kind && !a.cooling; }).length;
    var t = (usage && usage.totals) || null;
    var html = '<div class="gw-kpis">' +
      '<span>账号 <b>' + accs.length + '</b></span>' +
      '<span>健康 <b>' + healthy + '</b></span>' +
      '<span>已签到 <b>' + accs.filter(function (a) { return a.checkin_done; }).length + '</b></span>' +
      '<span>积分 <b>' + fmtNum(accs.reduce(function (s, a) { return s + (a.credits || 0); }, 0)) + '</b></span>' +
      '<span>窗口内请求 <b>' + (t ? fmtNum(t.requests) : '–') + '</b></span>' +
      '<span>失败 <b class="' + (t && t.errors > 0 ? 'gw-bad' : '') + '">' + (t ? fmtNum(t.errors) : '–') + '</b></span>' +
      '<span>Token <b>' + (t ? fmtNum(t.total_tokens) : '–') + '</b></span>' +
      '<span>积分消耗 <b>' + (t ? fmtNum(t.credits) : '–') + '</b></span>' +
      '<span>平均延迟 <b>' + (t ? fmtMs(t.avg_latency_ms) : '–') + '</b></span>' +
    '</div>';
    if (!accs.length) {
      html += '<div class="empty">wb2api 池中无账号</div>';
    } else {
      html += '<div class="gw-sub">池内账号（' + accs.length + '）</div>' +
        '<table><thead><tr><th>账号</th><th>地域</th><th>状态</th><th class="num">积分</th><th class="num">即将过期</th><th>今日签到</th><th>套餐</th></tr></thead><tbody>' +
        accs.map(function (a) {
          var st;
          if (a.disabled) st = '<span class="st disabled"><i></i>' + esc(a.disabled_reason || '已禁用') + '</span>';
          else if (a.dead_kind) st = '<span class="st session_dead"><i></i>' + esc(a.dead_kind) + '</span>';
          else if (a.cooling) st = '<span class="st cooldown"><i></i>冷却中</span>';
          else if (a.paused) st = '<span class="st disabled"><i></i>已暂停</span>';
          else st = '<span class="st ready"><i></i>可用</span>';
          return '<tr><td>' + esc(a.nickname || a.uid) + '</td><td>' + esc(a.realm) + '</td><td>' + st + '</td>' +
            '<td class="num">' + fmtNum(a.credits) + '</td>' +
            '<td class="num">' + (a.credits_expiring ? fmtNum(a.credits_expiring) : '–') + '</td>' +
            '<td>' + (a.checkin_done ? '<span class="gw-ok">✓</span>' : '<span class="mute">–</span>') + '</td>' +
            '<td>' + esc(a.member_tier || a.member_pkg || '–') + '</td></tr>';
        }).join('') + '</tbody></table>';
    }
    // 按模型 / 按账号聚合（usage.by_model / by_account，KeyedAgg：内嵌 Agg 的
    // requests/errors/tokens/credits/avg_latency_ms/cache_hit_rate）。只展示窗口内有请求的，
    // 按请求数降序，各取前 8——完整清单在 wb2api 面板，这里给的是"谁在烧、烧在哪"。
    html += gwAggTable('按模型', usage && usage.by_model, function (r) { return r.key || '–'; });
    html += gwAggTable('按账号', usage && usage.by_account, function (r) {
      return r.extra || r.key || '–';  // by_account 的 extra 放昵称
    });
    if (logs && logs.entries && logs.entries.length) {
      html += '<div class="gw-sub">最近请求（' + logs.entries.length + '）</div>' +        '<table><thead><tr><th>时间</th><th>模型</th><th>账号</th><th>结果</th><th class="num">耗时</th><th class="num">Token</th><th class="num">积分</th><th>Client</th></tr></thead><tbody>' +
        logs.entries.map(function (e) {
          var ok = e.ok !== false;
          var outcome = esc(e.outcome || (ok ? 'ok' : 'fail')) + (e.attempts > 1 ? ' <span class="mute">×' + e.attempts + '</span>' : '');
          // Token 列只在成功时有意义；失败请求该列显示上游状态码。
          var tokCell = ok ? fmtNum(e.total_tokens) : esc(String(e.status || ''));
          return '<tr><td>' + fmtTime(e.time) + '</td><td class="max">' + esc(e.model || e.path) + '</td><td class="max">' + esc(e.account) + '</td>' +
            '<td><span class="' + (ok ? 'gw-ok' : 'gw-bad') + '">' + outcome + '</span></td>' +
            '<td class="num">' + fmtMs(e.duration_ms) + '</td>' +
            '<td class="num">' + tokCell + '</td>' +
            '<td class="num">' + (e.credit_known ? fmtNum(e.credit) : '–') + '</td>' +
            '<td class="max">' + esc(e.client_ip) + '</td></tr>';
        }).join('') + '</tbody></table>';
    }
    $('gwBody').innerHTML = html;
    $('gwState').textContent = '已连接 · v' + (ov.version || '?');
    $('gwState').className = 'gw-ok';
  }
  $('gwRefresh').addEventListener('click', loadGateway);
  $('gwHours').addEventListener('change', loadGateway);
  $('gwOpen').addEventListener('click', function (ev) {
    // 外链地址来自 config.workbuddy.base_url；取不到时不跳转。
    ev.preventDefault();
    api('GET', '/api/config').then(function (r) {
      var url = r.json.config && r.json.config.workbuddy && r.json.config.workbuddy.base_url;
      if (!url) { toast('未配置 workbuddy.base_url'); return; }
      window.open(url.replace(/\/$/, '') + '/panel/', '_blank');
    }).catch(function (e) { toast(e.message); });
  });

  loadAll();
  setInterval(loadAll, 30000);
})();
