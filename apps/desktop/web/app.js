(function () {
  'use strict';

  var tauri = window.__TAURI__ && window.__TAURI__.core;
  var state = null;
  var errorNode = document.getElementById('sign-error');
  var bridgeWarning = document.getElementById('bridge-warning');

  function $(id) { return document.getElementById(id); }
  function esc(value) {
    return String(value === null || value === undefined ? '' : value)
      .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
  }
  function nodeLabel(state, id) {
    var node = state.nodes.filter(function (n) { return n.id === id; })[0];
    return node ? node.label : id;
  }
  function modeLabel(mode) { return mode === 'auto' ? 'Автоматически' : 'С подтверждением'; }
  function timeLabel(seconds) {
    if (!seconds) return '—';
    try { return new Date(seconds * 1000).toLocaleTimeString('ru-RU'); } catch (e) { return String(seconds); }
  }
  function setError(message) {
    if (!errorNode) return;
    errorNode.hidden = !message;
    errorNode.textContent = message || '';
  }

  async function invoke(command, args, options) {
    if (!tauri) throw new Error('Tauri IPC недоступен в браузере');
    return tauri.invoke(command, args || {});
  }

  function renderPreflight(s) {
    var p = s.preflight;
    var cls = p.critical_allowed ? 'is-ok' : 'is-bad';
    $('preflight').innerHTML =
      '<div><dt>Связь с API</dt><dd class="' + (p.connected ? 'is-ok' : 'is-bad') + '">' + (p.connected ? 'Подтверждена · ' + esc(nodeLabel(s, s.current)) : 'Нет подтверждённой связи') + '</dd></div>' +
      '<div><dt>Доверие</dt><dd class="' + (p.trust_fresh ? 'is-ok' : 'is-bad') + '">' + (p.trust_fresh ? 'Актуально' : 'Устарело') + '</dd></div>' +
      '<div><dt>Preflight</dt><dd class="' + cls + '">' + (p.critical_allowed ? 'Критическое действие разрешено локально' : esc(p.reason || 'Недоступно')) + '</dd></div>' +
      '<div><dt>Ожидающая операция</dt><dd>' + (p.pending_exists ? 'Есть · повтор сохранит ID' : 'Нет') + '</dd></div>';
    var btn = $('sign-btn');
    if (p.pending_exists) {
      btn.textContent = 'Повторить с тем же ID';
      btn.disabled = !p.connected || !p.trust_fresh;
    } else {
      btn.textContent = 'Подписать команду';
      btn.disabled = !p.critical_allowed;
    }
  }

  function renderSigned(s) {
    var root = $('signed');
    if (!s.last_signed) { root.hidden = true; root.innerHTML = ''; return; }
    var x = s.last_signed;
    root.hidden = false;
    root.innerHTML =
      '<strong>Команда подписана · операция <span class="mono">' + esc(x.operation_id) + '</span></strong>' +
      '<span>Envelope: ' + x.envelope_bytes + ' байт · grant JWS: ' + x.grant_jws_bytes + ' байт · command JWS: ' + x.command_jws_bytes + ' байт</span>' +
      '<span>Ключ: OS keychain · fingerprint <span class="mono">' + esc(x.key_fingerprint.slice(0, 24)) + '…</span></span>' +
      '<span>JWS prefix: <span class="mono">' + esc(x.command_jws_prefix) + '…</span></span>' +
      '<span class="mono">Приватный ключ и seed в webview не передаются. Полный envelope хранится в Rust-ядре.</span>';
  }

  function renderPending(s) {
    var root = $('pending');
    if (!s.pending_operation) {
      root.innerHTML = '<p class="pending-empty">Нет ожидающей операции. Подпишите критическое действие слева.</p>';
      return;
    }
    var p = s.pending_operation;
    root.innerHTML = '<div class="pending-box">' +
      '<strong>' + esc(p.title) + '</strong>' +
      '<span>ID операции: <code>' + esc(p.operation_id) + '</code> · подписано ' + esc(timeLabel(p.signed_at)) + '</span>' +
      '<span>Конверт: ' + p.signed.envelope_bytes + ' байт · Owner ' + esc(p.signed.owner_id) + ' · профиль ' + esc(p.signed.profile_id) + '</span>' +
      '<span class="hint">ID сохраняется при смене API-узла и повторе. Реальной отправки в сеть в спайке нет.</span>' +
      '</div>';
  }

  function renderBanner(s) {
    var banner = $('banner');
    var title = '';
    var text = '';
    var kind = '';
    var notice = s.notice;
    if (!notice) {
      if (s.reauth_required) {
        banner.hidden = false;
        banner.className = 'banner banner--warning';
        $('banner-title').textContent = 'Требуется повторная аутентификация';
        $('banner-text').textContent = 'Новый API-узел не принял сессию. Операция сохраняет стабильный ID.';
        $('banner-actions').innerHTML = '';
        return;
      }
      banner.hidden = true;
      return;
    }
    if (notice.kind === 'lost') {
      kind = 'banner--danger';
      title = 'Соединение с API-узлом потеряно';
      text = 'Узел ' + nodeLabel(s, notice.from) + ' не отвечает. Показаны сохранённые данные — они могут быть устаревшими. VPN-подключения не прерываются. ';
      if (notice.mention_pending_operation && s.pending_operation) text += 'Операция ' + s.pending_operation.operation_id + ' продолжается по стабильному ID. ';
      if (notice.to) text += 'Предложено переключение на ' + nodeLabel(s, notice.to) + '.';
    } else if (notice.kind === 'pinned_blocked') {
      kind = 'banner--warning';
      title = 'Связь с закреплённым узлом потеряна';
      text = nodeLabel(s, notice.from) + ' закреплён вручную и не отвечает. Автоматическое переключение не выполняется.';
      if (notice.mention_pending_operation && s.pending_operation) text += ' Операция ' + s.pending_operation.operation_id + ' сохраняет ID.';
    } else if (notice.kind === 'offline') {
      kind = 'banner--danger';
      title = 'Нет связи с API-узлами';
      text = 'Ни один доверенный API-узел не отвечает. Показаны сохранённые данные — они могут быть устаревшими. VPN-подключения не прерываются.';
      if (notice.mention_pending_operation && s.pending_operation) text += ' Операция ' + s.pending_operation.operation_id + ' продолжает ожидать подтверждения.';
    } else {
      kind = 'banner--success';
      title = notice.kind === 'auto_switched' ? 'Автоматическое переключение API-узла' : 'Переключение API-узла подтверждено';
      text = notice.message + ' Синхронизация ' + timeLabel(s.now) + '.';
      if (notice.mention_pending_operation && s.pending_operation) text += ' Операция ' + s.pending_operation.operation_id + ' продолжается по стабильному ID на новом API-узле.';
      var fromNode = s.nodes.filter(function (n) { return n.id === notice.from; })[0];
      if (fromNode && fromNode.online && s.current !== fromNode.id) {
        text += ' ' + fromNode.label + ' снова доступен; автоматический возврат не выполняется.';
      }
    }
    banner.hidden = false;
    banner.className = 'banner ' + kind;
    $('banner-title').textContent = title;
    $('banner-text').textContent = text;
    var actions = '';
    if (notice.kind === 'lost' && notice.to) {
      actions += '<button type="button" class="primary" data-confirm-switch="' + esc(notice.to) + '">Переключить на ' + esc(nodeLabel(s, notice.to)) + '</button>';
    } else if (notice.kind === 'pinned_blocked' && notice.to) {
      actions += '<button type="button" class="primary" data-confirm-switch="' + esc(notice.to) + '">Переключить на ' + esc(nodeLabel(s, notice.to)) + '</button>';
    } else if (notice.kind === 'auto_switched' || notice.kind === 'confirmed_switched') {
      var original = s.nodes.filter(function (n) { return n.id === notice.from; })[0];
      if (original && original.online && s.current !== original.id) {
        actions += '<button type="button" data-return-node="' + esc(original.id) + '">Вернуться на ' + esc(original.label) + '</button>';
      }
    }
    $('banner-actions').innerHTML = actions;
  }

  function renderNodes(s) {
    $('mode-label').textContent = 'FR-12 · ' + modeLabel(s.mode);
    var active = document.querySelectorAll('[data-mode]');
    active.forEach(function (btn) {
      var on = btn.dataset.mode === s.mode;
      btn.classList.toggle('is-active', on);
      btn.setAttribute('aria-pressed', String(on));
    });

    $('nodes').innerHTML = s.nodes.map(function (node) {
      var current = node.id === s.current;
      var pinned = node.id === s.pinned;
      var tags = '';
      if (current) tags += '<span class="tag">текущий API</span>';
      if (pinned) tags += '<span class="tag tag--pin">закреплён</span>';
      if (!node.online) tags += '<span class="tag tag--off">не отвечает</span>';
      var actions = '';
      if (node.online) {
        if (!current) actions += '<button type="button" data-select-node="' + esc(node.id) + '">Выбрать</button>';
        actions += '<button type="button" data-fail-node="' + esc(node.id) + '">Отказ</button>';
      } else {
        actions += '<button type="button" data-restore-node="' + esc(node.id) + '">Вернуть</button>';
      }
      return '<div class="node">' +
        '<div class="node__main"><div class="node__name">' + esc(node.label) + tags + '</div>' +
        '<div class="node__meta">' + (node.online ? node.rtt_ms + ' мс · доверенный API' : 'недоступен') + '</div></div>' +
        '<div class="node__actions">' + actions + '</div></div>';
    }).join('');
  }

  function renderTrust(s) {
    var key = s.key;
    $('trust').innerHTML =
      '<div><dt>Хранилище ключа</dt><dd>' + esc(key.storage) + ' · ' + (key.exists ? 'ключ создан' : 'ключ будет создан при первой подписи') + '</dd></div>' +
      '<div><dt>Fingerprint</dt><dd>' + (key.fingerprint ? esc(key.fingerprint.slice(0, 24)) + '…' : '—') + '</dd></div>' +
      '<div><dt>Доверие</dt><dd class="' + (s.trust.fresh ? 'is-ok' : 'is-bad') + '">' + (s.trust.fresh ? 'Актуально' : 'Устарело') + ' · TTL ' + s.trust.max_age_secs + ' с (пилот)</dd></div>' +
      '<div><dt>Authority</dt><dd>Синтетический ключ спайка<br><span class="node__meta">' + esc(s.authority_public_key.slice(0, 20)) + '…</span></dd></div>';
  }

  function renderLog(s) {
    $('last-event').textContent = s.last_event || '—';
    var items = [];
    s.switch_log.slice().reverse().forEach(function (rec) {
      var reason = rec.reason === 'auto' ? 'автоматически' : rec.reason === 'confirm' ? 'с подтверждением' : 'вручную';
      items.push('<li><strong>' + esc(timeLabel(rec.at)) + '</strong> · ' + esc(nodeLabel(s, rec.from)) + ' → ' + esc(nodeLabel(s, rec.to)) + ' · ' + reason + '</li>');
    });
    if (s.pending_operation) {
      items.push('<li><strong>' + esc(timeLabel(s.pending_operation.signed_at)) + '</strong> · подписана операция <code>' + esc(s.pending_operation.operation_id) + '</code></li>');
    }
    if (!items.length) items.push('<li>Событий пока нет.</li>');
    $('log').innerHTML = items.join('');
  }

  function render(s) {
    state = s;
    $('bridge-warning').hidden = true;
    $('adapter').textContent = s.adapter;
    var current = s.nodes.filter(function (n) { return n.id === s.current; })[0];
    $('api-label').textContent = 'API · ' + (current ? current.label : s.current);
    var dot = $('conn-dot');
    dot.className = 'dot' + (!s.preflight.connected || !s.trust.fresh ? ' is-danger' : '');
    renderPreflight(s);
    renderSigned(s);
    renderPending(s);
    renderBanner(s);
    renderNodes(s);
    renderTrust(s);
    renderLog(s);
  }

  async function run(command, args) {
    try {
      setError('');
      var next = await invoke(command, args);
      render(next);
    } catch (error) {
      setError(String(error && error.message ? error.message : error));
    }
  }

  function bind() {
    $('sign-btn').addEventListener('click', function () {
      run('sign_exit_switch');
    });
    document.querySelectorAll('[data-mode]').forEach(function (btn) {
      btn.addEventListener('click', function () {
        run('set_mode', { mode: btn.dataset.mode });
      });
    });
    $('choose-auto').addEventListener('click', function () { run('choose_auto'); });
    $('clear-pin').addEventListener('click', function () { run('clear_pin'); });

    document.addEventListener('click', function (event) {
      var t = event.target;
      if (!t || !t.closest) return;
      var selectNode = t.closest('[data-select-node]');
      if (selectNode) { run('select_node', { node: selectNode.dataset.selectNode }); return; }
      var failNode = t.closest('[data-fail-node]');
      if (failNode) { run('simulate_failure', { node: failNode.dataset.failNode }); return; }
      var restoreNode = t.closest('[data-restore-node]');
      if (restoreNode) { run('simulate_restore', { node: restoreNode.dataset.restoreNode }); return; }
      var confirmSwitch = t.closest('[data-confirm-switch]');
      if (confirmSwitch) { run('confirm_switch', { candidate: confirmSwitch.dataset.confirmSwitch }); return; }
      var returnNode = t.closest('[data-return-node]');
      if (returnNode) { run('return_to_node', { node: returnNode.dataset.returnNode }); return; }
      var demo = t.closest('[data-demo]');
      if (demo) {
        var action = demo.dataset.demo;
        if (action === 'fail-all') {
          if (state) {
            var online = state.nodes.filter(function (n) { return n.online; }).map(function (n) { return n.id; });
            // Fail current first, then remaining nodes, to exercise the real state machine.
            (async function () {
              var refresh = state;
              var ordered = [refresh.current].concat(online.filter(function (id) { return id !== refresh.current; }));
              for (var i = 0; i < ordered.length; i += 1) {
                try {
                  var next = await invoke('simulate_failure', { node: ordered[i] });
                  render(next);
                  state = next;
                } catch (error) { setError(String(error)); break; }
              }
            })();
          }
          return;
        }
        if (action === 'restore-all') {
          if (state) {
            (async function () {
              var ids = state.nodes.filter(function (n) { return !n.online; }).map(function (n) { return n.id; });
              for (var i = 0; i < ids.length; i += 1) {
                try {
                  var next = await invoke('simulate_restore', { node: ids[i] });
                  render(next);
                  state = next;
                } catch (error) { setError(String(error)); break; }
              }
            })();
          }
          return;
        }
        if (action === 'toggle-trust') { run('toggle_trust'); return; }
        if (action === 'clear-pending') { run('clear_pending_demo'); return; }
        if (action === 'reset') { run('reset_demo'); return; }
      }
    });
  }

  async function init() {
    bind();
    if (!tauri) {
      bridgeWarning.hidden = false;
      $('sign-btn').disabled = true;
      $('api-label').textContent = 'Нет Tauri IPC';
      return;
    }
    await run('get_state');
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
  else init();
})();
