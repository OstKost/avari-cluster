(function () {
  'use strict';

  var THEME_KEY = 'avari-theme';
  var ACCENT_KEY = 'avari-accent';
  var root = document.documentElement;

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

  /* Accent combination switch */
  var accentButtons = Array.prototype.slice.call(document.querySelectorAll('[data-set-accent]'));
  function applyAccent(accent, persist) {
    if (['fleet', 'ember', 'amber', 'tide'].indexOf(accent) === -1) return;
    root.dataset.accent = accent;
    accentButtons.forEach(function (button) {
      button.setAttribute('aria-pressed', String(button.dataset.setAccent === accent));
    });
    if (persist) {
      try { localStorage.setItem(ACCENT_KEY, accent); } catch (error) {}
    }
  }
  accentButtons.forEach(function (button) {
    button.addEventListener('click', function () { applyAccent(button.dataset.setAccent, true); });
  });
  try {
    var savedAccent = localStorage.getItem(ACCENT_KEY);
    applyAccent(savedAccent || 'fleet', false);
  } catch (error) {
    applyAccent('fleet', false);
  }

  /* Key filters (personal cabinet) */
  var keyTabs = document.querySelector('[data-key-tabs]');
  if (keyTabs) {
    var keyButtons = Array.prototype.slice.call(keyTabs.querySelectorAll('[data-key-filter]'));
    var keyCards = Array.prototype.slice.call(document.querySelectorAll('[data-key-state]'));
    var keyEmpty = document.querySelector('[data-key-empty]');
    function filterKeys(filter) {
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
    }
    keyTabs.addEventListener('click', function (event) {
      var button = event.target.closest('[data-key-filter]');
      if (button) filterKeys(button.dataset.keyFilter);
    });
    keyTabs.addEventListener('keydown', function (event) {
      if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
      var current = keyButtons.findIndex(function (button) { return button.getAttribute('aria-selected') === 'true'; });
      if (current < 0) current = 0;
      var next = current;
      if (event.key === 'ArrowLeft') next = (current - 1 + keyButtons.length) % keyButtons.length;
      if (event.key === 'ArrowRight') next = (current + 1) % keyButtons.length;
      if (event.key === 'Home') next = 0;
      if (event.key === 'End') next = keyButtons.length - 1;
      event.preventDefault();
      keyButtons[next].focus();
      filterKeys(keyButtons[next].dataset.keyFilter);
    });
    filterKeys('all');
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
  function getSheet(id) { return document.getElementById(id); }
  function closeSheet(sheet) {
    if (!sheet) return;
    sheet.classList.remove('is-open');
    sheet.setAttribute('aria-hidden', 'true');
    var overlay = document.getElementById(sheet.dataset.overlay || 'sheet-overlay');
    if (overlay) overlay.classList.remove('is-open');
    document.body.style.overflow = '';
    if (lastTrigger && typeof lastTrigger.focus === 'function') lastTrigger.focus();
    lastTrigger = null;
  }
  function openSheet(sheet, trigger) {
    if (!sheet) return;
    lastTrigger = trigger || document.activeElement;
    sheet.classList.add('is-open');
    sheet.setAttribute('aria-hidden', 'false');
    var overlay = document.getElementById(sheet.dataset.overlay || 'sheet-overlay');
    if (overlay) overlay.classList.add('is-open');
    document.body.style.overflow = 'hidden';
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
    if (event.key !== 'Escape') return;
    var sheet = document.querySelector('.av-sheet.is-open');
    if (sheet) closeSheet(sheet);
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
      var original = button.textContent;
      function done() {
        button.textContent = 'Скопировано';
        window.setTimeout(function () { button.textContent = original; }, 1600);
      }
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text).then(done).catch(function () {});
      } else {
        done();
      }
    });
  });
})();
