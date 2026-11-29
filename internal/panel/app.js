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

  function statusHtml(a) {
    var s = a.status, label;
    if (s === 'ready') label = '可用';
    else if (s === 'cooldown') label = '冷却中';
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

  function renderAccounts() {
    var list = state.accounts.filter(function (a) {
      return !state.filter || a.platform === state.filter;
    });
    $('accCount').textContent = list.length + ' 个账号';
    var body = $('accBody');
    if (!list.length) {
      body.innerHTML = '<tr><td colspan="7" class="empty">没有账号。点击右上角「同步 wb2api」从网关拉取。</td></tr>';
      return;
    }
    var html = '';
    list.forEach(function (a) {
      var pct = 0;
      if (a.last_balance && a.last_balance.detail && a.last_balance.detail.total > 0) {
        pct = Math.min(100, Math.round(a.credits / a.last_balance.detail.total * 100));
      }
      html += '<tr data-id="' + esc(a.id) + '">' +
        '<td>' + platformTag(a.platform) + '</td>' +
        '<td title="' + esc(a.account_id) + '">' + esc(a.label || a.account_id) + '</td>' +
        '<td>' + statusHtml(a) + '</td>' +
        '<td class="num">' + fmtNum(a.credits) + '<div class="bar"><b style="width:' + pct + '%"></b></div></td>' +
        '<td>' + checkinHtml(a) + '</td>' +
        '<td class="mute">' + fmtTime(a.balance_at) + '</td>' +
        '<td>' +
          '<button class="xs" data-act="checkin" data-id="' + esc(a.id) + '">签到</button> ' +
          '<button class="xs" data-act="balance" data-id="' + esc(a.id) + '">余额</button> ' +
          (a.enabled
            ? '<button class="xs" data-act="disable" data-id="' + esc(a.id) + '">停用</button>'
            : '<button class="xs" data-act="enable" data-id="' + esc(a.id) + '">启用</button>') +
        '</td></tr>';
    });
    body.innerHTML = html;
  }

  function renderOverview(j) {
    var k = j.kpi || {};
    $('kTotal').textContent = k.total || 0;
    $('kReady').textContent = k.ready || 0;
    $('kChecked').textContent = k.checked_today || 0;
    $('kCredits').textContent = fmtNum(k.credits);
    $('kDead').textContent = k.session_dead || 0;
    $('schedTag').textContent = j.scheduler ? '调度中' : '调度器已停';
    $('schedTag').style.color = j.scheduler ? 'var(--ok)' : 'var(--bad)';
    var sel = $('fPlatform');
    if (sel.options.length === 1) {
      (j.platforms || []).forEach(function (p) {
        var o = document.createElement('option');
        o.value = p.id; o.textContent = p.id;
        sel.appendChild(o);
      });
    }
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
    api('GET', '/api/overview').then(function (r) { renderOverview(r.json); });
    api('GET', '/api/accounts').then(function (r) {
      state.accounts = r.json.accounts || [];
      renderAccounts();
    });
    api('GET', '/api/logs').then(function (r) { renderLogs(r.json); });
  }

  function doAction(act, id) {
    var p;
    if (act === 'checkin') p = api('POST', '/api/accounts/' + encodeURIComponent(id) + '/run/checkin');
    else if (act === 'balance') p = api('POST', '/api/accounts/' + encodeURIComponent(id) + '/run/balance');
    else if (act === 'enable') p = api('POST', '/api/accounts/' + encodeURIComponent(id) + '/enable');
    else if (act === 'disable') p = api('POST', '/api/accounts/' + encodeURIComponent(id) + '/disable');
    else return;
    p.then(function (r) {
      var j = r.json;
      if (j.ok && j.result) toast(j.result.message || '完成');
      else if (j.ok) toast('完成');
      else toast(j.error || '失败');
      loadAll();
    }).catch(function (e) { toast(e.message); });
  }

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

  $('btnCheckinAll').addEventListener('click', function () {
    var list = state.accounts.filter(function (a) { return a.enabled && a.status !== 'session_dead'; });
    if (!list.length) { toast('没有可签到的账号'); return; }
    toast('开始签到 ' + list.length + ' 个账号');
    var i = 0;
    function next() {
      if (i >= list.length) { loadAll(); return; }
      api('POST', '/api/accounts/' + encodeURIComponent(list[i].id) + '/run/checkin')
        .catch(function () {}).then(function () { i++; next(); });
    }
    next();
  });

  $('keySave').addEventListener('click', function () {
    localStorage.setItem(KEY, $('keyInput').value.trim());
    $('keyBar').classList.remove('show');
    loadAll();
  });

  if (key()) $('keyInput').value = key();
  loadAll();
  setInterval(loadAll, 30000);
})();
