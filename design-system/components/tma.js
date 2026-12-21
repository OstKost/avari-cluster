(function () {
  'use strict';

  var $ = function (selector, root) { return (root || document).querySelector(selector); };
  var $$ = function (selector, root) { return Array.prototype.slice.call((root || document).querySelectorAll(selector)); };
  var sdk = window.AvariUI || null;

  /* ----------------------------------------------------------------------
     View router (hash-backed, like the other prototypes)
     ---------------------------------------------------------------------- */
  var views = $$('[data-tma-view]');
  var navLinks = $$('[data-tma-nav]');
  var viewNames = views.map(function (view) { return view.dataset.tmaView; });
  var originalTitle = document.title;
  var titles = { home: 'Обзор', keys: 'Мои ключи', monitor: 'Мониторинг', pay: 'Оплата' };

  function updateActiveNav(name) {
    navLinks.forEach(function (link) {
      if (link.dataset.tmaNav === name) link.setAttribute('aria-current', 'page');
      else link.removeAttribute('aria-current');
    });
    if (sdk && sdk.syncActiveIcons) sdk.syncActiveIcons(true);
  }

  function activateView(name, options) {
    if (viewNames.indexOf(name) === -1) name = 'home';
    views.forEach(function (view) {
      view.hidden = view.dataset.tmaView !== name;
    });
    updateActiveNav(name);
    document.title = (titles[name] || 'Обзор') + ' — Avari Cluster · Telegram Mini App';
    if (!options || options.initial !== true) {
      if (options && options.scroll === false) {
        /* keep position */
      } else {
        window.scrollTo(0, 0);
      }
    }
    if (name === 'keys') {
      /* The tab indicator is measured while visible. */
      var syncTabIndicator = function () { window.dispatchEvent(new Event('resize')); };
      syncTabIndicator();
      window.requestAnimationFrame(syncTabIndicator);
    }
    return name;
  }

  function goToView(name) {
    var next = activateView(name, { scroll: true });
    try {
      if (window.history && window.history.replaceState) window.history.replaceState(null, '', '#' + next);
      else window.location.hash = next;
    } catch (error) {}
  }

  $$('[data-tma-nav]').forEach(function (link) {
    link.addEventListener('click', function (event) {
      event.preventDefault();
      goToView(link.dataset.tmaNav);
    });
  });

  var initialName = (window.location.hash || '').replace(/^#/, '');
  /* View sections use prefixed ids, so a #keys-like fragment never makes the
     browser auto-scroll past the sticky topbar; the router opens the view. */
  activateView(viewNames.indexOf(initialName) !== -1 ? initialName : 'home', { initial: true });
  window.addEventListener('hashchange', function () {
    var name = (window.location.hash || '').replace(/^#/, '');
    if (viewNames.indexOf(name) !== -1) activateView(name, { scroll: true });
  });
  if (sdk && sdk.syncActiveIcons) sdk.syncActiveIcons(false);

  /* ----------------------------------------------------------------------
     Toast
     ---------------------------------------------------------------------- */
  var toast = $('[data-tma-toast]');
  var toastTimer = null;
  function showToast(message) {
    if (!toast) return;
    if (toastTimer) window.clearTimeout(toastTimer);
    toast.textContent = message;
    toast.hidden = false;
    toastTimer = window.setTimeout(function () {
      toast.hidden = true;
      toastTimer = null;
    }, 2400);
  }

  /* ----------------------------------------------------------------------
     API connection: indicator in the topbar, confirmed switch only on loss
     (FR-11; switching the API node never changes the VPN route)
     ---------------------------------------------------------------------- */
  var connection = { online: true, node: 'A', freshness: 'fresh' };
  var offlineBanner = $('[data-tma-offline]');
  var syncResult = $('[data-tma-sync-result]');
  var syncTitle = $('[data-tma-sync-title]');
  var syncText = $('[data-tma-sync-text]');
  var apiChip = $('[data-tma-api]');
  var apiLabel = $('[data-tma-api-label]');
  var profileConn = $('[data-tma-profile-conn]');
  var profileApi = $('[data-tma-profile-api]');
  var profileStatus = $('[data-tma-profile-status]');
  var freshnessNodes = $$('[data-tma-freshness]');

  function renderConnection() {
    var online = connection.online;
    if (apiChip) {
      apiChip.classList.toggle('is-offline', !online);
      apiChip.setAttribute('title', online
        ? 'Выбранный API-узел: Узел ' + connection.node + '. Связь стабильна.'
        : 'API-узел Узел ' + connection.node + ' не отвечает. Соединение потеряно.');
    }
    if (apiLabel) apiLabel.textContent = 'API · Узел ' + connection.node;
    if (profileApi) profileApi.textContent = 'Узел ' + connection.node + ' (API)';
    if (profileStatus) profileStatus.textContent = online ? 'Связь стабильна' : 'Соединение потеряно';
    if (profileConn) profileConn.classList.toggle('is-offline', !online);
    if (offlineBanner) offlineBanner.hidden = online;
    if (offlineBanner) {
      var offlineText = $('[data-tma-offline-text]', offlineBanner);
      if (offlineText) {
        offlineText.textContent = 'Узел ' + connection.node + ' не отвечает. Показаны сохранённые данные на 14:30 — они могут быть устаревшими. VPN-подключение при этом не прерывается.';
      }
    }
    freshnessNodes.forEach(function (node) {
      node.classList.toggle('is-stale', !online);
      if (!online) node.textContent = 'Данные могут быть устаревшими · последняя синхронизация 14:30';
      else if (connection.freshness === 'synced') node.textContent = 'Обновлено только что · проверки узлов';
      else node.textContent = 'Обновлено 2 мин назад · проверки узлов';
    });
  }

  function showSyncResult(title, text) {
    if (!syncResult) return;
    if (syncTitle) syncTitle.textContent = title;
    if (syncText) syncText.textContent = text;
    syncResult.hidden = false;
  }

  function hideSyncResult() {
    if (syncResult) syncResult.hidden = true;
  }

  function simulateOffline() {
    connection.online = false;
    connection.freshness = 'stale';
    hideSyncResult();
    renderConnection();
    var profileSheet = $('#profile-sheet');
    if (profileSheet && sdk) sdk.closeSheet(profileSheet);
    window.setTimeout(function () {
      var switchButton = $('[data-tma-open-switch]');
      if (switchButton) switchButton.focus();
    }, 120);
  }

  function restoreConnection(node, title) {
    connection.online = true;
    connection.node = node;
    connection.freshness = 'synced';
    renderConnection();
    showSyncResult(title, 'Данные синхронизированы только что. VPN-подключение и маршрут Entry → Exit не изменились.');
    window.setTimeout(function () {
      var dismiss = $('[data-dismiss-sync]');
      if (dismiss) dismiss.focus();
    }, 80);
  }

  var demoOffline = $('[data-demo-offline]');
  if (demoOffline) demoOffline.addEventListener('click', simulateOffline);

  var retryButton = $('[data-demo-retry]');
  if (retryButton) {
    retryButton.addEventListener('click', function () {
      restoreConnection(connection.node, 'Связь с Узлом ' + connection.node + ' восстановлена');
    });
  }

  var switchConfirm = $('[data-api-switch-confirm]');
  if (switchConfirm) {
    switchConfirm.addEventListener('click', function () {
      restoreConnection('B', 'Связь восстановлена через Узел B (резерв)');
    });
  }

  var dismissSync = $('[data-dismiss-sync]');
  if (dismissSync) {
    dismissSync.addEventListener('click', function () {
      hideSyncResult();
      var activeLink = $('.tma-tabbar [data-tma-nav][aria-current="page"]');
      if (activeLink) {
        window.setTimeout(function () { activeLink.focus(); }, 0);
      }
    });
  }

  renderConnection();

  /* ----------------------------------------------------------------------
     Monitoring refresh (basic status only; cached while offline)
     ---------------------------------------------------------------------- */
  var monitorRefresh = $('[data-tma-monitor-refresh]');
  if (monitorRefresh) {
    var monitorOriginal = monitorRefresh.innerHTML;
    monitorRefresh.addEventListener('click', function () {
      if (!connection.online) {
        showToast('Нет связи с API. Показаны последние сохранённые данные.');
        return;
      }
      if (monitorRefresh.disabled) return;
      monitorRefresh.disabled = true;
      monitorRefresh.innerHTML = '<span class="av-btn__spinner" aria-hidden="true"></span><span>Проверяю…</span>';
      window.setTimeout(function () {
        monitorRefresh.disabled = false;
        monitorRefresh.innerHTML = monitorOriginal;
        connection.freshness = 'synced';
        renderConnection();
        showToast('Статус серверов обновлён');
      }, 900);
    });
  }

  /* ----------------------------------------------------------------------
     Create key sheet: auto/expert modes, over-limit draft result
     ---------------------------------------------------------------------- */
  var createSheet = $('#create-sheet');
  var createForm = $('[data-tma-create-form]', createSheet || document);
  var createStatus = $('[data-create-status]', createSheet || document);
  var createSubmit = createForm ? $('button[type="submit"]', createForm) : null;
  var createSubmitLabel = createSubmit ? createSubmit.textContent : '';

  function setCreateMode(mode) {
    if (!createSheet) return;
    $$('[data-tma-create-mode]', createSheet).forEach(function (button) {
      button.setAttribute('aria-pressed', String(button.dataset.tmaCreateMode === mode));
    });
    $$('[data-tma-create-panel]', createSheet).forEach(function (panel) {
      panel.hidden = panel.dataset.tmaCreatePanel !== mode;
    });
  }

  function resetCreateSheet() {
    if (!createForm) return;
    createForm.reset();
    if (createStatus) createStatus.hidden = true;
    if (createSubmit) {
      createSubmit.disabled = false;
      createSubmit.textContent = createSubmitLabel;
    }
    setCreateMode('auto');
  }

  if (createSheet) {
    document.addEventListener('click', function (event) {
      var trigger = event.target.closest ? event.target.closest('[data-sheet-open="create-sheet"]') : null;
      if (trigger) resetCreateSheet();
    }, true);

    $$('[data-tma-create-mode]', createSheet).forEach(function (button) {
      button.addEventListener('click', function () {
        setCreateMode(button.dataset.tmaCreateMode);
      });
    });
    setCreateMode('auto');
  }

  if (createForm) {
    createForm.addEventListener('submit', function (event) {
      event.preventDefault();
      if (createStatus) {
        createStatus.hidden = false;
        var text = $('[data-create-status-text]', createStatus);
        if (text) {
          text.textContent = 'Ключ «' + (createForm.querySelector('[name="key-name"]').value.trim() || 'Новый ключ') + '» создан как черновик и отправлен на одобрение администратору. Он появится в разделе «Мои ключи» со статусом «Черновик».';
        }
        createStatus.setAttribute('tabindex', '-1');
        createStatus.focus({ preventScroll: true });
        createStatus.scrollIntoView({ block: 'nearest' });
      }
      if (createSubmit) {
        createSubmit.disabled = true;
        createSubmit.textContent = 'Черновик создан';
      }
    });
  }

  /* ----------------------------------------------------------------------
     Bottom sheets: swipe down on the handle to dismiss (close button stays)
     ---------------------------------------------------------------------- */
  $$('.tma-sheet .av-sheet__handle').forEach(function (handle) {
    var sheet = handle.closest('.av-sheet');
    if (!sheet) return;
    var startY = null;
    var startX = null;
    var pointerId = null;
    var dragging = false;

    function resetDrag() {
      startY = null;
      startX = null;
      pointerId = null;
      dragging = false;
      sheet.style.transition = '';
      sheet.style.transform = '';
    }

    handle.addEventListener('pointerdown', function (event) {
      if (event.button !== undefined && event.button !== 0) return;
      if (!sheet.classList.contains('is-open')) return;
      pointerId = event.pointerId;
      startY = event.clientY;
      startX = event.clientX;
      dragging = true;
      sheet.style.transition = 'none';
      if (handle.setPointerCapture && pointerId !== undefined) {
        try { handle.setPointerCapture(pointerId); } catch (error) {}
      }
      event.preventDefault();
    });

    handle.addEventListener('pointermove', function (event) {
      if (!dragging || pointerId !== event.pointerId) return;
      var dy = event.clientY - startY;
      var dx = event.clientX - startX;
      if (dy < 0) dy = dy * 0.18;
      if (Math.abs(dx) > Math.abs(dy) * 1.6 && dy < 12) return;
      sheet.style.transform = 'translate(-50%, ' + Math.max(dy, -18) + 'px)';
    });

    function finishDrag(event) {
      if (!dragging || (pointerId !== undefined && event.pointerId !== pointerId)) return;
      var dy = event.clientY - startY;
      var dismiss = dy > 90;
      resetDrag();
      if (dismiss) {
        var close = sheet.querySelector('[data-sheet-close]');
        if (close) close.click();
      }
    }

    handle.addEventListener('pointerup', finishDrag);
    handle.addEventListener('pointercancel', function () { resetDrag(); });
  });
})();
