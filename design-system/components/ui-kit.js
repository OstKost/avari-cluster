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
    var keyEmptyTitle = keyEmpty ? keyEmpty.querySelector('[data-empty-title]') : null;
    var keyEmptyText = keyEmpty ? keyEmpty.querySelector('[data-empty-text]') : null;
    var keyReset = keyEmpty ? keyEmpty.querySelector('[data-key-reset]') : null;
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
    }

    function filterKeys(filter, animate) {
      applyFilter(filter, animate !== false);
    }

    keyTabs.addEventListener('click', function (event) {
      var button = event.target.closest('[data-key-filter]');
      if (button) filterKeys(button.dataset.keyFilter, true);
    });
    if (keyReset) {
      keyReset.addEventListener('click', function () {
        filterKeys('all', true);
        var allButton = keyButtons.filter(function (button) { return button.dataset.keyFilter === 'all'; })[0];
        if (allButton) allButton.focus();
      });
    }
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

  /* Active connections hero slider (personal cabinet) */
  var hero = document.querySelector('[data-hero]');
  if (hero) {
    var heroTrack = hero.querySelector('[data-hero-track]');
    var heroSlides = Array.prototype.slice.call(hero.querySelectorAll('[data-hero-slide]'));
    var heroPrev = hero.querySelector('[data-hero-prev]');
    var heroNext = hero.querySelector('[data-hero-next]');
    var heroDotsWrap = hero.querySelector('[data-hero-dots]');
    var heroCount = hero.querySelector('[data-hero-count]');
    var heroFooter = hero.querySelector('.lk-hero__footer');
    var heroLive = hero.querySelector('[data-hero-live]');
    var heroIndex = 0;

    if (heroTrack && heroSlides.length) {
      if (heroSlides.length <= 1) {
        if (heroPrev) heroPrev.hidden = true;
        if (heroNext) heroNext.hidden = true;
        if (heroFooter) heroFooter.hidden = true;
      } else {
        if (heroDotsWrap) {
          var existingDots = heroDotsWrap.querySelectorAll('.lk-hero__dot');
          if (existingDots.length !== heroSlides.length) {
            heroDotsWrap.innerHTML = '';
            heroSlides.forEach(function () {
              var dot = document.createElement('span');
              dot.className = 'lk-hero__dot';
              heroDotsWrap.appendChild(dot);
            });
          }
        }
      }

      var heroDots = Array.prototype.slice.call(hero.querySelectorAll('.lk-hero__dot'));

      var setHeroSlide = function (nextIndex, announce) {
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
        var activeTitle = activeSlide ? activeSlide.querySelector('.lk-hero__title') : null;
        if (activeTitle && activeTitle.id) hero.setAttribute('aria-labelledby', activeTitle.id);
        if (announce && heroLive) {
          var name = activeSlide && activeSlide.dataset ? activeSlide.dataset.keyName : '';
          heroLive.textContent = 'Подключение ' + (heroIndex + 1) + ' из ' + total + (name ? ': ' + name : '');
        }
      };

      var goHero = function (delta) {
        setHeroSlide(heroIndex + delta, true);
      };

      if (heroPrev) heroPrev.addEventListener('click', function () { goHero(-1); });
      if (heroNext) heroNext.addEventListener('click', function () { goHero(1); });
      [heroPrev, heroNext].forEach(function (button) {
        if (!button) return;
        button.addEventListener('keydown', function (event) {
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
      heroTrack.addEventListener('touchstart', function (event) {
        if (event.touches.length !== 1) {
          heroTouchX = null;
          heroTouchY = null;
          return;
        }
        heroTouchX = event.touches[0].clientX;
        heroTouchY = event.touches[0].clientY;
      }, { passive: true });
      heroTrack.addEventListener('touchend', function (event) {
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
    var card = trigger && trigger.closest ? trigger.closest('[data-key-state], [data-key-slide]') : null;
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
    var preferred = sheet.querySelector('[data-autofocus]');
    var fallback = sheet.querySelector('button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])');
    var focusable = preferred || fallback;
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

  /* Animated menu icons: trace on hover, fill + pop on active change */
  var SVG_NS = 'http://www.w3.org/2000/svg';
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
    Array.prototype.forEach.call(document.querySelectorAll('.av-nav-svg'), function (svg) {
      var link = svg.closest ? svg.closest('a, button') : null;
      var active = !!(link && link.getAttribute('aria-current') === 'page');
      setSvgActive(svg, active, animate);
    });
  }

  function buildNavIcons() {
    Array.prototype.forEach.call(document.querySelectorAll('[data-nav-icon]'), function (slot) {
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
      svg.innerHTML = spec(id);
      slot.appendChild(svg);
      var target = svg.closest('a, button') || slot;
      target.addEventListener('pointerenter', function (event) {
        if (event.pointerType !== 'mouse') return;
        runTrace(svg);
      });
    });
  }

  buildNavIcons();
  syncActiveIcons(false);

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
      syncActiveIcons(true);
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

  /* App-styled selects: custom listbox on tablet/desktop, native select on phones */
  var selectMedia = window.matchMedia ? window.matchMedia('(min-width: 768px)') : null;
  var selectControllers = [];
  var selectUid = 0;

  function isCustomSelectViewport() {
    return selectMedia ? selectMedia.matches : window.innerWidth >= 768;
  }

  function createCustomSelect(select, variant) {
    if (select.dataset.customSelectReady === '1') return null;
    select.dataset.customSelectReady = '1';
    var isChip = variant === 'chip';
    var chip = isChip ? select.closest('.ad-api') : null;
    if (isChip && !chip) {
      select.dataset.customSelectReady = '0';
      return null;
    }

    var uid = ++selectUid;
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
      var sheet = trigger.closest ? trigger.closest('.av-sheet') : null;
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

    trigger.addEventListener('click', function () {
      if (select.disabled) return;
      if (open) closeMenu(true);
      else openMenu(0);
    });

    trigger.addEventListener('keydown', function (event) {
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
      node.addEventListener('mousedown', function (event) { event.preventDefault(); });
      node.addEventListener('mouseenter', function () {
        if (!select.options[index].disabled) setActive(index, false);
      });
      node.addEventListener('click', function () { choose(index); });
    });

    select.addEventListener('change', onNativeChange);
    var form = select.closest ? select.closest('form') : null;
    if (form) form.addEventListener('reset', onFormReset);
    document.addEventListener('pointerdown', onDocumentPointerDown, true);
    window.addEventListener('resize', onResize);

    sync();

    return {
      destroy: function () {
        closeMenu(false);
        select.removeEventListener('change', onNativeChange);
        document.removeEventListener('pointerdown', onDocumentPointerDown, true);
        window.removeEventListener('resize', onResize);
        if (form) form.removeEventListener('reset', onFormReset);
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
      }
    };
  }

  var customSelectsActive = false;

  function initCustomSelects(force) {
    var next = isCustomSelectViewport();
    if (!force && next === customSelectsActive) return;
    selectControllers.forEach(function (controller) { controller.destroy(); });
    selectControllers = [];
    customSelectsActive = next;
    if (!next) return;
    Array.prototype.forEach.call(document.querySelectorAll('select.av-select, select.ad-api__select'), function (select) {
      var variant = select.classList.contains('ad-api__select') ? 'chip' : 'field';
      var controller = createCustomSelect(select, variant);
      if (controller) selectControllers.push(controller);
    });
  }

  function syncCustomSelectMode() { initCustomSelects(false); }

  initCustomSelects(true);
  window.addEventListener('resize', syncCustomSelectMode);
  if (selectMedia) {
    if (selectMedia.addEventListener) selectMedia.addEventListener('change', syncCustomSelectMode);
    else if (selectMedia.addListener) selectMedia.addListener(syncCustomSelectMode);
  }
  if (window.ResizeObserver) {
    var lastSelectViewportWidth = window.innerWidth;
    var selectResizeObserver = new ResizeObserver(function () {
      if (window.innerWidth === lastSelectViewportWidth) return;
      lastSelectViewportWidth = window.innerWidth;
      syncCustomSelectMode();
    });
    selectResizeObserver.observe(document.documentElement);
  }

  window.AvariUI = {
    openSheet: openSheet,
    closeSheet: closeSheet,
    syncActiveIcons: syncActiveIcons
  };
})();
