(function () {
  'use strict';

  var reduceMotion = !!(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches);
  var isMac = /Mac|iPhone|iPad|iPod/.test(navigator.platform || navigator.userAgent || '');
  var modLabel = isMac ? '⌘' : 'Ctrl';

  function qs(selector, root) { return (root || document).querySelector(selector); }
  function qsa(selector, root) { return Array.prototype.slice.call((root || document).querySelectorAll(selector)); }
  function esc(value) {
    return String(value === null || value === undefined ? '' : value)
      .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;').replace(/'/g, '&#39;');
  }
  function pad2(num) { return num < 10 ? '0' + num : String(num); }
  function clock() {
    var date = new Date();
    return pad2(date.getHours()) + ':' + pad2(date.getMinutes()) + ':' + pad2(date.getSeconds());
  }
  function focusNode(node, preventScroll) {
    if (!node || typeof node.focus !== 'function') return;
    try { node.focus({ preventScroll: preventScroll !== false }); } catch (error) { node.focus(); }
  }
  function plural(n, forms) {
    var abs = Math.abs(n) % 100;
    var last = abs % 10;
    if (abs > 10 && abs < 20) return forms[2];
    if (last > 1 && last < 5) return forms[1];
    if (last === 1) return forms[0];
    return forms[2];
  }
  function setText(selector, value, root) {
    qsa(selector, root).forEach(function (node) { node.textContent = value; });
  }

  var app = qs('[data-dt-app]');
  if (!app) return;

  var live = qs('#dt-live');
  var toastNode = qs('#dt-toast');
  var toastTimer = null;
  function announce(message) {
    if (!live) return;
    live.textContent = '';
    window.setTimeout(function () { live.textContent = message; }, 20);
  }
  function toast(message) {
    if (!toastNode) return;
    toastNode.textContent = message;
    toastNode.hidden = false;
    if (toastTimer) window.clearTimeout(toastTimer);
    toastTimer = window.setTimeout(function () { toastNode.hidden = true; }, 3400);
  }

  /* ---------- Icons / constants ---------- */
  var ICON = {
    monitor: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-monitor"></use></svg>',
    inbox: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-inbox"></use></svg>',
    users: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-users"></use></svg>',
    roles: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-roles"></use></svg>',
    key: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-key"></use></svg>',
    nodes: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-server"></use></svg>',
    cascades: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-route"></use></svg>',
    operations: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-operations"></use></svg>',
    billing: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-wallet"></use></svg>',
    settings: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-sliders"></use></svg>',
    alert: '<svg class="av-icon" aria-hidden="true"><use href="#i-alert"></use></svg>',
    info: '<svg class="av-icon" aria-hidden="true"><use href="#i-info"></use></svg>',
    shield: '<svg class="av-icon" aria-hidden="true"><use href="#i-shield"></use></svg>',
    check: '<svg class="av-icon" aria-hidden="true"><use href="#i-check"></use></svg>',
    clock: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-clock"></use></svg>',
    close: '<svg class="av-icon" aria-hidden="true"><use href="#i-close"></use></svg>',
    refresh: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-refresh"></use></svg>',
    search: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-search"></use></svg>',
    arrow: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-arrow"></use></svg>',
    wifiOff: '<svg class="av-icon" aria-hidden="true"><use href="#i-wifi-off"></use></svg>',
    history: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-history"></use></svg>',
    lock: '<svg class="av-icon av-icon--sm" aria-hidden="true"><use href="#i-lock"></use></svg>'
  };

  var VIEW_TITLES = {
    monitoring: 'Мониторинг',
    requests: 'Заявки',
    users: 'Пользователи',
    roles: 'Роли и доступ',
    keys: 'Ключи и профили',
    nodes: 'Узлы и серверы',
    cascades: 'Каскады',
    operations: 'Операции',
    billing: 'Биллинг и пополнения',
    settings: 'Настройки'
  };

  var OP_STATUS = {
    accepted: { label: 'Принято локально', variant: 'info' },
    replicated: { label: 'Реплицировано', variant: 'info' },
    applying: { label: 'Применяется', variant: 'info' },
    applied: { label: 'Применено', variant: 'success' },
    pending: { label: 'Ожидает Owner', variant: 'warning' },
    conflict: { label: 'Конфликт', variant: 'danger' },
    failed: { label: 'Ошибка', variant: 'danger' },
    rejected: { label: 'Отклонено', variant: 'neutral' }
  };
  var ACTIVE_OP = ['accepted', 'replicated', 'applying', 'pending'];

  var ROLE_VARIANTS = {
    'Админ': 'info',
    'Стандарт': 'neutral',
    'Премиум': 'info',
    'Эксклюзив': 'success',
    'Тест': 'neutral'
  };

  /* ---------- Data factories ---------- */
  function createIssues() {
    return [
      {
        id: 'exit-b', zone: 'critical', owner: 'Entry A',
        title: 'Exit B · Финляндия недоступен',
        sub: 'Каскад Entry A → Exit B · AmneziaWG · 14 профилей',
        badge: 'Авария', variant: 'danger',
        source: 'Внешняя проверка · Collector',
        time: '14:31:52',
        services: 'Entry A → Exit B · 14 профилей',
        summary: 'Внешняя проверка не видит Exit B, локальная проверка Entry A → Exit B завершилась таймаутом. Каскадный трафик заблокирован по Fail Closed; Direct-трафик по разрешённой политике сохраняет маршрут.',
        action: 'switch-exit',
        checks: [
          { source: 'Entry A → Exit B', check: 'AmneziaWG handshake', proto: 'AWG · 51820/UDP', result: 'error', resultText: 'Ошибка', detail: 'Таймаут 5 с' },
          { source: 'Внешняя проверка', check: 'Доступность Exit B', proto: 'HTTPS · 443/TCP', result: 'error', resultText: 'Ошибка', detail: 'Нет ответа' },
          { source: 'Entry A', check: 'Локальный сервис Entry', proto: 'AWG · local', result: 'ok', resultText: 'Успешно', detail: 'Процесс активен' },
          { source: 'Exit B', check: 'Локальный probe', proto: '—', result: 'unknown', resultText: 'Нет данных', detail: 'Узел не отвечает с 14:31' },
          { source: 'Collector', check: 'Свежесть отчёта', proto: '—', result: 'stale', resultText: 'Устаревшие данные', detail: 'Последний отчёт 14:31:52' }
        ]
      },
      {
        id: 'exit-c', zone: 'warning', owner: 'Entry A',
        title: 'Exit C · Германия — возможна фильтрация UDP',
        sub: 'Каскад Entry A → Exit C · Hy2 требует PoC',
        badge: 'Предупреждение', variant: 'warning',
        source: 'Внешняя проверка · 2 точки',
        time: '14:31:40',
        services: 'Entry A → Exit C · 4 профиля',
        summary: 'TCP-проверка проходит, UDP-проверка из одной внешней точки нестабильна. Каскад остаётся доступным как резерв, но его пригодность для UDP-трафика требует подтверждения.',
        action: 'recheck',
        checks: [
          { source: 'Внешняя точка 1', check: 'Доступность TCP', proto: 'HTTPS · 443/TCP', result: 'ok', resultText: 'Успешно', detail: 'Ответ за 31 мс' },
          { source: 'Внешняя точка 2', check: 'UDP-обмен', proto: 'Hy2 · 8443/UDP', result: 'warning', resultText: 'Предупреждение', detail: 'Потеря пакетов 4,8%' },
          { source: 'Entry A → Exit C', check: 'Локальный путь', proto: 'Hy2 · path', result: 'ok', resultText: 'Успешно', detail: 'Проверено 14:31:38' }
        ]
      },
      {
        id: 'exit-a', zone: 'healthy', owner: 'Exit A',
        title: 'Exit A · Нидерланды доступен',
        sub: 'Каскад Entry A → Exit A · AmneziaWG · 6 профилей',
        badge: 'Работает', variant: 'success',
        source: 'Локальная и внешняя проверки', time: '14:31:55', services: 'Entry A → Exit A · 6 профилей', owner: 'Exit A',
        summary: 'Все проверки проходят, отчёт свежий. Активных действий не требуется.',
        action: 'none',
        checks: [
          { source: 'Entry A → Exit A', check: 'AmneziaWG handshake', proto: 'AWG · 51820/UDP', result: 'ok', resultText: 'Успешно', detail: 'Ответ за 18 мс' },
          { source: 'Внешняя проверка', check: 'Доступность Exit A', proto: 'HTTPS · 443/TCP', result: 'ok', resultText: 'Успешно', detail: 'Ответ за 24 мс' }
        ]
      },
      {
        id: 'exit-d', zone: 'healthy', owner: 'Exit D',
        title: 'Exit D · Канада доступен',
        sub: 'Каскад Entry A → Exit D · AmneziaWG · 4 профиля',
        badge: 'Работает', variant: 'success',
        source: 'Локальная и внешняя проверки', time: '14:31:49', services: 'Entry A → Exit D · 4 профиля', owner: 'Exit D',
        summary: 'Путь доступен, отчёт свежий.',
        action: 'none',
        checks: [
          { source: 'Entry A → Exit D', check: 'AmneziaWG handshake', proto: 'AWG · 51820/UDP', result: 'ok', resultText: 'Успешно', detail: 'Ответ за 42 мс' },
          { source: 'Внешняя проверка', check: 'Доступность Exit D', proto: 'HTTPS · 443/TCP', result: 'ok', resultText: 'Успешно', detail: 'Ответ за 56 мс' }
        ]
      },
      {
        id: 'entry-a', zone: 'healthy', owner: 'Entry A',
        title: 'Entry A · локальный сервис',
        sub: 'Runtime и Gate · 5 протоколов · 14 профилей',
        badge: 'Работает', variant: 'success',
        source: 'Local Probe · Entry A', time: '14:31:57', services: 'Runtime, Gate, каскады', owner: 'Entry A',
        summary: 'Локальные процессы активны, порты управления доступны только в Management Network.',
        action: 'none',
        checks: [
          { source: 'Entry A', check: 'Gate runtime', proto: 'loopback HTTP', result: 'ok', resultText: 'Успешно', detail: 'Готов' },
          { source: 'Entry A', check: 'Failover controller', proto: 'local', result: 'ok', resultText: 'Успешно', detail: 'Активен' }
        ]
      },
      {
        id: 'entry-b', zone: 'healthy', owner: 'Entry B',
        title: 'Entry B · локальный сервис',
        sub: 'Runtime и Gate · 3 протокола · 6 профилей',
        badge: 'Работает', variant: 'success',
        source: 'Local Probe · Entry B', time: '14:31:54', services: 'Runtime, Gate', owner: 'Entry B',
        summary: 'Локальные процессы активны, критичных отклонений нет.',
        action: 'none',
        checks: [
          { source: 'Entry B', check: 'Gate runtime', proto: 'loopback HTTP', result: 'ok', resultText: 'Успешно', detail: 'Готов' }
        ]
      }
    ];
  }

  function createSeedOperations() {
    return [
      {
        id: 'op-7f3a2c', title: 'Переключение Exit', subtitle: 'Entry A → Exit B → Exit C',
        type: 'exit-switch', initiator: 'Администратор', owner: 'Entry A', expectedVersion: 'v18',
        createdAt: '13:58:04', status: 'applied', resultTitle: 'Exit переключён',
        resultText: 'Entry A → Exit B → Exit C. Профиль Entry не изменился.',
        stages: [
          { key: 'accepted', label: 'Принято локально', state: 'done', detail: 'Команда подписана и сохранена на принявшем узле', time: '13:58:04' },
          { key: 'replicated', label: 'Реплицировано', state: 'done', detail: 'Команда доставлена на Entry A и другие узлы', time: '13:58:05' },
          { key: 'applying', label: 'Применяется', state: 'done', detail: 'Gate применяет Exit C на Entry A', time: '13:58:06' },
          { key: 'applied', label: 'Применено', state: 'done', detail: 'Owner подтвердил версию v18 · активен Exit C', time: '13:58:08' }
        ]
      },
      {
        id: 'op-71be09', title: 'Смена роли', subtitle: '@marina → Премиум',
        type: 'role-change', initiator: 'Администратор', owner: 'Entry A', expectedVersion: 'u12',
        createdAt: '14:12:20', status: 'pending', resultTitle: 'Ожидает Owner',
        resultText: 'Команда реплицирована, но Owner пока не подтвердил применение. Роль не считается изменённой.',
        pendingNote: 'Owner недоступен. Операция принята локально и ожидает подтверждения; повтор с тем же ID не создаёт вторую операцию.',
        stages: [
          { key: 'accepted', label: 'Принято локально', state: 'done', detail: 'Намерение сохранено на Узле B', time: '14:12:20' },
          { key: 'replicated', label: 'Реплицировано', state: 'done', detail: 'Команда доставлена другим узлам', time: '14:12:21' },
          { key: 'applying', label: 'Применяется', state: 'pending', detail: 'Owner Entry A недоступен · ожидает подтверждения' },
          { key: 'applied', label: 'Применено', state: 'pending', detail: 'Ожидает решения Owner' }
        ]
      },
      {
        id: 'op-4c02a7', title: 'Ротация credentials', subtitle: '@ilya · Ноутбук',
        type: 'rotate', initiator: 'Администратор', owner: 'Exit B', expectedVersion: 'v7 → v8',
        createdAt: '14:05:11', status: 'conflict', resultTitle: 'Конфликт версии',
        resultText: 'Ожидалась версия v7, у Owner уже v8. Операция не применена; обновите данные и повторите с актуальной версией.',
        stages: [
          { key: 'accepted', label: 'Принято локально', state: 'done', detail: 'Команда сохранена на принявшем узле', time: '14:05:11' },
          { key: 'replicated', label: 'Реплицировано', state: 'done', detail: 'Команда доставлена на Exit B', time: '14:05:12' },
          { key: 'applying', label: 'Применяется', state: 'error', detail: 'Конфликт expected version: v7 ≠ v8', time: '14:05:13' },
          { key: 'applied', label: 'Применено', state: 'pending', detail: 'Не применялось' }
        ]
      }
    ];
  }

  function createMatrixBase() {
    return {
      admin: { nl: true, de: true, fi: true, ch: true },
      standard: { nl: true, de: true, fi: true, ch: false },
      premium: { nl: true, de: true, fi: true, ch: false },
      exclusive: { nl: false, de: false, fi: false, ch: true },
      test: { nl: true, de: true, fi: false, ch: false }
    };
  }
  function cloneMatrix(matrix) {
    var copy = {};
    Object.keys(matrix).forEach(function (role) { copy[role] = Object.assign({}, matrix[role]); });
    return copy;
  }

  var MATRIX_SERVERS = [
    { id: 'nl', name: 'Общий · NL-1' },
    { id: 'de', name: 'Общий · DE-2' },
    { id: 'fi', name: 'Общий · FI-3' },
    { id: 'ch', name: 'Эксклюзив · CH-4' }
  ];
  var MATRIX_ROLES = [
    { id: 'admin', name: 'Админ' },
    { id: 'standard', name: 'Стандарт' },
    { id: 'premium', name: 'Премиум' },
    { id: 'exclusive', name: 'Эксклюзив' },
    { id: 'test', name: 'Тест' }
  ];

  function createState() {
    return {
      view: 'monitoring',
      sidebarCollapsed: false,
      navOpen: false,
      node: 'a',
      pinned: null,
      failoverMode: 'auto',
      connection: 'connected',
      switchTarget: null,
      switchLog: [],
      lastSync: '14:32:08',
      nodes: {
        a: { id: 'a', label: 'Узел A', hostName: 'Entry A', role: 'Основной API', rtt: 24, online: true, host: 'entry-a.avari.internal', protocols: 'AWG, Hy2, Mieru', profiles: '5 профилей' },
        b: { id: 'b', label: 'Узел B', hostName: 'Entry B', role: 'Резервный API', rtt: 38, online: true, host: 'entry-b.avari.internal', protocols: 'AWG, Hy2, Mieru', profiles: '3 профиля' },
        c: { id: 'c', label: 'Узел C', hostName: 'Exit A', role: 'Резервный API', rtt: 61, online: true, host: 'exit-a.avari.internal', protocols: 'AWG, Hy2, Mieru', profiles: '6 профилей' }
      },
      trustFresh: true,
      ownerAvailable: true,
      demoConflict: false,
      notice: null,
      issues: createIssues(),
      selectedIssue: 'exit-b',
      resolvedExit: false,
      exitOpId: null,
      operation: null,
      operations: createSeedOperations(),
      selectedOperation: 'op-7f3a2c',
      opFilter: 'all',
      requests: [
        { id: 'r1', username: '@marina', initial: 'М', name: 'Марина К.', time: '20 дек, 14:21', invitedBy: '@alexey', status: 'new' },
        { id: 'r2', username: '@ilya', initial: 'И', name: 'Илья П.', time: '20 дек, 13:58', invitedBy: '', status: 'new' },
        { id: 'r3', username: '@nikita', initial: 'Н', name: 'Никита С.', time: '20 дек, 12:40', invitedBy: '@marina', status: 'new' },
        { id: 'r4', username: '@olga', initial: 'О', name: 'Ольга В.', time: '19 дек, 18:05', invitedBy: '', status: 'approved', role: 'Стандарт' }
      ],
      users: [
        { id: 'u1', username: '@marina', name: 'Марина К.', role: 'Стандарт', keys: '4 активных · 1 ожидает' },
        { id: 'u2', username: '@ilya', name: 'Илья П.', role: 'Премиум', keys: '7 активных' },
        { id: 'u3', username: '@nikita', name: 'Никита С.', role: 'Стандарт', keys: '6 из 6' },
        { id: 'u4', username: '@olga', name: 'Ольга В.', role: 'Эксклюзив', keys: '2 активных' },
        { id: 'u5', username: '@admin', name: 'Администратор', role: 'Админ', keys: '—' }
      ],
      userQuery: '',
      keys: [
        { name: 'Ноутбук', protocol: 'AmneziaWG · Direct', owner: 'Exit B', user: '@marina', status: 'active', badge: 'Применено', variant: 'success' },
        { name: 'Телефон', protocol: 'AmneziaWG · Direct', owner: 'Exit B', user: '@marina', status: 'active', badge: 'Применено', variant: 'success' },
        { name: 'Домашний ПК', protocol: 'AmneziaWG · Double Hop', owner: 'Entry A', user: '@ilya', status: 'active', badge: 'Применено', variant: 'success' },
        { name: 'Планшет', protocol: 'VLESS + REALITY · Direct', owner: 'Exit A', user: '@olga', status: 'active', badge: 'Применено', variant: 'success' },
        { name: 'Рабочий ноутбук', protocol: 'AmneziaWG · Direct', owner: 'Exit C', user: '@nikita', status: 'pending', badge: 'Ожидает узел-владелец', variant: 'warning' },
        { name: 'Роутер', protocol: 'AmneziaWG · Direct', owner: 'Exit C', user: '@nikita', status: 'pending', badge: 'Ожидает узел-владелец', variant: 'warning' },
        { name: 'Игровой ПК', protocol: 'AmneziaWG · Double Hop', owner: 'Entry A', user: '@marina', status: 'draft', badge: 'Ожидает одобрения', variant: 'info' },
        { name: 'Старый телефон', protocol: 'AmneziaWG · Direct', owner: '—', user: '@ilya', status: 'archived', badge: 'Архив · без восстановления', variant: 'neutral' }
      ],
      keysFilter: 'all',
      topups: [
        { id: 't1', user: '@marina', initial: 'М', amount: 300, time: '20 дек, 14:05', status: 'pending' },
        { id: 't2', user: '@ilya', initial: 'И', amount: 150, time: '20 дек, 13:40', status: 'pending' },
        { id: 't3', user: '@olga', initial: 'О', amount: 500, time: '20 дек, 12:10', status: 'approved' }
      ],
      matrixBase: createMatrixBase(),
      matrixDraft: null,
      matrixEditing: false,
      roleUserId: null,
      connSeq: 0,
      opSeq: 0,
      gPending: false,
      gTimer: null,
      paletteOpen: false,
      paletteItems: [],
      paletteIndex: 0,
      currentModal: null,
      modalLastFocus: null,
      syncTimer: null,
      toastTimer: null,
      windowWide: window.innerWidth >= 1440
    };
  }

  var state = createState();

  /* ---------- Modal manager ---------- */
  function getFocusable(root) {
    return qsa('button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])', root).filter(function (node) {
      return node.offsetParent !== null || node === document.activeElement;
    });
  }
  function openModal(id, trigger) {
    var modal = document.getElementById(id);
    if (!modal) return;
    closePopovers();
    state.currentModal = id;
    state.modalLastFocus = trigger || document.activeElement;
    modal.hidden = false;
    var panel = qs('.dt-modal__panel', modal);
    var target = panel ? panel.querySelector('[data-autofocus]') : null;
    if (!target && panel) {
      var focusables = getFocusable(panel);
      target = focusables.length ? focusables[0] : panel;
    }
    window.setTimeout(function () {
      if (state.currentModal === id && target) focusNode(target, false);
    }, 20);
  }
  function closeModal(restoreFocus) {
    var id = state.currentModal;
    if (!id) return;
    var modal = document.getElementById(id);
    if (modal) modal.hidden = true;
    state.currentModal = null;
    if (id === 'dt-confirm-modal') { activeConfirm = null; }
    var last = state.modalLastFocus;
    state.modalLastFocus = null;
    if (restoreFocus !== false && last && document.body.contains(last) && typeof last.focus === 'function') {
      focusNode(last, true);
    }
  }
  function handleModalKey(event) {
    if (!state.currentModal) return;
    var modal = document.getElementById(state.currentModal);
    if (!modal) return;
    if (event.key === 'Escape') {
      event.preventDefault();
      closeModal(true);
      return;
    }
    if (event.key !== 'Tab') return;
    var panel = qs('.dt-modal__panel', modal);
    if (!panel) return;
    var focusables = getFocusable(panel);
    if (!focusables.length) { event.preventDefault(); return; }
    var first = focusables[0];
    var last = focusables[focusables.length - 1];
    var active = document.activeElement;
    if (event.shiftKey && (active === first || !panel.contains(active))) {
      event.preventDefault();
      focusNode(last, false);
    } else if (!event.shiftKey && (active === last || !panel.contains(active))) {
      event.preventDefault();
      focusNode(first, false);
    }
  }

  /* ---------- Confirm dialog ---------- */
  var confirmModal = qs('#dt-confirm-modal');
  var activeConfirm = null;
  var confirmSubmit = qs('[data-dt-confirm-submit]', confirmModal);
  var confirmCancel = qs('[data-dt-confirm-cancel]', confirmModal);
  function openConfirm(cfg, trigger) {
    if (!confirmModal) return;
    activeConfirm = cfg || {};
    setText('[data-dt-confirm-eyebrow]', cfg.eyebrow || 'Подтверждение действия', confirmModal);
    setText('[data-dt-confirm-title]', cfg.title || 'Подтвердить действие?', confirmModal);
    setText('[data-dt-confirm-text]', cfg.text || '', confirmModal);
    var target = qs('[data-dt-confirm-target]', confirmModal);
    var targetText = qs('[data-dt-confirm-target-text]', confirmModal);
    if (cfg.target) { target.hidden = false; targetText.textContent = cfg.target; } else { target.hidden = true; targetText.textContent = ''; }
    var impact = qs('[data-dt-confirm-impact]', confirmModal);
    impact.innerHTML = '';
    if (cfg.impact && cfg.impact.length) {
      impact.hidden = false;
      cfg.impact.forEach(function (item) {
        var li = document.createElement('li');
        li.textContent = item;
        impact.appendChild(li);
      });
    } else { impact.hidden = true; }
    var extra = qs('[data-dt-confirm-extra]', confirmModal);
    if (cfg.extraHtml) {
      extra.innerHTML = cfg.extraHtml;
    } else { extra.innerHTML = ''; }
    confirmSubmit.className = 'av-btn ' + (cfg.variant === 'danger' ? 'av-btn--danger' : cfg.variant === 'secondary' ? 'av-btn--secondary' : 'av-btn--primary');
    confirmSubmit.textContent = cfg.confirmLabel || 'Подтвердить';
    confirmSubmit.disabled = false;
    confirmCancel.textContent = cfg.cancelLabel || 'Отмена';
    openModal('dt-confirm-modal', trigger);
  }
  if (confirmSubmit) {
    confirmSubmit.addEventListener('click', function () {
      if (!activeConfirm) { closeModal(true); return; }
      var cfg = activeConfirm;
      var data = null;
      if (typeof cfg.read === 'function') data = cfg.read(confirmModal);
      activeConfirm = null;
      closeModal(false);
      if (typeof cfg.onConfirm === 'function') cfg.onConfirm(data);
    });
  }
  if (confirmCancel) confirmCancel.addEventListener('click', function () { activeConfirm = null; closeModal(true); });

  document.addEventListener('click', function (event) {
    var closer = event.target.closest ? event.target.closest('[data-dt-modal-close]') : null;
    if (closer) {
      if (state.currentModal === 'dt-confirm-modal') activeConfirm = null;
      closeModal(true);
    }
  });

  /* ---------- Popovers ---------- */
  var nodeToggle = qs('[data-dt-node-toggle]');
  var nodeMenu = qs('[data-dt-node-menu]');
  var profileToggle = qs('[data-dt-profile-toggle]');
  var profileMenu = qs('[data-dt-profile-menu]');
  function closePopovers(except) {
    if (nodeMenu && except !== 'node') { nodeMenu.hidden = true; if (nodeToggle) nodeToggle.setAttribute('aria-expanded', 'false'); }
    if (profileMenu && except !== 'profile') { profileMenu.hidden = true; if (profileToggle) profileToggle.setAttribute('aria-expanded', 'false'); }
  }
  function toggleNodeMenu() {
    if (!nodeMenu || !nodeToggle) return;
    var willOpen = nodeMenu.hidden;
    closePopovers('node');
    nodeMenu.hidden = !willOpen;
    nodeToggle.setAttribute('aria-expanded', String(willOpen));
    if (willOpen) {
      renderNodeMenu();
      var preferred = nodeMenu.querySelector('.dt-option[aria-pressed="true"]:not(:disabled)') || nodeMenu.querySelector('.dt-option:not(:disabled)');
      if (preferred) window.setTimeout(function () { focusNode(preferred, true); }, 0);
    }
  }
  if (nodeToggle) nodeToggle.addEventListener('click', function (event) { event.stopPropagation(); toggleNodeMenu(); });
  if (profileToggle) profileToggle.addEventListener('click', function (event) {
    event.stopPropagation();
    if (!profileMenu) return;
    var willOpen = profileMenu.hidden;
    closePopovers('profile');
    profileMenu.hidden = !willOpen;
    profileToggle.setAttribute('aria-expanded', String(willOpen));
    if (willOpen) {
      var first = profileMenu.querySelector('.dt-option');
      if (first) window.setTimeout(function () { focusNode(first, true); }, 0);
    }
  });
  document.addEventListener('click', function (event) {
    if (!event.target.closest || !event.target.closest('.dt-node-wrap')) {
      if (nodeMenu && !nodeMenu.hidden) closePopovers('node');
    }
    if (!event.target.closest || !event.target.closest('.dt-profile-wrap')) {
      if (profileMenu && !profileMenu.hidden) closePopovers('profile');
    }
  });
  document.addEventListener('keydown', function (event) {
    if (event.key !== 'Escape') return;
    if (state.paletteOpen || state.currentModal) return;
    var open = (nodeMenu && !nodeMenu.hidden) || (profileMenu && !profileMenu.hidden);
    if (open) {
      var returnTo = (nodeMenu && !nodeMenu.hidden) ? nodeToggle : profileToggle;
      closePopovers();
      if (returnTo) focusNode(returnTo, true);
    }
  });

  /* ---------- Sync / status / chrome ---------- */
  function currentNode() { return state.nodes[state.node]; }
  function isStale() { return state.connection !== 'connected' || !state.nodes[state.node].online; }
  function canCritical() { return state.connection === 'connected' && state.nodes[state.node].online && state.trustFresh; }
  function criticalReason() {
    if (!state.trustFresh) return 'Доверие устарело: критические действия недоступны до восстановления актуального доверия.';
    if (state.connection === 'offline') return 'Нет связи с API-узлами: критическое действие нельзя подтвердить до восстановления связи.';
    if (state.connection !== 'connected') return 'Связь с API-узлом потеряна или восстанавливается: дождитесь подтверждённой связи.';
    if (!state.nodes[state.node].online) return 'Текущий API-узел не отвечает: критическое действие недоступно.';
    return '';
  }
  function activeOperations() { return state.operations.filter(function (op) { return ACTIVE_OP.indexOf(op.status) !== -1; }); }
  function conflictOperations() { return state.operations.filter(function (op) { return op.status === 'conflict'; }); }
  function bestOnlineNode(excludeId) {
    var candidates = Object.keys(state.nodes).map(function (id) { return state.nodes[id]; }).filter(function (node) {
      return node.online && node.id !== excludeId;
    });
    candidates.sort(function (a, b) { return a.rtt - b.rtt; });
    return candidates[0] || null;
  }
  function getOwnerContext() {
    if (state.view === 'monitoring') {
      var issue = getIssue(state.selectedIssue);
      return issue ? issue.owner : '—';
    }
    if (state.view === 'operations') {
      var op = getOperation(state.selectedOperation);
      return op ? op.owner : '—';
    }
    if (state.view === 'cascades' || state.view === 'keys' || state.view === 'migration') return 'Entry A';
    return '—';
  }
  function renderChrome() {
    var node = currentNode();
    var dotClass = 'dt-status-dot';
    if (state.connection === 'connected' && node.online) dotClass = 'dt-status-dot';
    else if (state.connection === 'switching') dotClass = 'dt-status-dot is-warning';
    else dotClass = 'dt-status-dot is-danger';
    var nodeDot = qs('[data-dt-node-dot]');
    if (nodeDot) nodeDot.className = dotClass;
    var statusDot = qs('[data-dt-status-dot]');
    if (statusDot) statusDot.className = dotClass;
    setText('[data-dt-node-label]', node.label);
    var metaText = node.online ? node.rtt + ' мс' : 'нет связи';
    if (state.connection === 'switching' && state.switchTarget) metaText = '→ ' + state.nodes[state.switchTarget].label;
    setText('[data-dt-node-meta]', metaText);
    var pinBadge = qs('[data-dt-node-pin]');
    if (pinBadge) pinBadge.hidden = !state.pinned;
    if (nodeToggle) nodeToggle.title = 'Текущий API-узел: ' + node.label + (state.pinned ? ' (закреплён)' : '') + '. Нажмите, чтобы выбрать другой.';

    var connText = 'API · ' + node.label;
    if (state.connection === 'switching') connText = 'Переключение на ' + (state.switchTarget ? state.nodes[state.switchTarget].label : 'резервный узел') + '…';
    else if (state.connection === 'offline') connText = 'Нет связи со всеми API-узлами';
    else if (state.connection === 'lost') connText = 'Нет связи · ' + node.label;
    else if (!node.online) connText = 'Нет связи · ' + node.label;
    setText('[data-dt-status-conn]', connText);

    var stale = isStale();
    qsa('[data-dt-sync-label]').forEach(function (el) { el.textContent = stale ? 'Устаревшие данные' : 'Данные свежие'; });
    qsa('[data-dt-sync-time]').forEach(function (el) { el.textContent = state.lastSync; });
    qsa('[data-dt-freshness]').forEach(function (el) { el.classList.toggle('is-stale', stale); });

    var ownerEl = qs('[data-dt-owner]');
    if (ownerEl) ownerEl.textContent = getOwnerContext();

    var active = activeOperations();
    var conflicts = conflictOperations();
    var opBadge = qs('[data-dt-ops-badge]');
    if (opBadge) {
      var attention = active.length + conflicts.length;
      opBadge.hidden = attention === 0;
      opBadge.textContent = String(attention);
    }
    var opCount = qs('[data-dt-op-count]');
    if (opCount) {
      if (active.length && conflicts.length) opCount.textContent = active.length + ' в работе · ' + conflicts.length + ' ' + plural(conflicts.length, ['конфликт', 'конфликта', 'конфликтов']);
      else if (active.length) opCount.textContent = active.length + ' ' + plural(active.length, ['операция', 'операции', 'операций']) + ' в работе';
      else if (conflicts.length) opCount.textContent = conflicts.length + ' ' + plural(conflicts.length, ['конфликт', 'конфликта', 'конфликтов']);
      else opCount.textContent = 'Нет активных операций';
    }
    var opsBtn = qs('[data-dt-ops-jump]');
    if (opsBtn) opsBtn.classList.toggle('is-attention', active.length + conflicts.length > 0);

    var trustItem = qs('[data-dt-status-trust]');
    if (trustItem) {
      trustItem.classList.toggle('is-warning', !state.trustFresh);
      trustItem.classList.remove('is-danger');
    }
    setText('[data-dt-status-trust-text]', state.trustFresh ? 'Доверие актуально' : 'Доверие устарело · критические действия недоступны');

    var settingsSync = qs('[data-dt-settings-sync]');
    if (settingsSync) settingsSync.textContent = state.lastSync;
    var settingsNode = qs('[data-dt-settings-node]');
    if (settingsNode) settingsNode.textContent = 'API · ' + node.label + (node.online ? '' : ' · не отвечает');
    var settingsRtt = qs('[data-dt-settings-rtt]');
    if (settingsRtt) settingsRtt.textContent = node.online ? node.rtt + ' мс' : '—';
    var settingsPin = qs('[data-dt-settings-pin]');
    if (settingsPin) settingsPin.textContent = state.pinned ? 'Вручную · ' + state.nodes[state.pinned].label + ' закреплён' : 'Авто / не закреплён';
  }

  function updateCriticalUI() {
    var reason = criticalReason();
    var allowed = !reason;
    qsa('[data-dt-critical]').forEach(function (button) {
      button.disabled = !allowed;
      if (allowed) button.removeAttribute('title');
      else button.title = reason;
    });
    qsa('[data-dt-cascade-reason]').forEach(function (notice) {
      notice.hidden = allowed;
      var text = qs('[data-dt-cascade-reason-text]', notice);
      if (text) text.textContent = reason;
    });
  }

  function renderBanners() {
    var root = qs('#dt-banners');
    if (!root) return;
    var html = '';
    var node = currentNode();
    var backup = bestOnlineNode(state.node);
    if (state.connection === 'switching') {
      html += '<div class="dt-banner" role="status">' +
        '<span class="dt-banner__spinner" aria-hidden="true"></span>' +
        '<div class="dt-banner__body"><strong>Переключение на ' + esc(state.nodes[state.switchTarget] ? state.nodes[state.switchTarget].label : 'резервный узел') + '…</strong>' +
        '<span>Узел ' + esc(node.label.replace('Узел ', '')) + ' не отвечает. Данные на экране могут быть неполными до завершения переключения. VPN-маршруты не меняются.</span></div>' +
        '</div>';
    } else if (state.connection === 'lost') {
      var lostTitle = state.pinned === state.node ? 'Связь с закреплённым ' + node.label.replace('Узел ', 'Узлом ') + ' потеряна' : 'Соединение с API-узлом потеряно';
      var lostText = (state.pinned === state.node
        ? node.label + ' закреплён вручную и не отвечает. '
        : node.label + ' не отвечает. ') +
        'Показаны сохранённые данные на ' + state.lastSync + ' — они могут быть устаревшими. VPN-подключения при этом не прерываются.';
      html += '<div class="dt-banner dt-banner--danger" role="alert">' + ICON.alert +
        '<div class="dt-banner__body"><strong>' + esc(lostTitle) + '</strong><span>' + esc(lostText) + '</span></div>' +
        '<div class="dt-banner__actions">' +
        (backup ? '<button class="av-btn av-btn--primary av-btn--sm" type="button" data-dt-banner-switch="' + esc(backup.id) + '">Переключить на ' + esc(backup.label) + '</button>' : '') +
        '<button class="av-btn av-btn--ghost av-btn--sm" type="button" data-dt-retry>Повторить проверку</button>' +
        '</div></div>';
    } else if (state.connection === 'offline') {
      html += '<div class="dt-banner dt-banner--danger" role="alert">' + ICON.wifiOff +
        '<div class="dt-banner__body"><strong>Нет связи с API-узлами</strong>' +
        '<span>Ни один известный API-узел не отвечает. Показаны сохранённые данные на ' + esc(state.lastSync) + ' — они могут быть устаревшими. VPN-подключения при этом не прерываются.</span></div>' +
        '<div class="dt-banner__actions">' +
        '<button class="av-btn av-btn--ghost av-btn--sm" type="button" data-dt-retry>Повторить проверку</button>' +
        '<button class="av-btn av-btn--ghost av-btn--sm" type="button" data-dt-banner-nodes>Выбрать узел</button>' +
        '</div></div>';
    } else if (state.notice && state.connection === 'connected') {
      var notice = state.notice;
      var toNode = state.nodes[notice.to];
      var fromNode = state.nodes[notice.from];
      var noticeTitle = 'API · ' + toNode.label + ' · связь восстановлена';
      var noticeText = (notice.mode === 'auto'
        ? 'Автоматическое переключение: ' + fromNode.label + ' не отвечает. '
        : 'Переключение подтверждено вручную: ' + fromNode.label + ' не отвечает. ') +
        'Последняя синхронизация: ' + state.lastSync + '. VPN-подключения и маршруты Entry → Exit не изменились.';
      if (state.operation && ACTIVE_OP.indexOf(state.operation.status) !== -1) {
        noticeText += ' Операция ' + state.operation.id + ' продолжается по стабильному ID на новом API-узле.';
      }
      html += '<div class="dt-banner dt-banner--success" role="status">' + ICON.shield +
        '<div class="dt-banner__body"><strong>' + esc(noticeTitle) + '</strong><span>' + esc(noticeText) + '</span></div>' +
        '<div class="dt-banner__actions">' +
        (fromNode.online && state.node !== fromNode.id ? '<button class="av-btn av-btn--ghost av-btn--sm" type="button" data-dt-return-node="' + esc(fromNode.id) + '">Вернуться на ' + esc(fromNode.label) + '</button>' : '') +
        '<button class="av-btn av-btn--ghost av-btn--sm" type="button" data-dt-dismiss-notice>Скрыть</button>' +
        '</div></div>';
    }
    if (!state.trustFresh) {
      html += '<div class="dt-banner dt-banner--warning" role="status">' + ICON.shield +
        '<div class="dt-banner__body"><strong>Доверие устарело</strong>' +
        '<span>Критические действия недоступны до восстановления актуального доверия. Просмотр и обычные операции доступны в рамках действующих полномочий.</span></div>' +
        '</div>';
    }
    root.innerHTML = html;
    root.hidden = !html;
  }

  /* ---------- Monitoring ---------- */
  function getIssue(id) {
    for (var i = 0; i < state.issues.length; i += 1) if (state.issues[i].id === id) return state.issues[i];
    return null;
  }
  function orderedIssues() {
    var zones = ['critical', 'warning', 'healthy'];
    var ordered = [];
    zones.forEach(function (zone) {
      state.issues.forEach(function (issue) { if (issue.zone === zone) ordered.push(issue); });
    });
    return ordered;
  }
  function issueCardHtml(issue) {
    var selected = issue.id === state.selectedIssue;
    return '<button class="dt-issue' + (selected ? ' is-selected' : '') + '" type="button" data-dt-issue="' + esc(issue.id) + '" aria-pressed="' + String(selected) + '">' +
      '<span class="dt-issue__top"><span class="dt-issue__title">' + esc(issue.title) + '</span><span class="av-badge av-badge--' + esc(issue.variant) + '">' + esc(issue.badge) + '</span></span>' +
      '<span class="dt-issue__sub">' + esc(issue.sub) + '</span>' +
      '<span class="dt-issue__meta"><span>' + ICON.clock + esc(issue.time) + '</span><span>' + esc(issue.source) + '</span></span>' +
      '</button>';
  }
  function renderIssues() {
    var zones = { critical: [], warning: [], healthy: [] };
    state.issues.forEach(function (issue) {
      if (!zones[issue.zone]) zones[issue.zone] = [];
      zones[issue.zone].push(issue);
    });
    ['critical', 'warning', 'healthy'].forEach(function (zone) {
      var list = qs('[data-dt-zone-list="' + zone + '"]');
      var count = qs('[data-dt-zone-count="' + zone + '"]');
      var empty = qs('[data-dt-zone-empty="' + zone + '"]');
      if (count) count.textContent = String(zones[zone].length);
      if (empty) empty.hidden = zones[zone].length > 0;
      if (list) list.innerHTML = zones[zone].map(issueCardHtml).join('');
    });
  }
  function opBadgeHtml(status) {
    var info = OP_STATUS[status] || { label: status, variant: 'neutral' };
    var dot = status === 'pending' || status === 'applying' || status === 'accepted' || status === 'replicated' ? '<span class="av-badge__dot" aria-hidden="true"></span>' : '';
    return '<span class="av-badge av-badge--' + info.variant + '">' + dot + esc(info.label) + '</span>';
  }
  function operationCardHtml(op, compact) {
    var status = OP_STATUS[op.status] || { label: op.status, variant: 'neutral' };
    var html = '<div class="dt-op-card" data-dt-op-card="' + esc(op.id) + '">';
    html += '<div class="dt-op-card__head"><div>' +
      '<p class="av-eyebrow">Операция · <span class="dt-mono">' + esc(op.id) + '</span></p>' +
      '<h3 class="dt-op-card__title">' + esc(op.title) + '</h3>' +
      '<p class="dt-op-card__sub">' + esc(op.subtitle) + '</p>' +
      '</div>' + opBadgeHtml(op.status) + '</div>';
    if (op.resultTitle && ['applied', 'pending', 'conflict', 'failed', 'rejected'].indexOf(op.status) !== -1) {
      var resultClass = op.status === 'applied' ? 'dt-result' : op.status === 'pending' ? 'dt-result dt-result--warning' : 'dt-result dt-result--danger';
      var resultIcon = op.status === 'applied' ? ICON.check : op.status === 'pending' ? ICON.clock : ICON.alert;
      html += '<div class="' + resultClass + '" role="status" tabindex="-1" data-dt-op-result>' + resultIcon +
        '<div class="dt-result__body"><strong>' + esc(op.resultTitle) + '</strong><span>' + esc(op.resultText) + '</span></div></div>';
    }
    html += '<ol class="dt-op-stages" aria-label="Этапы операции">';
    op.stages.forEach(function (stage) {
      var mark = stage.state === 'done' ? '✓' : stage.state === 'error' ? '!' : '';
      var side = stage.time ? '<span class="dt-op-stage__side">' + esc(stage.time) + '</span>' : (stage.state === 'active' ? '<span class="dt-op-stage__side">выполняется…</span>' : '');
      html += '<li class="dt-op-stage is-' + esc(stage.state) + '">' +
        '<span class="dt-op-stage__dot" aria-hidden="true">' + mark + '</span>' +
        '<span class="dt-op-stage__label">' + esc(stage.label) + '</span>' + side +
        '<span class="dt-op-stage__detail">' + esc(stage.detail || '') + '</span></li>';
    });
    html += '</ol>';
    html += '<dl class="dt-op-meta">' +
      '<div><dt>Инициатор</dt><dd>' + esc(op.initiator) + '</dd></div>' +
      '<div><dt>Owner</dt><dd>' + esc(op.owner) + '</dd></div>' +
      '<div><dt>Ожидаемая версия</dt><dd class="dt-mono">' + esc(op.expectedVersion) + '</dd></div>' +
      '<div><dt>Создано</dt><dd class="dt-mono">' + esc(op.createdAt) + '</dd></div>' +
      '</dl>';
    if (compact && ACTIVE_OP.indexOf(op.status) !== -1) {
      html += '<p class="dt-note" style="margin-top:10px;">Операция использует стабильный ID <span class="dt-mono">' + esc(op.id) + '</span>. Повтор после смены API-узла не создаёт вторую операцию.</p>';
    }
    html += '</div>';
    return html;
  }
  function checkResultBadge(check) {
    var map = { ok: 'success', error: 'danger', warning: 'warning', unknown: 'neutral', stale: 'warning' };
    return '<span class="av-badge av-badge--' + (map[check.result] || 'neutral') + '">' + esc(check.resultText) + '</span>' +
      '<span class="dt-note" style="display:block;margin-top:3px;">' + esc(check.detail) + '</span>';
  }
  function issueChecksHtml(issue) {
    return '<div class="dt-table-wrap" role="region" aria-label="Результаты проверок" tabindex="0">' +
      '<table class="dt-table dt-table--checks dt-table--compact">' +
      '<thead><tr><th>Откуда</th><th>Проверка</th><th>Протокол · порт</th><th>Результат</th></tr></thead><tbody>' +
      issue.checks.map(function (check) {
        return '<tr>' +
          '<td data-label="Откуда">' + esc(check.source) + '</td>' +
          '<td data-label="Проверка">' + esc(check.check) + '</td>' +
          '<td data-label="Протокол · порт" class="dt-mono">' + esc(check.proto) + '</td>' +
          '<td data-label="Результат">' + checkResultBadge(check) + '</td>' +
          '</tr>';
      }).join('') +
      '</tbody></table></div>';
  }
  function renderInspector() {
    var root = qs('[data-dt-inspector-content]');
    if (!root) return;
    var issue = getIssue(state.selectedIssue) || orderedIssues()[0];
    if (!issue) { root.innerHTML = '<div class="dt-empty"><strong>Нет выбранного объекта</strong><span>Выберите проблему или рабочий объект в списке.</span></div>'; return; }
    var op = state.exitOpId ? getOperation(state.exitOpId) : null;
    var html = '';
    if (op && op.issueId === issue.id) {
      html += '<section class="dt-inspector__section" aria-label="Операция по выбранному объекту" style="margin-top:0;margin-bottom:14px;">' +
        operationCardHtml(op, true) + '</section>';
    }
    var eyebrow = issue.zone === 'critical' ? 'Критическая зона' : issue.zone === 'warning' ? 'Предупреждение' : 'Штатный объект';
    html += '<div class="dt-inspector__head"><div>' +
      '<p class="av-eyebrow">' + eyebrow + ' · Детали</p>' +
      '<h2 class="dt-inspector__title" tabindex="-1" data-dt-inspector-heading>' + esc(issue.title) + '</h2>' +
      '<p class="dt-inspector__sub">' + esc(issue.sub) + '</p>' +
      '</div><button class="av-btn av-btn--icon av-btn--icon-info dt-inspector__close" type="button" data-dt-inspector-close aria-label="Закрыть детали">' + ICON.close + '</button></div>';
    html += '<div class="av-row" style="margin-bottom:10px;"><span class="av-badge av-badge--' + esc(issue.variant) + '"><span class="av-badge__dot" aria-hidden="true"></span>' + esc(issue.badge) + '</span>' +
      (isStale() ? '<span class="av-badge av-badge--warning">Устаревшие данные · ' + esc(state.lastSync) + '</span>' : '') + '</div>';
    html += '<dl class="dt-inspector__meta">' +
      '<div><dt>Источник</dt><dd>' + esc(issue.source) + '</dd></div>' +
      '<div><dt>Время проверки</dt><dd class="dt-mono">' + esc(issue.time) + '</dd></div>' +
      '<div><dt>Затронутые сервисы</dt><dd>' + esc(issue.services) + '</dd></div>' +
      '<div><dt>Owner</dt><dd>' + esc(issue.owner) + '</dd></div>' +
      '</dl>';
    html += '<p class="dt-secondary" style="font-size:12.5px;">' + esc(issue.summary) + '</p>';
    var actions = '';
    if (issue.action === 'switch-exit') {
      actions += '<button class="av-btn av-btn--primary" type="button" data-dt-switch-exit data-dt-critical>' + ICON.refresh + 'Переключить Exit</button>';
      actions += '<button class="av-btn av-btn--secondary" type="button" data-dt-recheck>Повторить проверку</button>';
      actions += '<a class="av-btn av-btn--ghost" href="#cascades" data-dt-nav="cascades">Открыть каскад' + ICON.arrow + '</a>';
    } else if (issue.action === 'recheck') {
      actions += '<button class="av-btn av-btn--secondary" type="button" data-dt-recheck>Проверить снова</button>';
      actions += '<a class="av-btn av-btn--ghost" href="#cascades" data-dt-nav="cascades">Открыть каскад' + ICON.arrow + '</a>';
    } else {
      actions += '<a class="av-btn av-btn--ghost" href="#cascades" data-dt-nav="cascades">Открыть каскад' + ICON.arrow + '</a>';
    }
    html += '<div class="dt-inspector__actions">' + actions + '</div>';
    if (issue.action === 'switch-exit' && !canCritical()) {
      html += '<div class="av-notice av-notice--warning dt-inspector__reason" role="status" data-dt-critical-reason>' + ICON.alert + '<div><strong>Критическое действие недоступно</strong><span>' + esc(criticalReason()) + '</span></div></div>';
    }
    html += '<div class="dt-inspector__section"><div class="dt-inspector__section-head"><h3>Детальная проверка</h3><span class="dt-note">' + esc(issue.checks.length) + ' ' + plural(issue.checks.length, ['проверка', 'проверки', 'проверок']) + '</span></div>' + issueChecksHtml(issue) + '</div>';
    root.innerHTML = html;
    updateCriticalUI();
  }
  function selectIssue(id, opts) {
    if (!getIssue(id)) return;
    state.selectedIssue = id;
    if (window.innerWidth < 1440) app.classList.add('is-inspector-open');
    renderIssues();
    renderInspector();
    renderChrome();
    updateCriticalUI();
    if (opts && opts.focusInspector) {
      var heading = qs('[data-dt-inspector-heading]');
      if (heading) focusNode(heading, true);
    }
  }
  function closeInspector() {
    app.classList.remove('is-inspector-open');
    var issueButton = qs('[data-dt-issue="' + state.selectedIssue + '"]');
    if (issueButton) focusNode(issueButton, true);
  }

  /* ---------- Pages: requests ---------- */
  function newRequestsCount() { return state.requests.filter(function (r) { return r.status === 'new'; }).length; }
  function renderRequests() {
    var root = qs('[data-dt-requests]');
    if (!root) return;
    var newCount = newRequestsCount();
    qsa('[data-dt-requests-count]').forEach(function (el) {
      el.textContent = String(newCount);
      el.hidden = newCount === 0;
    });
    setText('[data-dt-requests-new]', String(newCount));
    qsa('.dt-titlebar__right a[href="#requests"]').forEach(function (link) {
      link.setAttribute('aria-label', 'Новые заявки: ' + newCount);
    });
    root.innerHTML = state.requests.map(function (req) {
      if (req.status === 'new') {
        return '<article class="dt-request" data-dt-request="' + esc(req.id) + '">' +
          '<div class="dt-request__user"><span class="av-avatar" aria-hidden="true">' + esc(req.initial) + '</span>' +
          '<div><div class="dt-request__name">' + esc(req.username) + '</div>' +
          '<div class="dt-request__meta">Заявка на доступ · ' + esc(req.time) + (req.invitedBy ? ' · пригласил ' + esc(req.invitedBy) : '') + '</div></div></div>' +
          '<div class="dt-request__actions">' +
          '<button class="av-btn av-btn--secondary av-btn--sm" type="button" data-dt-request-reject="' + esc(req.id) + '">Отклонить</button>' +
          '<button class="av-btn av-btn--primary av-btn--sm" type="button" data-dt-request-approve="' + esc(req.id) + '">Одобрить</button>' +
          '</div></article>';
      }
      var badge = req.status === 'approved' ? '<span class="av-badge av-badge--success"><span class="av-badge__dot" aria-hidden="true"></span>Одобрено · ' + esc(req.role || 'Стандарт') + '</span>'
        : '<span class="av-badge av-badge--neutral">Отклонено</span>';
      var detail = req.status === 'rejected' && req.reason ? ' · Причина: ' + esc(req.reason) : '';
      return '<article class="dt-request is-processed" data-dt-request="' + esc(req.id) + '">' +
        '<div class="dt-request__user"><span class="av-avatar" aria-hidden="true">' + esc(req.initial) + '</span>' +
        '<div><div class="dt-request__name">' + esc(req.username) + '</div>' +
        '<div class="dt-request__meta">' + esc(req.time) + detail + '</div></div></div>' +
        '<div class="dt-request__status">' + badge + '</div></article>';
    }).join('');
  }
  function getRequest(id) { return state.requests.filter(function (r) { return r.id === id; })[0] || null; }
  function approveRequest(id, trigger) {
    var req = getRequest(id);
    if (!req || req.status !== 'new') return;
    openConfirm({
      eyebrow: 'Заявки / Одобрение',
      title: 'Одобрить заявку ' + req.username + '?',
      text: 'Пользователь получит доступ с ролью «Стандарт» и уведомление в Telegram. После одобрения он сможет создать ключи сам.',
      target: req.username + ' · заявка от ' + req.time,
      impact: ['Роль по умолчанию: Стандарт', 'Лимит ключей: 6; сверх лимита — черновик и одобрение администратора', 'Пользователь получит сообщение в Telegram'],
      confirmLabel: 'Одобрить заявку',
      onConfirm: function () {
        req.status = 'approved'; req.role = 'Стандарт';
        renderRequests(); renderChrome();
        toast('Заявка ' + req.username + ' одобрена · роль «Стандарт»');
        announce('Заявка ' + req.username + ' одобрена, назначена роль Стандарт');
        var next = qs('[data-dt-request-approve], [data-dt-request-reject]');
        if (next) focusNode(next, true); else { var h = qs('#dt-view-requests h1'); if (h) focusNode(h, true); }
      }
    }, trigger);
  }
  function rejectRequest(id, trigger) {
    var req = getRequest(id);
    if (!req || req.status !== 'new') return;
    openConfirm({
      eyebrow: 'Заявки / Отклонение',
      title: 'Отклонить заявку ' + req.username + '?',
      text: 'Пользователь не получит доступ. Причина необязательна, но поможет при повторной заявке.',
      target: req.username + ' · заявка от ' + req.time,
      extraHtml: '<div class="dt-modal__field"><label for="dt-reject-reason">Причина отказа (необязательно)</label><textarea class="av-textarea" id="dt-reject-reason" rows="3" placeholder="Например, заявка создана повторно"></textarea></div>',
      variant: 'danger',
      confirmLabel: 'Отклонить заявку',
      read: function (modal) { var field = qs('#dt-reject-reason', modal); return field ? field.value.trim() : ''; },
      onConfirm: function (reason) {
        req.status = 'rejected'; req.reason = reason || '';
        renderRequests(); renderChrome();
        toast('Заявка ' + req.username + ' отклонена');
        announce('Заявка ' + req.username + ' отклонена');
        var next = qs('[data-dt-request-approve], [data-dt-request-reject]');
        if (next) focusNode(next, true); else { var h = qs('#dt-view-requests h1'); if (h) focusNode(h, true); }
      }
    }, trigger);
  }

  /* ---------- Pages: users ---------- */
  function renderUsers() {
    var tbody = qs('[data-dt-users]');
    if (!tbody) return;
    var query = state.userQuery.trim().toLowerCase();
    var list = state.users.filter(function (user) {
      if (!query) return true;
      return (user.name + ' ' + user.username + ' ' + user.role).toLowerCase().indexOf(query) !== -1;
    });
    setText('[data-dt-users-count]', list.length + ' ' + plural(list.length, ['пользователь', 'пользователя', 'пользователей']));
    if (!list.length) {
      tbody.innerHTML = '<tr><td colspan="5"><div class="dt-empty"><strong>Ничего не найдено</strong><span>Проверьте имя или @username. Поиск идёт по пользователям, ролям и никнеймам.</span></div></td></tr>';
      return;
    }
    tbody.innerHTML = list.map(function (user) {
      var variant = ROLE_VARIANTS[user.role] || 'neutral';
      return '<tr>' +
        '<td data-label="Пользователь"><div class="dt-user-cell"><span class="dt-user-cell__name">' + esc(user.name) + '</span><span class="dt-user-cell__handle">' + esc(user.username) + '</span></div></td>' +
        '<td data-label="Роль"><span class="av-badge av-badge--' + variant + '">' + esc(user.role) + '</span></td>' +
        '<td data-label="Ключи">' + esc(user.keys) + '</td>' +
        '<td data-label="Статус"><span class="av-badge av-badge--success"><span class="av-badge__dot" aria-hidden="true"></span>Активен</span></td>' +
        '<td data-label="Действие"><button class="av-btn av-btn--ghost av-btn--sm" type="button" data-dt-user-role="' + esc(user.id) + '">Сменить роль</button></td>' +
        '</tr>';
    }).join('');
  }
  function getUser(id) { return state.users.filter(function (u) { return u.id === id; })[0] || null; }
  function openRoleModal(userId, trigger) {
    var user = getUser(userId);
    if (!user) return;
    state.roleUserId = userId;
    var modal = qs('#dt-role-modal');
    if (!modal) return;
    var target = qs('[data-dt-role-user]', modal);
    if (target) target.textContent = user.name + ' · ' + user.username + ' · сейчас «' + user.role + '»';
    qsa('input[name="dt-role-change"]', modal).forEach(function (radio) {
      radio.checked = radio.value === user.role;
      var card = radio.closest('.dt-radio-card');
      if (card) card.classList.toggle('is-checked', radio.checked);
    });
    openModal('dt-role-modal', trigger);
  }
  function syncRoleCardStyles(modal) {
    qsa('input[name="dt-role-change"]', modal).forEach(function (radio) {
      var card = radio.closest('.dt-radio-card');
      if (card) card.classList.toggle('is-checked', radio.checked);
    });
  }
  var roleModal = qs('#dt-role-modal');
  if (roleModal) {
    roleModal.addEventListener('change', function (event) {
      if (event.target && event.target.name === 'dt-role-change') syncRoleCardStyles(roleModal);
    });
    var roleSubmit = qs('[data-dt-role-submit]', roleModal);
    if (roleSubmit) roleSubmit.addEventListener('click', function () {
      var user = getUser(state.roleUserId);
      var checked = roleModal.querySelector('input[name="dt-role-change"]:checked');
      var nextRole = checked ? checked.value : null;
      closeModal(false);
      if (!user || !nextRole) return;
      if (user.role === nextRole) { toast('Роль не изменилась'); return; }
      user.role = nextRole;
      if (nextRole === 'Стандарт') user.keys = '6 из 6';
      if (nextRole === 'Премиум') user.keys = '7 активных';
      if (nextRole === 'Эксклюзив') user.keys = '2 активных';
      if (nextRole === 'Админ') user.keys = '—';
      if (nextRole === 'Тест') user.keys = '1 профиль · 7 дней';
      renderUsers(); renderChrome();
      toast(user.username + ' · роль изменена на «' + nextRole + '»');
      announce('Роль пользователя ' + user.username + ' изменена на ' + nextRole + '. Несовместимые ключи отключены, пользователь уведомлён в Telegram.');
      var trigger = qs('[data-dt-user-role="' + user.id + '"]');
      if (trigger) focusNode(trigger, true);
    });
  }

  /* ---------- Pages: roles / matrix ---------- */
  function normalizeMatrixDraft() {
    if (!state.matrixDraft) return;
    var draft = state.matrixDraft;
    MATRIX_ROLES.forEach(function (role) {
      MATRIX_SERVERS.forEach(function (server) { if (role.id === 'admin') draft.admin[server.id] = true; });
    });
    MATRIX_SERVERS.forEach(function (server) {
      var exclusive = !!draft.exclusive[server.id];
      MATRIX_ROLES.forEach(function (role) {
        if (role.id !== 'admin' && role.id !== 'exclusive' && exclusive) draft[role.id][server.id] = false;
      });
    });
  }
  function renderMatrixButtons() {
    var editing = state.matrixEditing;
    var edit = qs('[data-dt-matrix-edit]');
    var cancel = qs('[data-dt-matrix-cancel]');
    var save = qs('[data-dt-matrix-save]');
    if (edit) edit.hidden = editing;
    if (cancel) cancel.hidden = !editing;
    if (save) save.hidden = !editing;
    var mode = qs('[data-dt-matrix-mode]');
    if (mode) mode.textContent = editing ? 'Режим редактирования. Отметьте доступные серверы и сохраните изменения — потребуется подтверждение.' : 'Режим просмотра. Изменения требуют подтверждения.';
  }
  function renderMatrix() {
    var root = qs('[data-dt-matrix]');
    if (!root) return;
    var editing = state.matrixEditing;
    var data = editing ? state.matrixDraft : state.matrixBase;
    if (!data) data = state.matrixBase;
    var html = '<div class="dt-table-wrap" role="region" aria-label="Матрица доступа ролей к серверам" tabindex="0">' +
      '<table class="dt-table dt-table--matrix">' +
      '<thead><tr><th scope="col">Роль</th>' +
      MATRIX_SERVERS.map(function (server) {
        var free = !!data.exclusive[server.id];
        return '<th scope="col"><span class="dt-matrix__server">' + esc(server.name) + (free ? '<span class="dt-matrix__free">бесплатно</span>' : '') + '</span></th>';
      }).join('') +
      '</tr></thead><tbody>';
    MATRIX_ROLES.forEach(function (role) {
      html += '<tr><th scope="row" class="dt-matrix__role">' + esc(role.name) + '</th>';
      MATRIX_SERVERS.forEach(function (server) {
        var allowed = !!data[role.id][server.id];
        var locked = editing && role.id !== 'admin' && role.id !== 'exclusive' && !!data.exclusive[server.id];
        var label = role.name + ' — ' + server.name;
        if (editing) {
          html += '<td data-label="' + esc(server.name) + '">' +
            '<input class="dt-matrix__check" type="checkbox" data-dt-matrix-cell data-role="' + esc(role.id) + '" data-server="' + esc(server.id) + '" aria-label="' + esc(label) + '"' +
            (allowed ? ' checked' : '') + (role.id === 'admin' || locked ? ' disabled' : '') + (locked ? ' title="Эксклюзивный сервер недоступен другим ролям"' : '') + '>' +
            '</td>';
        } else {
          html += '<td data-label="' + esc(server.name) + '"><span class="dt-matrix__mark' + (allowed ? ' is-yes' : '') + '" role="img" aria-label="' + esc(label + (allowed ? ': доступ есть' : ': доступа нет')) + '">' + (allowed ? '✓' : '—') + '</span></td>';
        }
      });
      html += '</tr>';
    });
    html += '</tbody></table></div>';
    html += '<p class="dt-note" style="margin-top:10px;">Эксклюзивный сервер доступен только роли «Эксклюзив» и администратору. Если «Эксклюзив» снимает отметку, сервер снова становится общим.</p>';
    root.innerHTML = html;
    renderMatrixButtons();
  }
  function matrixDiff() {
    var base = state.matrixBase;
    var draft = state.matrixDraft;
    var changes = [];
    if (!draft) return changes;
    MATRIX_ROLES.forEach(function (role) {
      if (role.id === 'admin') return;
      MATRIX_SERVERS.forEach(function (server) {
        var before = !!base[role.id][server.id];
        var after = !!draft[role.id][server.id];
        if (before !== after) {
          changes.push(role.name + ' · ' + server.name + ': ' + (after ? 'доступ открыт' : 'доступ закрыт'));
        }
      });
    });
    return changes;
  }
  function startMatrixEdit() {
    state.matrixEditing = true;
    state.matrixDraft = cloneMatrix(state.matrixBase);
    normalizeMatrixDraft();
    renderMatrix();
    var first = qs('[data-dt-matrix-cell]:not(:disabled)');
    if (first) focusNode(first, true);
    announce('Режим редактирования матрицы ролей');
  }
  function cancelMatrixEdit() {
    state.matrixEditing = false;
    state.matrixDraft = null;
    renderMatrix();
    var edit = qs('[data-dt-matrix-edit]');
    if (edit) focusNode(edit, true);
    toast('Изменения матрицы отменены');
  }
  function saveMatrix(trigger) {
    var changes = matrixDiff();
    if (!changes.length) { toast('В матрице нет изменений'); return; }
    openConfirm({
      eyebrow: 'Роли / Матрица доступа',
      title: 'Сохранить матрицу ролей?',
      text: 'Изменения затронут доступ пользователей и могут отключить несовместимые ключи. Проверьте список изменений перед подтверждением.',
      target: 'Матрица ролей · ' + MATRIX_ROLES.length + ' ролей, ' + MATRIX_SERVERS.length + ' сервера',
      impact: changes,
      confirmLabel: 'Сохранить матрицу',
      onConfirm: function () {
        state.matrixBase = cloneMatrix(state.matrixDraft);
        state.matrixEditing = false;
        state.matrixDraft = null;
        renderMatrix();
        toast('Матрица ролей сохранена');
        announce('Матрица ролей сохранена. Изменено позиций: ' + changes.length);
        var edit = qs('[data-dt-matrix-edit]');
        if (edit) focusNode(edit, true);
      }
    }, trigger);
  }

  /* ---------- Pages: keys ---------- */
  function renderKeys() {
    var tbody = qs('[data-dt-keys]');
    if (!tbody) return;
    qsa('[data-dt-key-filter]').forEach(function (button) {
      button.setAttribute('aria-pressed', String(button.dataset.dtKeyFilter === state.keysFilter));
    });
    var list = state.keys.filter(function (key) { return state.keysFilter === 'all' || key.status === state.keysFilter; });
    var empty = qs('[data-dt-keys-empty]');
    if (empty) empty.hidden = list.length > 0;
    var wrap = tbody.closest('.dt-table-wrap');
    if (wrap) wrap.hidden = list.length === 0;
    tbody.innerHTML = list.map(function (key) {
      return '<tr>' +
        '<td data-label="Профиль" class="dt-table__strong">' + esc(key.name) + '</td>' +
        '<td data-label="Протокол">' + esc(key.protocol) + '</td>' +
        '<td data-label="Узел-владелец">' + esc(key.owner) + '</td>' +
        '<td data-label="Пользователь" class="dt-mono">' + esc(key.user) + '</td>' +
        '<td data-label="Статус"><span class="av-badge av-badge--' + esc(key.variant) + '">' + esc(key.badge) + '</span></td>' +
        '</tr>';
    }).join('');
  }

  /* ---------- Pages: nodes ---------- */
  function renderNodes() {
    var tbody = qs('[data-dt-nodes]');
    if (!tbody) return;
    var rows = [];
    ['a', 'b', 'c'].forEach(function (id) {
      var node = state.nodes[id];
      rows.push({
        name: node.label + ' · ' + node.hostName,
        role: node.role,
        host: node.host,
        protocols: node.protocols,
        profiles: node.profiles,
        online: node.online,
        rtt: node.online ? node.rtt + ' мс' : '—',
        current: state.node === id
      });
    });
    rows.push({
      name: 'Exit B · Финляндия', role: 'Data Plane · Exit', host: 'exit-b.avari.internal',
      protocols: 'AWG, Hy2, Mieru', profiles: '14 профилей',
      online: !state.resolvedExit ? false : false, rtt: '—', current: false,
      custom: state.resolvedExit ? 'недоступен · обход Exit C' : 'недоступен · авария'
    });
    rows.push({
      name: 'Exit C · Германия', role: 'Data Plane · Exit', host: 'exit-c.avari.internal',
      protocols: 'AWG, Hy2, Mieru', profiles: '14 профилей',
      online: true, rtt: '—', current: false,
      custom: state.resolvedExit ? 'активен · обход Exit B' : 'доступен · предупреждение UDP'
    });
    rows.push({
      name: 'Exit D · Канада', role: 'Data Plane · Exit', host: 'exit-d.avari.internal',
      protocols: 'AmneziaWG', profiles: '4 профиля', online: true, rtt: '—', current: false
    });
    tbody.innerHTML = rows.map(function (row) {
      var label = row.custom || (row.online ? 'Доступен' : 'Недоступен');
      var variant = row.custom ? (row.custom.indexOf('недоступен') === 0 ? 'danger' : row.custom.indexOf('активен') === 0 ? 'success' : 'warning') : (row.online ? 'success' : 'danger');
      return '<tr>' +
        '<td data-label="Узел"><span class="dt-table__strong">' + esc(row.name) + '</span>' + (row.current ? ' <span class="av-badge av-badge--info" style="margin-left:4px;">текущий API</span>' : '') + '</td>' +
        '<td data-label="Роль">' + esc(row.role) + '</td>' +
        '<td data-label="Адрес" class="dt-mono">' + esc(row.host) + '</td>' +
        '<td data-label="Протоколы">' + esc(row.protocols) + '</td>' +
        '<td data-label="Профили">' + esc(row.profiles) + '</td>' +
        '<td data-label="Доступность"><span class="av-badge av-badge--' + variant + '">' + esc(label) + '</span></td>' +
        '<td data-label="API RTT" class="dt-table__num">' + esc(row.rtt) + '</td>' +
        '</tr>';
    }).join('');
  }

  /* ---------- Pages: cascades ---------- */
  function renderCascades() {
    var root = qs('[data-dt-cascades]');
    if (!root) return;
    var cards;
    if (!state.resolvedExit) {
      cards = [
        { cls: 'is-danger', route: 'Entry A → Exit B', badge: '<span class="av-badge av-badge--danger"><span class="av-badge__dot" aria-hidden="true"></span>Exit B недоступен</span>', meta: 'AmneziaWG · Double Hop · 14 профилей', note: 'Активный Exit не отвечает. Каскадный трафик заблокирован по Fail Closed; требуется переключение на резерв.', action: 'switch' },
        { cls: '', route: 'Entry A → Exit C', badge: '<span class="av-badge av-badge--success"><span class="av-badge__dot" aria-hidden="true"></span>Готов как резерв</span>', meta: 'AmneziaWG · Double Hop · 14 профилей', note: 'Резервный Exit. Возможна фильтрация UDP — проверьте перед использованием для UDP-трафика.', action: '' },
        { cls: '', route: 'Entry A → Exit D', badge: '<span class="av-badge av-badge--success"><span class="av-badge__dot" aria-hidden="true"></span>Готов как резерв</span>', meta: 'AmneziaWG · Double Hop · 4 профиля', note: 'Резервный Exit. Профиль Entry при переключении на него не изменится.', action: '' }
      ];
    } else {
      cards = [
        { cls: 'is-active', route: 'Entry A → Exit C', badge: '<span class="av-badge av-badge--success"><span class="av-badge__dot" aria-hidden="true"></span>Активен · обход Exit B</span>', meta: 'AmneziaWG · Double Hop · 14 профилей', note: 'Профиль Entry не изменился. Exit B остаётся недоступен; автоматический возврат на него не выполняется.', action: '' },
        { cls: '', route: 'Entry A → Exit D', badge: '<span class="av-badge av-badge--success"><span class="av-badge__dot" aria-hidden="true"></span>Готов как резерв</span>', meta: 'AmneziaWG · Double Hop · 4 профиля', note: 'Резервный Exit.', action: '' },
        { cls: 'is-danger', route: 'Entry A → Exit B', badge: '<span class="av-badge av-badge--danger"><span class="av-badge__dot" aria-hidden="true"></span>Недоступен</span>', meta: 'AmneziaWG · Double Hop · 14 профилей', note: 'Остаётся недоступен. Возврат только вручную в рамках авторизованной конфигурации.', action: '' }
      ];
    }
    root.innerHTML = cards.map(function (card) {
      var action = '';
      if (card.action === 'switch') {
        action = '<button class="av-btn av-btn--primary av-btn--sm" type="button" data-dt-switch-exit data-dt-critical>Переключить Exit</button>';
      }
      action += '<a class="av-btn av-btn--ghost av-btn--sm" href="#monitoring" data-dt-nav="monitoring">Открыть мониторинг' + ICON.arrow + '</a>';
      return '<article class="dt-card dt-card--cascade ' + card.cls + '">' +
        '<div class="dt-card__head" style="margin-bottom:0;"><div><div class="dt-cascade__route">' + esc(card.route) + '</div><div class="dt-card__sub">' + esc(card.meta) + '</div></div>' + card.badge + '</div>' +
        '<p class="dt-secondary" style="font-size:12px;">' + esc(card.note) + '</p>' +
        '<div class="dt-card__actions">' + action + '</div>' +
        '</article>';
    }).join('');
    updateCriticalUI();
  }

  /* ---------- Operations ---------- */
  function getOperation(id) { return state.operations.filter(function (op) { return op.id === id; })[0] || null; }
  function filteredOperations() {
    var filter = state.opFilter;
    return state.operations.filter(function (op) {
      if (filter === 'all') return true;
      if (filter === 'pending') return ACTIVE_OP.indexOf(op.status) !== -1;
      if (filter === 'conflict') return op.status === 'conflict' || op.status === 'failed' || op.status === 'rejected';
      if (filter === 'applied') return op.status === 'applied';
      return true;
    });
  }
  function renderOperations() {
    var listRoot = qs('[data-dt-ops-list]');
    var detailRoot = qs('[data-dt-op-detail]');
    if (!listRoot || !detailRoot) return;
    qsa('[data-dt-op-filter]').forEach(function (button) {
      button.setAttribute('aria-pressed', String(button.dataset.dtOpFilter === state.opFilter));
    });
    var counts = {
      all: state.operations.length,
      pending: state.operations.filter(function (op) { return ACTIVE_OP.indexOf(op.status) !== -1; }).length,
      conflict: state.operations.filter(function (op) { return op.status === 'conflict' || op.status === 'failed' || op.status === 'rejected'; }).length,
      applied: state.operations.filter(function (op) { return op.status === 'applied'; }).length
    };
    Object.keys(counts).forEach(function (key) {
      qsa('[data-dt-op-count-filter="' + key + '"]').forEach(function (el) { el.textContent = String(counts[key]); });
    });
    var list = filteredOperations();
    if (state.selectedOperation && !list.some(function (op) { return op.id === state.selectedOperation; })) {
      state.selectedOperation = list.length ? list[0].id : null;
    }
    if (!list.length) {
      listRoot.innerHTML = '<div class="dt-card dt-empty"><strong>В этом фильтре операций нет</strong><span>Выберите другой статус или откройте все операции.</span></div>';
    } else {
      listRoot.innerHTML = list.map(function (op) {
        var selected = op.id === state.selectedOperation;
        var info = OP_STATUS[op.status] || { label: op.status, variant: 'neutral' };
        return '<button class="dt-op-item' + (selected ? ' is-selected' : '') + '" type="button" data-dt-op-select="' + esc(op.id) + '" aria-pressed="' + String(selected) + '">' +
          '<span class="dt-op-item__top"><span class="dt-op-item__title">' + esc(op.title) + '</span><span class="av-badge av-badge--' + info.variant + '">' + esc(info.label) + '</span></span>' +
          '<span class="dt-op-item__sub">' + esc(op.subtitle) + '</span>' +
          '<span class="dt-op-item__foot"><span>' + esc(op.id) + '</span><span>' + esc(op.createdAt) + '</span></span>' +
          '</button>';
      }).join('');
    }
    var selectedOp = state.selectedOperation ? getOperation(state.selectedOperation) : null;
    if (!selectedOp) {
      detailRoot.innerHTML = '<div class="dt-empty"><strong>Операция не выбрана</strong><span>Выберите операцию в списке, чтобы увидеть этапы, Owner и статус репликации.</span></div>';
    } else {
      detailRoot.innerHTML = '<div class="dt-op-detail__inner">' + operationCardHtml(selectedOp, false) +
        '<div class="av-notice" style="margin-top:12px;">' + ICON.info + '<div><strong>Независимые статусы</strong><span>Принятие намерения, репликация и применение подтверждаются отдельно. «Применено» на Owner не означает, что все остальные узлы уже получили результат.</span></div></div>' +
        '</div>';
    }
  }
  function selectOperation(id, opts) {
    state.selectedOperation = id;
    renderOperations();
    renderChrome();
    if (opts && opts.focusDetail) focusNode(qs('[data-dt-op-detail]'), true);
  }

  /* ---------- Operation lifecycle ---------- */
  function nextOpId() {
    state.opSeq += 1;
    var suffix = (state.opSeq * 2654435 % 0xffffff).toString(16);
    while (suffix.length < 6) suffix = '0' + suffix;
    return 'op-' + suffix;
  }
  function stageByKey(op, key) {
    for (var i = 0; i < op.stages.length; i += 1) if (op.stages[i].key === key) return op.stages[i];
    return null;
  }
  function newExitOperation() {
    var now = clock();
    return {
      id: nextOpId(),
      title: 'Переключение Exit',
      subtitle: 'Entry A → Exit B → Exit C',
      type: 'exit-switch',
      issueId: 'exit-b',
      initiator: 'Администратор',
      owner: 'Entry A',
      expectedVersion: 'v18',
      createdAt: now,
      status: 'accepted',
      stages: [
        { key: 'accepted', label: 'Принято локально', state: 'done', detail: 'Команда подписана, сохранена на текущем API-узле и готова к репликации', time: now },
        { key: 'replicated', label: 'Реплицировано', state: 'pending', detail: 'Ожидает доставки другим узлам' },
        { key: 'applying', label: 'Применяется', state: 'pending', detail: 'Ожидает подтверждения Owner' },
        { key: 'applied', label: 'Применено', state: 'pending', detail: 'Ожидает применения и проверки Gate' }
      ]
    };
  }
  function updateOperationViews(op, options) {
    renderOperations();
    renderChrome();
    renderIssues();
    renderCascades();
    renderNodes();
    if (state.selectedIssue === op.issueId) renderInspector();
    if (options && options.focusResult) {
      if (state.view === 'monitoring' && window.innerWidth >= 1440) {
        var result = qs('[data-dt-inspector-content] [data-dt-op-result]');
        if (result) focusNode(result, true);
      } else if (state.view === 'operations') {
        var resultOps = qs('[data-dt-op-detail] [data-dt-op-result]');
        if (resultOps) focusNode(resultOps, true);
      }
    }
  }
  function scheduleOperation(op) {
    op._token = op.id + ':' + (++state.opSeq);
    op._cancelled = false;
    var token = op._token;
    function alive() { return !op._cancelled && op._token === token && state.operations.indexOf(op) !== -1; }
    var t1 = reduceMotion ? 180 : 460;
    var t2 = reduceMotion ? 400 : 950;
    var t3 = reduceMotion ? 650 : 1700;

    window.setTimeout(function () {
      if (!alive()) return;
      var replicated = stageByKey(op, 'replicated');
      if (replicated) { replicated.state = 'done'; replicated.detail = 'Команда доставлена на Entry A и доступные реплики'; replicated.time = clock(); }
      if (!state.ownerAvailable) {
        op.status = 'pending';
        op.resultTitle = 'Ожидает Owner';
        op.resultText = 'Owner Entry A недоступен. Операция принята локально и ожидает подтверждения; повтор с тем же ID не создаёт вторую операцию.';
        var applying = stageByKey(op, 'applying');
        if (applying) { applying.state = 'pending'; applying.detail = 'Owner Entry A недоступен · ожидает подтверждения'; }
        state.operation = op;
        updateOperationViews(op, { focusResult: true });
        announce('Операция ' + op.id + ' ожидает Owner');
        return;
      }
      op.status = 'replicated';
      updateOperationViews(op, false);
    }, t1);

    window.setTimeout(function () {
      if (!alive() || op.status === 'pending') return;
      var applying = stageByKey(op, 'applying');
      if (applying) { applying.state = 'active'; applying.detail = 'Gate применяет Exit C на Entry A'; applying.time = clock(); }
      op.status = 'applying';
      updateOperationViews(op, false);
    }, t2);

    window.setTimeout(function () {
      if (!alive() || op.status === 'pending') return;
      var applying = stageByKey(op, 'applying');
      var applied = stageByKey(op, 'applied');
      if (op.demoConflict) {
        if (applying) { applying.state = 'error'; applying.detail = 'Конфликт expected version: ожидалась v18, у Owner v19'; applying.time = clock(); }
        op.status = 'conflict';
        op.resultTitle = 'Конфликт версии';
        op.resultText = 'Ожидалась версия v18, у Owner уже v19. Операция не применена; обновите данные и повторите с актуальной версией.';
        updateOperationViews(op, { focusResult: true });
        announce('Конфликт версии. Операция не применена');
        toast('Конфликт версии: операция не применена');
        return;
      }
      if (applying) { applying.state = 'done'; applying.detail = 'Gate применил Exit C и подтвердил состояние'; applying.time = clock(); }
      if (applied) { applied.state = 'done'; applied.detail = 'Owner Entry A подтвердил версию v18 · активен Exit C'; applied.time = clock(); }
      op.status = 'applied';
      op.resultTitle = 'Exit переключён';
      op.resultText = 'Entry A → Exit B → Exit C. Профиль Entry не изменился; Exit B остаётся недоступен.';
      state.operation = op;
      resolveExitB();
      updateOperationViews(op, { focusResult: true });
      announce('Операция ' + op.id + ' применена. Exit переключён на Exit C. Профиль Entry не изменился');
      toast('Exit переключён · Entry A → Exit C');
    }, t3);
  }
  function resumePendingOperation() {
    var op = state.operation;
    if (!op || op.status !== 'pending' || op._cancelled) return;
    op._token = op.id + ':resume:' + (++state.opSeq);
    op.status = 'replicated';
    op.resultTitle = '';
    op.resultText = '';
    var applying = stageByKey(op, 'applying');
    if (applying) { applying.state = 'pending'; applying.detail = 'Owner снова доступен · ожидает применения'; }
    updateOperationViews(op, false);
    var token = op._token;
    window.setTimeout(function () {
      if (op._cancelled || op._token !== token || state.operations.indexOf(op) === -1) return;
      var applyingNow = stageByKey(op, 'applying');
      if (applyingNow) { applyingNow.state = 'active'; applyingNow.detail = 'Gate применяет Exit C на Entry A'; applyingNow.time = clock(); }
      op.status = 'applying';
      updateOperationViews(op, false);
    }, reduceMotion ? 160 : 420);
    window.setTimeout(function () {
      if (op._cancelled || op._token !== token || state.operations.indexOf(op) === -1) return;
      if (op.demoConflict) {
        var applyingErr = stageByKey(op, 'applying');
        if (applyingErr) { applyingErr.state = 'error'; applyingErr.detail = 'Конфликт expected version: ожидалась v18, у Owner v19'; }
        op.status = 'conflict';
        op.resultTitle = 'Конфликт версии';
        op.resultText = 'Ожидалась версия v18, у Owner уже v19. Операция не применена.';
        updateOperationViews(op, { focusResult: true });
        announce('Конфликт версии. Операция не применена');
        return;
      }
      var appDone = stageByKey(op, 'applying');
      var appliedDone = stageByKey(op, 'applied');
      if (appDone) { appDone.state = 'done'; appDone.detail = 'Gate применил Exit C и подтвердил состояние'; appDone.time = clock(); }
      if (appliedDone) { appliedDone.state = 'done'; appliedDone.detail = 'Owner Entry A подтвердил версию v18 · активен Exit C'; appliedDone.time = clock(); }
      op.status = 'applied';
      op.resultTitle = 'Exit переключён';
      op.resultText = 'Entry A → Exit B → Exit C. Профиль Entry не изменился; Exit B остаётся недоступен.';
      state.operation = op;
      resolveExitB();
      updateOperationViews(op, { focusResult: true });
      announce('Операция ' + op.id + ' применена. Exit переключён на Exit C');
      toast('Exit переключён · Entry A → Exit C');
    }, reduceMotion ? 520 : 1300);
  }
  function resolveExitB() {
    if (state.resolvedExit) return;
    state.resolvedExit = true;
    var issue = getIssue('exit-b');
    if (!issue) return;
    issue.zone = 'healthy';
    issue.title = 'Entry A → Exit C · активен';
    issue.sub = 'Обход Exit B · AmneziaWG · 14 профилей';
    issue.badge = 'Работает';
    issue.variant = 'success';
    issue.source = 'Подтверждено Owner · Entry A';
    issue.time = clock();
    issue.services = 'Entry A → Exit C · 14 профилей';
    issue.owner = 'Entry A';
    issue.summary = 'Exit B остаётся недоступен. Каскад работает через резервный Exit C; профиль Entry не изменился. Автоматический возврат на Exit B не выполняется.';
    issue.action = 'none';
    issue.checks = [
      { source: 'Entry A → Exit C', check: 'AmneziaWG handshake', proto: 'AWG · 51820/UDP', result: 'ok', resultText: 'Успешно', detail: 'Подтверждено после переключения' },
      { source: 'Gate · Entry A', check: 'Активный Exit', proto: 'AmneziaWG · path', result: 'ok', resultText: 'Успешно', detail: 'Exit C активен' },
      { source: 'Exit B', check: 'Локальный probe', proto: '—', result: 'unknown', resultText: 'Нет данных', detail: 'Узел остаётся недоступен' }
    ];
  }
  function startExitSwitch(trigger) {
    if (!canCritical()) {
      toast(criticalReason() || 'Критическое действие недоступно');
      return;
    }
    if (state.operation && ACTIVE_OP.indexOf(state.operation.status) !== -1) {
      toast('Операция ' + state.operation.id + ' ещё выполняется');
      return;
    }
    if (state.resolvedExit) {
      toast('Каскад уже работает через Exit C');
      return;
    }
    var current = state.operation;
    var triggerUsed = trigger || document.activeElement;
    openConfirm({
      eyebrow: 'Мониторинг / Критическое действие',
      title: 'Переключить Exit каскада?',
      text: 'Новый Exit будет применён на Entry A. Профиль Entry не изменится, но активные TCP-сессии могут прерваться, а выходной IP — измениться.',
      target: 'Entry A → Exit B → Exit C · 14 профилей',
      impact: [
        'Активный Exit B будет заменён на резервный Exit C',
        'Профиль Entry и выданные пользователям конфигурации не меняются',
        'Активные TCP-сессии могут прерваться; выходной IP изменится',
        'Автоматический возврат на Exit B после восстановления не выполняется',
        'Операция будет применена только после подтверждения Owner Entry A'
      ],
      confirmLabel: 'Переключить Exit',
      onConfirm: function () {
        if (!canCritical()) { toast(criticalReason() || 'Критическое действие недоступно'); return; }
        var op = newExitOperation();
        if (state.demoConflict) { op.demoConflict = true; state.demoConflict = false; }
        state.operations.unshift(op);
        state.operation = op;
        state.selectedOperation = op.id;
        state.exitOpId = op.id;
        renderOperations(); renderChrome(); renderInspector();
        renderSettings();
        toast('Операция ' + op.id + ' принята локально');
        announce('Операция ' + op.id + ' принята локально. Ожидает подтверждения Owner');
        scheduleOperation(op);
      }
    }, triggerUsed);
  }

  /* ---------- Pages: billing ---------- */
  function renderBilling() {
    var root = qs('[data-dt-topups]');
    if (!root) return;
    var pending = state.topups.filter(function (t) { return t.status === 'pending'; });
    var total = qs('[data-dt-topup-total]');
    if (total) total.textContent = pending.length + ' ' + plural(pending.length, ['заявка', 'заявки', 'заявок']);
    root.innerHTML = state.topups.map(function (item) {
      if (item.status === 'pending') {
        return '<article class="dt-request" data-dt-topup="' + esc(item.id) + '">' +
          '<div class="dt-request__user"><span class="av-avatar" aria-hidden="true">' + esc(item.initial) + '</span>' +
          '<div><div class="dt-request__name">' + esc(item.user) + '</div><div class="dt-request__meta">Пополнение на <span class="dt-amount">' + item.amount + ' ₮</span> · ' + esc(item.time) + '</div></div></div>' +
          '<div class="dt-request__actions">' +
          '<button class="av-btn av-btn--secondary av-btn--sm" type="button" data-dt-topup-reject="' + esc(item.id) + '">Отклонить</button>' +
          '<button class="av-btn av-btn--primary av-btn--sm" type="button" data-dt-topup-approve="' + esc(item.id) + '">Подтвердить</button>' +
          '</div></article>';
      }
      var badge = item.status === 'approved'
        ? '<span class="av-badge av-badge--success"><span class="av-badge__dot" aria-hidden="true"></span>Подтверждено</span>'
        : '<span class="av-badge av-badge--neutral">Отклонено</span>';
      var reason = item.status === 'rejected' && item.reason ? ' · Причина: ' + esc(item.reason) : '';
      return '<article class="dt-request is-processed"><div class="dt-request__user"><span class="av-avatar" aria-hidden="true">' + esc(item.initial) + '</span>' +
        '<div><div class="dt-request__name">' + esc(item.user) + '</div><div class="dt-request__meta">' + esc(item.time) + ' · <span class="dt-amount">' + item.amount + ' ₮</span>' + reason + '</div></div></div>' +
        '<div class="dt-request__status">' + badge + '</div></article>';
    }).join('');
  }
  function getTopup(id) { return state.topups.filter(function (t) { return t.id === id; })[0] || null; }
  function approveTopup(id, trigger) {
    var item = getTopup(id);
    if (!item || item.status !== 'pending') return;
    openConfirm({
      eyebrow: 'Биллинг / Пополнение',
      title: 'Подтвердить пополнение?',
      text: 'Сумма будет зачислена на виртуальный баланс пользователя после ручной проверки.',
      target: item.user + ' · ' + item.amount + ' ₮ · ' + item.time,
      impact: ['Баланс увеличится на ' + item.amount + ' ₮', 'Пользователь увидит подтверждение в личном кабинете и TMA'],
      confirmLabel: 'Подтвердить пополнение',
      onConfirm: function () {
        item.status = 'approved';
        renderBilling(); renderChrome();
        toast('Пополнение ' + item.user + ' на ' + item.amount + ' ₮ подтверждено');
        announce('Пополнение ' + item.user + ' на ' + item.amount + ' траффика подтверждено');
      }
    }, trigger);
  }
  function rejectTopup(id, trigger) {
    var item = getTopup(id);
    if (!item || item.status !== 'pending') return;
    openConfirm({
      eyebrow: 'Биллинг / Пополнение',
      title: 'Отклонить пополнение?',
      text: 'Сумма не будет зачислена. Причина необязательна, но поможет пользователю при следующей попытке.',
      target: item.user + ' · ' + item.amount + ' ₮ · ' + item.time,
      extraHtml: '<div class="dt-modal__field"><label for="dt-topup-reason">Причина отклонения (необязательно)</label><textarea class="av-textarea" id="dt-topup-reason" rows="3" placeholder="Например, перевод не найден"></textarea></div>',
      variant: 'danger',
      confirmLabel: 'Отклонить пополнение',
      read: function (modal) { var field = qs('#dt-topup-reason', modal); return field ? field.value.trim() : ''; },
      onConfirm: function (reason) {
        item.status = 'rejected'; item.reason = reason || '';
        renderBilling(); renderChrome();
        toast('Пополнение ' + item.user + ' отклонено');
        announce('Пополнение ' + item.user + ' отклонено');
      }
    }, trigger);
  }

  /* ---------- Node / FR-12 logic ---------- */
  function renderNodeMenu() {
    if (!nodeMenu) return;
    var auto = nodeMenu.querySelector('[data-dt-node-auto]');
    if (auto) {
      auto.setAttribute('aria-pressed', String(!state.pinned));
      var check = qs('[data-dt-auto-check]', auto);
      if (check) check.textContent = state.pinned ? '' : '✓';
    }
    var options = qs('[data-dt-node-options]', nodeMenu);
    if (!options) return;
    options.innerHTML = Object.keys(state.nodes).map(function (id) {
      var node = state.nodes[id];
      var selected = state.node === id;
      return '<button class="dt-option" type="button" data-dt-node-pick="' + esc(id) + '" aria-pressed="' + String(selected) + '"' + (node.online ? '' : ' disabled') + '>' +
        '<span class="dt-option__check" aria-hidden="true">' + (selected ? '✓' : '') + '</span>' +
        '<span class="dt-option__body"><span class="dt-option__title">' + esc(node.label + ' · ' + node.hostName) + '</span>' +
        '<span class="dt-option__meta">' + esc(node.online ? node.rtt + ' мс · ' + node.role : 'не отвечает') + '</span></span>' +
        (state.pinned === id ? '<span class="dt-option__side">закреплён</span>' : '') +
        '</button>';
    }).join('');
  }
  function recordSwitch(fromId, toId, mode) {
    state.switchLog.unshift({ from: fromId, to: toId, mode: mode, time: clock() });
    if (state.switchLog.length > 8) state.switchLog.length = 8;
  }
  function reconnectCurrent() {
    state.connection = 'connected';
    state.switchTarget = null;
    state.lastSync = clock();
    state.notice = null;
    renderAll();
  }
  function attemptAutoFailover(fromId, backup) {
    if (!backup) return false;
    var seq = ++state.connSeq;
    state.connection = 'switching';
    state.switchTarget = backup.id;
    state.notice = null;
    renderAll();
    announce('Связь с ' + state.nodes[fromId].label + ' потеряна. Переключение на ' + backup.label);
    window.setTimeout(function () {
      if (seq !== state.connSeq) return;
      if (!state.nodes[backup.id].online) {
        state.connection = 'offline';
        state.switchTarget = null;
        renderAll();
        return;
      }
      state.node = backup.id;
      state.connection = 'connected';
      state.switchTarget = null;
      state.lastSync = clock();
      state.notice = { type: 'success', from: fromId, to: backup.id, mode: 'auto' };
      recordSwitch(fromId, backup.id, 'auto');
      renderAll();
      announce('Автоматическое переключение выполнено: API · ' + backup.label + '. VPN-подключения и маршруты Entry → Exit не изменились.');
    }, reduceMotion ? 150 : 720);
    return true;
  }
  function failNode(id) {
    var node = state.nodes[id];
    if (!node || !node.online) return;
    node.online = false;
    if (state.node !== id) {
      renderAll();
      toast(node.label + ' недоступен');
      return;
    }
    state.connSeq += 1;
    state.switchTarget = null;
    state.notice = null;
    state.operation = state.operation;
    var backup = bestOnlineNode(id);
    if (state.pinned === id) {
      state.connection = 'lost';
      renderAll();
      announce('Связь с закреплённым ' + node.label + ' потеряна. Автоматическое переключение не выполняется.');
      return;
    }
    if (state.failoverMode === 'auto' && backup) {
      attemptAutoFailover(id, backup);
      return;
    }
    state.connection = backup ? 'lost' : 'offline';
    renderAll();
    announce(backup ? 'Соединение с API-узлом потеряно. Предложено переключение на ' + backup.label : 'Нет связи с API-узлами');
  }
  function failAllNodes() {
    state.connSeq += 1;
    Object.keys(state.nodes).forEach(function (id) { state.nodes[id].online = false; });
    state.connection = 'offline';
    state.switchTarget = null;
    state.notice = null;
    renderAll();
    announce('Нет связи с API-узлами. Показаны сохранённые данные, они могут быть устаревшими.');
  }
  function restoreNode(id) {
    var node = state.nodes[id];
    if (!node) return;
    node.online = true;
    if (state.connection === 'connected' && state.nodes[state.node].online) {
      renderAll();
      toast(node.label + ' снова доступен');
      return;
    }
    if (state.node === id) {
      state.connSeq += 1;
      state.connection = 'connected';
      state.switchTarget = null;
      state.lastSync = clock();
      state.notice = null;
      renderAll();
      toast('Связь с ' + node.label + ' восстановлена');
      announce('Связь с ' + node.label + ' восстановлена');
      return;
    }
    var backup = bestOnlineNode(state.node);
    if (backup && !state.pinned && state.failoverMode === 'auto') {
      attemptAutoFailover(state.node, backup);
      return;
    }
    if (backup) {
      state.connection = 'lost';
      state.switchTarget = null;
    }
    renderAll();
  }
  function restoreAllNodes() {
    Object.keys(state.nodes).forEach(function (id) { state.nodes[id].online = true; });
    if (state.connection !== 'connected' || !state.nodes[state.node].online) {
      state.connSeq += 1;
      state.connection = 'connected';
      state.switchTarget = null;
      state.lastSync = clock();
      state.notice = null;
      renderAll();
      toast('Связь с API восстановлена');
      announce('Связь с API восстановлена');
      return;
    }
    renderAll();
    toast('Все API-узлы доступны');
  }
  function manualSwitchNode(id, opts) {
    var node = state.nodes[id];
    if (!node || !node.online) { toast('Узел недоступен'); return; }
    var fromId = opts && opts.from ? opts.from : state.node;
    if (fromId === id && state.connection === 'connected' && (opts && opts.pin)) {
      state.pinned = id;
      closePopovers();
      renderAll();
      toast('Выбран ' + node.label + ' · закреплён');
      return;
    }
    state.connSeq += 1;
    state.node = id;
    state.connection = 'connected';
    state.switchTarget = null;
    state.lastSync = clock();
    if (opts && opts.pin) state.pinned = id;
    state.notice = null;
    if (fromId && fromId !== id) recordSwitch(fromId, id, opts && opts.mode ? opts.mode : 'manual');
    closePopovers();
    renderAll();
    var message = 'Выбран API · ' + node.label + (state.pinned === id ? ' · закреплён' : '');
    toast(message);
    announce(message + '. VPN-подключения и маршруты Entry → Exit не изменились.');
  }
  function chooseAutoNode() {
    var backup = bestOnlineNode(null);
    if (!backup) { toast('Нет доступных API-узлов'); closePopovers(); return; }
    state.pinned = null;
    var from = state.node;
    state.connSeq += 1;
    state.node = backup.id;
    state.connection = 'connected';
    state.switchTarget = null;
    state.lastSync = clock();
    state.notice = null;
    if (from !== backup.id) recordSwitch(from, backup.id, 'manual');
    closePopovers();
    renderAll();
    toast('Автовыбор: ' + backup.label + ' · минимальный RTT');
    announce('Автовыбор API-узла: ' + backup.label);
  }
  function unpinNode() {
    state.pinned = null;
    renderAll();
    toast('Закрепление снято');
    announce('Ручной выбор больше не закреплён');
  }
  function returnToNode(fromId) {
    var from = state.nodes[fromId];
    if (!from || !from.online) return;
    var prev = state.node;
    manualSwitchNode(fromId, { pin: true, from: prev, mode: 'manual' });
  }
  function requestBannerSwitch(backupId, trigger) {
    var backup = state.nodes[backupId];
    if (!backup || !backup.online) { toast('Резервный узел недоступен'); return; }
    var from = currentNode();
    openConfirm({
      eyebrow: 'Связь с API / Переключение',
      title: 'Переключить API-узел?',
      text: from.label + ' не отвечает. Переключиться на ' + backup.label + '? VPN-подключения и маршруты Entry → Exit не изменятся.',
      target: 'API · ' + from.label + ' → ' + backup.label,
      impact: [
        'VPN-подключения и маршрут Entry → Exit остаются без изменений',
        'Незавершённые операции проверяются по стабильному ID и не создаются повторно',
        'Если сессия недействительна, потребуется повторная аутентификация'
      ],
      confirmLabel: 'Переключить на ' + backup.label,
      onConfirm: function () {
        var fromId = from.id;
        var targetId = backup.id;
        var wasPinned = state.pinned === fromId;
        state.connSeq += 1;
        state.node = targetId;
        state.pinned = wasPinned ? targetId : state.pinned;
        state.connection = 'connected';
        state.switchTarget = null;
        state.lastSync = clock();
        state.notice = { type: 'success', from: fromId, to: targetId, mode: 'confirm' };
        recordSwitch(fromId, targetId, 'confirm');
        renderAll();
        announce('Переключение подтверждено: API · ' + backup.label + '. VPN-подключения и маршруты Entry → Exit не изменились.');
        toast('API · ' + backup.label + ' · связь восстановлена');
      }
    }, trigger);
  }
  function retryConnection() {
    if (state.connection === 'connected' && state.nodes[state.node].online) {
      refreshCurrentView();
      return;
    }
    var current = currentNode();
    if (current.online) {
      reconnectCurrent();
      toast('Связь с ' + current.label + ' восстановлена');
      return;
    }
    var backup = bestOnlineNode(current.id);
    if (!backup) {
      toast('Ни один API-узел не отвечает');
      announce('Проверка не удалась: ни один API-узел не отвечает');
      return;
    }
    if (state.failoverMode === 'auto' && !state.pinned) {
      attemptAutoFailover(current.id, backup);
      return;
    }
    toast(current.label + ' по-прежнему не отвечает');
    announce(current.label + ' по-прежнему не отвечает. Доступен ' + backup.label);
  }
  function renderSettings() {
    qsa('[data-dt-failover-radio]').forEach(function (radio) {
      radio.checked = radio.value === state.failoverMode;
      var card = radio.closest('.dt-radio-card');
      if (card) card.classList.toggle('is-checked', radio.checked);
    });
    var pinNote = qs('[data-dt-pin-note]');
    if (pinNote) pinNote.textContent = state.pinned
      ? 'Ручной выбор: ' + state.nodes[state.pinned].label + ' закреплён. Автоматическое переключение не уводит с закреплённого узла.'
      : 'Ручной выбор не закреплён — узел может меняться по правилам режима.';
    var unpin = qs('[data-dt-unpin]');
    if (unpin) unpin.hidden = !state.pinned;

    var badge = qs('[data-dt-settings-conn-badge]');
    var badgeText = qs('[data-dt-settings-conn-text]');
    if (badge && badgeText) {
      var variant = 'success';
      var text = 'Связь стабильна';
      if (state.connection === 'switching') { variant = 'warning'; text = 'Переключение…'; }
      else if (state.connection === 'lost') { variant = 'warning'; text = 'Связь потеряна'; }
      else if (state.connection === 'offline') { variant = 'danger'; text = 'Нет связи с API'; }
      else if (!currentNode().online) { variant = 'danger'; text = 'Узел не отвечает'; }
      badge.className = 'av-badge av-badge--' + variant;
      badge.innerHTML = '<span class="av-badge__dot" aria-hidden="true"></span><span data-dt-settings-conn-text>' + esc(text) + '</span>';
    }

    var logRoot = qs('[data-dt-switch-log]');
    if (logRoot) {
      if (!state.switchLog.length) {
        logRoot.innerHTML = '<li><span>Пока переключений не было.</span></li>';
      } else {
        logRoot.innerHTML = state.switchLog.map(function (item) {
          var modeLabel = item.mode === 'auto' ? 'автоматически' : item.mode === 'confirm' ? 'с подтверждением' : 'вручную';
          return '<li><span>' + esc(state.nodes[item.from].label + ' → ' + state.nodes[item.to].label + ' · ' + modeLabel) + '</span><time>' + esc(item.time) + '</time></li>';
        }).join('');
      }
    }

    var trustBadge = qs('[data-dt-trust-badge]');
    if (trustBadge) {
      trustBadge.className = 'av-badge av-badge--' + (state.trustFresh ? 'success' : 'warning');
      trustBadge.innerHTML = '<span class="av-badge__dot" aria-hidden="true"></span>' + (state.trustFresh ? 'Доверие актуально' : 'Доверие устарело');
    }

    var demoState = qs('[data-dt-demo-state]');
    if (demoState) {
      var nodeState = ['a', 'b', 'c'].map(function (id) { return state.nodes[id].label + ': ' + (state.nodes[id].online ? 'доступен' : 'недоступен'); }).join(' · ');
      var extra = [];
      extra.push(state.ownerAvailable ? 'Owner доступен' : 'Owner недоступен');
      extra.push(state.trustFresh ? 'доверие актуально' : 'доверие устарело');
      if (state.demoConflict) extra.push('следующая операция: конфликт');
      demoState.textContent = nodeState + ' · ' + extra.join(' · ');
    }
    var ownerBtn = qs('[data-dt-demo="toggle-owner"]');
    if (ownerBtn) {
      ownerBtn.setAttribute('aria-pressed', String(!state.ownerAvailable));
      ownerBtn.textContent = state.ownerAvailable ? 'Симулировать: Owner недоступен' : 'Вернуть Owner';
    }
    var conflictBtn = qs('[data-dt-demo="toggle-conflict"]');
    if (conflictBtn) {
      conflictBtn.setAttribute('aria-pressed', String(state.demoConflict));
      conflictBtn.classList.toggle('av-btn--primary', state.demoConflict);
      conflictBtn.classList.toggle('av-btn--secondary', !state.demoConflict);
    }
    var trustBtn = qs('[data-dt-demo="toggle-trust"]');
    if (trustBtn) {
      trustBtn.setAttribute('aria-pressed', String(!state.trustFresh));
      trustBtn.textContent = state.trustFresh ? 'Устаревшее доверие' : 'Вернуть актуальное доверие';
      trustBtn.classList.toggle('av-btn--primary', !state.trustFresh);
      trustBtn.classList.toggle('av-btn--secondary', state.trustFresh);
    }
  }

  /* ---------- Demo actions ---------- */
  function handleDemo(action) {
    if (action === 'fail-node-a') { failNode('a'); }
    else if (action === 'restore-node-a') { restoreNode('a'); }
    else if (action === 'fail-all') { failAllNodes(); }
    else if (action === 'restore-all') { restoreAllNodes(); }
    else if (action === 'toggle-owner') {
      state.ownerAvailable = !state.ownerAvailable;
      renderAll();
      if (state.ownerAvailable) {
        toast('Owner снова доступен');
        announce('Owner Entry A снова доступен');
        resumePendingOperation();
      } else {
        toast('Owner недоступен · следующая критическая операция будет ждать Owner');
        announce('Owner Entry A недоступен');
      }
    } else if (action === 'toggle-conflict') {
      state.demoConflict = !state.demoConflict;
      renderSettings();
      toast(state.demoConflict ? 'Следующая операция завершится конфликтом версии' : 'Конфликт версии отключён');
    } else if (action === 'toggle-trust') {
      state.trustFresh = !state.trustFresh;
      renderAll();
      toast(state.trustFresh ? 'Доверие актуально' : 'Доверие устарело · критические действия ограничены');
      announce(state.trustFresh ? 'Доверие актуально' : 'Доверие устарело. Критические действия недоступны.');
    } else if (action === 'reset') {
      resetDemo();
    }
  }
  function resetDemo() {
    state.connSeq += 1;
    state.operations.forEach(function (op) { op._cancelled = true; });
    if (state.gTimer) window.clearTimeout(state.gTimer);
    var keepView = state.view;
    var keepCollapsed = state.sidebarCollapsed;
    state = createState();
    state.view = keepView;
    state.sidebarCollapsed = keepCollapsed;
    app.classList.remove('is-inspector-open', 'is-nav-open');
    renderAll();
    route(keepView, { focus: false });
    toast('Демо-сценарии сброшены');
    announce('Демо-сценарии сброшены');
  }

  /* ---------- Full render ---------- */
  function renderAll() {
    renderChrome();
    renderIssues();
    renderInspector();
    renderRequests();
    renderUsers();
    renderKeys();
    renderMatrix();
    renderNodes();
    renderCascades();
    renderOperations();
    renderBilling();
    renderSettings();
    renderNodeMenu();
    renderBanners();
    updateCriticalUI();
  }

  /* ---------- Refresh / check all ---------- */
  function refreshCurrentView() {
    if (state.connection !== 'connected' || !state.nodes[state.node].online) {
      toast('Нет подтверждённой связи с API — обновление недоступно');
      announce('Нет подтверждённой связи с API. Показаны сохранённые данные.');
      return;
    }
    state.lastSync = clock();
    renderChrome();
    renderSettings();
    toast('Данные обновлены · ' + state.lastSync);
    announce('Данные обновлены. Синхронизация ' + state.lastSync);
  }
  function checkAll(button) {
    if (state.connection !== 'connected' || !state.nodes[state.node].online) {
      refreshCurrentView();
      return;
    }
    var label = button ? qs('[data-dt-check-all-label]', button) : null;
    if (button) button.disabled = true;
    if (label) label.textContent = 'Проверяем…';
    window.setTimeout(function () {
      state.lastSync = clock();
      if (button) button.disabled = false;
      if (label) label.textContent = 'Проверить все';
      renderChrome(); renderSettings();
      var critical = state.issues.filter(function (i) { return i.zone === 'critical'; }).length;
      var warning = state.issues.filter(function (i) { return i.zone === 'warning'; }).length;
      var text = critical || warning
        ? 'Проверка завершена: ' + critical + ' ' + plural(critical, ['авария', 'аварии', 'аварий']) + ', ' + warning + ' ' + plural(warning, ['предупреждение', 'предупреждения', 'предупреждений'])
        : 'Проверка завершена: проблем не найдено';
      toast(text + ' · ' + state.lastSync);
      announce(text);
    }, reduceMotion ? 120 : 650);
  }

  /* ---------- Routing ---------- */
  function route(view, opts) {
    if (!VIEW_TITLES[view]) view = 'monitoring';
    var previous = state.view;
    state.view = view;
    qsa('[data-dt-view]').forEach(function (section) {
      section.hidden = section.dataset.dtView !== view;
    });
    qsa('[data-dt-nav]').forEach(function (link) {
      if (link.classList.contains('dt-nav__item')) {
        if (link.dataset.dtNav === view) link.setAttribute('aria-current', 'page');
        else link.removeAttribute('aria-current');
      }
    });
    document.title = VIEW_TITLES[view] + ' — Desktop Admin Avari Keys v2.0';
    app.classList.remove('is-nav-open');
    var sidebarBackdrop = qs('[data-dt-sidebar-backdrop]');
    if (sidebarBackdrop) sidebarBackdrop.hidden = true;
    var menuBtn = qs('[data-dt-mobile-nav]');
    if (menuBtn) menuBtn.setAttribute('aria-expanded', 'false');
    if (view !== 'monitoring') app.classList.remove('is-inspector-open');
    closePopovers();
    var content = qs('#dt-content');
    if (content) content.scrollTop = 0;
    renderChrome();
    renderNodes();
    if (view === 'operations') renderOperations();
    if (view === 'settings') renderSettings();
    if (view === 'cascades') updateCriticalUI();
    if (!opts || opts.focus !== false) {
      var activeSection = qs('[data-dt-view="' + view + '"]');
      var heading = activeSection ? activeSection.querySelector('h1') : null;
      if (heading) focusNode(heading, true);
    }
    if (opts && opts.announce !== false && previous !== view) announce('Открыт раздел: ' + VIEW_TITLES[view]);
  }
  function navigate(view) {
    var hash = '#' + view;
    if (location.hash !== hash) location.hash = hash;
    else route(view, { focus: true });
  }
  window.addEventListener('hashchange', function () {
    route(location.hash.replace(/^#/, ''), { focus: true });
  });

  /* ---------- Sidebar ---------- */
  function toggleSidebar() {
    if (window.innerWidth < 1024) {
      state.navOpen = !state.navOpen;
      app.classList.toggle('is-nav-open', state.navOpen);
      var backdrop = qs('[data-dt-sidebar-backdrop]');
      if (backdrop) backdrop.hidden = !state.navOpen;
      var menuBtn = qs('[data-dt-mobile-nav]');
      if (menuBtn) {
        menuBtn.setAttribute('aria-expanded', String(state.navOpen));
        menuBtn.setAttribute('aria-label', state.navOpen ? 'Закрыть меню' : 'Открыть меню');
      }
      return;
    }
    state.sidebarCollapsed = !state.sidebarCollapsed;
    app.classList.toggle('is-collapsed', state.sidebarCollapsed);
    var collapse = qs('[data-dt-collapse]');
    if (collapse) {
      collapse.setAttribute('aria-expanded', String(!state.sidebarCollapsed));
      collapse.setAttribute('aria-label', state.sidebarCollapsed ? 'Развернуть боковую панель' : 'Свернуть боковую панель');
      collapse.title = (state.sidebarCollapsed ? 'Развернуть панель' : 'Свернуть панель') + ' (⌘B)';
    }
  }

  /* ---------- Command palette ---------- */
  function buildCommands() {
    var commands = Object.keys(VIEW_TITLES).map(function (view) {
      var hints = { monitoring: 'G M', requests: 'G Z', users: 'G U', roles: 'G R', keys: 'G K', nodes: 'G N', cascades: 'G C', operations: 'G O', billing: 'G B', settings: 'G S' };
      return { group: 'Переход', title: VIEW_TITLES[view], hint: hints[view] || '', keywords: view + ' раздел ' + VIEW_TITLES[view], icon: view === 'monitoring' ? ICON.monitor : view === 'requests' ? ICON.inbox : view === 'users' ? ICON.users : view === 'roles' ? ICON.roles : view === 'keys' ? ICON.key : view === 'nodes' ? ICON.nodes : view === 'cascades' ? ICON.cascades : view === 'operations' ? ICON.operations : view === 'billing' ? ICON.billing : ICON.settings, run: function () { navigate(view); } };
    });
    commands.push({ group: 'Действия', title: 'Обновить данные текущего раздела', hint: 'R', keywords: 'обновить refresh синхронизация', icon: ICON.refresh, run: refreshCurrentView });
    commands.push({ group: 'Действия', title: 'Свернуть или развернуть боковую панель', hint: modLabel + ' B', keywords: 'панель сайдбар свернуть развернуть', icon: ICON.settings, run: toggleSidebar });
    commands.push({ group: 'Действия', title: 'Справка по горячим клавишам', hint: '?', keywords: 'клавиши горячие справка помощь', icon: ICON.shield, run: function () { openHotkeys(); } });
    commands.push({ group: 'Настройки', title: 'Настройки связи с API и FR-12', hint: '', keywords: 'api связь failover переключение узел настройки', icon: ICON.settings, run: function () { navigate('settings'); } });
    state.issues.forEach(function (issue) {
      commands.push({ group: 'Объекты мониторинга', title: issue.title, hint: 'Мониторинг', keywords: 'проблема объект ' + issue.title + ' ' + issue.sub + ' ' + issue.zone, icon: ICON.monitor, run: function () { navigate('monitoring'); state.selectedIssue = issue.id; renderIssues(); renderInspector(); if (window.innerWidth < 1440) app.classList.add('is-inspector-open'); updateCriticalUI(); } });
    });
    return commands;
  }
  function paletteItemId(index) { return 'dt-palette-item-' + index; }
  function renderPalette(query) {
    var listRoot = qs('#dt-palette-list');
    var input = qs('#dt-palette-input');
    if (!listRoot) return;
    var all = buildCommands();
    var q = (query || '').trim().toLowerCase();
    var items = all.filter(function (item) {
      if (!q) return true;
      return (item.title + ' ' + item.keywords + ' ' + item.group).toLowerCase().indexOf(q) !== -1;
    });
    state.paletteItems = items;
    if (state.paletteIndex >= items.length) state.paletteIndex = 0;
    if (!items.length) {
      listRoot.innerHTML = '<div class="dt-palette__empty">Ничего не найдено. Проверьте запрос или закройте палитру клавишей Esc.</div>';
      if (input) input.removeAttribute('aria-activedescendant');
      return;
    }
    var html = '';
    var currentGroup = null;
    var firstId = '';
    items.forEach(function (item, index) {
      if (item.group !== currentGroup) {
        currentGroup = item.group;
        html += '<div class="dt-palette__group" role="presentation">' + esc(currentGroup) + '</div>';
      }
      var id = paletteItemId(index);
      if (!firstId) firstId = id;
      html += '<button class="dt-palette__option' + (index === state.paletteIndex ? ' is-active' : '') + '" type="button" role="option" id="' + id + '" aria-selected="' + String(index === state.paletteIndex) + '" data-dt-palette-index="' + index + '">' +
        (item.icon || '') + '<span class="dt-palette__option-title">' + esc(item.title) + '</span>' +
        (item.hint ? '<span class="dt-palette__option-hint">' + esc(item.hint) + '</span>' : '') + '</button>';
    });
    listRoot.innerHTML = html;
    var activeId = paletteItemId(state.paletteIndex);
    if (input) input.setAttribute('aria-activedescendant', activeId);
    var active = qs('#' + activeId, listRoot);
    if (active && active.scrollIntoView) active.scrollIntoView({ block: 'nearest' });
  }
  function openPalette() {
    if (state.currentModal) return;
    closePopovers();
    state.paletteOpen = true;
    state.paletteIndex = 0;
    state.modalLastFocus = document.activeElement;
    var layer = qs('#dt-palette');
    var input = qs('#dt-palette-input');
    if (layer) layer.hidden = false;
    if (input) {
      input.value = '';
      renderPalette('');
      window.setTimeout(function () { focusNode(input, false); }, 20);
    }
  }
  function closePalette(restoreFocus) {
    if (!state.paletteOpen) return;
    state.paletteOpen = false;
    var layer = qs('#dt-palette');
    if (layer) layer.hidden = true;
    var input = qs('#dt-palette-input');
    if (input) input.setAttribute('aria-activedescendant', '');
    if (restoreFocus !== false && state.modalLastFocus && document.body.contains(state.modalLastFocus)) {
      focusNode(state.modalLastFocus, true);
    }
    state.modalLastFocus = null;
  }
  function runPaletteItem(index) {
    var item = state.paletteItems[index];
    if (!item) return;
    closePalette(false);
    item.run();
  }
  function handlePaletteKey(event) {
    if (!state.paletteOpen) return;
    var count = state.paletteItems.length;
    if (event.key === 'Escape') {
      event.preventDefault();
      closePalette(true);
      return;
    }
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      if (count) { state.paletteIndex = (state.paletteIndex + 1) % count; renderPalette(qs('#dt-palette-input') ? qs('#dt-palette-input').value : ''); }
      return;
    }
    if (event.key === 'ArrowUp') {
      event.preventDefault();
      if (count) { state.paletteIndex = (state.paletteIndex - 1 + count) % count; renderPalette(qs('#dt-palette-input') ? qs('#dt-palette-input').value : ''); }
      return;
    }
    if (event.key === 'Home') {
      event.preventDefault();
      state.paletteIndex = 0;
      renderPalette(qs('#dt-palette-input') ? qs('#dt-palette-input').value : '');
      return;
    }
    if (event.key === 'End') {
      event.preventDefault();
      state.paletteIndex = Math.max(0, count - 1);
      renderPalette(qs('#dt-palette-input') ? qs('#dt-palette-input').value : '');
      return;
    }
    if (event.key === 'Enter') {
      event.preventDefault();
      runPaletteItem(state.paletteIndex);
      return;
    }
    if (event.key === 'Tab') event.preventDefault();
  }

  /* ---------- Hotkeys help ---------- */
  function openHotkeys(trigger) {
    openModal('dt-hotkeys-modal', trigger || document.querySelector('[data-dt-hotkeys-open]'));
  }

  /* ---------- Global keyboard ---------- */
  function handleListMove(delta) {
    if (state.view === 'monitoring') {
      var ordered = orderedIssues();
      if (!ordered.length) return false;
      var index = -1;
      ordered.forEach(function (issue, i) { if (issue.id === state.selectedIssue) index = i; });
      if (index < 0) index = 0;
      var nextIndex = (index + delta + ordered.length) % ordered.length;
      var next = ordered[nextIndex];
      if (!next) return false;
      selectIssue(next.id, { focusInspector: false });
      var button = qs('[data-dt-issue="' + next.id + '"]');
      if (button) focusNode(button, true);
      return true;
    }
    if (state.view === 'operations') {
      var list = filteredOperations();
      if (!list.length) return false;
      var idx = -1;
      list.forEach(function (op, i) { if (op.id === state.selectedOperation) idx = i; });
      if (idx < 0) idx = 0;
      var nextOp = list[(idx + delta + list.length) % list.length];
      if (!nextOp) return false;
      selectOperation(nextOp.id, { focusDetail: false });
      var opButton = qs('[data-dt-op-select="' + nextOp.id + '"]');
      if (opButton) focusNode(opButton, true);
      return true;
    }
    if (state.view === 'requests') {
      var reqs = state.requests.filter(function (r) { return r.status === 'new'; });
      if (!reqs.length) return false;
      // Move focus between request action buttons by choosing the next request.
      var active = document.activeElement;
      var activeReq = active && active.closest ? active.closest('[data-dt-request]') : null;
      var reqIndex = -1;
      if (activeReq) {
        reqs.forEach(function (r, i) { if (r.id === activeReq.dataset.dtRequest) reqIndex = i; });
      }
      var nextReq = reqs[(reqIndex + delta + reqs.length) % reqs.length];
      if (!nextReq) return false;
      var requestArticle = qs('[data-dt-request="' + nextReq.id + '"]');
      var action = requestArticle ? requestArticle.querySelector('[data-dt-request-approve]') : null;
      if (action) focusNode(action, true);
      return true;
    }
    return false;
  }
  function focusViewSearch() {
    var activeView = qs('[data-dt-view]:not([hidden])');
    if (!activeView) return false;
    var search = activeView.querySelector('[data-dt-search]');
    if (!search) return false;
    focusNode(search, false);
    if (typeof search.select === 'function') search.select();
    return true;
  }
  document.addEventListener('keydown', function (event) {
    if (state.paletteOpen) { handlePaletteKey(event); return; }
    if (state.currentModal) { handleModalKey(event); return; }
    var target = event.target;
    var tag = target && target.tagName ? target.tagName.toLowerCase() : '';
    var editable = tag === 'input' || tag === 'textarea' || tag === 'select' || (target && target.isContentEditable);
    var mod = event.metaKey || event.ctrlKey;

    if (event.key === 'Escape') {
      var closed = false;
      if (state.gPending) { state.gPending = false; if (state.gTimer) window.clearTimeout(state.gTimer); closed = true; }
      if ((nodeMenu && !nodeMenu.hidden) || (profileMenu && !profileMenu.hidden)) { closePopovers(); closed = true; }
      if (app.classList.contains('is-inspector-open') && window.innerWidth < 1440) { closeInspector(); closed = true; }
      else if (state.navOpen) { toggleSidebar(); closed = true; }
      if (closed) event.preventDefault();
      return;
    }
    if (mod && !event.altKey && event.key.toLowerCase() === 'k') {
      event.preventDefault();
      if (state.paletteOpen) closePalette(true); else openPalette();
      return;
    }
    if (mod && !event.altKey && event.key.toLowerCase() === 'b') {
      event.preventDefault();
      toggleSidebar();
      return;
    }
    if (mod && !event.altKey && event.key === ',') {
      event.preventDefault();
      navigate('settings');
      return;
    }
    if (editable) return;
    if (mod && !event.altKey && event.key.toLowerCase() === 'f') {
      event.preventDefault();
      if (!focusViewSearch()) openPalette();
      return;
    }
    if (mod || event.altKey) return;
    if (event.key === '/') {
      event.preventDefault();
      if (!focusViewSearch()) openPalette();
      return;
    }
    if (event.key === '?') {
      event.preventDefault();
      openHotkeys();
      return;
    }
    if (event.key === 'g' || event.key === 'G') {
      event.preventDefault();
      state.gPending = true;
      if (state.gTimer) window.clearTimeout(state.gTimer);
      state.gTimer = window.setTimeout(function () { state.gPending = false; }, 1300);
      announce('Переход: нажмите M, Z, U, R, K, N, C, O, B или S');
      return;
    }
    if (state.gPending) {
      var map = { m: 'monitoring', z: 'requests', u: 'users', r: 'roles', k: 'keys', n: 'nodes', c: 'cascades', o: 'operations', b: 'billing', s: 'settings' };
      var key = event.key.toLowerCase();
      state.gPending = false;
      if (state.gTimer) window.clearTimeout(state.gTimer);
      if (map[key]) { event.preventDefault(); navigate(map[key]); }
      return;
    }
    if (event.key === 'j' || event.key === 'J' || (event.key === 'ArrowDown' && target && target.closest && target.closest('[data-dt-issues], [data-dt-ops-list]'))) {
      if (handleListMove(1)) event.preventDefault();
      return;
    }
    if (event.key === 'k' || event.key === 'K' || (event.key === 'ArrowUp' && target && target.closest && target.closest('[data-dt-issues], [data-dt-ops-list]'))) {
      if (handleListMove(-1)) event.preventDefault();
      return;
    }
    if (event.key === 'r' || event.key === 'R') {
      event.preventDefault();
      refreshCurrentView();
      return;
    }
  });

  /* ---------- Event bindings ---------- */
  document.addEventListener('click', function (event) {
    var target = event.target;
    if (!target || !target.closest) return;
    var navLink = target.closest('[data-dt-nav]');
    if (navLink) {
      closePopovers();
      if (state.navOpen) toggleSidebar();
    }
    var issueBtn = target.closest('[data-dt-issue]');
    if (issueBtn) {
      selectIssue(issueBtn.dataset.dtIssue, { focusInspector: window.innerWidth < 1440 });
      return;
    }
    if (target.closest('[data-dt-inspector-close]')) { closeInspector(); return; }
    var switchBtn = target.closest('[data-dt-switch-exit]');
    if (switchBtn) { startExitSwitch(switchBtn); return; }
    if (target.closest('[data-dt-recheck]')) {
      refreshCurrentView();
      return;
    }
    var requestApprove = target.closest('[data-dt-request-approve]');
    if (requestApprove) { approveRequest(requestApprove.dataset.dtRequestApprove, requestApprove); return; }
    var requestReject = target.closest('[data-dt-request-reject]');
    if (requestReject) { rejectRequest(requestReject.dataset.dtRequestReject, requestReject); return; }
    var userRole = target.closest('[data-dt-user-role]');
    if (userRole) { openRoleModal(userRole.dataset.dtUserRole, userRole); return; }
    var keyFilter = target.closest('[data-dt-key-filter]');
    if (keyFilter) { state.keysFilter = keyFilter.dataset.dtKeyFilter; renderKeys(); return; }
    var opFilter = target.closest('[data-dt-op-filter]');
    if (opFilter) { state.opFilter = opFilter.dataset.dtOpFilter; renderOperations(); return; }
    var opSelect = target.closest('[data-dt-op-select]');
    if (opSelect) { selectOperation(opSelect.dataset.dtOpSelect, { focusDetail: false }); return; }
    var topupApprove = target.closest('[data-dt-topup-approve]');
    if (topupApprove) { approveTopup(topupApprove.dataset.dtTopupApprove, topupApprove); return; }
    var topupReject = target.closest('[data-dt-topup-reject]');
    if (topupReject) { rejectTopup(topupReject.dataset.dtTopupReject, topupReject); return; }
    var demoBtn = target.closest('[data-dt-demo]');
    if (demoBtn) { handleDemo(demoBtn.dataset.dtDemo); return; }
    if (target.closest('[data-dt-matrix-edit]')) { startMatrixEdit(); return; }
    if (target.closest('[data-dt-matrix-cancel]')) { cancelMatrixEdit(); return; }
    var saveMatrixBtn = target.closest('[data-dt-matrix-save]');
    if (saveMatrixBtn) { saveMatrix(saveMatrixBtn); return; }
    if (target.closest('[data-dt-hotkeys-open]')) { openHotkeys(target.closest('[data-dt-hotkeys-open]')); return; }
    if (target.closest('[data-dt-command-open]')) { openPalette(); return; }
    if (target.closest('[data-dt-collapse]')) { toggleSidebar(); return; }
    if (target.closest('[data-dt-mobile-nav]')) { toggleSidebar(); return; }
    if (target.closest('[data-dt-sidebar-backdrop]')) { if (state.navOpen) toggleSidebar(); return; }
    if (target.closest('[data-dt-refresh]')) {
      var refreshBtn = target.closest('[data-dt-refresh]');
      refreshBtn.disabled = true;
      window.setTimeout(function () { refreshBtn.disabled = false; }, reduceMotion ? 80 : 350);
      refreshCurrentView();
      return;
    }
    var checkAllBtn = target.closest('[data-dt-check-all]');
    if (checkAllBtn) { checkAll(checkAllBtn); return; }
    if (target.closest('[data-dt-ops-jump]')) { navigate('operations'); return; }
    if (target.closest('[data-dt-notifications]')) {
      toast('Уведомления: 2 непрочитанных — новые заявки и смена роли');
      announce('Уведомления: 2 непрочитанных');
      return;
    }
    var nodePick = target.closest('[data-dt-node-pick]');
    if (nodePick) {
      var pickId = nodePick.dataset.dtNodePick;
      manualSwitchNode(pickId, { pin: true, from: state.node, mode: 'manual' });
      return;
    }
    if (target.closest('[data-dt-node-auto]')) { chooseAutoNode(); return; }
    var profileAction = target.closest('[data-dt-profile-action]');
    if (profileAction) {
      var action = profileAction.dataset.dtProfileAction;
      closePopovers();
      if (action === 'settings') navigate('settings');
      else if (action === 'hotkeys') openHotkeys(profileAction);
      else if (action === 'theme') {
        var order = ['dark', 'light', 'fantasy'];
        var current = document.documentElement.dataset.theme || 'dark';
        var next = order[(order.indexOf(current) + 1) % order.length];
        var themeBtn = document.querySelector('[data-set-theme="' + next + '"]');
        if (themeBtn) themeBtn.click();
        toast('Тема: ' + next);
      }
      return;
    }
    var bannerSwitch = target.closest('[data-dt-banner-switch]');
    if (bannerSwitch) { requestBannerSwitch(bannerSwitch.dataset.dtBannerSwitch, bannerSwitch); return; }
    if (target.closest('[data-dt-retry]')) { retryConnection(); return; }
    if (target.closest('[data-dt-banner-nodes]')) {
      if (nodeMenu && nodeToggle) {
        if (nodeMenu.hidden) toggleNodeMenu(); else focusNode(nodeToggle, true);
      }
      return;
    }
    var returnNode = target.closest('[data-dt-return-node]');
    if (returnNode) { returnToNode(returnNode.dataset.dtReturnNode); return; }
    if (target.closest('[data-dt-unpin]')) { unpinNode(); return; }
    if (target.closest('[data-dt-dismiss-notice]')) { state.notice = null; renderBanners(); return; }
    if (target.closest('[data-dt-palette-close]')) { closePalette(true); return; }
    var palOption = target.closest('[data-dt-palette-index]');
    if (palOption) { runPaletteItem(Number(palOption.dataset.dtPaletteIndex)); return; }
  });

  document.addEventListener('input', function (event) {
    var target = event.target;
    if (!target) return;
    if (target.id === 'dt-user-search') { state.userQuery = target.value; renderUsers(); return; }
    if (target.id === 'dt-palette-input') {
      state.paletteIndex = 0;
      renderPalette(target.value);
    }
  });

  document.addEventListener('change', function (event) {
    var target = event.target;
    if (!target) return;
    if (target.matches && target.matches('[data-dt-matrix-cell]')) {
      var role = target.dataset.role;
      var server = target.dataset.server;
      if (state.matrixDraft && state.matrixDraft[role]) {
        state.matrixDraft[role][server] = target.checked;
        normalizeMatrixDraft();
        renderMatrix();
        var again = qs('[data-dt-matrix-cell][data-role="' + role + '"][data-server="' + server + '"]');
        if (again) focusNode(again, true);
      }
      return;
    }
    if (target.name === 'dt-failover-mode') {
      var mode = target.value;
      if (mode !== state.failoverMode) {
        state.failoverMode = mode;
        renderSettings();
        toast(mode === 'auto' ? 'FR-12: автоматическое переключение при отказе' : 'FR-12: переключение с подтверждением');
        announce(mode === 'auto' ? 'Режим переключения API-узла: автоматически при отказе' : 'Режим переключения API-узла: с подтверждением');
        if (mode === 'auto' && state.connection === 'lost' && !state.pinned) {
          var backup = bestOnlineNode(state.node);
          if (backup) attemptAutoFailover(state.node, backup);
        }
      }
      return;
    }
    if (target.matches && target.matches('[data-set-theme]')) {
      // package/core.js handles theme application; keep the toast out of the way.
      return;
    }
  });

  window.addEventListener('resize', function () {
    var wide = window.innerWidth >= 1440;
    if (wide !== state.windowWide) {
      state.windowWide = wide;
      if (wide) app.classList.remove('is-inspector-open');
    }
    if (window.innerWidth >= 1024) {
      state.navOpen = false;
      app.classList.remove('is-nav-open');
      var backdrop = qs('[data-dt-sidebar-backdrop]');
      if (backdrop) backdrop.hidden = true;
      var menuBtn = qs('[data-dt-mobile-nav]');
      if (menuBtn) menuBtn.setAttribute('aria-expanded', 'false');
    }
  });

  /* ---------- Init ---------- */
  qsa('[data-dt-kbd="mod"]').forEach(function (el) { el.textContent = modLabel; });
  qsa('[data-dt-kbd="mod"]').forEach(function (el) { el.title = isMac ? 'Command' : 'Control'; });

  renderAll();
  var initialView = location.hash ? location.hash.replace(/^#/, '') : 'monitoring';
  route(initialView, { focus: false, announce: false });
  if (window.innerWidth < 1440) app.classList.remove('is-inspector-open');
})();
