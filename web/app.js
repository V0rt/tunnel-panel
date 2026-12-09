/* Панель туннелей — клиентская логика. Без зависимостей, без сборки. */
(function () {
  'use strict';

  var POLL_MS = 10000;
  var LOG_LINES = 300;

  function $(sel, root) { return (root || document).querySelector(sel); }
  function $all(sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); }

  var els = {
    version: $('#cf-version'),
    summary: $('#summary'),
    tunnels: $('#tunnels'),
    empty: $('#empty'),
    notice: $('#notice'),
    noticeText: $('.notice__text'),
    noticeClose: $('#notice-close'),
    bootError: $('#boot-error'),
    bootText: $('#boot-text'),
    retry: $('#btn-retry'),
    refresh: $('#btn-refresh'),
    newBtn: $('#btn-new'),
    emptyNew: $('#btn-empty-new'),
    passwordBtn: $('#btn-password'),
    logout: $('#btn-logout'),
    footUpdated: $('#foot-updated'),
    createPanel: $('#panel-create'),
    createForm: $('#form-create'),
    createMsg: $('#create-msg'),
    createWarnings: $('#create-warnings'),
    createBtn: $('#btn-create'),
    passwordPanel: $('#panel-password'),
    passwordForm: $('#form-password'),
    passwordMsg: $('#password-msg'),
    passwordDone: $('#password-done'),
    logdock: $('#logdock'),
    logName: $('#log-name'),
    logMeta: $('#log-meta'),
    logPre: $('#log-pre'),
    logRefresh: $('#log-refresh'),
    logClose: $('#log-close')
  };

  var S = {
    csrf: '',
    list: [],
    byName: new Map(),
    cards: new Map(),
    busy: new Set(),
    loading: new Map(),
    editors: new Map(),
    logName: null,
    logBusy: false,
    stateBusy: false,
    pollId: null
  };

  /* ---------- утилиты ---------- */

  function stripAnsi(line) {
    /* eslint-disable-next-line no-control-regex */
    return String(line == null ? '' : line).replace(/\u001b\[[0-9;]*[A-Za-z]/g, '');
  }

  function plural(n, one, few, many) {
    var a = Math.abs(n) % 100;
    var b = a % 10;
    if (a > 10 && a < 20) { return many; }
    if (b > 1 && b < 5) { return few; }
    if (b === 1) { return one; }
    return many;
  }

  function fmtUptime(sec) {
    var s = Math.max(0, Math.floor(Number(sec) || 0));
    var m = Math.floor(s / 60);
    var h = Math.floor(m / 60);
    var d = Math.floor(h / 24);
    if (s < 60) { return s + ' с'; }
    if (m < 60) { return m + ' мин ' + pad(s % 60) + ' с'; }
    if (h < 24) { return h + ' ч ' + pad(m % 60) + ' мин'; }
    return d + ' д ' + (h % 24) + ' ч';
  }

  function pad(n) { return (n < 10 ? '0' : '') + n; }

  function timeNow() {
    var d = new Date();
    return pad(d.getHours()) + ':' + pad(d.getMinutes()) + ':' + pad(d.getSeconds());
  }

  function todayPrefix() {
    var d = new Date();
    return d.getFullYear() + '-' + pad(d.getMonth() + 1) + '-' + pad(d.getDate());
  }

  /* ---------- сеть ---------- */

  function api(path, body) {
    var init = { method: body === undefined ? 'GET' : 'POST', cache: 'no-store', headers: {} };
    if (body !== undefined) {
      init.headers['Content-Type'] = 'application/json';
      init.headers['X-CSRF-Token'] = S.csrf;
      init.body = JSON.stringify(body);
    }
    return fetch(path, init).then(function (res) {
      return res.json().catch(function () { return null; }).then(function (data) {
        if (res.status === 401) {
          location.replace('/login');
          throw new Error('Сессия истекла. Войдите заново.');
        }
        if (!res.ok) {
          throw new Error((data && data.error) || ('Ошибка ' + res.status));
        }
        return data || {};
      });
    }, function () {
      throw new Error('Нет связи с панелью. Проверьте соединение с роутером.');
    });
  }

  /* ---------- сообщения ---------- */

  function clearMsg(el) {
    if (!el) { return; }
    el.textContent = '';
    el.dataset.tone = '';
    el.hidden = true;
  }

  function setMsgEl(el, text, tone, warnings) {
    if (!el) { return; }
    el.textContent = '';
    el.dataset.tone = tone || '';
    if (text) {
      var span = document.createElement('span');
      span.className = 'msg__text';
      span.textContent = text;
      el.appendChild(span);
    }
    if (warnings && warnings.length) {
      var ul = document.createElement('ul');
      ul.className = 'warnlist';
      warnings.forEach(function (w) {
        var li = document.createElement('li');
        li.textContent = w;
        ul.appendChild(li);
      });
      el.appendChild(ul);
    }
    el.hidden = !el.textContent;
  }

  function setCardMsg(card, text, tone, warnings) {
    if (!card) { return; }
    setMsgEl(card.querySelector('[data-role="msg"]'), text, tone, warnings);
  }

  function setNotice(text) {
    if (!els.notice) { return; }
    els.noticeText.textContent = text || '';
    els.notice.hidden = !text;
  }

  /* ---------- карточки туннелей ---------- */

  function buildCard(tunnel) {
    var card = document.createElement('article');
    card.className = 'card';
    card.dataset.name = tunnel.name;
    card.dataset.running = tunnel.running ? 'true' : 'false';
    card.innerHTML =
      '<div class="card__head">' +
        '<div class="card__id">' +
          '<span class="dot" data-role="dot" aria-hidden="true"></span>' +
          '<div class="card__names">' +
            '<h2 class="card__name" data-role="name"></h2>' +
            '<code class="card__uuid" data-role="uuid"></code>' +
          '</div>' +
          '<span class="badge" data-role="state"></span>' +
        '</div>' +
        '<div class="card__actions">' +
          '<button type="button" class="btn btn--sm" data-act="start">Старт</button>' +
          '<button type="button" class="btn btn--sm" data-act="stop">Стоп</button>' +
          '<button type="button" class="btn btn--sm" data-act="restart">Рестарт</button>' +
          '<button type="button" class="btn btn--sm btn--ghost" data-act="log">Лог</button>' +
        '</div>' +
      '</div>' +
      '<div class="card__meta">' +
        '<span class="meta"><span class="meta__k">pid</span><span class="meta__v" data-role="pid">—</span></span>' +
        '<span class="meta"><span class="meta__k">uptime</span><span class="meta__v" data-role="uptime">—</span></span>' +
        '<span class="meta"><span class="meta__k">соединений</span><span class="meta__v" data-role="conns">0</span></span>' +
        '<label class="switch">' +
          '<input type="checkbox" data-act="autostart">' +
          '<span class="switch__box" aria-hidden="true"></span>' +
          '<span class="switch__label">Автозапуск</span>' +
        '</label>' +
        '<p class="msg card__msg" data-role="msg" role="status" hidden></p>' +
      '</div>' +
      '<div class="routes-wrap">' +
        '<div class="routes__cap">ingress</div>' +
        '<div class="routes" data-role="routes"></div>' +
        '<div class="routes__none" data-role="routes-none">маршруты не заданы</div>' +
      '</div>' +
      '<div class="card__foot">' +
        '<button type="button" class="btn btn--sm btn--ghost" data-act="edit">Изменить маршруты</button>' +
        '<span class="lastlog" data-role="lastlog"></span>' +
      '</div>' +
      '<div class="editor" data-role="editor" hidden>' +
        '<p class="editor__hint">Каждая строка — правило ingress: hostname и адрес сервиса.</p>' +
        '<div class="editor__rows" data-role="rows"></div>' +
        '<div class="editor__actions">' +
          '<button type="button" class="btn btn--sm" data-act="add-row">Добавить маршрут</button>' +
          '<span class="editor__spacer"></span>' +
          '<button type="button" class="btn btn--sm btn--accent" data-act="save">Сохранить</button>' +
          '<button type="button" class="btn btn--sm btn--ghost" data-act="cancel">Отмена</button>' +
        '</div>' +
        '<p class="msg" data-role="emsg" role="status" hidden></p>' +
      '</div>';
    return card;
  }

  function renderRoutes(card, ingress) {
    var box = card.querySelector('[data-role="routes"]');
    var none = card.querySelector('[data-role="routes-none"]');
    if (!box || !none) { return; }
    box.textContent = '';
    var list = Array.isArray(ingress) ? ingress : [];
    if (!list.length) {
      box.hidden = true;
      none.hidden = false;
      return;
    }
    box.hidden = false;
    none.hidden = true;
    list.forEach(function (rule) {
      var row = document.createElement('div');
      row.className = 'route';
      var h = document.createElement('code');
      h.className = 'route__h';
      h.textContent = rule && rule.hostname ? rule.hostname : '—';
      var lead = document.createElement('span');
      lead.className = 'route__lead';
      lead.setAttribute('aria-hidden', 'true');
      var s = document.createElement('code');
      s.className = 'route__s';
      s.textContent = rule && rule.service ? rule.service : '—';
      row.appendChild(h);
      row.appendChild(lead);
      row.appendChild(s);
      box.appendChild(row);
    });
  }

  function patchCard(card, t) {
    if (!card || !t) { return; }
    var busy = S.busy.has(t.name);
    var q = function (role) { return card.querySelector('[data-role="' + role + '"]'); };

    card.dataset.running = t.running ? 'true' : 'false';
    q('name').textContent = t.name;
    q('uuid').textContent = t.uuid || '—';
    q('uuid').title = t.uuid || '';

    var dot = q('dot');
    dot.dataset.state = t.running ? 'on' : 'off';

    var badge = q('state');
    badge.textContent = t.running ? 'работает' : 'остановлен';
    badge.dataset.tone = t.running ? 'ok' : 'idle';

    q('pid').textContent = t.running && t.pid ? String(t.pid) : '—';
    q('uptime').textContent = t.running ? fmtUptime(t.uptime_sec) : '—';
    q('conns').textContent = String(Number(t.conns) || 0);

    var auto = card.querySelector('[data-act="autostart"]');
    if (auto) {
      if (document.activeElement !== auto) { auto.checked = !!t.autostart; }
      auto.disabled = busy;
    }

    var startBtn = card.querySelector('[data-act="start"]');
    var stopBtn = card.querySelector('[data-act="stop"]');
    var restartBtn = card.querySelector('[data-act="restart"]');
    var editBtn = card.querySelector('[data-act="edit"]');
    if (startBtn) { startBtn.disabled = busy || !!t.running; }
    if (stopBtn) { stopBtn.disabled = busy || !t.running; }
    if (restartBtn) { restartBtn.disabled = busy || !t.running; }
    if (editBtn) { editBtn.disabled = busy; }

    ['start', 'stop', 'restart', 'log', 'edit'].forEach(function (act) {
      var btn = card.querySelector('[data-act="' + act + '"]');
      if (btn) { btn.classList.toggle('is-loading', S.loading.get(t.name) === btn); }
    });

    if (!S.editors.has(t.name)) { renderRoutes(card, t.ingress); }

    var last = q('lastlog');
    if (last) {
      var logs = Array.isArray(t.last_log) ? t.last_log : [];
      var line = logs.length ? stripAnsi(logs[logs.length - 1]).replace(/\s+$/, '') : '';
      last.textContent = line;
      last.title = line;
      last.hidden = !line;
    }
  }

  function summaryText(list) {
    if (!list.length) { return 'Туннелей нет'; }
    var running = list.filter(function (t) { return t.running; }).length;
    var conns = list.reduce(function (acc, t) { return acc + (Number(t.conns) || 0); }, 0);
    return list.length + ' ' + plural(list.length, 'туннель', 'туннеля', 'туннелей') +
      ' · запущено ' + running +
      ' · соединений ' + conns;
  }

  function applyState(state) {
    if (state.csrf) { S.csrf = state.csrf; }

    var version = state.cloudflared && state.cloudflared.version;
    if (els.version) { els.version.textContent = 'cloudflared ' + (version || '—'); }
    if (els.version) { els.version.dataset.known = version ? 'true' : 'false'; }

    var list = Array.isArray(state.tunnels) ? state.tunnels : [];
    S.list = list;
    S.byName = new Map();
    list.forEach(function (t) { S.byName.set(t.name, t); });

    // убрать карточки исчезнувших туннелей
    Array.from(S.cards.keys()).forEach(function (name) {
      if (!S.byName.has(name)) {
        var card = S.cards.get(name);
        if (card && card.parentNode) { card.parentNode.removeChild(card); }
        S.cards.delete(name);
        S.busy.delete(name);
        S.loading.delete(name);
        S.editors.delete(name);
        if (S.logName === name) { closeLog(); }
      }
    });

    list.forEach(function (t) {
      var card = S.cards.get(t.name);
      if (!card) {
        card = buildCard(t);
        S.cards.set(t.name, card);
        card.style.setProperty('--i', String(S.cards.size - 1));
        els.tunnels.appendChild(card);
      }
      patchCard(card, t);
    });

    els.tunnels.hidden = !list.length;
    els.empty.hidden = !!list.length;
    els.summary.textContent = summaryText(list);
    els.summary.dataset.stale = 'false';
    els.footUpdated.textContent = 'обновлено ' + timeNow();

    if (S.logName) { loadLog(); }
  }

  function refresh(silent) {
    if (S.stateBusy) { return Promise.resolve(); }
    S.stateBusy = true;
    els.tunnels.setAttribute('aria-busy', 'true');
    return api('/api/state').then(function (state) {
      els.bootError.hidden = true;
      applyState(state);
      if (!silent) { setNotice(''); }
    }).catch(function (err) {
      els.tunnels.setAttribute('aria-busy', 'false');
      if (!S.list.length) { showBootError(err.message); }
      else if (!silent) { setNotice(err.message); }
      els.summary.dataset.stale = 'true';
      els.footUpdated.textContent = 'нет связи · ' + timeNow();
    }).then(function () {
      S.stateBusy = false;
      els.tunnels.setAttribute('aria-busy', 'false');
    });
  }

  function showBootError(text) {
    els.bootText.textContent = text || 'Нет связи с панелью.';
    els.bootError.hidden = false;
    els.summary.textContent = 'Состояние недоступно';
  }

  /* ---------- действия с туннелем ---------- */

  function setBusy(name, flag, btn) {
    if (flag) {
      S.busy.add(name);
      if (btn) {
        S.loading.set(name, btn);
        btn.classList.add('is-loading');
      }
    } else {
      S.busy.delete(name);
      var current = S.loading.get(name);
      if (current) { current.classList.remove('is-loading'); }
      S.loading.delete(name);
    }
    var t = S.byName.get(name);
    var card = S.cards.get(name);
    if (t && card) { patchCard(card, t); }
  }

  var ACTIONS = {
    start: { path: '/api/tunnel/start', done: 'Туннель запущен.' },
    stop: { path: '/api/tunnel/stop', done: 'Туннель остановлен.' },
    restart: { path: '/api/tunnel/restart', done: 'Туннель перезапущен.' }
  };

  function tunnelAction(name, act, btn) {
    var spec = ACTIONS[act];
    if (!spec) { return; }
    if (act === 'stop' && !confirm('Остановить туннель «' + name + '»?')) { return; }
    if (act === 'restart' && !confirm('Перезапустить туннель «' + name + '»?')) { return; }

    var card = S.cards.get(name);
    if (!card) { return; }
    setCardMsg(card, '', '');
    setBusy(name, true, btn);

    api(spec.path, { name: name }).then(function (res) {
      var text = (res && res.message) || spec.done;
      var warnings = res && res.warnings;
      setCardMsg(card, text, warnings && warnings.length ? 'warn' : 'ok', warnings);
      return refresh(true);
    }).catch(function (err) {
      setCardMsg(card, err.message, 'error');
    }).then(function () {
      setBusy(name, false);
    });
  }

  function toggleAutostart(name, checked, input) {
    var card = S.cards.get(name);
    var t = S.byName.get(name);
    setCardMsg(card, '', '');
    setBusy(name, true);
    api('/api/tunnel/autostart', { name: name, autostart: checked }).then(function () {
      if (t) { t.autostart = checked; }
      setCardMsg(card, checked ? 'Автозапуск включён.' : 'Автозапуск выключен.', 'ok');
    }).catch(function (err) {
      if (input) { input.checked = !checked; }
      setCardMsg(card, err.message, 'error');
    }).then(function () {
      setBusy(name, false);
    });
  }

  /* ---------- редактор ingress ---------- */

  function openEditor(name, card) {
    var t = S.byName.get(name);
    var rows = ((t && t.ingress) || []).map(function (rule) {
      return { hostname: (rule && rule.hostname) || '', service: (rule && rule.service) || '' };
    });
    if (!rows.length) { rows.push({ hostname: '', service: '' }); }

    var editor = { rows: rows };
    S.editors.set(name, editor);

    var box = card.querySelector('[data-role="editor"]');
    box.hidden = false;
    var editBtn = card.querySelector('[data-act="edit"]');
    if (editBtn) { editBtn.textContent = 'Скрыть маршруты'; }
    clearMsg(card.querySelector('[data-role="emsg"]'));
    renderEditorRows(card, editor);

    var first = box.querySelector('input');
    if (first) { first.focus(); }
  }

  function renderEditorRows(card, editor) {
    var box = card.querySelector('[data-role="rows"]');
    if (!box) { return; }
    box.textContent = '';
    editor.rows.forEach(function (row, index) {
      var el = document.createElement('div');
      el.className = 'erow';
      el.dataset.index = String(index);

      var host = document.createElement('input');
      host.className = 'input input--mono';
      host.dataset.k = 'hostname';
      host.placeholder = 'hostname';
      host.spellcheck = false;
      host.autocomplete = 'off';
      host.setAttribute('aria-label', 'Hostname маршрута ' + (index + 1));
      host.value = row.hostname || '';

      var arrow = document.createElement('span');
      arrow.className = 'erow__arrow';
      arrow.setAttribute('aria-hidden', 'true');
      arrow.textContent = '→';

      var service = document.createElement('input');
      service.className = 'input input--mono';
      service.dataset.k = 'service';
      service.placeholder = 'http://192.168.1.10:8080';
      service.spellcheck = false;
      service.autocomplete = 'off';
      service.setAttribute('aria-label', 'Сервис маршрута ' + (index + 1));
      service.value = row.service || '';

      var del = document.createElement('button');
      del.type = 'button';
      del.className = 'btn btn--sm btn--ghost erow__del';
      del.dataset.act = 'del-row';
      del.textContent = 'Удалить';
      del.setAttribute('aria-label', 'Удалить маршрут ' + (index + 1));

      el.appendChild(host);
      el.appendChild(arrow);
      el.appendChild(service);
      el.appendChild(del);
      box.appendChild(el);
    });
  }

  function closeEditor(name, card) {
    S.editors.delete(name);
    if (!card) { return; }
    var box = card.querySelector('[data-role="editor"]');
    if (box) { box.hidden = true; }
    var editBtn = card.querySelector('[data-act="edit"]');
    if (editBtn) { editBtn.textContent = 'Изменить маршруты'; }
    clearMsg(card.querySelector('[data-role="emsg"]'));
    var t = S.byName.get(name);
    if (t) { renderRoutes(card, t.ingress); }
  }

  function toggleEditor(name, card) {
    var box = card.querySelector('[data-role="editor"]');
    if (box && !box.hidden) { closeEditor(name, card); return; }
    openEditor(name, card);
  }

  function addEditorRow(name, card) {
    var editor = S.editors.get(name);
    if (!editor) { return; }
    editor.rows.push({ hostname: '', service: '' });
    renderEditorRows(card, editor);
    var inputs = $all('.erow input', card.querySelector('[data-role="rows"]'));
    var last = inputs[inputs.length - 2];
    if (last) { last.focus(); }
  }

  function removeEditorRow(name, card, index) {
    var editor = S.editors.get(name);
    if (!editor) { return; }
    editor.rows.splice(index, 1);
    if (!editor.rows.length) { editor.rows.push({ hostname: '', service: '' }); }
    renderEditorRows(card, editor);
  }

  function saveIngress(name, card, btn) {
    var editor = S.editors.get(name);
    if (!editor) { return; }
    var emsg = card.querySelector('[data-role="emsg"]');
    var clean = [];

    for (var i = 0; i < editor.rows.length; i += 1) {
      var row = editor.rows[i];
      var hostname = String(row.hostname || '').trim();
      var service = String(row.service || '').trim();
      if (!hostname && !service) { continue; }
      if (!hostname || !service) {
        setMsgEl(emsg, 'В каждом маршруте нужны hostname и адрес сервиса.', 'error');
        return;
      }
      clean.push({ hostname: hostname, service: service });
    }

    if (!clean.length) {
      setMsgEl(emsg, 'Добавьте хотя бы один маршрут.', 'error');
      return;
    }

    clearMsg(emsg);
    setBusy(name, true, btn);

    api('/api/tunnel/ingress', { name: name, ingress: clean }).then(function (res) {
      var t = S.byName.get(name);
      if (t) { t.ingress = clean; }
      closeEditor(name, card);
      var warnings = res && res.warnings;
      setCardMsg(card, 'Маршруты сохранены.', warnings && warnings.length ? 'warn' : 'ok', warnings);
      return refresh(true);
    }).catch(function (err) {
      setMsgEl(emsg, err.message, 'error');
    }).then(function () {
      setBusy(name, false);
    });
  }

  /* ---------- журнал ---------- */

  function openLog(name) {
    S.logName = name;
    els.logName.textContent = name;
    els.logMeta.textContent = 'загрузка…';
    els.logMeta.dataset.tone = '';
    els.logPre.textContent = '';
    els.logPre.dataset.filled = '0';
    els.logdock.hidden = false;
    document.body.classList.add('log-open');
    loadLog();
  }

  function closeLog() {
    S.logName = null;
    els.logdock.hidden = true;
    document.body.classList.remove('log-open');
    els.logPre.textContent = '—';
  }

  function loadLog() {
    if (!S.logName || S.logBusy) { return; }
    S.logBusy = true;

    var pre = els.logPre;
    var wasPinned = pre.dataset.filled !== '1' ||
      (pre.scrollHeight - pre.scrollTop - pre.clientHeight) < 48;

    els.logRefresh.classList.add('is-loading');
    els.logRefresh.disabled = true;

    var url = '/api/log?name=' + encodeURIComponent(S.logName) + '&lines=' + LOG_LINES;
    api(url).then(function (res) {
      var lines = (Array.isArray(res.log) ? res.log : []).map(stripAnsi);
      pre.textContent = lines.length ? lines.join('\n') : 'Журнал пуст.';
      pre.dataset.filled = '1';
      els.logMeta.textContent = lines.length + ' ' +
        plural(lines.length, 'строка', 'строки', 'строк') + ' · ' + timeNow();
      els.logMeta.dataset.tone = '';
      if (wasPinned) { pre.scrollTop = pre.scrollHeight; }
    }).catch(function (err) {
      els.logMeta.textContent = err.message;
      els.logMeta.dataset.tone = 'error';
    }).then(function () {
      S.logBusy = false;
      els.logRefresh.disabled = false;
      els.logRefresh.classList.remove('is-loading');
    });
  }

  /* ---------- формы ---------- */

  function togglePanel(id) {
    var panel = document.getElementById(id);
    if (!panel) { return; }
    var willOpen = panel.hidden;
    panel.hidden = !willOpen;

    var toggle = id === 'panel-create' ? els.newBtn : els.passwordBtn;
    if (toggle) { toggle.setAttribute('aria-expanded', willOpen ? 'true' : 'false'); }

    if (id === 'panel-password' && willOpen) { resetPasswordPanel(); }

    if (willOpen) {
      var focusable = panel.querySelector('input, textarea, button');
      if (focusable) { focusable.focus(); }
    } else if (toggle) {
      toggle.focus();
    }
  }

  function closePanel(id) {
    var panel = document.getElementById(id);
    if (!panel || panel.hidden) { return; }
    panel.hidden = true;
    var toggle = id === 'panel-create' ? els.newBtn : els.passwordBtn;
    if (toggle) {
      toggle.setAttribute('aria-expanded', 'false');
      toggle.focus();
    }
  }

  function resetPasswordPanel() {
    els.passwordDone.hidden = true;
    els.passwordForm.hidden = false;
    els.passwordForm.reset();
    clearMsg(els.passwordMsg);
  }

  function onPasswordSubmit(event) {
    event.preventDefault();
    var form = event.currentTarget;
    var current = form.elements.current_password.value || '';
    var password = form.elements.password.value || '';
    var repeat = form.elements.repeat.value || '';

    if (!current) {
      setMsgEl(els.passwordMsg, 'Введите текущий пароль.', 'error');
      form.elements.current_password.focus();
      return;
    }
    if (password.length < 8) {
      setMsgEl(els.passwordMsg, 'Пароль должен быть не короче 8 символов.', 'error');
      form.elements.password.focus();
      return;
    }
    if (password !== repeat) {
      setMsgEl(els.passwordMsg, 'Пароли не совпадают.', 'error');
      form.elements.repeat.focus();
      return;
    }

    var btn = $('#btn-password-save');
    var inputs = $all('input', form);
    clearMsg(els.passwordMsg);
    btn.disabled = true;
    btn.classList.add('is-loading');
    inputs.forEach(function (i) { i.disabled = true; });

    api('/api/password', { current_password: current, password: password }).then(function () {
      form.reset();
      form.hidden = true;
      els.passwordDone.hidden = false;
      setMsgEl(els.passwordMsg, '', '');
    }).catch(function (err) {
      setMsgEl(els.passwordMsg, err.message, 'error');
    }).then(function () {
      btn.disabled = false;
      btn.classList.remove('is-loading');
      inputs.forEach(function (i) { i.disabled = false; });
    });
  }

  function onCreateSubmit(event) {
    event.preventDefault();
    var form = event.currentTarget;
    var name = String(form.elements.name.value || '').trim();
    var hostname = String(form.elements.hostname.value || '').trim();
    var service = String(form.elements.service.value || '').trim();

    clearMsg(els.createMsg);
    els.createWarnings.hidden = true;
    els.createWarnings.textContent = '';

    if (!name) {
      setMsgEl(els.createMsg, 'Укажите имя туннеля.', 'error');
      form.elements.name.focus();
      return;
    }
    if (!/^[a-z0-9][a-z0-9-]{0,30}$/.test(name)) {
      setMsgEl(els.createMsg, 'Имя: строчные латинские буквы, цифры и дефис, до 31 символа.', 'error');
      form.elements.name.focus();
      return;
    }
    if ((hostname && !service) || (!hostname && service)) {
      setMsgEl(els.createMsg, 'Заполните hostname и сервис вместе или оставьте оба поля пустыми.', 'error');
      return;
    }

    var inputs = $all('input', form);
    els.createBtn.disabled = true;
    els.createBtn.classList.add('is-loading');
    inputs.forEach(function (i) { i.disabled = true; });

    api('/api/tunnel/create', { name: name, hostname: hostname, service: service }).then(function (res) {
      var warnings = res && res.warnings;
      setMsgEl(els.createMsg, 'Туннель «' + name + '» создан.', warnings && warnings.length ? 'warn' : 'ok');
      if (warnings && warnings.length) {
        els.createWarnings.textContent = '';
        warnings.forEach(function (w) {
          var li = document.createElement('li');
          li.textContent = w;
          els.createWarnings.appendChild(li);
        });
        els.createWarnings.hidden = false;
      }
      form.reset();
      return refresh(true);
    }).catch(function (err) {
      setMsgEl(els.createMsg, err.message, 'error');
    }).then(function () {
      els.createBtn.disabled = false;
      els.createBtn.classList.remove('is-loading');
      inputs.forEach(function (i) { i.disabled = false; });
    });
  }

  /* ---------- события ---------- */

  function onTunnelsClick(event) {
    var btn = event.target.closest('[data-act]');
    if (!btn) { return; }
    var card = btn.closest('.card');
    if (!card) { return; }
    var name = card.dataset.name;
    var act = btn.dataset.act;

    if (act === 'start' || act === 'stop' || act === 'restart') {
      tunnelAction(name, act, btn);
    } else if (act === 'log') {
      openLog(name);
    } else if (act === 'edit') {
      toggleEditor(name, card);
    } else if (act === 'add-row') {
      addEditorRow(name, card);
    } else if (act === 'del-row') {
      var row = btn.closest('.erow');
      removeEditorRow(name, card, row ? Number(row.dataset.index) : -1);
    } else if (act === 'save') {
      saveIngress(name, card, btn);
    } else if (act === 'cancel') {
      closeEditor(name, card);
    }
  }

  function onTunnelsInput(event) {
    var input = event.target;
    if (!input.dataset || !input.dataset.k) { return; }
    var row = input.closest('.erow');
    var card = input.closest('.card');
    if (!row || !card) { return; }
    var editor = S.editors.get(card.dataset.name);
    if (!editor) { return; }
    var index = Number(row.dataset.index);
    if (!editor.rows[index]) { return; }
    editor.rows[index][input.dataset.k] = input.value;
  }

  function onTunnelsChange(event) {
    var input = event.target;
    if (!input.dataset || input.dataset.act !== 'autostart') { return; }
    var card = input.closest('.card');
    if (!card) { return; }
    toggleAutostart(card.dataset.name, input.checked, input);
  }

  function onLogout() {
    fetch('/logout', {
      method: 'POST',
      cache: 'no-store',
      headers: { 'X-CSRF-Token': S.csrf }
    }).catch(function () {
      /* всё равно уходим на страницу входа */
    }).then(function () {
      location.replace('/login');
    });
  }

  function startPoll() {
    if (S.pollId) { return; }
    S.pollId = setInterval(function () {
      if (document.visibilityState === 'visible') { refresh(true); }
    }, POLL_MS);
  }

  function stopPoll() {
    if (!S.pollId) { return; }
    clearInterval(S.pollId);
    S.pollId = null;
  }

  function bind() {
    els.tunnels.addEventListener('click', onTunnelsClick);
    els.tunnels.addEventListener('input', onTunnelsInput);
    els.tunnels.addEventListener('change', onTunnelsChange);

    els.refresh.addEventListener('click', function () { refresh(false); });
    els.newBtn.addEventListener('click', function () { togglePanel('panel-create'); });
    if (els.emptyNew) { els.emptyNew.addEventListener('click', function () { togglePanel('panel-create'); }); }
    els.passwordBtn.addEventListener('click', function () { togglePanel('panel-password'); });
    els.logout.addEventListener('click', onLogout);
    els.retry.addEventListener('click', function () { els.bootError.hidden = true; refresh(false); });
    els.noticeClose.addEventListener('click', function () { setNotice(''); });

    els.createForm.addEventListener('submit', onCreateSubmit);
    els.passwordForm.addEventListener('submit', onPasswordSubmit);

    els.logRefresh.addEventListener('click', function () { loadLog(); });
    els.logClose.addEventListener('click', closeLog);

    document.addEventListener('click', function (event) {
      var closer = event.target.closest('[data-close]');
      if (closer) { closePanel(closer.dataset.close); }
    });

    document.addEventListener('keydown', function (event) {
      if (event.key !== 'Escape') { return; }
      if (!els.logdock.hidden) { closeLog(); return; }
      var openEditorCard = els.tunnels.querySelector('.editor:not([hidden])');
      if (openEditorCard) {
        var card = openEditorCard.closest('.card');
        if (card) { closeEditor(card.dataset.name, card); }
      }
    });

    document.addEventListener('visibilitychange', function () {
      if (document.visibilityState === 'visible') {
        refresh(true);
        startPoll();
      } else {
        stopPoll();
      }
    });
  }

  function init() {
    if (!els.tunnels) { return; }
    bind();
    refresh(false).then(function () {
      startPoll();
    });
    if (document.visibilityState !== 'visible') { stopPoll(); }
  }

  init();
})();
