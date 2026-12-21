/* ==========================================================================
   Avari Cluster UI package — core behaviors (v1.0.0)
   Requires tokens via package/index.css or package/core.css.

   Public API: window.AvariUI
     init(root, options)      — explicit idempotent initialization
     destroy(root?)           — teardown (SPA)
     theme.apply/get          — dark / light / fantasy, persisted
     sheets.open/close        — focus trap, Escape, overlay, return focus
     selects.enhance          — custom listbox >= 768px, native < 768px
     tabs.enhance             — filter tabs [data-key-tabs], panel tabs [data-tabs]
     slider.create            — connection slider ([data-hero])
     icons.build              — animated nav icons ([data-nav-icon])
     toast.show               — brief confirmation only
     copy                     — clipboard helper + [data-copy] buttons

   Events (bubbling CustomEvent):
     avari:sheet-open  { sheet, id, trigger }
     avari:sheet-close { sheet, id, returnTo }
     avari:change      { type, name, value, ... }
     avari:result      { type, ok?, message?, ... }

   Prototypes auto-initialize on document.documentElement unless
   data-avari-auto="false" on <html> or AvariUI.init() was called explicitly.
   No billing logic lives here.
   ========================================================================== */
(function () {
  'use strict';

  if (window.AvariUI && window.AvariUI.version) return;

  var VERSION = '1.0.0';
  var SVG_NS = 'http://www.w3.org/2000/svg';
  var THEME_NAMES = ['dark', 'light', 'fantasy'];
  var instances = [];
  var defaultInstance = null;
  var explicitInit = false;

  /* ----------------------------------------------------------------------
     Small utilities
     ---------------------------------------------------------------------- */
  function normalizeRoot(root) {
    if (!root) return document.documentElement;
    if (typeof root === 'string') {
      var found = document.querySelector(root);
      return found || document.documentElement;
    }
    if (root === document || root === window) return document.documentElement;
    if (root.nodeType === 1) return root;
    return document.documentElement;
  }

  function qsa(selector, root) {
    root = root || document;
    var nodes = Array.prototype.slice.call(root.querySelectorAll(selector));
    if (root.nodeType === 1 && root.matches && root.matches(selector)) nodes.unshift(root);
    return nodes;
  }

  function qs(selector, root) {
    return (root || document).querySelector(selector);
  }

  function closest(node, selector) {
    if (!node || !node.closest) return null;
    return node.closest(selector);
  }

  function emit(target, name, detail) {
    if (!target || !target.dispatchEvent) return;
    var event;
    try {
      event = new CustomEvent(name, { bubbles: true, detail: detail || {} });
    } catch (error) {
      event = document.createEvent('CustomEvent');
      event.initCustomEvent(name, true, false, detail || {});
    }
    target.dispatchEvent(event);
  }

  function makeListeners() {
    var offs = [];
    return {
      on: function (target, type, handler, options) {
        if (!target || !target.addEventListener) return function () {};
        target.addEventListener(type, handler, options);
        var off = function () {
          try { target.removeEventListener(type, handler, options); } catch (error) {}
        };
        offs.push(off);
        return off;
      },
      push: function (off) {
        if (typeof off === 'function') offs.push(off);
      },
      clear: function () {
        while (offs.length) {
          try { offs.pop()(); } catch (error) {}
        }
      }
    };
  }

  /* ----------------------------------------------------------------------
     Shared toast (created on demand as .av-toast)
     ---------------------------------------------------------------------- */
  var toastTimer = null;
  var toastHideTimer = null;

  function ensureToastNode() {
    var node = document.querySelector('[data-avari-toast]');
    if (node) return node;
    node = document.createElement('div');
    node.className = 'av-toast';
    node.setAttribute('data-avari-toast', '');
    node.setAttribute('role', 'status');
    node.setAttribute('aria-live', 'polite');
    node.hidden = true;
    (document.body || document.documentElement).appendChild(node);
    return node;
  }

  function clearToastTimers() {
    if (toastTimer) { window.clearTimeout(toastTimer); toastTimer = null; }
    if (toastHideTimer) { window.clearTimeout(toastHideTimer); toastHideTimer = null; }
  }

  var toastApi = {
    show: function (message, options) {
      options = options || {};
      if (!document.body) return null;
      var node = ensureToastNode();
      clearToastTimers();
      node.textContent = message === null || message === undefined ? '' : String(message);
      node.hidden = false;
      void node.offsetWidth;
      node.classList.add('is-open');
      var duration = typeof options.duration === 'number' ? options.duration : 2400;
      toastTimer = window.setTimeout(function () {
        toastTimer = null;
        node.classList.remove('is-open');
        toastHideTimer = window.setTimeout(function () {
          toastHideTimer = null;
          node.hidden = true;
        }, 200);
      }, Math.max(0, duration));
      emit(document.documentElement, 'avari:result', {
        type: 'toast',
        message: node.textContent,
        kind: options.kind || 'info'
      });
      return node;
    },
    hide: function () {
      clearToastTimers();
      var node = document.querySelector('[data-avari-toast]');
      if (!node) return;
      node.classList.remove('is-open');
      node.hidden = true;
    }
  };

  /* ----------------------------------------------------------------------
     Clipboard helper
     ---------------------------------------------------------------------- */
  function fallbackCopy(text) {
    var area = document.createElement('textarea');
    area.value = text;
    area.setAttribute('readonly', '');
    area.style.position = 'fixed';
    area.style.top = '-1000px';
    area.style.opacity = '0';
    document.body.appendChild(area);
    var ok = false;
    try {
      area.select();
      ok = document.execCommand('copy');
    } catch (error) {
      ok = false;
    }
    if (area.parentNode) area.parentNode.removeChild(area);
    return ok;
  }

  function writeClipboard(text) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      return navigator.clipboard.writeText(text).then(function () { return true; }).catch(function () {
        return fallbackCopy(text);
      });
    }
    return Promise.resolve(fallbackCopy(text));
  }

  function makeCopy(defaultScope) {
    return function copy(textOrElement, options) {
      options = options || {};
      var text = '';
      var trigger = options.trigger || null;
      if (textOrElement && textOrElement.nodeType === 1) {
        trigger = trigger || textOrElement;
        text = textOrElement.dataset.copy || '';
      } else {
        text = textOrElement === null || textOrElement === undefined ? '' : String(textOrElement);
      }
      var label = trigger ? trigger.querySelector('[data-copy-label]') : null;
      var original = label ? label.textContent : '';
      function done() {
        if (trigger && trigger.__avariCopyTimer) {
          window.clearTimeout(trigger.__avariCopyTimer);
          trigger.__avariCopyTimer = null;
        }
        if (label) {
          label.textContent = 'Скопировано';
        } else if (trigger) {
          trigger.textContent = 'Скопировано';
        }
        if (trigger) {
          trigger.__avariCopyTimer = window.setTimeout(function () {
            trigger.__avariCopyTimer = null;
            if (label) label.textContent = original;
            else if (trigger) trigger.textContent = original;
          }, 1600);
        }
      }
      return writeClipboard(text).then(function (ok) {
        if (ok) done();
        if (options.toast && ok) toastApi.show('Скопировано');
        emit(trigger || defaultScope || document.documentElement, 'avari:result', {
          type: 'copy',
          ok: !!ok,
          text: text
        });
        return !!ok;
      });
    };
  }

  /* ----------------------------------------------------------------------
     Animated menu icons
     ---------------------------------------------------------------------- */
  var TRACE_DURATION = 750;
  var TRACE_STAGGER = 90;
  var navIconUid = 0;

  function traceLayer(markup) {
    return markup.replace(/^<(\w+)/, '<$1 class="ni-stroke ni-cut" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"');
  }

  function shapeIconSpec(shapes, strokes) {
    return function (id) {
      var mask = '<mask id="' + id + '-m" maskUnits="userSpaceOnUse" x="-2" y="-2" width="28" height="28">'
        + '<g fill="#fff" stroke="none">' + shapes.join('') + '</g>'
        + '<g fill="none" stroke="#000" stroke-linecap="round" stroke-linejoin="round" stroke-width="2.4">' + strokes.join('') + '</g>'
        + '</mask>';
      var filter = '<filter id="' + id + '-g" x="-2" y="-2" width="5" height="5" filterUnits="objectBoundingBox"><feGaussianBlur stdDeviation="1.1" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter>';
      return '<defs>' + mask + filter + '</defs>'
        + '<g class="ni-fill" mask="url(#' + id + '-m)"><g fill="currentColor" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round">' + shapes.join('') + '</g></g>'
        + shapes.concat(strokes).map(traceLayer).join('')
        + '<circle class="ni-tip" r="1.35" cx="0" cy="0" filter="url(#' + id + '-g)"/>';
    };
  }

  var NAV_ICON_SPECS = {
    home: function (id) {
      var shape = 'M4 10.6 12 3.6l8 7v9.1a1.8 1.8 0 0 1-1.8 1.8H5.8A1.8 1.8 0 0 1 4 19.7z';
      var door = 'M9.7 21.5v-5.2a2.3 2.3 0 0 1 4.6 0v5.2';
      return '<defs>'
        + '<mask id="' + id + '-m" maskUnits="userSpaceOnUse" x="-2" y="-2" width="28" height="28">'
        + '<path d="' + shape + '" fill="#fff"/>'
        + '<path d="' + door + '" fill="none" stroke="#000" stroke-linecap="round" stroke-linejoin="round" stroke-width="2.6"/>'
        + '</mask>'
        + '<filter id="' + id + '-g" x="-2" y="-2" width="5" height="5" filterUnits="objectBoundingBox"><feGaussianBlur stdDeviation="1.1" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter>'
        + '</defs>'
        + '<g class="ni-fill" mask="url(#' + id + '-m)"><path d="' + shape + '" fill="currentColor" stroke="currentColor" stroke-linejoin="round" stroke-width="1.9"/></g>'
        + '<path class="ni-stroke ni-cut" d="' + shape + '" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/>'
        + '<path class="ni-stroke ni-cut" d="' + door + '" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/>'
        + '<circle class="ni-tip" r="1.35" cx="0" cy="0" filter="url(#' + id + '-g)"/>';
    },
    key: function (id) {
      var shaft = 'M11.7 11.7 19.8 19.8';
      var tooth1 = 'M15.4 15.4l2-2';
      var tooth2 = 'M17.8 17.8l2-2';
      return '<defs>'
        + '<mask id="' + id + '-m" maskUnits="userSpaceOnUse" x="-2" y="-2" width="28" height="28">'
        + '<circle cx="8.5" cy="8.5" r="4.5" fill="#fff"/>'
        + '<path d="' + shaft + '" fill="none" stroke="#fff" stroke-width="3.2" stroke-linecap="round"/>'
        + '<path d="' + tooth1 + '" fill="none" stroke="#fff" stroke-width="1.9" stroke-linecap="round"/>'
        + '<path d="' + tooth2 + '" fill="none" stroke="#fff" stroke-width="1.9" stroke-linecap="round"/>'
        + '<circle cx="8.5" cy="8.5" r="1.9" fill="#000"/>'
        + '</mask>'
        + '<filter id="' + id + '-g" x="-2" y="-2" width="5" height="5" filterUnits="objectBoundingBox"><feGaussianBlur stdDeviation="1.1" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter>'
        + '</defs>'
        + '<g class="ni-fill" mask="url(#' + id + '-m)">'
        + '<circle cx="8.5" cy="8.5" r="4.5" fill="currentColor"/>'
        + '<path d="' + shaft + '" fill="none" stroke="currentColor" stroke-width="3.2" stroke-linecap="round"/>'
        + '<path d="' + tooth1 + '" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<path d="' + tooth2 + '" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '</g>'
        + '<circle class="ni-stroke ni-cut" cx="8.5" cy="8.5" r="4.5" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9"/>'
        + '<circle class="ni-stroke ni-cut" cx="8.5" cy="8.5" r="1.9" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9"/>'
        + '<path class="ni-stroke ni-cut" d="' + shaft + '" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<path class="ni-stroke ni-cut" d="' + tooth1 + '" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<path class="ni-stroke ni-cut" d="' + tooth2 + '" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<circle class="ni-tip" r="1.35" cx="0" cy="0" filter="url(#' + id + '-g)"/>';
    },
    plus: function (id) {
      return '<defs><filter id="' + id + '-g" x="-2" y="-2" width="5" height="5" filterUnits="objectBoundingBox"><feGaussianBlur stdDeviation="1.1" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter></defs>'
        + '<path class="ni-stroke" d="M12 5v14" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<path class="ni-stroke" d="M5 12h14" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<circle class="ni-tip" r="1.35" cx="0" cy="0" filter="url(#' + id + '-g)"/>';
    },
    wallet: function (id) {
      var body = 'M4 7a2 2 0 0 1 2-2h11a2 2 0 0 1 2 2v1h-2.5a2.5 2.5 0 0 0 0 5H19v3a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2z';
      var pocket = 'M19 8v5h-2.5a2.5 2.5 0 0 1 0-5H19';
      return '<defs>'
        + '<mask id="' + id + '-m" maskUnits="userSpaceOnUse" x="-2" y="-2" width="28" height="28">'
        + '<path d="' + body + '" fill="#fff"/>'
        + '<path d="' + pocket + '" fill="none" stroke="#000" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/>'
        + '</mask>'
        + '<filter id="' + id + '-g" x="-2" y="-2" width="5" height="5" filterUnits="objectBoundingBox"><feGaussianBlur stdDeviation="1.1" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter>'
        + '</defs>'
        + '<g class="ni-fill" mask="url(#' + id + '-m)"><path d="' + body + '" fill="currentColor" stroke="currentColor" stroke-linejoin="round" stroke-width="1.9"/></g>'
        + '<path class="ni-stroke ni-cut" d="' + body + '" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/>'
        + '<path class="ni-stroke ni-cut" d="' + pocket + '" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/>'
        + '<circle class="ni-tip" r="1.35" cx="0" cy="0" filter="url(#' + id + '-g)"/>';
    },
    sliders: function (id) {
      return '<defs><filter id="' + id + '-g" x="-2" y="-2" width="5" height="5" filterUnits="objectBoundingBox"><feGaussianBlur stdDeviation="1.1" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter></defs>'
        + '<path class="ni-stroke" d="M4 6h16" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<path class="ni-stroke" d="M4 12h16" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<path class="ni-stroke" d="M4 18h16" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>'
        + '<circle class="ni-stroke" cx="9" cy="6" r="2.2" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9"/>'
        + '<circle class="ni-stroke" cx="15" cy="12" r="2.2" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9"/>'
        + '<circle class="ni-stroke" cx="7" cy="18" r="2.2" pathLength="1" fill="none" stroke="currentColor" stroke-width="1.9"/>'
        + '<circle class="ni-tip" r="1.35" cx="0" cy="0" filter="url(#' + id + '-g)"/>';
    },
    monitor: shapeIconSpec(
      ['<rect x="3.5" y="4.5" width="17" height="11.5" rx="2.2"/>'],
      ['<path d="M6.5 10.5h3l1.5-3 2.5 6 1.5-3h2.5"/>', '<path d="M9 20h6"/>', '<path d="M12 16v4"/>']
    ),
    inbox: shapeIconSpec(
      ['<path d="M5.2 5.5h13.6A1.7 1.7 0 0 1 20.5 7.2v9.6a1.7 1.7 0 0 1-1.7 1.7H5.2a1.7 1.7 0 0 1-1.7-1.7V7.2a1.7 1.7 0 0 1 1.7-1.7z"/>'],
      ['<path d="M3.5 12.6h4.7l1.3 2.3h5l1.3-2.3h4.7"/>']
    ),
    users: shapeIconSpec(
      ['<circle cx="9" cy="8" r="3.2"/>', '<path d="M3.5 19.5c.7-3.2 2.8-5 5.5-5s4.8 1.8 5.5 5z"/>', '<circle cx="17" cy="9" r="2.4"/>'],
      ['<path d="M16.2 14.7c2.3.2 3.8 1.7 4.3 4.2"/>']
    ),
    roles: shapeIconSpec(
      ['<path d="M12 3 5 6v5.2c0 4.4 2.9 7.3 7 9.8 4.1-2.5 7-5.4 7-9.8V6z"/>'],
      ['<path d="m9 12 2 2 4-4"/>']
    ),
    nodes: shapeIconSpec(
      ['<rect x="4" y="4" width="16" height="6" rx="1.6"/>', '<rect x="4" y="14" width="16" height="6" rx="1.6"/>'],
      ['<path d="M7.2 7h.01"/>', '<path d="M11 7h5"/>', '<path d="M7.2 17h.01"/>', '<path d="M11 17h5"/>']
    ),
    route: shapeIconSpec(
      ['<circle cx="5.5" cy="18" r="2.6"/>', '<circle cx="12" cy="6" r="2.6"/>', '<circle cx="18.5" cy="18" r="2.6"/>'],
      ['<path d="M7.4 16 10.2 8.2"/>', '<path d="M13.8 8.2 16.6 16"/>']
    )
  };

  function traceEase(t) {
    var u = t;
    for (var i = 0; i < 6; i++) {
      var x = ((1.9 * u - 2.85) * u + 1.95) * u - t;
      var dx = (5.7 * u - 5.7) * u + 1.95;
      if (Math.abs(x) < 1e-5 || !dx) break;
      u -= x / dx;
    }
    u = Math.max(0, Math.min(1, u));
    return u * u * (3 - 2 * u);
  }

  function stopTrace(svg) {
    if (!svg) return;
    cancelAnimationFrame(svg._avRaf || 0);
    svg._avRaf = 0;
    (svg._avAnims || []).forEach(function (anim) {
      try { anim.cancel(); } catch (error) {}
    });
    svg._avAnims = [];
    var tip = svg.querySelector('.ni-tip');
    if (tip) tip.style.opacity = '0';
  }

  /* ----------------------------------------------------------------------
     Instance
     ---------------------------------------------------------------------- */
  function createInstance(scope, options) {
    options = options || {};
    var reduceMotion = !!(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches);
    var themeKey = options.themeKey || 'avari-theme';
    var persistTheme = options.persistTheme !== false;
    var restoreTheme = options.restoreTheme !== false;
    var selectBreakpoint = typeof options.selectBreakpoint === 'number' ? options.selectBreakpoint : 768;

    var globalListen = makeListeners();
    var destroyed = false;
    var tabControllers = [];
    var sliderControllers = [];
    var selectControllers = [];
    var generatedIcons = [];
    var selectMode = null;
    var selectMedia = window.matchMedia ? window.matchMedia('(min-width: ' + selectBreakpoint + 'px)') : null;
    var lastTrigger = null;
    var scrollLocked = false;
    var previousBodyPaddingRight = '';
    var openFocusTimer = null;
    var copy = makeCopy(scope);

    /* -------------------- Theme -------------------- */
    var themeButtons = qsa('[data-set-theme]', scope);

    function applyTheme(theme, persist, shouldEmit) {
      if (THEME_NAMES.indexOf(theme) === -1) return;
      var html = document.documentElement;
      var previous = html.dataset.theme;
      html.dataset.theme = theme;
      Array.prototype.forEach.call(document.querySelectorAll('[data-set-theme]'), function (button) {
        button.setAttribute('aria-pressed', String(button.dataset.setTheme === theme));
      });
      if (persist && persistTheme) {
        try { localStorage.setItem(themeKey, theme); } catch (error) {}
      }
      if (shouldEmit !== false && previous !== theme) {
        emit(html, 'avari:change', {
          type: 'theme',
          name: 'theme',
          value: theme,
          previous: previous
        });
      }
    }

    themeButtons.forEach(function (button) {
      globalListen.on(button, 'click', function () {
        applyTheme(button.dataset.setTheme, true, true);
      });
    });

    try { localStorage.removeItem('avari-accent'); } catch (error) {}
    if (restoreTheme) {
      try {
        var savedTheme = localStorage.getItem(themeKey);
        if (savedTheme && THEME_NAMES.indexOf(savedTheme) !== -1) applyTheme(savedTheme, false, false);
      } catch (error) {}
    }

    /* -------------------- Tabs / filters -------------------- */
    function createKeyTabs(tabsRoot) {
      var binder = makeListeners();
      var keyButtons = qsa('[data-key-filter]', tabsRoot);
      var keyCards = qsa('[data-key-state]', scope);
      var keyEmpty = qs('[data-key-empty]', scope);
      var keyEmptyTitle = keyEmpty ? qs('[data-empty-title]', keyEmpty) : null;
      var keyEmptyText = keyEmpty ? qs('[data-empty-text]', keyEmpty) : null;
      var keyReset = keyEmpty ? qs('[data-key-reset]', keyEmpty) : null;
      var keyIndicator = qs('.av-tabs__indicator', tabsRoot);
      var currentFilter = null;

      function moveIndicator() {
        if (!keyIndicator) return;
        var active = qs('[data-key-filter][aria-selected="true"]', tabsRoot);
        if (!active) return;
        keyIndicator.style.width = active.offsetWidth + 'px';
        keyIndicator.style.transform = 'translateX(' + active.offsetLeft + 'px)';
        keyIndicator.classList.add('is-ready');
      }

      function applyFilter(filter, animate, shouldEmit) {
        var beforeRects = new Map();
        if (animate && !reduceMotion) {
          keyCards.forEach(function (card) {
            if (!card.hidden) beforeRects.set(card, card.getBoundingClientRect());
          });
        }
        var visible = 0;
        keyButtons.forEach(function (button) {
          var active = button.dataset.keyFilter === filter;
          button.setAttribute('aria-selected', String(active));
          button.tabIndex = active ? 0 : -1;
          if (active && button.id) {
            var panel = document.getElementById(button.getAttribute('aria-controls'));
            if (panel) panel.setAttribute('aria-labelledby', button.id);
          }
        });
        keyCards.forEach(function (card) {
          var show = filter === 'all' || card.dataset.keyState === filter;
          card.hidden = !show;
          if (show) visible += 1;
        });
        if (keyEmpty) {
          keyEmpty.hidden = visible !== 0;
          if (visible === 0) {
            if (keyEmptyTitle) keyEmptyTitle.textContent = filter === 'all' ? 'В этом разделе пока нет ключей' : 'По выбранному фильтру ключей нет';
            if (keyEmptyText) keyEmptyText.textContent = filter === 'all' ? 'Создайте ключ, чтобы он появился здесь.' : 'Выберите другой фильтр или покажите все ключи.';
            if (keyReset) keyReset.hidden = filter === 'all';
          }
        }
        moveIndicator();

        if (animate && !reduceMotion) {
          keyCards.forEach(function (card) {
            if (card.hidden) return;
            var oldRect = beforeRects.get(card);
            if (oldRect) {
              var newRect = card.getBoundingClientRect();
              var dx = oldRect.left - newRect.left;
              var dy = oldRect.top - newRect.top;
              if (Math.abs(dx) > 0.5 || Math.abs(dy) > 0.5) {
                card.animate([
                  { transform: 'translate(' + dx + 'px, ' + dy + 'px)' },
                  { transform: 'translate(0, 0)' }
                ], { duration: 320, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' });
              }
            } else {
              card.animate([
                { opacity: 0, transform: 'translateY(8px)' },
                { opacity: 1, transform: 'translateY(0)' }
              ], { duration: 320, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' });
            }
          });
        }

        if (shouldEmit !== false && currentFilter !== filter) {
          emit(tabsRoot, 'avari:change', {
            type: 'tabs',
            name: tabsRoot.getAttribute('aria-label') || 'tabs',
            value: filter,
            previous: currentFilter
          });
        }
        currentFilter = filter;
      }

      function filterKeys(filter, animate, shouldEmit) {
        applyFilter(filter, animate !== false, shouldEmit !== false);
      }

      binder.on(tabsRoot, 'click', function (event) {
        var button = closest(event.target, '[data-key-filter]');
        if (!button || !tabsRoot.contains(button)) return;
        filterKeys(button.dataset.keyFilter, true, true);
      });

      if (keyReset) {
        binder.on(keyReset, 'click', function () {
          filterKeys('all', true, true);
          var allButton = keyButtons.filter(function (button) { return button.dataset.keyFilter === 'all'; })[0];
          if (allButton) allButton.focus();
        });
      }

      binder.on(tabsRoot, 'keydown', function (event) {
        if (['ArrowLeft', 'ArrowRight', 'Home', 'End'].indexOf(event.key) === -1) return;
        var current = keyButtons.findIndex(function (button) { return button.getAttribute('aria-selected') === 'true'; });
        if (current < 0) current = 0;
        var next = current;
        if (event.key === 'ArrowLeft') next = (current - 1 + keyButtons.length) % keyButtons.length;
        if (event.key === 'ArrowRight') next = (current + 1) % keyButtons.length;
        if (event.key === 'Home') next = 0;
        if (event.key === 'End') next = keyButtons.length - 1;
        event.preventDefault();
        keyButtons[next].focus();
        filterKeys(keyButtons[next].dataset.keyFilter, true, true);
      });

      applyFilter('all', false, false);
      binder.on(window, 'resize', moveIndicator);
      if (document.fonts && document.fonts.ready) {
        document.fonts.ready.then(moveIndicator);
      }

      var controller = {
        root: tabsRoot,
        filter: function (filter) { filterKeys(filter, true, true); },
        moveIndicator: moveIndicator,
        destroy: function () {
          binder.clear();
          if (tabsRoot.__avariTabs === controller) tabsRoot.__avariTabs = null;
        }
      };
      tabsRoot.__avariTabs = controller;
      return controller;
    }

    function createPanelTabs(tabsRoot) {
      var binder = makeListeners();
      var buttons = qsa('[role="tab"]', tabsRoot);
      var panels = buttons.map(function (button) {
        var id = button.getAttribute('aria-controls');
        return id ? document.getElementById(id) : null;
      });
      var indicator = qs('.av-tabs__indicator', tabsRoot);

      function moveIndicator() {
        if (!indicator) return;
        var active = qs('[role="tab"][aria-selected="true"]', tabsRoot);
        if (!active) return;
        indicator.style.width = active.offsetWidth + 'px';
        indicator.style.transform = 'translateX(' + active.offsetLeft + 'px)';
        indicator.classList.add('is-ready');
      }

      function select(button, shouldFocus, shouldEmit) {
        var index = buttons.indexOf(button);
        if (index === -1) return;
        buttons.forEach(function (item, itemIndex) {
          var active = item === button;
          item.setAttribute('aria-selected', String(active));
          item.tabIndex = active ? 0 : -1;
          if (active && item.id) {
            var panel = panels[itemIndex];
            if (panel) panel.setAttribute('aria-labelledby', item.id);
          }
        });
        panels.forEach(function (panel, panelIndex) {
          if (panel) panel.hidden = panelIndex !== index;
        });
        if (shouldFocus) button.focus();
        moveIndicator();
        if (shouldEmit) {
          emit(tabsRoot, 'avari:change', {
            type: 'tabs',
            name: tabsRoot.getAttribute('aria-label') || 'tabs',
            value: button.dataset.value || button.id || button.textContent.trim(),
            index: index
          });
        }
      }

      var initial = buttons.filter(function (button) { return button.getAttribute('aria-selected') === 'true'; })[0] || buttons[0];
      if (initial) select(initial, false, false);

      binder.on(tabsRoot, 'click', function (event) {
        var button = closest(event.target, '[role="tab"]');
        if (!button || buttons.indexOf(button) === -1) return;
        select(button, false, true);
      });

      binder.on(tabsRoot, 'keydown', function (event) {
        if (['ArrowLeft', 'ArrowRight', 'Home', 'End'].indexOf(event.key) === -1) return;
        var current = buttons.findIndex(function (button) { return button.getAttribute('aria-selected') === 'true'; });
        if (current < 0) current = 0;
        var next = current;
        if (event.key === 'ArrowLeft') next = (current - 1 + buttons.length) % buttons.length;
        if (event.key === 'ArrowRight') next = (current + 1) % buttons.length;
        if (event.key === 'Home') next = 0;
        if (event.key === 'End') next = buttons.length - 1;
        event.preventDefault();
        select(buttons[next], true, true);
      });

      binder.on(window, 'resize', moveIndicator);
      if (document.fonts && document.fonts.ready) {
        document.fonts.ready.then(moveIndicator);
      }

      var controller = {
        root: tabsRoot,
        select: function (index) { if (buttons[index]) select(buttons[index], false, true); },
        moveIndicator: moveIndicator,
        destroy: function () {
          binder.clear();
          if (tabsRoot.__avariTabs === controller) tabsRoot.__avariTabs = null;
        }
      };
      tabsRoot.__avariTabs = controller;
      return controller;
    }

    function enhanceTabs(subroot) {
      var target = subroot || scope;
      qsa('[data-key-tabs]', target).forEach(function (tabsRoot) {
        if (tabsRoot.__avariTabs) return;
        tabControllers.push(createKeyTabs(tabsRoot));
      });
      qsa('[data-tabs]', target).forEach(function (tabsRoot) {
        if (tabsRoot.__avariTabs) return;
        tabControllers.push(createPanelTabs(tabsRoot));
      });
    }

    /* -------------------- Connection slider -------------------- */
    function createSlider(hero) {
      if (!hero || hero.__avariSlider) return hero ? hero.__avariSlider : null;
      var binder = makeListeners();
      var heroTrack = qs('[data-hero-track]', hero);
      var heroSlides = qsa('[data-hero-slide]', hero);
      if (!heroTrack || !heroSlides.length) {
        binder.clear();
        return null;
      }
      var heroPrev = qs('[data-hero-prev]', hero);
      var heroNext = qs('[data-hero-next]', hero);
      var heroDotsWrap = qs('[data-hero-dots]', hero);
      var heroCount = qs('[data-hero-count]', hero);
      var heroFooter = qs('.lk-hero__footer', hero);
      var heroLive = qs('[data-hero-live]', hero);
      var heroIndex = 0;
      var generatedDots = [];
      var heroDots = [];

      if (heroSlides.length <= 1) {
        if (heroPrev) heroPrev.hidden = true;
        if (heroNext) heroNext.hidden = true;
        if (heroFooter) heroFooter.hidden = true;
      } else {
        var existingDots = heroDotsWrap ? heroDotsWrap.querySelectorAll('.lk-hero__dot') : [];
        if (heroDotsWrap && existingDots.length !== heroSlides.length) {
          heroDotsWrap.innerHTML = '';
          heroSlides.forEach(function () {
            var dot = document.createElement('span');
            dot.className = 'lk-hero__dot';
            dot.setAttribute('data-avari-generated', '');
            heroDotsWrap.appendChild(dot);
            generatedDots.push(dot);
          });
        }
        heroDots = qsa('.lk-hero__dot', hero);
      }

      function setHeroSlide(nextIndex, announce) {
        var total = heroSlides.length;
        if (!total) return;
        heroIndex = ((nextIndex % total) + total) % total;
        heroTrack.style.transform = 'translate3d(' + (-heroIndex * 100) + '%, 0, 0)';
        heroSlides.forEach(function (slide, index) {
          var active = index === heroIndex;
          if (active) {
            slide.removeAttribute('inert');
            slide.inert = false;
            slide.removeAttribute('aria-hidden');
          } else {
            slide.setAttribute('inert', '');
            slide.inert = true;
            slide.setAttribute('aria-hidden', 'true');
          }
        });
        heroDots.forEach(function (dot, index) {
          dot.classList.toggle('is-active', index === heroIndex);
        });
        if (heroCount) heroCount.textContent = (heroIndex + 1) + ' / ' + total;
        var activeSlide = heroSlides[heroIndex];
        var activeTitle = activeSlide ? qs('.lk-hero__title', activeSlide) : null;
        if (activeTitle && activeTitle.id) hero.setAttribute('aria-labelledby', activeTitle.id);
        if (announce && heroLive) {
          var name = activeSlide && activeSlide.dataset ? activeSlide.dataset.keyName : '';
          heroLive.textContent = 'Подключение ' + (heroIndex + 1) + ' из ' + total + (name ? ': ' + name : '');
        }
        if (announce) {
          emit(hero, 'avari:change', {
            type: 'slider',
            name: hero.id || 'connections',
            value: heroIndex,
            index: heroIndex,
            total: total,
            slideName: activeSlide && activeSlide.dataset ? (activeSlide.dataset.keyName || '') : ''
          });
        }
      }

      function goHero(delta) {
        setHeroSlide(heroIndex + delta, true);
      }

      if (heroPrev) binder.on(heroPrev, 'click', function () { goHero(-1); });
      if (heroNext) binder.on(heroNext, 'click', function () { goHero(1); });
      [heroPrev, heroNext].forEach(function (button) {
        if (!button) return;
        binder.on(button, 'keydown', function (event) {
          if (event.key === 'ArrowLeft') {
            event.preventDefault();
            goHero(-1);
          } else if (event.key === 'ArrowRight') {
            event.preventDefault();
            goHero(1);
          }
        });
      });

      var heroTouchX = null;
      var heroTouchY = null;
      binder.on(heroTrack, 'touchstart', function (event) {
        if (event.touches.length !== 1) {
          heroTouchX = null;
          heroTouchY = null;
          return;
        }
        heroTouchX = event.touches[0].clientX;
        heroTouchY = event.touches[0].clientY;
      }, { passive: true });
      binder.on(heroTrack, 'touchend', function (event) {
        if (heroTouchX === null) return;
        var touch = event.changedTouches && event.changedTouches[0];
        var dx = touch ? touch.clientX - heroTouchX : 0;
        var dy = touch ? touch.clientY - heroTouchY : 0;
        heroTouchX = null;
        heroTouchY = null;
        if (Math.abs(dx) < 40 || Math.abs(dx) < Math.abs(dy) * 1.4) return;
        goHero(dx < 0 ? 1 : -1);
      }, { passive: true });

      setHeroSlide(0, false);

      var controller = {
        element: hero,
        next: function () { goHero(1); },
        prev: function () { goHero(-1); },
        goTo: function (index) { setHeroSlide(index, true); },
        getIndex: function () { return heroIndex; },
        getTotal: function () { return heroSlides.length; },
        destroy: function () {
          binder.clear();
          generatedDots.forEach(function (dot) {
            if (dot.parentNode) dot.parentNode.removeChild(dot);
          });
          generatedDots = [];
          if (hero.__avariSlider === controller) hero.__avariSlider = null;
        }
      };
      hero.__avariSlider = controller;
      return controller;
    }

    function enhanceSliders(subroot) {
      var target = subroot || scope;
      qsa('[data-hero]', target).forEach(function (hero) {
        if (hero.__avariSlider) return;
        var controller = createSlider(hero);
        if (controller) sliderControllers.push(controller);
      });
    }

    /* -------------------- Sheets / modals -------------------- */
    function resolveSheet(target) {
      if (!target) return null;
      if (typeof target === 'string') return document.getElementById(target);
      return target;
    }

    function lockScroll() {
      if (scrollLocked) return;
      var scrollbar = window.innerWidth - document.documentElement.clientWidth;
      previousBodyPaddingRight = document.body.style.paddingRight;
      if (scrollbar > 0) document.body.style.paddingRight = scrollbar + 'px';
      document.body.style.overflow = 'hidden';
      scrollLocked = true;
    }

    function unlockScroll() {
      if (!scrollLocked) return;
      document.body.style.overflow = '';
      document.body.style.paddingRight = previousBodyPaddingRight;
      scrollLocked = false;
    }

    function fillSheet(sheet, trigger) {
      var card = trigger && trigger.closest ? trigger.closest('[data-key-state], [data-key-slide]') : null;
      if (!card) return;
      var name = card.dataset.keyName || '';
      var protocol = card.dataset.keyProtocol || '';
      var server = card.dataset.keyServer || '';
      var traffic = card.dataset.keyTraffic || '';
      var activity = card.dataset.keyActivity || '';
      var status = card.dataset.keyStatus || '';

      if (sheet.id === 'config-sheet') {
        var configSub = qs('[data-config-target]', sheet);
        if (configSub) configSub.textContent = [name, protocol, server].filter(Boolean).join(' · ');
        var copyButton = qs('[data-config-copy]', sheet);
        if (copyButton) {
          copyButton.dataset.copy = 'avari://demo/profile/' + (name || 'key').toLowerCase().replace(/\s+/g, '-');
        }
      }

      if (sheet.id === 'pending-sheet') {
        var pendingSub = qs('[data-pending-target]', sheet);
        if (pendingSub) pendingSub.textContent = [name, protocol].filter(Boolean).join(' · ');
      }

      if (sheet.id === 'details-sheet') {
        var title = qs('[data-details-title]', sheet);
        var sub = qs('[data-details-sub]', sheet);
        if (title) title.textContent = name;
        if (sub) sub.textContent = protocol;
        var fields = { server: server, traffic: traffic, activity: activity, status: status };
        Object.keys(fields).forEach(function (key) {
          var field = qs('[data-detail="' + key + '"]', sheet);
          if (field) field.textContent = fields[key] || '—';
        });
      }
    }

    function closeSheet(target) {
      var sheet = resolveSheet(target);
      if (!sheet) return;
      var wasOpen = sheet.classList.contains('is-open');
      if (openFocusTimer) {
        window.clearTimeout(openFocusTimer);
        openFocusTimer = null;
      }
      sheet.classList.remove('is-open');
      sheet.setAttribute('aria-hidden', 'true');
      var overlay = document.getElementById(sheet.dataset.overlay || 'sheet-overlay');
      if (overlay) overlay.classList.remove('is-open');
      unlockScroll();
      var returnTo = lastTrigger;
      lastTrigger = null;
      if (returnTo && document.contains(returnTo) && typeof returnTo.focus === 'function') {
        returnTo.focus();
      }
      if (wasOpen) {
        emit(sheet, 'avari:sheet-close', {
          sheet: sheet,
          id: sheet.id,
          returnTo: returnTo || null
        });
      }
    }

    function openSheet(target, trigger) {
      var sheet = resolveSheet(target);
      if (!sheet) return;
      if (sheet.classList.contains('is-open')) return;
      var existing = document.querySelector('.av-sheet.is-open');
      if (existing && existing !== sheet) {
        existing.classList.remove('is-open');
        existing.setAttribute('aria-hidden', 'true');
        emit(existing, 'avari:sheet-close', {
          sheet: existing,
          id: existing.id,
          returnTo: trigger || null
        });
        if (!lastTrigger) lastTrigger = trigger || document.activeElement;
      } else if (!existing) {
        lastTrigger = trigger || document.activeElement;
      }
      fillSheet(sheet, trigger);
      sheet.classList.add('is-open');
      sheet.setAttribute('aria-hidden', 'false');
      var overlay = document.getElementById(sheet.dataset.overlay || 'sheet-overlay');
      if (overlay) overlay.classList.add('is-open');
      lockScroll();
      var preferred = qs('[data-autofocus]', sheet);
      var fallback = qs('button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])', sheet);
      var focusable = preferred || fallback;
      if (focusable) {
        openFocusTimer = window.setTimeout(function () {
          openFocusTimer = null;
          focusable.focus();
        }, 80);
      }
      emit(sheet, 'avari:sheet-open', {
        sheet: sheet,
        id: sheet.id,
        trigger: trigger || null
      });
    }

    qsa('[data-sheet-open]', scope).forEach(function (trigger) {
      globalListen.on(trigger, 'click', function (event) {
        var sheet = resolveSheet(trigger.dataset.sheetOpen);
        if (!sheet) return;
        event.preventDefault();
        openSheet(sheet, trigger);
      });
    });

    qsa('[data-sheet-close]', scope).forEach(function (button) {
      globalListen.on(button, 'click', function () {
        closeSheet(closest(button, '.av-sheet'));
      });
    });

    qsa('.av-overlay', scope).forEach(function (overlay) {
      globalListen.on(overlay, 'click', function () {
        var sheet = document.querySelector('.av-sheet.is-open');
        if (sheet && (sheet.dataset.overlay || 'sheet-overlay') === overlay.id) closeSheet(sheet);
      });
    });

    globalListen.on(document, 'keydown', function (event) {
      var sheet = document.querySelector('.av-sheet.is-open');
      if (!sheet) return;
      if (event.key === 'Escape') {
        closeSheet(sheet);
        return;
      }
      if (event.key !== 'Tab') return;
      var focusables = Array.prototype.slice.call(sheet.querySelectorAll('button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])')).filter(function (el) {
        return el.offsetParent !== null || el === document.activeElement;
      });
      if (!focusables.length) return;
      var first = focusables[0];
      var last = focusables[focusables.length - 1];
      var active = document.activeElement;
      if (event.shiftKey && (active === first || !sheet.contains(active))) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && (active === last || !sheet.contains(active))) {
        event.preventDefault();
        first.focus();
      }
    });

    /* -------------------- Animated nav icons -------------------- */
    function runTrace(svg) {
      if (!svg || reduceMotion || !svg.animate) return;
      var strokes = Array.prototype.slice.call(svg.querySelectorAll('.ni-stroke'));
      if (!strokes.length) return;
      stopTrace(svg);
      var anims = [];
      strokes.forEach(function (stroke, index) {
        try {
          anims.push(stroke.animate([
            { strokeDashoffset: 1 },
            { strokeDashoffset: 0 }
          ], {
            duration: TRACE_DURATION,
            delay: index * TRACE_STAGGER,
            easing: 'cubic-bezier(0.65, 0, 0.35, 1)',
            fill: 'backwards'
          }));
        } catch (error) {}
      });
      try {
        anims.push(svg.animate([
          { transform: 'rotate(-6deg)' },
          { transform: 'rotate(0deg)' }
        ], { duration: TRACE_DURATION, easing: 'ease-out' }));
      } catch (error) {}
      svg._avAnims = anims;

      var tip = svg.querySelector('.ni-tip');
      var first = svg.querySelector('.ni-stroke');
      if (!tip || !first) return;
      var length = 0;
      try { length = first.getTotalLength(); } catch (error) { length = 0; }
      if (!length) { tip.style.opacity = '0'; return; }
      var start = performance.now();
      tip.style.opacity = '0';
      var step = function (now) {
        var t = Math.min(1, (now - start) / TRACE_DURATION);
        try {
          var point = first.getPointAtLength(traceEase(t) * length);
          tip.setAttribute('cx', String(point.x));
          tip.setAttribute('cy', String(point.y));
        } catch (error) {}
        tip.style.opacity = String(t < 0.08 ? t / 0.08 : t > 0.85 ? Math.max(0, (1 - t) / 0.15) : 1);
        if (t < 1) {
          svg._avRaf = requestAnimationFrame(step);
        } else {
          tip.style.opacity = '0';
          svg._avRaf = 0;
        }
      };
      svg._avRaf = requestAnimationFrame(step);
    }

    function startHold(svg, trace) {
      if (!svg || reduceMotion) return;
      var count = svg.querySelectorAll('.ni-stroke').length;
      var total = TRACE_DURATION + count * TRACE_STAGGER;
      svg.setAttribute('data-hold', '1');
      svg.style.setProperty('--ni-delay', '0s');
      if (trace) runTrace(svg);
      if (svg._holdTimer) window.clearTimeout(svg._holdTimer);
      svg._holdTimer = window.setTimeout(function () {
        svg._holdTimer = null;
        svg.removeAttribute('data-hold');
      }, total);
    }

    function setSvgActive(svg, active, animate) {
      var was = svg.classList.contains('is-active');
      if (active) {
        if (!was) {
          if (animate && !reduceMotion) {
            startHold(svg, true);
            svg.classList.add('is-active');
            svg.classList.remove('is-activated');
            void svg.getBoundingClientRect();
            svg.classList.add('is-activated');
            window.setTimeout(function () { svg.classList.remove('is-activated'); }, 540);
          } else {
            svg.classList.add('is-active');
            svg.removeAttribute('data-hold');
          }
        }
      } else if (was || svg.hasAttribute('data-hold')) {
        svg.classList.remove('is-active', 'is-activated');
        if (svg._holdTimer) {
          window.clearTimeout(svg._holdTimer);
          svg._holdTimer = null;
        }
        svg.removeAttribute('data-hold');
        svg.style.setProperty('--ni-delay', '0s');
        stopTrace(svg);
      }
    }

    function syncActiveIcons(animate) {
      qsa('.av-nav-svg', scope).forEach(function (svg) {
        var link = closest(svg, 'a, button');
        var active = !!(link && link.getAttribute('aria-current') === 'page');
        setSvgActive(svg, active, animate);
      });
    }

    function buildNavIcons(subroot) {
      var target = subroot || scope;
      qsa('[data-nav-icon]', target).forEach(function (slot) {
        if (slot.__avariIconBuilt) return;
        if (qs('.av-nav-svg', slot)) {
          slot.__avariIconBuilt = true;
          return;
        }
        var name = slot.getAttribute('data-nav-icon');
        var spec = NAV_ICON_SPECS[name] || NAV_ICON_SPECS.home;
        var id = 'av-ni-' + name + '-' + (++navIconUid);
        var svg = document.createElementNS(SVG_NS, 'svg');
        svg.setAttribute('class', 'av-nav-svg');
        svg.setAttribute('viewBox', '0 0 24 24');
        svg.setAttribute('width', '22');
        svg.setAttribute('height', '22');
        svg.setAttribute('aria-hidden', 'true');
        svg.setAttribute('focusable', 'false');
        svg.setAttribute('data-avari-generated', '');
        svg.innerHTML = spec(id);
        slot.appendChild(svg);
        slot.__avariIconBuilt = true;
        var linkTarget = closest(svg, 'a, button') || slot;
        var onEnter = function (event) {
          if (event.pointerType !== 'mouse') return;
          runTrace(svg);
        };
        globalListen.on(linkTarget, 'pointerenter', onEnter);
        generatedIcons.push({ slot: slot, svg: svg, target: linkTarget, onEnter: onEnter });
      });
    }

    qsa('.av-nav a[href^="#"], .lk-bottom-nav a[href^="#"]', scope).forEach(function (link) {
      globalListen.on(link, 'click', function () {
        if (link.hasAttribute('data-sheet-open')) return;
        var href = link.getAttribute('href');
        if (href.length > 1 && !document.querySelector(href)) return;
        Array.prototype.forEach.call(document.querySelectorAll('.av-nav a[href], .lk-bottom-nav a[href]'), function (item) {
          if (item.hasAttribute('data-sheet-open')) return;
          if (item.getAttribute('href') === href) item.setAttribute('aria-current', 'page');
          else item.removeAttribute('aria-current');
        });
        syncActiveIcons(true);
      });
    });

    /* -------------------- Demo payment form -------------------- */
    qsa('[data-pay-form]', scope).forEach(function (form) {
      globalListen.on(form, 'submit', function (event) {
        event.preventDefault();
        var status = qs('[data-pay-status]', form);
        if (status) {
          status.hidden = false;
          status.textContent = 'Заявка отправлена на проверку. Сумма появится на балансе после одобрения администратора.';
        }
        var submit = qs('button[type="submit"]', form);
        if (submit) {
          submit.disabled = true;
          submit.textContent = 'На проверке';
        }
        emit(form, 'avari:result', { type: 'pay-form', status: 'pending' });
      });
    });

    /* -------------------- Copy buttons -------------------- */
    qsa('[data-copy]', scope).forEach(function (button) {
      globalListen.on(button, 'click', function () {
        copy(button.dataset.copy || '', { trigger: button });
      });
    });

    /* -------------------- Segmented controls -------------------- */
    globalListen.on(scope, 'click', function (event) {
      var group = closest(event.target, '[data-segmented]');
      if (!group || !scope.contains(group)) return;
      var button = closest(event.target, 'button');
      if (!button || !group.contains(button)) return;
      var buttons = qsa('button', group);
      buttons.forEach(function (item) {
        item.setAttribute('aria-pressed', String(item === button));
      });
      emit(group, 'avari:change', {
        type: 'segmented',
        name: group.getAttribute('aria-label') || 'segmented',
        value: button.dataset.value || button.value || button.textContent.trim(),
        index: buttons.indexOf(button)
      });
    });

    /* -------------------- Native change -> avari:change -------------------- */
    globalListen.on(scope, 'change', function (event) {
      var target = event.target;
      if (!target || target.nodeType !== 1 || !target.matches) return;
      var type = null;
      if (target.matches('select.av-select, select.ad-api__select')) type = 'select';
      else if (target.matches('.av-switch input')) type = 'switch';
      else if (target.matches('.av-choice input')) type = 'choice';
      else if (target.matches('input.av-input, textarea.av-textarea')) type = 'input';
      if (!type) return;
      var isCheck = target.type === 'checkbox' || target.type === 'radio';
      emit(target, 'avari:change', {
        type: type,
        name: target.name || target.id || '',
        value: isCheck ? target.checked : target.value,
        checked: isCheck ? target.checked : undefined,
        index: target.selectedIndex
      });
    });

    /* -------------------- Custom selects -------------------- */
    function isCustomSelectViewport() {
      return selectMedia ? selectMedia.matches : window.innerWidth >= selectBreakpoint;
    }

    function createCustomSelect(select, variant) {
      if (select.dataset.customSelectReady === '1') return null;
      select.dataset.customSelectReady = '1';
      var isChip = variant === 'chip';
      var chip = isChip ? closest(select, '.ad-api') : null;
      if (isChip && !chip) {
        select.dataset.customSelectReady = '0';
        return null;
      }

      var binder = makeListeners();
      var uid = ++navIconUid;
      var selectId = select.id || ('av-select-' + uid);
      var labelEl = select.id ? document.querySelector('label[for="' + select.id + '"]') : null;
      var labelText = select.getAttribute('aria-label') || (labelEl ? labelEl.textContent.trim() : '');

      var trigger = document.createElement('button');
      trigger.type = 'button';
      trigger.className = isChip ? 'ad-api__trigger' : 'av-select-trigger';
      trigger.id = selectId + '-trigger';
      trigger.setAttribute('role', 'combobox');
      trigger.setAttribute('aria-haspopup', 'listbox');
      trigger.setAttribute('aria-expanded', 'false');

      var srLabel = document.createElement('span');
      srLabel.className = 'av-sr-only';
      srLabel.id = trigger.id + '-label';
      srLabel.textContent = labelText || 'Выберите значение';
      var valueSpan = document.createElement('span');
      valueSpan.className = 'av-select-trigger__value';
      valueSpan.id = trigger.id + '-value';
      trigger.appendChild(srLabel);
      trigger.appendChild(valueSpan);
      trigger.setAttribute('aria-labelledby', srLabel.id + ' ' + valueSpan.id);

      if (!isChip) {
        var caret = document.createElement('span');
        caret.className = 'av-select-trigger__caret';
        caret.setAttribute('aria-hidden', 'true');
        trigger.appendChild(caret);
      }

      var menu = document.createElement('ul');
      menu.className = 'av-select-menu' + (isChip ? ' av-select-menu--api' : '');
      menu.id = trigger.id + '-menu';
      menu.setAttribute('role', 'listbox');
      menu.tabIndex = -1;
      menu.hidden = true;
      trigger.setAttribute('aria-controls', menu.id);

      var optionNodes = [];
      Array.prototype.forEach.call(select.options, function (option, index) {
        var node = document.createElement('li');
        node.className = 'av-select-option';
        node.id = menu.id + '-opt-' + index;
        node.setAttribute('role', 'option');
        node.setAttribute('data-index', String(index));
        node.setAttribute('aria-selected', String(index === select.selectedIndex));
        if (option.disabled) node.setAttribute('aria-disabled', 'true');
        var label = document.createElement('span');
        label.className = 'av-select-option__label';
        label.textContent = option.textContent.trim();
        var check = document.createElement('span');
        check.className = 'av-select-option__check';
        check.setAttribute('aria-hidden', 'true');
        node.appendChild(label);
        node.appendChild(check);
        menu.appendChild(node);
        optionNodes.push(node);
      });

      var wrap = null;
      var originalTabIndex = select.getAttribute('tabindex');
      if (isChip) {
        chip.classList.add('ad-api--enhanced');
        select.classList.add('ad-api__select--custom-hidden');
        chip.insertBefore(trigger, select);
        chip.appendChild(menu);
      } else {
        wrap = document.createElement('div');
        wrap.className = 'av-select-wrap';
        select.parentNode.insertBefore(wrap, select);
        wrap.appendChild(select);
        wrap.appendChild(trigger);
        wrap.appendChild(menu);
      }
      select.tabIndex = -1;
      select.setAttribute('aria-hidden', 'true');
      if (labelEl && select.id) labelEl.htmlFor = trigger.id;

      var host = chip || wrap;
      var open = false;
      var activeIndex = select.selectedIndex >= 0 ? select.selectedIndex : 0;
      var typeBuffer = '';
      var typeTimer = null;

      function firstEnabled() {
        for (var i = 0; i < select.options.length; i++) {
          if (!select.options[i].disabled) return i;
        }
        return -1;
      }

      function lastEnabled() {
        for (var i = select.options.length - 1; i >= 0; i--) {
          if (!select.options[i].disabled) return i;
        }
        return -1;
      }

      function updateActive(scroll) {
        optionNodes.forEach(function (node, index) {
          node.classList.toggle('is-active', index === activeIndex && open);
        });
        var activeNode = optionNodes[activeIndex];
        if (activeNode && open) {
          trigger.setAttribute('aria-activedescendant', activeNode.id);
          if (scroll && typeof activeNode.scrollIntoView === 'function') {
            try { activeNode.scrollIntoView({ block: 'nearest' }); } catch (error) {}
          }
        } else {
          trigger.removeAttribute('aria-activedescendant');
        }
      }

      function moveActive(step) {
        var count = select.options.length;
        if (!count) return;
        var index = activeIndex < 0 ? 0 : activeIndex;
        for (var n = 0; n < count; n++) {
          index = (index + step + count) % count;
          if (!select.options[index].disabled) {
            activeIndex = index;
            updateActive(true);
            return;
          }
        }
      }

      function setActive(index, scroll) {
        if (!select.options[index] || select.options[index].disabled) return;
        activeIndex = index;
        updateActive(scroll !== false);
      }

      function positionMenu() {
        if (isChip) return;
        menu.classList.remove('av-select-menu--up');
        var rect = trigger.getBoundingClientRect();
        var boundaryTop = 0;
        var boundaryBottom = window.innerHeight;
        var sheet = closest(trigger, '.av-sheet');
        if (sheet) {
          var sheetRect = sheet.getBoundingClientRect();
          boundaryTop = Math.max(boundaryTop, sheetRect.top);
          boundaryBottom = Math.min(boundaryBottom, sheetRect.bottom);
        }
        var menuHeight = Math.min(menu.scrollHeight || 0, 264);
        var below = boundaryBottom - rect.bottom;
        var above = rect.top - boundaryTop;
        if (below < menuHeight + 12 && above > below) menu.classList.add('av-select-menu--up');
      }

      function closeMenu(refocus) {
        if (!open) return;
        open = false;
        menu.hidden = true;
        host.classList.remove('is-open');
        trigger.setAttribute('aria-expanded', 'false');
        trigger.removeAttribute('aria-activedescendant');
        optionNodes.forEach(function (node) { node.classList.remove('is-active'); });
        if (refocus) trigger.focus();
      }

      function openMenu(step) {
        sync();
        if (!select.options.length || select.disabled) return;
        if (activeIndex < 0 || activeIndex >= select.options.length || select.options[activeIndex].disabled) {
          activeIndex = firstEnabled();
        }
        if (activeIndex < 0) return;
        open = true;
        menu.hidden = false;
        host.classList.add('is-open');
        trigger.setAttribute('aria-expanded', 'true');
        updateActive(false);
        positionMenu();
        if (step) moveActive(step);
      }

      function sync() {
        var index = select.selectedIndex >= 0 ? select.selectedIndex : 0;
        var text = select.options[index] ? select.options[index].textContent.trim() : '';
        valueSpan.textContent = text;
        trigger.title = text;
        trigger.disabled = !!select.disabled;
        optionNodes.forEach(function (node, optionIndex) {
          node.setAttribute('aria-selected', String(optionIndex === select.selectedIndex));
          var disabled = !!(select.options[optionIndex] && select.options[optionIndex].disabled);
          if (disabled) node.setAttribute('aria-disabled', 'true');
          else node.removeAttribute('aria-disabled');
        });
      }

      function choose(index) {
        if (!select.options[index] || select.options[index].disabled) return;
        var changed = select.selectedIndex !== index;
        if (changed) {
          select.selectedIndex = index;
          select.dispatchEvent(new Event('change', { bubbles: true }));
        }
        sync();
        closeMenu(true);
      }

      function runTypeahead(character) {
        typeBuffer += character.toLowerCase();
        if (typeTimer) window.clearTimeout(typeTimer);
        typeTimer = window.setTimeout(function () { typeBuffer = ''; typeTimer = null; }, 500);
        var count = select.options.length;
        for (var n = 0; n < count; n++) {
          var index = (activeIndex + n) % count;
          var option = select.options[index];
          if (!option.disabled && option.textContent.trim().toLowerCase().indexOf(typeBuffer) === 0) {
            setActive(index, true);
            return;
          }
        }
      }

      function onNativeChange() { sync(); }
      function onFormReset() { window.setTimeout(function () { sync(); if (open) closeMenu(false); }, 0); }
      function onResize() { if (open) closeMenu(false); }
      function onDocumentPointerDown(event) {
        if (!open) return;
        if (trigger.contains(event.target) || menu.contains(event.target)) return;
        closeMenu(false);
      }

      binder.on(trigger, 'click', function () {
        if (select.disabled) return;
        if (open) closeMenu(true);
        else openMenu(0);
      });

      binder.on(trigger, 'keydown', function (event) {
        var key = event.key;
        if (!open) {
          if (key === 'ArrowDown' || key === 'ArrowUp') {
            event.preventDefault();
            openMenu(key === 'ArrowDown' ? 1 : -1);
          } else if (key === 'Enter' || key === ' ' || key === 'Spacebar') {
            event.preventDefault();
            openMenu(0);
          } else if (key === 'Home' || key === 'End') {
            event.preventDefault();
            openMenu(0);
            setActive(key === 'Home' ? firstEnabled() : lastEnabled(), true);
          }
          return;
        }
        if (key === 'ArrowDown') {
          event.preventDefault();
          moveActive(1);
        } else if (key === 'ArrowUp') {
          event.preventDefault();
          moveActive(-1);
        } else if (key === 'Home') {
          event.preventDefault();
          setActive(firstEnabled(), true);
        } else if (key === 'End') {
          event.preventDefault();
          setActive(lastEnabled(), true);
        } else if (key === 'Enter' || key === ' ' || key === 'Spacebar') {
          event.preventDefault();
          choose(activeIndex);
        } else if (key === 'Escape') {
          event.preventDefault();
          closeMenu(true);
        } else if (key === 'Tab') {
          closeMenu(false);
        } else if (key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey) {
          event.preventDefault();
          runTypeahead(key);
        }
      });

      optionNodes.forEach(function (node, index) {
        binder.on(node, 'mousedown', function (event) { event.preventDefault(); });
        binder.on(node, 'mouseenter', function () {
          if (!select.options[index].disabled) setActive(index, false);
        });
        binder.on(node, 'click', function () { choose(index); });
      });

      binder.on(select, 'change', onNativeChange);
      var form = closest(select, 'form');
      if (form) binder.on(form, 'reset', onFormReset);
      binder.on(document, 'pointerdown', onDocumentPointerDown, true);
      binder.on(window, 'resize', onResize);

      sync();

      var controller = {
        select: select,
        trigger: trigger,
        menu: menu,
        sync: sync,
        destroy: function () {
          binder.clear();
          if (typeTimer) { window.clearTimeout(typeTimer); typeTimer = null; }
          closeMenu(false);
          if (labelEl && select.id) labelEl.htmlFor = select.id;
          if (trigger.parentNode) trigger.parentNode.removeChild(trigger);
          if (menu.parentNode) menu.parentNode.removeChild(menu);
          if (isChip) {
            chip.classList.remove('ad-api--enhanced', 'is-open');
            select.classList.remove('ad-api__select--custom-hidden');
          }
          if (wrap) {
            if (select.parentNode === wrap && wrap.parentNode) wrap.parentNode.insertBefore(select, wrap);
            if (wrap.parentNode) wrap.parentNode.removeChild(wrap);
          }
          select.removeAttribute('aria-hidden');
          if (originalTabIndex === null) select.removeAttribute('tabindex');
          else select.setAttribute('tabindex', originalTabIndex);
          select.dataset.customSelectReady = '0';
          select.__avariSelectController = null;
        }
      };
      select.__avariSelectController = controller;
      return controller;
    }

    function destroyAllSelects() {
      while (selectControllers.length) {
        var controller = selectControllers.pop();
        try { controller.destroy(); } catch (error) {}
      }
    }

    function enhanceSelects(subroot) {
      var next = isCustomSelectViewport();
      if (selectMode === null) selectMode = next;
      if (next !== selectMode) {
        destroyAllSelects();
        selectMode = next;
      }
      if (!selectMode) return;
      var target = subroot || scope;
      qsa('select.av-select, select.ad-api__select', target).forEach(function (select) {
        if (select.__avariSelectController) return;
        var variant = select.classList.contains('ad-api__select') ? 'chip' : 'field';
        var controller = createCustomSelect(select, variant);
        if (controller) selectControllers.push(controller);
      });
    }

    function syncSelects() {
      var next = isCustomSelectViewport();
      if (next === selectMode) return;
      destroyAllSelects();
      selectMode = next;
      if (selectMode) enhanceSelects(scope);
    }

    globalListen.on(window, 'resize', syncSelects);
    if (selectMedia) {
      if (selectMedia.addEventListener) globalListen.on(selectMedia, 'change', syncSelects);
      else if (selectMedia.addListener) {
        selectMedia.addListener(syncSelects);
        globalListen.push(function () { selectMedia.removeListener(syncSelects); });
      }
    }
    var selectResizeObserver = null;
    if (window.ResizeObserver) {
      var lastSelectViewportWidth = window.innerWidth;
      selectResizeObserver = new ResizeObserver(function () {
        if (window.innerWidth === lastSelectViewportWidth) return;
        lastSelectViewportWidth = window.innerWidth;
        syncSelects();
      });
      selectResizeObserver.observe(document.documentElement);
      globalListen.push(function () {
        try { selectResizeObserver.disconnect(); } catch (error) {}
      });
    }

    /* -------------------- Teardown -------------------- */
    function destroy() {
      if (destroyed) return;
      destroyed = true;
      if (openFocusTimer) {
        window.clearTimeout(openFocusTimer);
        openFocusTimer = null;
      }
      qsa('.av-sheet.is-open', scope).forEach(function (sheet) {
        sheet.classList.remove('is-open');
        sheet.setAttribute('aria-hidden', 'true');
        var overlay = document.getElementById(sheet.dataset.overlay || 'sheet-overlay');
        if (overlay) overlay.classList.remove('is-open');
      });
      unlockScroll();
      lastTrigger = null;

      while (tabControllers.length) {
        var tabController = tabControllers.pop();
        try { tabController.destroy(); } catch (error) {}
      }
      while (sliderControllers.length) {
        var sliderController = sliderControllers.pop();
        try { sliderController.destroy(); } catch (error) {}
      }
      destroyAllSelects();
      generatedIcons.forEach(function (entry) {
        if (entry.svg && entry.svg.parentNode) entry.svg.parentNode.removeChild(entry.svg);
        if (entry.slot) entry.slot.__avariIconBuilt = false;
        stopTrace(entry.svg);
      });
      generatedIcons = [];
      globalListen.clear();

      if (scope.__avariInstance === api) scope.__avariInstance = null;
      var index = instances.indexOf(api);
      if (index !== -1) instances.splice(index, 1);
      if (defaultInstance === api) defaultInstance = instances[0] || null;
    }

    /* -------------------- Init order -------------------- */
    enhanceTabs(scope);
    enhanceSliders(scope);
    buildNavIcons(scope);
    syncActiveIcons(false);
    enhanceSelects(scope);

    var api = {
      version: VERSION,
      root: scope,
      __destroyed: false,
      theme: {
        apply: function (theme, persist) {
          applyTheme(theme, persist !== false, true);
          return theme;
        },
        get: function () {
          return document.documentElement.dataset.theme || 'dark';
        }
      },
      sheets: {
        open: openSheet,
        close: closeSheet,
        isOpen: function (target) {
          var sheet = resolveSheet(target);
          return !!(sheet && sheet.classList.contains('is-open'));
        }
      },
      selects: { enhance: enhanceSelects },
      tabs: { enhance: enhanceTabs },
      slider: {
        create: function (element, sliderOptions) {
          var hero = typeof element === 'string' ? qs(element) : element;
          if (!hero) return null;
          if (hero.__avariSlider) return hero.__avariSlider;
          var controller = createSlider(hero);
          if (controller) sliderControllers.push(controller);
          return controller;
        },
        enhance: enhanceSliders
      },
      icons: {
        build: buildNavIcons,
        sync: syncActiveIcons
      },
      syncActiveIcons: syncActiveIcons,
      toast: toastApi,
      copy: copy,
      destroy: destroy
    };

    return api;
  }

  /* ----------------------------------------------------------------------
     Registry / public API
     ---------------------------------------------------------------------- */
  function initRoot(scope, options) {
    if (scope.__avariInstance && !scope.__avariInstance.__destroyed) return scope.__avariInstance;
    var api = createInstance(scope, options);
    scope.__avariInstance = api;
    instances.push(api);
    if (!defaultInstance) defaultInstance = api;
    return api;
  }

  function init(root, options) {
    explicitInit = true;
    var scope = normalizeRoot(root);
    return initRoot(scope, options || {});
  }

  function destroy(rootOrInstance) {
    if (!rootOrInstance) {
      instances.slice().forEach(function (instance) {
        try { instance.destroy(); } catch (error) {}
      });
      return;
    }
    if (rootOrInstance && typeof rootOrInstance.destroy === 'function' && rootOrInstance.root) {
      rootOrInstance.destroy();
      return;
    }
    var scope = normalizeRoot(rootOrInstance);
    if (scope.__avariInstance) scope.__avariInstance.destroy();
  }

  function ensureInstance() {
    if (defaultInstance && !defaultInstance.__destroyed) return defaultInstance;
    return initRoot(normalizeRoot(), {});
  }

  var globalCopy = function (textOrElement, options) {
    return ensureInstance().copy(textOrElement, options);
  };

  var publicApi = {
    version: VERSION,
    init: init,
    destroy: destroy,
    theme: {
      apply: function (theme, persist) { return ensureInstance().theme.apply(theme, persist); },
      get: function () { return ensureInstance().theme.get(); }
    },
    sheets: {
      open: function (target, trigger) { return ensureInstance().sheets.open(target, trigger); },
      close: function (target) { return ensureInstance().sheets.close(target); },
      isOpen: function (target) { return ensureInstance().sheets.isOpen(target); }
    },
    selects: {
      enhance: function (root) { return ensureInstance().selects.enhance(root); }
    },
    tabs: {
      enhance: function (root) { return ensureInstance().tabs.enhance(root); }
    },
    slider: {
      create: function (element, options) { return ensureInstance().slider.create(element, options); },
      enhance: function (root) { return ensureInstance().slider.enhance(root); }
    },
    icons: {
      build: function (root) { return ensureInstance().icons.build(root); },
      sync: function (animate) { return ensureInstance().icons.sync(animate); }
    },
    toast: toastApi,
    copy: globalCopy,
    syncActiveIcons: function (animate) { return ensureInstance().syncActiveIcons(animate); },
    /* Backward-compatible aliases used by pattern controllers. */
    openSheet: function (sheet, trigger) { return ensureInstance().sheets.open(sheet, trigger); },
    closeSheet: function (sheet) { return ensureInstance().sheets.close(sheet); }
  };

  window.AvariUI = publicApi;

  function autoInit() {
    if (explicitInit) return;
    if (document.documentElement.getAttribute('data-avari-auto') === 'false') return;
    initRoot(document.documentElement, {});
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', autoInit);
  } else {
    autoInit();
  }
})();
