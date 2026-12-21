(function () {
  'use strict';

  var $ = function (selector, root) { return (root || document).querySelector(selector); };
  var $$ = function (selector, root) { return Array.prototype.slice.call((root || document).querySelectorAll(selector)); };
  var sdk = window.AvariUI || null;
  var body = document.body;

  /* ----------------------------------------------------------------------
     View router (hash-backed, same pattern as the web prototypes)
     ---------------------------------------------------------------------- */
  var views = $$('[data-mb-view]');
  var navLinks = $$('[data-mb-nav]');
  var viewNames = views.map(function (view) { return view.dataset.mbView; });
  var titles = {
    profiles: 'Профили',
    availability: 'Доступность',
    profile: 'Профиль',
    signin: 'Вход'
  };

  function isSignedIn() {
    return body.getAttribute('data-mb-auth') !== 'out';
  }

  function updateActiveNav(name) {
    navLinks.forEach(function (link) {
      if (link.dataset.mbNav === name && name !== 'signin') link.setAttribute('aria-current', 'page');
      else link.removeAttribute('aria-current');
    });
    if (sdk && sdk.syncActiveIcons) sdk.syncActiveIcons(true);
  }

  function activateView(name, options) {
    if (!isSignedIn()) name = 'signin';
    if (viewNames.indexOf(name) === -1) name = isSignedIn() ? 'profiles' : 'signin';
    views.forEach(function (view) {
      view.hidden = view.dataset.mbView !== name;
    });
    updateActiveNav(name);
    document.title = (titles[name] || 'Профили') + ' — Avari Keys v2.0 · Mobile (черновик)';
    if (!options || options.initial !== true) {
      if (!options || options.scroll !== false) window.scrollTo(0, 0);
    }
    if (name === 'profiles') {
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

  navLinks.forEach(function (link) {
    link.addEventListener('click', function (event) {
      event.preventDefault();
      goToView(link.dataset.mbNav);
    });
  });
  $$('[data-mb-go]').forEach(function (trigger) {
    trigger.addEventListener('click', function (event) {
      event.preventDefault();
      goToView(trigger.dataset.mbGo);
    });
  });

  var initialAuth = (window.location.hash || '') === '#signin' ? 'out' : 'in';
  body.setAttribute('data-mb-auth', initialAuth);
  var initialName = (window.location.hash || '').replace(/^#/, '');
  activateView(viewNames.indexOf(initialName) !== -1 ? initialName : (initialAuth === 'in' ? 'profiles' : 'signin'), { initial: true });
  window.addEventListener('hashchange', function () {
    var name = (window.location.hash || '').replace(/^#/, '');
    if (viewNames.indexOf(name) !== -1) activateView(name, { scroll: true });
  });
  if (sdk && sdk.syncActiveIcons) sdk.syncActiveIcons(false);

  /* ----------------------------------------------------------------------
     Toast
     ---------------------------------------------------------------------- */
  var toast = $('[data-mb-toast]');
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
     API connection: indicator in the topbar, confirmed switch only on loss.
     Switching the API node never changes the VPN profile or Entry → Exit.
     ---------------------------------------------------------------------- */
  var connection = { online: true, node: 'A', freshness: 'fresh' };
  var offlineBanner = $('[data-mb-offline]');
  var syncResult = $('[data-mb-sync]');
  var syncTitle = $('[data-mb-sync-title]');
  var syncText = $('[data-mb-sync-text]');
  var apiChip = $('[data-mb-api]');
  var apiLabel = $('[data-mb-api-label]');
  var profileConn = $('[data-mb-profile-conn]');
  var profileApi = $('[data-mb-profile-api]');
  var profileStatus = $('[data-mb-profile-status]');
  var freshnessNodes = $$('[data-mb-freshness]');
  var apiTarget = $('[data-mb-api-target]');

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
      var offlineText = $('[data-mb-offline-text]', offlineBanner);
      if (offlineText) {
        offlineText.textContent = 'Узел ' + connection.node + ' не отвечает. Показаны сохранённые данные на 14:30 — они могут быть устаревшими. VPN-подключение при этом не прерывается.';
      }
    }
    if (apiTarget) {
      apiTarget.textContent = online
        ? 'Узел ' + connection.node + ' отвечает · переключение не требуется'
        : 'Узел ' + connection.node + ' не отвечает · доступен резервный ' + (connection.node === 'A' ? 'Узел B' : 'Узел A');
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
    var openSheet = $('.av-sheet.is-open');
    if (openSheet && sdk) sdk.closeSheet(openSheet);
    window.setTimeout(function () {
      var switchButton = $('[data-mb-open-switch]');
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
      var dismiss = $('[data-mb-dismiss-sync]');
      if (dismiss) dismiss.focus();
    }, 80);
  }

  var demoOffline = $('[data-mb-demo-offline]');
  if (demoOffline) demoOffline.addEventListener('click', simulateOffline);

  var retryButton = $('[data-mb-retry]');
  if (retryButton) {
    retryButton.addEventListener('click', function () {
      restoreConnection(connection.node, 'Связь с Узлом ' + connection.node + ' восстановлена');
    });
  }

  var switchConfirm = $('[data-mb-switch-confirm]');
  if (switchConfirm) {
    switchConfirm.addEventListener('click', function () {
      var nextNode = connection.node === 'A' ? 'B' : 'A';
      restoreConnection(nextNode, 'Связь восстановлена через Узел ' + nextNode + ' (резерв)');
    });
  }

  var dismissSync = $('[data-mb-dismiss-sync]');
  if (dismissSync) {
    dismissSync.addEventListener('click', function () {
      hideSyncResult();
      var activeLink = $('.mb-tabbar [data-mb-nav][aria-current="page"]');
      if (activeLink) {
        window.setTimeout(function () { activeLink.focus(); }, 0);
      }
    });
  }

  renderConnection();

  /* ----------------------------------------------------------------------
     Availability refresh (basic status only; cached while offline)
     ---------------------------------------------------------------------- */
  var monitorRefresh = $('[data-mb-refresh]');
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
     Profile cards: export flow and details / pending sheets
     ---------------------------------------------------------------------- */
  function readCard(card) {
    if (!card || !card.dataset) return null;
    return {
      name: card.dataset.keyName || 'Профиль',
      protocol: card.dataset.keyProtocol || '',
      server: card.dataset.keyServer || '',
      owner: card.dataset.keyOwner || '',
      traffic: card.dataset.keyTraffic || '',
      activity: card.dataset.keyActivity || '',
      status: card.dataset.keyStatus || '',
      version: card.dataset.keyVersion || '—',
      state: card.dataset.keyState || 'active'
    };
  }

  function cardOf(trigger) {
    return trigger && trigger.closest ? trigger.closest('[data-key-state]') : null;
  }

  var currentCard = null;
  var currentTrigger = null;

  var exportSheet = $('#mb-export-sheet');
  var exportStates = $$('[data-mb-export-state]', exportSheet || document);
  var exportTarget = $('[data-mb-export-target]', exportSheet || document);
  var handoffResult = $('[data-mb-handoff-result]', exportSheet || document);
  var copyLink = $('[data-copy]', exportSheet || document);
  var exportTimer = null;
  var ownerDown = false;

  function setExportState(state) {
    exportStates.forEach(function (panel) {
      panel.hidden = panel.dataset.mbExportState !== state;
    });
  }

  function targetText(data) {
    return [data.name, data.protocol, data.server].filter(Boolean).join(' · ');
  }

  function resetExport(data) {
    if (exportTimer) { window.clearTimeout(exportTimer); exportTimer = null; }
    if (exportTarget) exportTarget.textContent = targetText(data);
    if (handoffResult) handoffResult.hidden = true;
    if (copyLink) copyLink.dataset.copy = 'avari://demo/mobile/profile/' + encodeURIComponent((data.name || 'profile').toLowerCase().replace(/\s+/g, '-'));
    setExportState('ready');
  }

  function startExport() {
    if (!currentCard) return;
    if (exportTimer) { window.clearTimeout(exportTimer); exportTimer = null; }
    if (ownerDown) {
      setExportState('owner-down');
      var retry = $('[data-mb-export-retry]', exportSheet || document);
      if (retry) retry.focus();
      return;
    }
    setExportState('loading');
    exportTimer = window.setTimeout(function () {
      exportTimer = null;
      setExportState('done');
      var handoff = $('[data-mb-handoff]', exportSheet || document);
      if (handoff) handoff.focus();
    }, 650);
  }

  document.addEventListener('click', function (event) {
    var trigger = event.target.closest ? event.target.closest('[data-mb-export-trigger]') : null;
    if (!trigger) return;
    currentCard = cardOf(trigger);
    currentTrigger = trigger;
    if (currentCard) resetExport(readCard(currentCard));
  }, true);

  if (exportSheet) {
    var requestButton = $('[data-mb-export-request]', exportSheet);
    if (requestButton) requestButton.addEventListener('click', function () {
      if (currentCard) exportTarget && (exportTarget.textContent = targetText(readCard(currentCard)));
      startExport();
    });
    var retryExport = $('[data-mb-export-retry]', exportSheet);
    if (retryExport) retryExport.addEventListener('click', function () {
      if (ownerDown) {
        showToast('Узел-владелец всё ещё недоступен.');
        retryExport.focus();
        return;
      }
      startExport();
    });
    var handoffButton = $('[data-mb-handoff]', exportSheet);
    if (handoffButton) handoffButton.addEventListener('click', function () {
      if (handoffResult) {
        handoffResult.hidden = false;
        handoffResult.focus({ preventScroll: true });
      }
    });
    var shareButton = $('[data-mb-share]', exportSheet);
    if (shareButton) shareButton.addEventListener('click', function () {
      showToast('Файл подготовлен к отправке через системное меню.');
    });
  }

  /* Details sheet */
  var detailsSheet = $('#mb-details-sheet');
  var detailsTrigger = null;
  document.addEventListener('click', function (event) {
    var trigger = event.target.closest ? event.target.closest('[data-mb-details-trigger]') : null;
    if (!trigger) return;
    var card = cardOf(trigger);
    var data = readCard(card);
    if (!data) return;
    currentCard = card;
    detailsTrigger = trigger;
    var title = $('[data-mb-details-title]', detailsSheet || document);
    var sub = $('[data-mb-details-sub]', detailsSheet || document);
    if (title) title.textContent = data.name;
    if (sub) sub.textContent = data.protocol || '—';
    ['server', 'owner', 'traffic', 'activity', 'status', 'version'].forEach(function (key) {
      var field = $('[data-mb-detail="' + key + '"]', detailsSheet || document);
      if (field) field.textContent = data[key] || '—';
    });
    var detailsExport = $('[data-mb-details-export]', detailsSheet || document);
    if (detailsExport) detailsExport.hidden = data.state !== 'active';
  }, true);

  if (detailsSheet) {
    var detailsExport = $('[data-mb-details-export]', detailsSheet);
    if (detailsExport) detailsExport.addEventListener('click', function () {
      if (!currentCard || !exportSheet) return;
      if (sdk) sdk.closeSheet(detailsSheet);
      resetExport(readCard(currentCard));
      window.setTimeout(function () {
        if (sdk) sdk.openSheet(exportSheet, detailsTrigger || currentTrigger);
      }, 0);
    });
  }

  /* Pending sheet */
  var pendingSheet = $('#mb-pending-sheet');
  var pendingResult = $('[data-mb-pending-result]', pendingSheet || document);
  document.addEventListener('click', function (event) {
    var trigger = event.target.closest ? event.target.closest('[data-mb-pending-trigger]') : null;
    if (!trigger) return;
    var data = readCard(cardOf(trigger));
    if (!data) return;
    var target = $('[data-mb-pending-target]', pendingSheet || document);
    if (target) target.textContent = [data.name, data.protocol].filter(Boolean).join(' · ');
    if (pendingResult) pendingResult.hidden = true;
  }, true);
  if (pendingSheet) {
    var pendingCheck = $('[data-mb-pending-check]', pendingSheet);
    if (pendingCheck) pendingCheck.addEventListener('click', function () {
      if (pendingResult) {
        pendingResult.hidden = false;
        pendingResult.focus({ preventScroll: true });
      }
    });
  }

  /* Owner availability demo toggle */
  var demoOwner = $('[data-mb-demo-owner]');
  var ownerLabel = $('[data-mb-owner-label]');
  var ownerState = $('[data-mb-owner-state]');
  function renderOwnerDemo() {
    if (!demoOwner) return;
    demoOwner.setAttribute('aria-pressed', String(ownerDown));
    if (ownerLabel) ownerLabel.textContent = ownerDown ? 'Вернуть доступность Owner' : 'Смоделировать недоступность Owner';
    if (ownerState) ownerState.textContent = ownerDown
      ? 'Узел-владелец недоступен (демо): получение конфигурации показывает явную ошибку и повтор.'
      : 'Узел-владелец доступен: выдача конфигурации с Owner работает.';
  }
  if (demoOwner) demoOwner.addEventListener('click', function () {
    ownerDown = !ownerDown;
    renderOwnerDemo();
    showToast(ownerDown ? 'Демо: узел-владелец недоступен' : 'Демо: узел-владелец снова доступен');
  });
  renderOwnerDemo();

  /* ----------------------------------------------------------------------
     Sign in / sign out (draft device binding flow)
     ---------------------------------------------------------------------- */
  var signinForm = $('[data-mb-signin-form]');
  var signinInput = $('#mb-signin-code');
  var signinError = $('[data-mb-signin-error]');
  var signinSubmit = $('[data-mb-signin-submit]');
  var signinLabel = signinSubmit ? signinSubmit.textContent : 'Войти';

  function resetConnection() {
    connection.online = true;
    connection.node = 'A';
    connection.freshness = 'fresh';
    hideSyncResult();
    renderConnection();
  }

  if (signinInput && signinError) {
    signinInput.addEventListener('input', function () {
      if (signinError.hidden) return;
      signinError.hidden = true;
      signinInput.removeAttribute('aria-invalid');
    });
  }

  if (signinForm) {
    signinForm.addEventListener('submit', function (event) {
      event.preventDefault();
      if (!signinInput) return;
      var code = signinInput.value.trim();
      if (!code) {
        if (signinError) signinError.hidden = false;
        signinInput.setAttribute('aria-invalid', 'true');
        signinInput.focus();
        return;
      }
      if (signinError) signinError.hidden = true;
      signinInput.removeAttribute('aria-invalid');
      if (signinSubmit) {
        signinSubmit.disabled = true;
        signinSubmit.textContent = 'Проверяем…';
      }
      window.setTimeout(function () {
        if (signinSubmit) {
          signinSubmit.disabled = false;
          signinSubmit.textContent = signinLabel;
        }
        signinInput.value = '';
        body.setAttribute('data-mb-auth', 'in');
        goToView('profiles');
        showToast('Вход выполнен');
      }, 600);
    });
  }

  var signoutConfirm = $('[data-mb-signout-confirm]');
  if (signoutConfirm) {
    signoutConfirm.addEventListener('click', function () {
      ownerDown = false;
      renderOwnerDemo();
      resetConnection();
      body.setAttribute('data-mb-auth', 'out');
      goToView('signin');
      window.setTimeout(function () {
        if (signinInput) signinInput.focus();
      }, 140);
    });
  }

  /* ----------------------------------------------------------------------
     Bottom sheets: swipe down on the handle to dismiss (close button stays)
     ---------------------------------------------------------------------- */
  $$('.mb-sheet .av-sheet__handle').forEach(function (handle) {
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
