(function () {
  'use strict';

  var THEME_KEY = 'avari-theme';
  var root = document.documentElement;
  var reduceMotion = !!(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches);

  /* Theme switch */
  var themeButtons = Array.prototype.slice.call(document.querySelectorAll('[data-set-theme]'));
  function applyTheme(theme, persist) {
    if (['dark', 'light', 'fantasy'].indexOf(theme) === -1) return;
    root.dataset.theme = theme;
    themeButtons.forEach(function (button) {
      button.setAttribute('aria-pressed', String(button.dataset.setTheme === theme));
    });
    if (persist) {
      try { localStorage.setItem(THEME_KEY, theme); } catch (error) {}
    }
  }
  themeButtons.forEach(function (button) {
    button.addEventListener('click', function () { applyTheme(button.dataset.setTheme, true); });
  });
  try {
    var savedTheme = localStorage.getItem(THEME_KEY);
    if (savedTheme) applyTheme(savedTheme, false);
  } catch (error) {}
  try { localStorage.removeItem('avari-accent'); } catch (error) {}

  /* Key filters (personal cabinet) */
  var keyTabs = document.querySelector('[data-key-tabs]');
  if (keyTabs) {
    var keyButtons = Array.prototype.slice.call(keyTabs.querySelectorAll('[data-key-filter]'));
    var keyCards = Array.prototype.slice.call(document.querySelectorAll('[data-key-state]'));
    var keyEmpty = document.querySelector('[data-key-empty]');
    var keyIndicator = keyTabs.querySelector('.av-tabs__indicator');

    function moveIndicator() {
      if (!keyIndicator) return;
      var active = keyTabs.querySelector('[data-key-filter][aria-selected="true"]');
      if (!active) return;
      keyIndicator.style.width = active.offsetWidth + 'px';
      keyIndicator.style.transform = 'translateX(' + active.offsetLeft + 'px)';
      keyIndicator.classList.add('is-ready');
    }

    function applyFilter(filter, animate) {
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
        if (button.id) {
          var panel = document.getElementById(button.getAttribute('aria-controls'));
          if (panel) panel.setAttribute('aria-labelledby', button.id);
        }
      });
      keyCards.forEach(function (card) {
        var show = filter === 'all' || card.dataset.keyState === filter;
        card.hidden = !show;
        if (show) visible += 1;
      });
      if (keyEmpty) keyEmpty.hidden = visible !== 0;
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
    }

    function filterKeys(filter, animate) {
      applyFilter(filter, animate !== false);
    }

    keyTabs.addEventListener('click', function (event) {
      var button = event.target.closest('[data-key-filter]');
      if (button) filterKeys(button.dataset.keyFilter, true);
    });
    keyTabs.addEventListener('keydown', function (event) {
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
      filterKeys(keyButtons[next].dataset.keyFilter, true);
    });

    applyFilter('all', false);
    window.addEventListener('resize', moveIndicator);
    if (document.fonts && document.fonts.ready) {
      document.fonts.ready.then(moveIndicator);
    }
  }

  /* Segmented controls (demo) */
  Array.prototype.forEach.call(document.querySelectorAll('[data-segmented]'), function (group) {
    group.addEventListener('click', function (event) {
      var button = event.target.closest('button');
      if (!button || !group.contains(button)) return;
      Array.prototype.forEach.call(group.querySelectorAll('button'), function (item) {
        item.setAttribute('aria-pressed', String(item === button));
      });
    });
  });

  /* Sheets / modals */
  var lastTrigger = null;
  var scrollLocked = false;
  var previousBodyPaddingRight = '';

  function getSheet(id) { return document.getElementById(id); }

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
    var card = trigger && trigger.closest ? trigger.closest('[data-key-state]') : null;
    if (!card) return;
    var name = card.dataset.keyName || '';
    var protocol = card.dataset.keyProtocol || '';
    var server = card.dataset.keyServer || '';
    var traffic = card.dataset.keyTraffic || '';
    var activity = card.dataset.keyActivity || '';
    var status = card.dataset.keyStatus || '';

    if (sheet.id === 'config-sheet') {
      var configSub = sheet.querySelector('[data-config-target]');
      if (configSub) configSub.textContent = [name, protocol, server].filter(Boolean).join(' · ');
      var copyButton = sheet.querySelector('[data-config-copy]');
      if (copyButton) {
        copyButton.dataset.copy = 'avari://demo/profile/' + (name || 'key').toLowerCase().replace(/\s+/g, '-');
      }
    }

    if (sheet.id === 'pending-sheet') {
      var pendingSub = sheet.querySelector('[data-pending-target]');
      if (pendingSub) pendingSub.textContent = [name, protocol].filter(Boolean).join(' · ');
    }

    if (sheet.id === 'details-sheet') {
      var title = sheet.querySelector('[data-details-title]');
      var sub = sheet.querySelector('[data-details-sub]');
      if (title) title.textContent = name;
      if (sub) sub.textContent = protocol;
      var fields = { server: server, traffic: traffic, activity: activity, status: status };
      Object.keys(fields).forEach(function (key) {
        var field = sheet.querySelector('[data-detail="' + key + '"]');
        if (field) field.textContent = fields[key] || '—';
      });
    }
  }

  function closeSheet(sheet) {
    if (!sheet) return;
    sheet.classList.remove('is-open');
    sheet.setAttribute('aria-hidden', 'true');
    var overlay = document.getElementById(sheet.dataset.overlay || 'sheet-overlay');
    if (overlay) overlay.classList.remove('is-open');
    unlockScroll();
    if (lastTrigger && typeof lastTrigger.focus === 'function') lastTrigger.focus();
    lastTrigger = null;
  }

  function openSheet(sheet, trigger) {
    if (!sheet) return;
    var existing = document.querySelector('.av-sheet.is-open');
    if (existing && existing !== sheet) {
      existing.classList.remove('is-open');
      existing.setAttribute('aria-hidden', 'true');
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
    var focusable = sheet.querySelector('button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])');
    if (focusable) window.setTimeout(function () { focusable.focus(); }, 80);
  }

  Array.prototype.forEach.call(document.querySelectorAll('[data-sheet-open]'), function (trigger) {
    trigger.addEventListener('click', function (event) {
      var sheet = getSheet(trigger.dataset.sheetOpen);
      if (!sheet) return;
      event.preventDefault();
      openSheet(sheet, trigger);
    });
  });
  Array.prototype.forEach.call(document.querySelectorAll('[data-sheet-close]'), function (button) {
    button.addEventListener('click', function () { closeSheet(button.closest('.av-sheet')); });
  });
  Array.prototype.forEach.call(document.querySelectorAll('.av-overlay'), function (overlay) {
    overlay.addEventListener('click', function () {
      var sheet = document.querySelector('.av-sheet.is-open');
      if (sheet && (sheet.dataset.overlay || 'sheet-overlay') === overlay.id) closeSheet(sheet);
    });
  });
  document.addEventListener('keydown', function (event) {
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

  /* Active section in sidebar / bottom nav */
  Array.prototype.forEach.call(document.querySelectorAll('.av-nav a[href^="#"], .lk-bottom-nav a[href^="#"]'), function (link) {
    link.addEventListener('click', function () {
      if (link.hasAttribute('data-sheet-open')) return;
      var href = link.getAttribute('href');
      if (href.length > 1 && !document.querySelector(href)) return;
      Array.prototype.forEach.call(document.querySelectorAll('.av-nav a[href], .lk-bottom-nav a[href]'), function (item) {
        if (item.hasAttribute('data-sheet-open')) return;
        if (item.getAttribute('href') === href) item.setAttribute('aria-current', 'page');
        else item.removeAttribute('aria-current');
      });
    });
  });

  /* Demo payment form */
  Array.prototype.forEach.call(document.querySelectorAll('[data-pay-form]'), function (form) {
    form.addEventListener('submit', function (event) {
      event.preventDefault();
      var status = form.querySelector('[data-pay-status]');
      if (status) {
        status.hidden = false;
        status.textContent = 'Заявка отправлена на проверку. Сумма появится на балансе после одобрения администратора.';
      }
      var submit = form.querySelector('button[type="submit"]');
      if (submit) {
        submit.disabled = true;
        submit.textContent = 'На проверке';
      }
    });
  });

  /* Copy demo */
  Array.prototype.forEach.call(document.querySelectorAll('[data-copy]'), function (button) {
    button.addEventListener('click', function () {
      var text = button.dataset.copy || '';
      var label = button.querySelector('[data-copy-label]');
      var original = label ? label.textContent : button.textContent;
      function done() {
        if (label) label.textContent = 'Скопировано';
        else button.textContent = 'Скопировано';
        window.setTimeout(function () {
          if (label) label.textContent = original;
          else button.textContent = original;
        }, 1600);
      }
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text).then(done).catch(function () {});
      } else {
        done();
      }
    });
  });
})();
