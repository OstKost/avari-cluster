(function () {
  'use strict';

  var ui = window.AvariUI || {};
  var reduceMotion = !!(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches);

  function qs(selector, root) { return (root || document).querySelector(selector); }
  function qsa(selector, root) { return Array.prototype.slice.call((root || document).querySelectorAll(selector)); }
  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = text;
    return node;
  }
  function setText(root, selector, text) {
    var node = root ? qs(selector, root) : null;
    if (node) node.textContent = text;
    return node;
  }
  function focusNode(node) {
    if (!node || typeof node.focus !== 'function') return;
    try { node.focus({ preventScroll: true }); } catch (error) { node.focus(); }
  }
  function closeSheet(sheet) {
    if (!sheet) return;
    if (ui.closeSheet) ui.closeSheet(sheet);
  }
  function openSheet(sheet, trigger) {
    if (!sheet) return;
    if (ui.openSheet) ui.openSheet(sheet, trigger);
  }
  function setBadge(node, variant, text, dot) {
    if (!node) return;
    node.className = 'av-badge av-badge--' + variant;
    node.textContent = '';
    if (dot) {
      var dotNode = el('span', 'av-badge__dot');
      dotNode.setAttribute('aria-hidden', 'true');
      node.appendChild(dotNode);
    }
    node.appendChild(document.createTextNode(text));
  }
  function showResult(panel, title, text, focus) {
    var notice = panel ? qs('[data-result-notice]', panel) : null;
    if (!notice) return null;
    setText(notice, '[data-result-title]', title || '');
    setText(notice, '[data-result-text]', text || '');
    notice.hidden = false;
    if (focus !== false) focusNode(notice);
    return notice;
  }
  function readMotionMs(token, fallback) {
    try {
      var computed = window.getComputedStyle(document.documentElement).getPropertyValue(token).trim();
      if (!computed) return fallback;
      if (computed.slice(-2) === 'ms') return parseFloat(computed) || fallback;
      if (computed.slice(-1) === 's') return (parseFloat(computed) * 1000) || fallback;
    } catch (error) {}
    return fallback;
  }
  var expandMs = readMotionMs('--duration-slow', 320);
  var collapseMs = readMotionMs('--duration-normal', 220);

  /* ---------- Monitoring zones: smooth open / close ---------- */
  qsa('details.av-zone').forEach(function (details) {
    var summary = qs('summary', details);
    if (!summary) return;
    summary.addEventListener('click', function (event) {
      var body = qs('.av-zone__body', details);
      if (!body) return;
      event.preventDefault();
      if (details.dataset.animating === '1') return;
      if (reduceMotion || !body.animate) {
        details.open = !details.open;
        return;
      }
      details.dataset.animating = '1';
      var clearBody = function () {
        body.style.overflow = '';
        body.style.height = '';
        body.style.opacity = '';
        delete details.dataset.animating;
      };
      if (details.open) {
        var startHeight = body.getBoundingClientRect().height;
        body.style.overflow = 'hidden';
        var closeAnim = body.animate([
          { height: startHeight + 'px', opacity: 1 },
          { height: '0px', opacity: 0 }
        ], { duration: collapseMs, easing: 'cubic-bezier(0.4, 0, 1, 1)' });
        var closeDone = false;
        var finishClose = function () {
          if (closeDone) return;
          closeDone = true;
          try { closeAnim.cancel(); } catch (error) {}
          details.open = false;
          clearBody();
        };
        closeAnim.onfinish = finishClose;
        window.setTimeout(finishClose, collapseMs + 60);
      } else {
        details.open = true;
        body.style.overflow = 'hidden';
        body.style.height = '0px';
        body.style.opacity = '0';
        var targetHeight = body.scrollHeight;
        var openAnim = body.animate([
          { height: '0px', opacity: 0 },
          { height: targetHeight + 'px', opacity: 1 }
        ], { duration: expandMs, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' });
        var openDone = false;
        var finishOpen = function () {
          if (openDone) return;
          openDone = true;
          try { openAnim.cancel(); } catch (error) {}
          clearBody();
        };
        openAnim.onfinish = finishOpen;
        window.setTimeout(finishOpen, expandMs + 60);
      }
    });
  });

  /* ---------- Admin shell: drawer and section navigation ---------- */
  var shell = qs('[data-admin-shell]');
  var sidebar = qs('#admin-sidebar');
  var menuButton = qs('[data-admin-menu]');
  var backdrop = qs('[data-sidebar-backdrop]');
  var mobileQuery = window.matchMedia ? window.matchMedia('(max-width: 1023px)') : null;

  function isMobileNav() { return mobileQuery ? mobileQuery.matches : window.innerWidth <= 1023; }

  function initDrawer() {
    if (!sidebar || !menuButton) return;
    var drawerOpenState = false;

    function lockDrawerScroll(locked) {
      document.body.classList.toggle('ad-drawer-open', locked);
    }

    function focusableInDrawer() {
      return qsa('a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])', sidebar).filter(function (item) {
        return item.offsetParent !== null || item === document.activeElement;
      });
    }

    function setDrawer(open, restoreFocus) {
      if (!isMobileNav()) {
        drawerOpenState = false;
        sidebar.classList.remove('is-open');
        if (backdrop) backdrop.classList.remove('is-open');
        if (backdrop) backdrop.setAttribute('aria-hidden', 'true');
        menuButton.setAttribute('aria-expanded', 'false');
        lockDrawerScroll(false);
        sidebar.inert = false;
        return;
      }
      drawerOpenState = !!open;
      sidebar.classList.toggle('is-open', drawerOpenState);
      if (backdrop) {
        backdrop.classList.toggle('is-open', drawerOpenState);
        backdrop.setAttribute('aria-hidden', String(!drawerOpenState));
      }
      menuButton.setAttribute('aria-expanded', String(drawerOpenState));
      lockDrawerScroll(drawerOpenState);
      sidebar.inert = !drawerOpenState;
      if (drawerOpenState) {
        var first = focusableInDrawer()[0];
        if (first) window.setTimeout(function () { focusNode(first); }, 80);
      } else if (restoreFocus) {
        focusNode(menuButton);
      }
    }

    function syncInert() {
      if (isMobileNav()) {
        if (!drawerOpenState) sidebar.inert = true;
      } else {
        sidebar.inert = false;
        sidebar.classList.remove('is-open');
        if (backdrop) backdrop.classList.remove('is-open');
        if (backdrop) backdrop.setAttribute('aria-hidden', 'true');
        menuButton.setAttribute('aria-expanded', 'false');
        lockDrawerScroll(false);
        drawerOpenState = false;
      }
    }

    menuButton.addEventListener('click', function () {
      setDrawer(!drawerOpenState, false);
    });
    if (backdrop) backdrop.addEventListener('click', function () { setDrawer(false, true); });
    qsa('a[href]', sidebar).forEach(function (link) {
      link.addEventListener('click', function () {
        if (isMobileNav() && drawerOpenState) setDrawer(false, false);
      });
    });
    document.addEventListener('keydown', function (event) {
      if (!isMobileNav() || !drawerOpenState) return;
      if (event.key === 'Escape') {
        setDrawer(false, true);
        return;
      }
      if (event.key !== 'Tab') return;
      var items = focusableInDrawer();
      if (!items.length) return;
      var first = items[0];
      var last = items[items.length - 1];
      var active = document.activeElement;
      if (event.shiftKey && (active === first || !sidebar.contains(active))) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && (active === last || !sidebar.contains(active))) {
        event.preventDefault();
        first.focus();
      }
    });
    if (mobileQuery) {
      if (mobileQuery.addEventListener) mobileQuery.addEventListener('change', syncInert);
      else if (mobileQuery.addListener) mobileQuery.addListener(syncInert);
    }
    syncInert();
  }
  initDrawer();

  if (shell) {
    var panels = qsa('[data-admin-panel]', shell);
    var panelMap = {};
    panels.forEach(function (panel) { panelMap[panel.id] = panel; });
    var navLinks = qsa('[data-admin-nav]', shell);
    var titleNode = qs('[data-admin-title]', shell);

    function focusPanelHeading(panel) {
      if (!panel) return;
      var heading = qs('h1', panel);
      if (!heading) return;
      heading.setAttribute('tabindex', '-1');
      focusNode(heading);
    }

    function activatePanel(id, animateIcons) {
      if (!panelMap[id]) id = 'monitoring';
      panels.forEach(function (panel) { panel.hidden = panel.id !== id; });
      navLinks.forEach(function (link) {
        var active = link.getAttribute('href') === '#' + id;
        if (active) link.setAttribute('aria-current', 'page');
        else link.removeAttribute('aria-current');
      });
      var panel = panelMap[id] || panels[0];
      var title = panel && panel.dataset.title ? panel.dataset.title : id;
      if (titleNode) titleNode.textContent = title;
      document.title = title + ' — Админка Avari Cluster';
      if (ui.syncActiveIcons) ui.syncActiveIcons(animateIcons !== false);
      return panel;
    }

    function handleHash(fromUser) {
      var id = (window.location.hash || '').replace(/^#/, '');
      if (!panelMap[id]) id = 'monitoring';
      var panel = activatePanel(id, fromUser);
      if (fromUser) {
        window.scrollTo(0, 0);
        focusPanelHeading(panel);
      }
      return panel;
    }

    window.addEventListener('hashchange', function () { handleHash(true); });
    handleHash(false);
  }

  /* ---------- API node selector ---------- */
  qsa('[data-api-select]').forEach(function (select) {
    select.addEventListener('change', function () {
      var chip = select.closest('.ad-api');
      var selected = select.options[select.selectedIndex] ? select.options[select.selectedIndex].textContent : '';
      if (chip) {
        chip.setAttribute('title', 'Выбор API-узла. Текущий: ' + selected + '. Связь стабильна.');
        chip.dataset.apiShort = select.value === 'b' ? 'B' : 'A';
      }
      var panel = qs('.ad-panel:not([hidden])');
      if (panel) showResult(panel, 'API-узел выбран', 'Текущий API-узел: ' + selected + '. Подключение активно, данные синхронизируются.', false);
    });
  });

  /* ---------- Search ---------- */
  function applySearchFilter(sheet, query) {
    if (!sheet) return;
    var items = qsa('[data-search-item]', sheet);
    var empty = qs('[data-search-empty]', sheet);
    var count = qs('[data-search-count]', sheet);
    var q = (query || '').trim().toLowerCase();
    var tokens = q ? q.split(/\s+/).filter(Boolean) : [];
    var shown = 0;
    items.forEach(function (item) {
      var haystack = ((item.textContent || '') + ' ' + (item.dataset.searchKeywords || '')).toLowerCase();
      var matches = tokens.every(function (token) { return haystack.indexOf(token) !== -1; });
      item.hidden = !matches;
      if (matches) shown += 1;
    });
    if (empty) empty.hidden = shown !== 0;
    if (count) count.textContent = q ? ('Найдено: ' + shown) : 'Быстрые переходы';
  }

  var searchForm = qs('[data-search-form]');
  var searchInput = qs('[data-search-input]');
  var searchClear = qs('[data-search-clear]');
  if (searchInput) {
    var syncSearchClear = function () {
      if (searchClear) searchClear.hidden = !searchInput.value;
    };
    searchInput.addEventListener('input', syncSearchClear);
    syncSearchClear();
  }
  if (searchClear) {
    searchClear.addEventListener('click', function () {
      if (!searchInput) return;
      searchInput.value = '';
      searchClear.hidden = true;
      searchInput.focus();
    });
  }
  if (searchForm) {
    searchForm.addEventListener('submit', function (event) {
      event.preventDefault();
      var sheet = qs('#search-sheet');
      if (!sheet) return;
      var query = searchInput ? searchInput.value.trim() : '';
      var sheetInput = qs('[data-search-sheet-input]', sheet);
      if (sheetInput) sheetInput.value = query;
      var searchTrigger = document.activeElement && searchForm.contains(document.activeElement)
        ? document.activeElement
        : (searchInput || searchForm);
      openSheet(sheet, searchTrigger);
      applySearchFilter(sheet, query);
    });
  }
  var searchSheet = qs('#search-sheet');
  if (searchSheet) {
    var searchSheetInput = qs('[data-search-sheet-input]', searchSheet);
    if (searchSheetInput) {
      searchSheetInput.addEventListener('input', function () { applySearchFilter(searchSheet, searchSheetInput.value); });
      var closeSearchResults = function () {
        applySearchFilter(searchSheet, searchSheetInput.value);
      };
      qsa('[data-search-item]', searchSheet).forEach(function (item) {
        item.addEventListener('click', function () { closeSheet(searchSheet); });
      });
      searchSheet._applyQuery = closeSearchResults;
    }
    qsa('[data-search-open]').forEach(function (trigger) {
      trigger.addEventListener('click', function () {
        var query = searchInput ? searchInput.value.trim() : '';
        if (searchSheetInput) searchSheetInput.value = query;
        window.setTimeout(function () { applySearchFilter(searchSheet, query); }, 0);
      });
    });
  }

  /* ---------- Loading buttons ---------- */
  function setButtonLoading(button, loading) {
    if (!button) return;
    button.disabled = loading;
    var spinner = qs('[data-btn-spinner]', button);
    if (spinner) spinner.hidden = !loading;
    var label = qs('[data-btn-label]', button);
    if (label) {
      if (!label.dataset.label) label.dataset.label = label.textContent;
      label.textContent = loading ? (label.dataset.loading || 'Загрузка…') : label.dataset.label;
    }
  }

  var refreshButton = qs('[data-refresh-monitoring]');
  if (refreshButton) {
    refreshButton.addEventListener('click', function () {
      if (refreshButton.disabled) return;
      var panel = refreshButton.closest('[data-admin-panel]');
      setButtonLoading(refreshButton, true);
      window.setTimeout(function () {
        setButtonLoading(refreshButton, false);
        var time = qs('[data-sync-time]', panel);
        if (time) time.textContent = 'только что';
        var select = qs('[data-api-select]');
        var apiName = select && select.options[select.selectedIndex] ? select.options[select.selectedIndex].textContent : 'API · Узел A';
        showResult(panel, 'Данные мониторинга обновлены', 'Проверки выполнены с ' + apiName + '. Состояние зон актуально на текущий момент.', true);
      }, reduceMotion ? 0 : 650);
    });
  }

  var checkAllButton = qs('[data-check-all]');
  if (checkAllButton) {
    checkAllButton.addEventListener('click', function () {
      if (checkAllButton.disabled) return;
      var panel = checkAllButton.closest('[data-admin-panel]');
      setButtonLoading(checkAllButton, true);
      window.setTimeout(function () {
        setButtonLoading(checkAllButton, false);
        showResult(panel, 'Проверка запущена', 'Проверяются 5 серверов и 3 каскада. Результаты появятся в зонах по мере завершения.', true);
      }, reduceMotion ? 0 : 750);
    });
  }

  /* ---------- Detailed check sheet ---------- */
  var CHECK_DATA = {
    'exit-b': {
      title: 'Детальная проверка · Exit B',
      meta: 'ID srv-exit-b-fi · источник: API · Узел A · 14:32:08',
      summary: 'Доступен с 1 из 4 проверенных узлов: Exit A. Не отвечает с API · Узел A, Entry A и Exit C.',
      verdict: 'Затронуто 14 профилей каскада Entry A → Exit B. Рекомендуется переключить Exit каскада на Exit A и повторить проверку.',
      rows: [
        { from: 'API · Узел A', check: 'TCP handshake', proto: 'VLESS · 443', transport: 'TCP', short: 'Ошибка', detail: 'Таймаут 5 с', ok: false },
        { from: 'Entry A · Нидерланды', check: 'UDP probe', proto: 'AmneziaWG · 51820', transport: 'UDP', short: 'Ошибка', detail: 'Нет ответа', ok: false },
        { from: 'Exit A · Нидерланды', check: 'TCP handshake', proto: 'VLESS · 443', transport: 'TCP', short: 'Успешно', detail: 'Ответ за 31 мс', ok: true },
        { from: 'Exit C · Германия', check: 'TLS handshake', proto: 'VLESS · 443', transport: 'TCP', short: 'Ошибка', detail: 'Таймаут 5 с', ok: false }
      ]
    },
    'exit-c': {
      title: 'Детальная проверка · Exit C',
      meta: 'ID srv-exit-c-de · источник: API · Узел A · 14:31:46',
      summary: 'Сервер отвечает по TCP, но 2 из 4 проверок не прошли: потеря пакетов 4,8% на UDP-проверках.',
      verdict: 'Признаки нестабильности или фильтрации UDP. Наблюдайте за каскадом Entry A → Exit C; при ухудшении переключите Exit на Exit A.',
      rows: [
        { from: 'API · Узел A', check: 'TCP handshake', proto: 'VLESS · 443', transport: 'TCP', short: 'Успешно', detail: 'Ответ за 38 мс', ok: true },
        { from: 'Entry A · Нидерланды', check: 'UDP probe', proto: 'AmneziaWG · 51820', transport: 'UDP', short: 'Ошибка', detail: 'Потеря пакетов 4,8%', ok: false },
        { from: 'Exit A · Нидерланды', check: 'UDP probe', proto: 'AmneziaWG · 51820', transport: 'UDP', short: 'Ошибка', detail: 'Нет ответа: 2 из 5', ok: false },
        { from: 'API · Узел B (резерв)', check: 'TCP handshake', proto: 'VLESS · 443', transport: 'TCP', short: 'Успешно', detail: 'Ответ за 61 мс', ok: true }
      ]
    }
  };

  var checkHintUid = 0;

  function fillCheckSheet(sheet, data) {
    if (!sheet || !data) return;
    setText(sheet, '[data-check-title]', data.title);
    setText(sheet, '[data-check-meta]', data.meta);
    setText(sheet, '[data-check-summary]', data.summary);
    setText(sheet, '[data-check-verdict]', data.verdict);
    var tbody = qs('[data-check-rows]', sheet);
    if (!tbody) return;
    tbody.textContent = '';
    data.rows.forEach(function (row) {
      var tr = document.createElement('tr');
      var tdFrom = el('td', null, row.from);
      tdFrom.setAttribute('data-label', 'Откуда');
      var tdCheck = el('td', null, row.check);
      tdCheck.setAttribute('data-label', 'Проверка');
      var tdProto = el('td', 'ad-mono', row.proto);
      tdProto.setAttribute('data-label', 'Протокол · порт');
      var tdTransport = el('td', null, row.transport);
      tdTransport.setAttribute('data-label', 'Транспорт');
      var tdResult = document.createElement('td');
      tdResult.setAttribute('data-label', 'Результат');
      var hint = el('span', 'av-hint');
      hint.dataset.detail = row.detail;
      var trigger = el('span', 'av-badge av-badge--' + (row.ok ? 'success' : 'danger') + ' av-hint__trigger');
      trigger.setAttribute('tabindex', '0');
      trigger.setAttribute('role', 'note');
      trigger.setAttribute('aria-label', row.short + ': ' + row.detail);
      var hintId = 'check-result-hint-' + (++checkHintUid);
      trigger.setAttribute('aria-describedby', hintId);
      var dot = el('span', 'av-badge__dot');
      dot.setAttribute('aria-hidden', 'true');
      trigger.appendChild(dot);
      trigger.appendChild(document.createTextNode(row.short));
      var pop = el('span', 'av-hint__pop', row.detail);
      pop.id = hintId;
      pop.setAttribute('role', 'tooltip');
      hint.appendChild(trigger);
      hint.appendChild(pop);
      tdResult.appendChild(hint);
      tr.appendChild(tdFrom);
      tr.appendChild(tdCheck);
      tr.appendChild(tdProto);
      tr.appendChild(tdTransport);
      tr.appendChild(tdResult);
      tbody.appendChild(tr);
    });
  }

  qsa('[data-check-open]').forEach(function (button) {
    button.addEventListener('click', function () {
      var data = CHECK_DATA[button.dataset.checkKey || ''];
      if (!data) return;
      fillCheckSheet(qs('#check-sheet'), data);
    });
  });

  /* ---------- Switch Exit flow ---------- */
  var pendingSwitch = null;

  function openSwitchSheet(button) {
    var panel = button.closest('[data-admin-panel]');
    var issue = button.closest('[data-issue]');
    var cascade = button.closest('[data-cascade]');
    var key = button.dataset.switchKey || (issue && issue.dataset.issueKey) || (cascade && cascade.dataset.cascadeKey) || '';
    var target = button.dataset.switchTarget || (cascade && cascade.dataset.cascadeName) || (issue && issue.dataset.issueName) || 'Каскад';
    var profiles = button.dataset.switchProfiles || (cascade && cascade.dataset.cascadeProfiles) || (issue && issue.dataset.issueProfiles) || '—';
    var newExit = button.dataset.switchNewExit || 'Exit A';
    pendingSwitch = { panel: panel, key: key, target: target, profiles: profiles, newExit: newExit };
    var sheet = qs('#switch-exit-sheet');
    if (!sheet) return;
    setText(sheet, '[data-switch-target]', target);
    setText(sheet, '[data-switch-consequence]', 'Каскад «' + target + '» будет переведён на ' + newExit + '. Затронуто профилей: ' + profiles + '. Текущие подключения прервутся на несколько секунд.');
    setText(sheet, '[data-switch-profiles]', profiles);
    setText(sheet, '[data-switch-newexit]', newExit);
  }

  qsa('[data-switch-exit]').forEach(function (button) {
    button.addEventListener('click', function () { openSwitchSheet(button); });
  });

  var confirmSwitchButton = qs('[data-confirm-switch-exit]');
  if (confirmSwitchButton) {
    confirmSwitchButton.addEventListener('click', function () {
      if (!pendingSwitch) return;
      var ctx = pendingSwitch;
      pendingSwitch = null;
      var sheet = qs('#switch-exit-sheet');
      closeSheet(sheet);

      qsa('[data-issue-key="' + ctx.key + '"]').forEach(function (issue) {
        var badge = qs('[data-issue-badge]', issue);
        if (badge) setBadge(badge, 'warning', 'Ожидает повторной проверки', true);
        var confirmed = qs('[data-issue-confirmed]', issue);
        if (confirmed) {
          confirmed.hidden = false;
          setText(confirmed, '[data-issue-confirmed-text]', 'Exit переключён на ' + ctx.newExit + ' в 14:34. ' + ctx.profiles + ' профилей переведены. Требуется повторная проверка.');
        }
        var switchButton = qs('[data-switch-exit]', issue);
        if (switchButton) {
          switchButton.disabled = true;
          var switchLabel = qs('[data-switch-label]', switchButton);
          if (switchLabel) switchLabel.textContent = 'Exit переключён';
          else switchButton.textContent = 'Exit переключён';
        }
      });
      qsa('[data-cascade-key="' + ctx.key + '"]').forEach(function (cascade) {
        var badge = qs('[data-cascade-badge]', cascade);
        if (badge) setBadge(badge, 'warning', 'Ожидает проверки', true);
        var exitNode = qs('[data-cascade-exit]', cascade);
        if (exitNode) exitNode.textContent = ctx.newExit;
        var confirmed = qs('[data-cascade-confirmed]', cascade);
        if (confirmed) {
          confirmed.hidden = false;
          setText(confirmed, '[data-cascade-confirmed-text]', 'Exit переключён на ' + ctx.newExit + '. ' + ctx.profiles + ' профилей переведены, требуется повторная проверка.');
        }
        var switchButton = qs('[data-switch-exit]', cascade);
        if (switchButton) {
          switchButton.disabled = true;
          var switchLabel = qs('[data-switch-label]', switchButton);
          if (switchLabel) switchLabel.textContent = 'Ожидает проверки';
          else switchButton.textContent = 'Ожидает проверки';
        }
      });
      showResult(ctx.panel, 'Exit переключён', 'Каскад «' + ctx.target + '» переведён на ' + ctx.newExit + '. Затронуто профилей: ' + ctx.profiles + '. Попросите пользователя подтвердить подключение и повторите проверку.', true);
    });
  }

  /* ---------- Requests: approve / reject ---------- */
  var ROLE_LABELS = {
    standard: 'Стандарт',
    premium: 'Премиум',
    exclusive: 'Эксклюзив',
    test: 'Тест',
    admin: 'Админ'
  };
  var ROLE_HELP = {
    standard: 'Стандарт · 6 ключей, серверы из матрицы; сверх лимита — черновик и одобрение администратора.',
    premium: 'Премиум · 20 ключей, все общие серверы.',
    exclusive: 'Эксклюзив · без ограничений ключей на назначенных серверах; серверы отмечаются в матрице ролей. Эксклюзивные серверы бесплатны.',
    test: 'Тест · 1 профиль в каскаде на 7 дней; после истечения профили отключаются.',
    admin: 'Админ · все серверы, без ограничений ключей; не является плательщиком по умолчанию.'
  };
  var ROLE_LIMITS = {
    standard: '6 ключей · серверы из матрицы',
    premium: '20 ключей · все общие серверы',
    exclusive: 'Без ограничений на Private S · бесплатно',
    test: '1 профиль в каскаде · 7 дней',
    admin: 'Без ограничений · все серверы'
  };
  var ROLE_BADGE = {
    standard: 'info',
    premium: 'success',
    exclusive: 'warning',
    test: 'neutral',
    admin: 'neutral'
  };

  function pendingRequests() { return qsa('[data-request]'); }
  function updateRequestCount() {
    var count = pendingRequests().length;
    qsa('[data-requests-count]').forEach(function (node) {
      node.textContent = String(count);
      node.hidden = count === 0;
    });
    qsa('[data-requests-empty]').forEach(function (empty) { empty.hidden = count !== 0; });
    return count;
  }

  function addProcessedRequest(username, status, detail) {
    var list = qs('[data-request-processed]');
    if (!list) return;
    var row = el('div', 'ad-history-row');
    var main = el('div', 'ad-history-row__main');
    var dot = el('span', 'ad-history-row__dot ' + (status === 'Одобрена' ? 'ad-history-row__dot--success' : 'ad-history-row__dot--neutral'));
    dot.setAttribute('aria-hidden', 'true');
    var textWrap = document.createElement('div');
    textWrap.appendChild(el('strong', null, '@' + username));
    textWrap.appendChild(document.createTextNode(' · ' + status + ' · ' + detail));
    main.appendChild(dot);
    main.appendChild(textWrap);
    row.appendChild(main);
    row.appendChild(el('span', 'ad-history-row__meta', 'только что'));
    list.insertBefore(row, list.firstChild);
  }

  function updateApproveRoleHelp(sheet) {
    var select = qs('[data-approve-role]', sheet);
    if (!select) return;
    setText(sheet, '[data-approve-role-help]', ROLE_HELP[select.value] || '');
  }

  var pendingRequest = null;

  qsa('[data-request-approve]').forEach(function (button) {
    button.addEventListener('click', function () {
      var card = button.closest('[data-request]');
      if (!card) return;
      var sheet = qs('#approve-request-sheet');
      pendingRequest = {
        card: card,
        panel: card.closest('[data-admin-panel]'),
        username: card.dataset.requestUsername || 'user',
        inviter: card.dataset.requestInviter || ''
      };
      if (!sheet) return;
      setText(sheet, '[data-approve-username]', '@' + pendingRequest.username);
      setText(sheet, '[data-approve-inviter]', pendingRequest.inviter ? 'Пригласил: @' + pendingRequest.inviter : 'Приглашение не указано');
      var select = qs('[data-approve-role]', sheet);
      if (select) {
        select.value = 'standard';
        select.dispatchEvent(new Event('change', { bubbles: true }));
      }
      updateApproveRoleHelp(sheet);
    });
  });

  var approveRoleSelect = qs('[data-approve-role]');
  if (approveRoleSelect) {
    approveRoleSelect.addEventListener('change', function () {
      updateApproveRoleHelp(approveRoleSelect.closest('.av-sheet'));
    });
  }

  var confirmApproveButton = qs('[data-confirm-approve]');
  if (confirmApproveButton) {
    confirmApproveButton.addEventListener('click', function () {
      if (!pendingRequest) return;
      var ctx = pendingRequest;
      pendingRequest = null;
      var sheet = qs('#approve-request-sheet');
      var select = qs('[data-approve-role]', sheet);
      var role = select ? select.value : 'standard';
      var roleLabel = ROLE_LABELS[role] || role;
      closeSheet(sheet);
      if (ctx.card && ctx.card.parentNode) ctx.card.parentNode.removeChild(ctx.card);
      addProcessedRequest(ctx.username, 'Одобрена', 'Роль «' + roleLabel + '» · уведомление в Telegram');
      updateRequestCount();
      showResult(ctx.panel, 'Заявка одобрена', '@' + ctx.username + ' получил роль «' + roleLabel + '». Пользователь уведомлён в Telegram; ключи создаёт самостоятельно.', true);
    });
  }

  qsa('[data-request-reject]').forEach(function (button) {
    button.addEventListener('click', function () {
      var card = button.closest('[data-request]');
      if (!card) return;
      var sheet = qs('#reject-request-sheet');
      pendingRequest = {
        card: card,
        panel: card.closest('[data-admin-panel]'),
        username: card.dataset.requestUsername || 'user',
        inviter: card.dataset.requestInviter || ''
      };
      if (!sheet) return;
      setText(sheet, '[data-reject-username]', '@' + pendingRequest.username);
      setText(sheet, '[data-reject-inviter]', pendingRequest.inviter ? 'Пригласил: @' + pendingRequest.inviter : 'Приглашение не указано');
      var reason = qs('[data-reject-reason]', sheet);
      if (reason) reason.value = '';
    });
  });

  var confirmRejectButton = qs('[data-confirm-reject]');
  if (confirmRejectButton) {
    confirmRejectButton.addEventListener('click', function () {
      if (!pendingRequest) return;
      var ctx = pendingRequest;
      pendingRequest = null;
      var sheet = qs('#reject-request-sheet');
      var reasonField = qs('[data-reject-reason]', sheet);
      var reason = reasonField ? reasonField.value.trim() : '';
      closeSheet(sheet);
      if (ctx.card && ctx.card.parentNode) ctx.card.parentNode.removeChild(ctx.card);
      addProcessedRequest(ctx.username, 'Отклонена', reason ? 'Причина: ' + reason : 'Причина не указана');
      updateRequestCount();
      showResult(ctx.panel, 'Заявка отклонена', '@' + ctx.username + ' — заявка отклонена. ' + (reason ? 'Причина: ' + reason + '. ' : 'Причина не указана. ') + 'Пользователь уведомлён в Telegram.', true);
    });
  }

  updateRequestCount();

  /* ---------- Role change for an existing user ---------- */
  var pendingUser = null;

  function updateRoleChangeHelp(sheet, currentRole) {
    var select = qs('[data-role-change-select]', sheet);
    var confirmBtn = qs('[data-confirm-role-change]', sheet);
    if (!select) return;
    var value = select.value;
    setText(sheet, '[data-role-change-help]', ROLE_HELP[value] || '');
    if (confirmBtn) confirmBtn.disabled = value === currentRole;
  }

  qsa('[data-role-change]').forEach(function (button) {
    button.addEventListener('click', function () {
      var row = button.closest('[data-user]');
      if (!row) return;
      var sheet = qs('#role-change-sheet');
      pendingUser = {
        row: row,
        panel: row.closest('[data-admin-panel]'),
        username: row.dataset.userUsername || 'user',
        name: row.dataset.userName || row.dataset.userUsername || 'Пользователь',
        currentRole: row.dataset.userRole || 'standard'
      };
      if (!sheet) return;
      setText(sheet, '[data-role-change-user]', pendingUser.name + ' · @' + pendingUser.username);
      setText(sheet, '[data-role-change-current]', ROLE_LABELS[pendingUser.currentRole] || pendingUser.currentRole);
      var select = qs('[data-role-change-select]', sheet);
      if (select) {
        select.value = pendingUser.currentRole;
        select.dispatchEvent(new Event('change', { bubbles: true }));
      }
      updateRoleChangeHelp(sheet, pendingUser.currentRole);
    });
  });

  var roleChangeSelect = qs('[data-role-change-select]');
  if (roleChangeSelect) {
    roleChangeSelect.addEventListener('change', function () {
      if (pendingUser) updateRoleChangeHelp(roleChangeSelect.closest('.av-sheet'), pendingUser.currentRole);
    });
  }

  var confirmRoleChangeButton = qs('[data-confirm-role-change]');
  if (confirmRoleChangeButton) {
    confirmRoleChangeButton.addEventListener('click', function () {
      if (!pendingUser) return;
      var ctx = pendingUser;
      pendingUser = null;
      var sheet = qs('#role-change-sheet');
      var select = qs('[data-role-change-select]', sheet);
      var newRole = select ? select.value : ctx.currentRole;
      if (newRole === ctx.currentRole) return;
      var oldLabel = ROLE_LABELS[ctx.currentRole] || ctx.currentRole;
      var newLabel = ROLE_LABELS[newRole] || newRole;
      closeSheet(sheet);
      if (ctx.row) {
        ctx.row.dataset.userRole = newRole;
        var badge = qs('[data-user-role-badge]', ctx.row);
        if (badge) setBadge(badge, ROLE_BADGE[newRole] || 'info', newLabel, true);
        var limit = qs('[data-user-limit]', ctx.row);
        if (limit) limit.textContent = ROLE_LIMITS[newRole] || '';
      }
      showResult(ctx.panel, 'Роль изменена', ctx.name + ' (@' + ctx.username + '): роль «' + oldLabel + '» изменена на «' + newLabel + '». Доступ пересмотрен; несовместимые ключи отключены без восстановления, пользователь уведомлён в Telegram.', true);
    });
  }

  /* ---------- Role matrix ---------- */
  qsa('[data-matrix]').forEach(function (matrix) {
    var checks = qsa('.ad-matrix__check', matrix);
    var editButton = qs('[data-matrix-edit]', matrix);
    var saveButton = qs('[data-matrix-save]', matrix);
    var cancelButton = qs('[data-matrix-cancel]', matrix);
    var status = qs('[data-matrix-status]', matrix);
    var confirmSheetId = matrix.dataset.matrixConfirmSheet || '';
    var confirmSheet = confirmSheetId ? qs('#' + confirmSheetId) : null;
    var confirmButton = confirmSheet ? qs('[data-matrix-confirm]', confirmSheet) : null;
    var panel = matrix.closest('[data-admin-panel]') || matrix;
    var savedState = {};
    var pendingChanges = [];
    var pendingAffected = 0;
    var editing = false;

    function keyFor(check) { return check.dataset.role + '|' + check.dataset.server; }

    function readSavedState() {
      checks.forEach(function (check) {
        if (check.dataset.role === 'admin') savedState[keyFor(check)] = true;
        else savedState[keyFor(check)] = check.checked;
      });
    }

    function applyEditState(nextEditing, restoreSaved) {
      editing = !!nextEditing;
      matrix.classList.toggle('is-editing', editing);
      if (restoreSaved) {
        checks.forEach(function (check) {
          check.checked = check.dataset.role === 'admin' ? true : !!savedState[keyFor(check)];
        });
      }
      if (editing) {
        checks.forEach(function (check) {
          if (check.dataset.role === 'admin') {
            check.checked = true;
            check.disabled = true;
          }
        });
        var exclusiveChecked = {};
        checks.forEach(function (check) {
          if (check.dataset.role === 'exclusive') exclusiveChecked[check.dataset.server] = check.checked;
        });
        checks.forEach(function (check) {
          var role = check.dataset.role;
          var server = check.dataset.server;
          if (role === 'admin') {
            check.disabled = true;
          } else if (role === 'exclusive') {
            check.disabled = false;
          } else if (exclusiveChecked[server]) {
            check.checked = false;
            check.disabled = true;
          } else {
            check.disabled = false;
          }
        });
      } else {
        checks.forEach(function (check) { check.disabled = true; });
      }
      if (editButton) editButton.hidden = editing;
      if (saveButton) saveButton.hidden = !editing;
      if (cancelButton) cancelButton.hidden = !editing;
      if (editButton) editButton.setAttribute('aria-pressed', String(editing));
    }

    function collectChanges() {
      var changed = [];
      checks.forEach(function (check) {
        if (check.dataset.role === 'admin') return;
        var key = keyFor(check);
        if (!!savedState[key] !== check.checked) {
          changed.push({ check: check, to: check.checked });
        }
      });
      return changed;
    }

    function applySavedChanges(affected) {
      readSavedState();
      applyEditState(false, true);
      if (status) status.textContent = 'Изменения сохранены. Матрица обновлена; несовместимые ключи отключены, пользователи уведомлены в Telegram.';
      showResult(panel, 'Матрица ролей сохранена', 'Изменения вступили в силу. Затронуто пользователей: ' + affected + '. Несовместимые ключи отключены без восстановления, пользователи уведомлены в Telegram.', true);
    }

    readSavedState();
    applyEditState(false, true);

    if (editButton) {
      editButton.addEventListener('click', function () {
        applyEditState(true, true);
        if (status) status.textContent = 'Режим редактирования: отметьте серверы для ролей. Сервер, отмеченный у «Эксклюзива», становится недоступен остальным ролям, кроме администратора.';
        var first = checks.filter(function (check) { return !check.disabled; })[0];
        if (first) focusNode(first);
      });
    }

    checks.forEach(function (check) {
      check.addEventListener('change', function () {
        if (!editing) return;
        if (check.dataset.role === 'exclusive') {
          var server = check.dataset.server;
          checks.forEach(function (other) {
            if (other.dataset.server !== server || other === check) return;
            if (other.dataset.role === 'admin') {
              other.checked = true;
              other.disabled = true;
            } else if (other.dataset.role === 'exclusive') {
              return;
            } else if (check.checked) {
              other.checked = false;
              other.disabled = true;
            } else {
              other.disabled = false;
            }
          });
        }
        if (status) status.textContent = 'Есть несохранённые изменения. Нажмите «Сохранить» для подтверждения.';
      });
    });

    if (cancelButton) {
      cancelButton.addEventListener('click', function () {
        applyEditState(false, true);
        if (status) status.textContent = 'Изменения отменены. Матрица возвращена к исходному состоянию.';
        if (editButton) focusNode(editButton);
      });
    }

    if (saveButton) {
      saveButton.addEventListener('click', function () {
        var changes = collectChanges();
        if (!changes.length) {
          applyEditState(false, true);
          if (status) status.textContent = 'Изменений нет — матрица осталась прежней.';
          if (editButton) focusNode(editButton);
          return;
        }
        var rolesChanged = {};
        changes.forEach(function (change) { rolesChanged[change.check.dataset.role] = true; });
        var affected = 0;
        Object.keys(rolesChanged).forEach(function (role) {
          var count = parseInt(matrix.getAttribute('data-users-' + role) || '0', 10);
          if (!isNaN(count)) affected += count;
        });
        pendingChanges = changes;
        pendingAffected = affected;
        if (confirmSheet) {
          var list = qs('[data-matrix-changes]', confirmSheet);
          if (list) {
            list.textContent = '';
            changes.forEach(function (change) {
              var label = change.check.getAttribute('aria-label') || 'Доступ';
              list.appendChild(el('li', null, label + ': доступ ' + (change.to ? 'открыт' : 'закрыт')));
            });
          }
          setText(confirmSheet, '[data-matrix-affected]', 'Затронуто пользователей: ' + affected);
          openSheet(confirmSheet, saveButton);
        } else {
          applySavedChanges(affected);
        }
      });
    }

    if (confirmButton) {
      confirmButton.addEventListener('click', function () {
        if (!pendingChanges.length) return;
        var affected = pendingAffected;
        pendingChanges = [];
        pendingAffected = 0;
        if (confirmSheet) closeSheet(confirmSheet);
        applySavedChanges(affected);
      });
    }
  });

  /* ---------- Top-up requests ---------- */
  function pendingTopups() { return qsa('[data-topup][data-topup-pending="true"]'); }

  function updateTopupCount() {
    var count = pendingTopups().length;
    qsa('[data-topups-count]').forEach(function (node) {
      node.textContent = String(count);
      node.hidden = count === 0;
    });
    qsa('[data-topups-empty]').forEach(function (empty) { empty.hidden = count !== 0; });
    return count;
  }

  function prependBillingHistory(dotClass, text, meta) {
    var list = qs('[data-billing-history]');
    if (!list) return;
    var row = el('div', 'ad-history-row');
    var main = el('div', 'ad-history-row__main');
    var dot = el('span', 'ad-history-row__dot ' + dotClass);
    dot.setAttribute('aria-hidden', 'true');
    main.appendChild(dot);
    main.appendChild(el('span', null, text));
    row.appendChild(main);
    row.appendChild(el('span', 'ad-history-row__meta', meta));
    list.insertBefore(row, list.firstChild);
  }

  function markTopup(row, approved, reason) {
    if (!row) return;
    var username = row.dataset.topupUsername || 'user';
    var amount = row.dataset.topupAmount || '0';
    row.dataset.topupPending = 'false';
    var statusNode = qs('[data-topup-status]', row);
    if (statusNode) setBadge(statusNode, approved ? 'success' : 'neutral', approved ? 'Зачислено' : 'Отклонено', true);
    var actions = qs('[data-topup-actions]', row);
    if (actions && actions.parentNode) actions.parentNode.removeChild(actions);
    prependBillingHistory(approved ? 'ad-history-row__dot--success' : 'ad-history-row__dot--neutral', (approved ? 'Зачисление' : 'Отклонение платежа') + ' · @' + username + ' · ' + amount + ' ₮', 'только что');
    updateTopupCount();
  }

  var pendingTopup = null;

  qsa('[data-topup-approve]').forEach(function (button) {
    button.addEventListener('click', function () {
      var row = button.closest('[data-topup]');
      if (!row) return;
      var sheet = qs('#topup-approve-sheet');
      pendingTopup = {
        row: row,
        panel: row.closest('[data-admin-panel]'),
        username: row.dataset.topupUsername || 'user',
        amount: row.dataset.topupAmount || '0'
      };
      if (!sheet) return;
      setText(sheet, '[data-topup-username]', '@' + pendingTopup.username);
      setText(sheet, '[data-topup-amount]', pendingTopup.amount + ' ₮');
      setText(sheet, '[data-topup-confirm-label]', 'Зачислить ' + pendingTopup.amount + ' ₮');
    });
  });

  var confirmTopupApprove = qs('[data-confirm-topup-approve]');
  if (confirmTopupApprove) {
    confirmTopupApprove.addEventListener('click', function () {
      if (!pendingTopup) return;
      var ctx = pendingTopup;
      pendingTopup = null;
      var sheet = qs('#topup-approve-sheet');
      closeSheet(sheet);
      markTopup(ctx.row, true, '');
      showResult(ctx.panel, 'Платёж подтверждён', ctx.amount + ' ₮ зачислены на виртуальный баланс @' + ctx.username + '. Пользователь уведомлён в Telegram.', true);
    });
  }

  qsa('[data-topup-reject]').forEach(function (button) {
    button.addEventListener('click', function () {
      var row = button.closest('[data-topup]');
      if (!row) return;
      var sheet = qs('#topup-reject-sheet');
      pendingTopup = {
        row: row,
        panel: row.closest('[data-admin-panel]'),
        username: row.dataset.topupUsername || 'user',
        amount: row.dataset.topupAmount || '0'
      };
      if (!sheet) return;
      setText(sheet, '[data-topup-reject-username]', '@' + pendingTopup.username);
      setText(sheet, '[data-topup-reject-amount]', pendingTopup.amount + ' ₮');
      var reason = qs('[data-topup-reject-reason]', sheet);
      if (reason) reason.value = '';
    });
  });

  var confirmTopupReject = qs('[data-confirm-topup-reject]');
  if (confirmTopupReject) {
    confirmTopupReject.addEventListener('click', function () {
      if (!pendingTopup) return;
      var ctx = pendingTopup;
      pendingTopup = null;
      var sheet = qs('#topup-reject-sheet');
      var reasonField = qs('[data-topup-reject-reason]', sheet);
      var reason = reasonField ? reasonField.value.trim() : '';
      closeSheet(sheet);
      markTopup(ctx.row, false, reason);
      showResult(ctx.panel, 'Платёж отклонён', ctx.amount + ' ₮ от @' + ctx.username + ' не зачислены. ' + (reason ? 'Причина: ' + reason + '. ' : 'Причина не указана. ') + 'Пользователь уведомлён в Telegram.', true);
    });
  }

  updateTopupCount();

  /* ---------- Add node form ---------- */
  var addNodeForm = qs('[data-add-node-form]');
  if (addNodeForm) {
    addNodeForm.addEventListener('submit', function (event) {
      event.preventDefault();
      if (typeof addNodeForm.reportValidity === 'function' && !addNodeForm.reportValidity()) return;
      var nameField = qs('[name="node-name"]', addNodeForm);
      var hostField = qs('[name="node-host"]', addNodeForm);
      var roleField = qs('[name="node-role"]', addNodeForm);
      var regionField = qs('[name="node-region"]', addNodeForm);
      var costField = qs('[name="node-cost"]', addNodeForm);
      var name = nameField ? nameField.value.trim() : '';
      var host = hostField ? hostField.value.trim() : '';
      var role = roleField ? roleField.value : 'exit';
      var region = regionField ? regionField.value.trim() : '';
      var cost = costField ? costField.value.trim() : '';
      var roleNames = { api: 'API', entry: 'Entry', exit: 'Exit', exclusive: 'Эксклюзив' };
      var roleLabel = roleNames[role] || role;
      var costText = role === 'exclusive' ? 'Бесплатно · эксклюзив' : (cost ? cost + ' ₮/мес' : '—');
      var tbody = qs('[data-nodes-list]');
      if (tbody) {
        var tr = document.createElement('tr');
        var tdNode = el('td');
        tdNode.setAttribute('data-label', 'Узел');
        var userWrap = el('div', 'ad-table__user');
        userWrap.appendChild(el('strong', null, name));
        userWrap.appendChild(el('span', 'ad-mono', host));
        tdNode.appendChild(userWrap);
        var tdRole = el('td', null, roleLabel);
        tdRole.setAttribute('data-label', 'Роль');
        var tdRegion = el('td', null, region);
        tdRegion.setAttribute('data-label', 'Регион');
        var tdStatus = document.createElement('td');
        tdStatus.setAttribute('data-label', 'Статус');
        var badge = el('span', 'av-badge');
        setBadge(badge, 'info', 'Проверка', true);
        tdStatus.appendChild(badge);
        var tdLoad = el('td', null, '—');
        tdLoad.setAttribute('data-label', 'Нагрузка');
        var tdCost = el('td', null, costText);
        tdCost.setAttribute('data-label', 'Стоимость');
        var tdChecked = el('td', null, 'сейчас');
        tdChecked.setAttribute('data-label', 'Проверка');
        tr.appendChild(tdNode);
        tr.appendChild(tdRole);
        tr.appendChild(tdRegion);
        tr.appendChild(tdStatus);
        tr.appendChild(tdLoad);
        tr.appendChild(tdCost);
        tr.appendChild(tdChecked);
        tbody.appendChild(tr);
      }
      var sheet = addNodeForm.closest('.av-sheet');
      closeSheet(sheet);
      addNodeForm.reset();
      showResult(qs('#nodes'), 'Узел добавлен', '«' + name + '» (' + roleLabel + ' · ' + region + ') добавлен в список. Проверка доступности начнётся автоматически.', true);
    });
  }
})();
