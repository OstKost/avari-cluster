# Shared layouts and shells

## Personal cabinet shell (`design-system/personal-cabinet.html`)

- Desktop >= 1200: `.lk-shell` grid = sidebar 248px + main; `.lk-grid` inside main = feed max 640px + right rail 320px.
- 768-1199: sidebar hidden in favor of `.lk-topbar` with brand; rail moves under feed.
- < 768: single column, topbar, bottom navigation `.lk-bottom-nav`, horizontal snap key cards, bottom sheets.
- Sidebar includes brand, profile block, navigation, balance card, theme switch.
- Topbar is sticky 64px glass surface with API-node chip, notifications, avatar.

Representative shell source is in `design-system/personal-cabinet.html` lines 36-113 and 329-336. The full page source is:

```html
<!doctype html>
<html lang="ru" data-theme="dark">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Личный кабинет — Avari Cluster</title>
  <link rel="stylesheet" href="components/ui-kit.css">
  <script defer src="components/ui-kit.js"></script>
</head>
<body>
  <svg xmlns="http://www.w3.org/2000/svg" class="av-sr-only" aria-hidden="true" focusable="false">
    <symbol id="i-home" viewBox="0 0 24 24"><path d="M3 10.5 12 3l9 7.5V20a1 1 0 0 1-1 1h-5v-6H9v6H4a1 1 0 0 1-1-1z"/></symbol>
    <symbol id="i-key" viewBox="0 0 24 24"><circle cx="14" cy="10" r="4"/><path d="M10.5 13.5 4 20v2h3v-2h2v-2h2l1-1"/></symbol>
    <symbol id="i-plus" viewBox="0 0 24 24"><path d="M12 5v14M5 12h14"/></symbol>
    <symbol id="i-wallet" viewBox="0 0 24 24"><path d="M4 7a2 2 0 0 1 2-2h12v4M4 7v10a2 2 0 0 0 2 2h14V9H6a2 2 0 0 1-2-2Z"/><path d="M15.5 13.5h2.5"/></symbol>
    <symbol id="i-sliders" viewBox="0 0 24 24"><path d="M4 7h10M18 7h2M4 17h2M10 17h10M14 4v6M8 14v6"/></symbol>
    <symbol id="i-bell" viewBox="0 0 24 24"><path d="M6 9a6 6 0 1 1 12 0c0 5 2 5 2 7H4c0-2 2-2 2-7ZM10 20a2 2 0 0 0 4 0"/></symbol>
    <symbol id="i-server" viewBox="0 0 24 24"><path d="M5 4h14v6H5zM5 14h14v6H5zM8 7h.01M8 17h.01M16 7h.01M16 17h.01"/></symbol>
    <symbol id="i-laptop" viewBox="0 0 24 24"><path d="M5 5h14v10H5zM3 19h18l-2-4H5z"/></symbol>
    <symbol id="i-phone" viewBox="0 0 24 24"><path d="M8 3h8v18H8zM11 18h2"/></symbol>
    <symbol id="i-tablet" viewBox="0 0 24 24"><path d="M5 3h14v18H5zM10 18h4"/></symbol>
    <symbol id="i-globe" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c3 3 3 15 0 18M12 3c-3 3-3 15 0 18"/></symbol>
    <symbol id="i-clock" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/></symbol>
    <symbol id="i-shield" viewBox="0 0 24 24"><path d="M12 3 5 6v5c0 4.5 3 7.5 7 10 4-2.5 7-5.5 7-10V6z"/><path d="m9 12 2 2 4-4"/></symbol>
    <symbol id="i-alert" viewBox="0 0 24 24"><path d="M12 4 3 20h18zM12 9v5M12 17h.01"/></symbol>
    <symbol id="i-info" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01"/></symbol>
    <symbol id="i-download" viewBox="0 0 24 24"><path d="M12 4v11M8 11l4 4 4-4M5 20h14"/></symbol>
    <symbol id="i-copy" viewBox="0 0 24 24"><path d="M9 9h10v11H9zM5 15V4h10"/></symbol>
    <symbol id="i-arrow" viewBox="0 0 24 24"><path d="M5 12h14M13 6l6 6-6 6"/></symbol>
    <symbol id="i-card" viewBox="0 0 24 24"><path d="M3 6h18v12H3zM3 10h18"/></symbol>
    <symbol id="i-refresh" viewBox="0 0 24 24"><path d="M20 11a8 8 0 0 0-14-4L4 9M4 4v5h5M4 13a8 8 0 0 0 14 4l2-2M20 20v-5h-5"/></symbol>
    <symbol id="i-archive" viewBox="0 0 24 24"><path d="M4 7h16v4H4zM6 11v9h12v-9M9 15h6"/></symbol>
    <symbol id="i-close" viewBox="0 0 24 24"><path d="m6 6 12 12M18 6 6 18"/></symbol>
    <symbol id="i-chevron-left" viewBox="0 0 24 24"><path d="m14.5 6-6 6 6 6"/></symbol>
    <symbol id="i-chevron-right" viewBox="0 0 24 24"><path d="m9.5 6 6 6-6 6"/></symbol>
  </svg>

  <div class="lk-shell">
    <div class="lk-ambient" aria-hidden="true"></div>

    <aside class="lk-sidebar" aria-label="Личный кабинет">
      <div class="lk-sidebar__top">
        <a class="av-brand" href="#overview" aria-label="Avari, личный кабинет">
          <span class="av-brand__mark" aria-hidden="true">A</span>
          <span>AVARI<small>Личный кабинет</small></span>
        </a>
      </div>

      <div class="lk-profile">
        <span class="av-avatar" aria-hidden="true">А</span>
        <div class="lk-profile__info">
          <div class="lk-profile__name" title="Алексей">Алексей</div>
          <div class="lk-profile__meta">
            <span class="lk-profile__handle" title="@alexey">@alexey</span>
            <span class="av-badge av-badge--info" title="Роль: Стандарт">Стандарт</span>
          </div>
        </div>
      </div>

      <nav class="av-nav" aria-label="Разделы личного кабинета">
        <a class="av-nav__item" href="#overview" aria-current="page">
          <span class="av-nav-icon" data-nav-icon="home" aria-hidden="true"></span><span>Обзор</span>
        </a>
        <a class="av-nav__item" href="#keys">
          <span class="av-nav-icon" data-nav-icon="key" aria-hidden="true"></span><span>Мои ключи</span><span class="av-nav__badge">4</span>
        </a>
        <a class="av-nav__item" href="#create" data-sheet-open="create-sheet">
          <span class="av-nav-icon" data-nav-icon="plus" aria-hidden="true"></span><span>Создать ключ</span>
        </a>
        <a class="av-nav__item" href="#billing">
          <span class="av-nav-icon" data-nav-icon="wallet" aria-hidden="true"></span><span>Оплата</span>
        </a>
        <a class="av-nav__item" href="#settings" data-sheet-open="settings-sheet">
          <span class="av-nav-icon" data-nav-icon="sliders" aria-hidden="true"></span><span>Настройки</span>
        </a>
      </nav>

      <div class="lk-sidebar__spacer"></div>

      <div class="lk-sidebar__balance">
        <div class="av-balance">
          <span class="av-balance__label">Баланс</span>
          <span class="av-amount av-amount--md av-balance__value av-balance__value--negative">
            <strong>−100</strong>
            <svg class="av-currency" viewBox="0 0 64 64" aria-hidden="true"><path fill="currentColor" d="M10 10h44l-4 9H38v37H26V19H14z"/><path fill="currentColor" fill-opacity=".55" d="M10 52C20 34 36 24 56 16 44 27 30 39 20 55c-3-3-6-4-10-3z"/></svg>
          </span>
          <span class="av-balance__meta">Списание 1 января · 320 ₮</span>
        </div>
        <button class="av-btn av-btn--secondary av-btn--sm av-btn--full" type="button" data-sheet-open="pay-sheet">Пополнить баланс</button>
      </div>

      <div class="lk-sidebar__footer">
        <div class="av-theme-switch" role="group" aria-label="Тема оформления">
          <button type="button" data-set-theme="dark" aria-pressed="true">Dark</button>
          <button type="button" data-set-theme="light" aria-pressed="false">Light</button>
          <button type="button" data-set-theme="fantasy" aria-pressed="false">Fantasy</button>
        </div>
        <a class="av-btn av-btn--ghost av-btn--sm av-btn--full" href="#settings" data-sheet-open="settings-sheet">Настройки аккаунта</a>
      </div>
    </aside>

    <div class="lk-content">
      <header class="lk-topbar">
        <div class="lk-topbar__brand av-brand" aria-hidden="true">
          <span class="av-brand__mark">A</span><span>AVARI</span>
        </div>
        <div class="lk-topbar__title">Личный кабинет <span class="av-muted">/ Обзор</span></div>
        <div class="lk-topbar__actions">
          <span class="lk-api" title="Выбранный API-узел"><span class="lk-api__dot"></span><span>API · Узел A</span></span>
          <a class="av-btn av-btn--icon" href="#events" aria-label="События аккаунта">
            <svg class="av-icon"><use href="#i-bell"></use></svg>
          </a>
          <span class="av-avatar av-avatar--sm" aria-hidden="true">А</span>
        </div>
      </header>

      <main class="lk-grid">
        <div class="lk-feed">
          <div class="lk-greeting">
            <div>
              <p class="av-eyebrow" style="margin-bottom:8px;">Обзор</p>
              <h1>Привет, Алексей</h1>
              <p>Здесь ваши ключи, оплата и всё, что нужно для подключения.</p>
            </div>
            <span class="av-badge av-badge--success" title="Роль и доступ активны"><span class="av-badge__dot"></span>Доступ активен</span>
          </div>

          <section class="av-card av-card--glass lk-hero" id="overview" aria-labelledby="hero-title" data-hero>
            <span class="av-sr-only" data-hero-live aria-live="polite"></span>
            <div class="lk-hero__stage">
              <div class="lk-hero__viewport" data-hero-viewport>
                <div class="lk-hero__track" data-hero-track>
                  <article class="lk-hero__slide" data-hero-slide data-key-slide data-key-name="Ноутбук" data-key-protocol="AmneziaWG · Direct" data-key-server="Exit B · Финляндия" data-key-traffic="14,2 ГБ" data-key-activity="сегодня, 14:32" data-key-status="Применено" aria-labelledby="hero-title" aria-roledescription="слайд" aria-label="1 из 2">
                    <div class="lk-hero__body">
                      <div class="av-row av-between av-row--nowrap">
                        <span class="av-eyebrow">Активные подключения</span>
                        <span class="av-badge av-badge--success"><span class="av-badge__dot"></span>Применено</span>
                      </div>
                      <div>
                        <h2 class="lk-hero__title" id="hero-title">Ноутбук · AmneziaWG · Direct</h2>
                        <p class="av-muted av-small" style="margin-top:8px;">Узел-владелец Exit B · Финляндия. Последнее подтверждение — сегодня, 14:32.</p>
                      </div>
                      <div class="lk-hero__meta">
                        <span><svg class="av-icon av-icon--sm"><use href="#i-globe"></use></svg>Финляндия</span>
                        <span><svg class="av-icon av-icon--sm"><use href="#i-server"></use></svg>Exit B</span>
                        <span><svg class="av-icon av-icon--sm"><use href="#i-clock"></use></svg>обновлено 2 мин назад</span>
                        <span><svg class="av-icon av-icon--sm"><use href="#i-arrow"></use></svg>14,2 ГБ за месяц</span>
                      </div>
                      <div class="lk-hero__actions">
                        <button class="av-btn av-btn--primary" type="button" data-sheet-open="config-sheet">Получить конфигурацию</button>
                        <button class="av-btn av-btn--secondary" type="button" data-sheet-open="create-sheet">Создать ещё ключ</button>
                      </div>
                    </div>
                  </article>
                  <article class="lk-hero__slide" data-hero-slide data-key-slide data-key-name="Домашний ПК" data-key-protocol="AmneziaWG · Double Hop" data-key-server="Entry A → Exit B" data-key-traffic="6,8 ГБ" data-key-activity="вчера, 22:10" data-key-status="Применено" aria-labelledby="hero-title-2" aria-roledescription="слайд" aria-label="2 из 2" aria-hidden="true" inert>
                    <div class="lk-hero__body">
                      <div class="av-row av-between av-row--nowrap">
                        <span class="av-eyebrow">Активные подключения</span>
                        <span class="av-badge av-badge--success"><span class="av-badge__dot"></span>Применено</span>
                      </div>
                      <div>
                        <h2 class="lk-hero__title" id="hero-title-2">Домашний ПК · AmneziaWG · Double Hop</h2>
                        <p class="av-muted av-small" style="margin-top:8px;">Маршрут Entry A → Exit B. Последнее подтверждение — вчера, 22:10.</p>
                      </div>
                      <div class="lk-hero__meta">
                        <span><svg class="av-icon av-icon--sm"><use href="#i-globe"></use></svg>Финляндия</span>
                        <span><svg class="av-icon av-icon--sm"><use href="#i-server"></use></svg>Entry A → Exit B</span>
                        <span><svg class="av-icon av-icon--sm"><use href="#i-clock"></use></svg>обновлено вчера, 22:10</span>
                        <span><svg class="av-icon av-icon--sm"><use href="#i-arrow"></use></svg>6,8 ГБ за месяц</span>
                      </div>
                      <div class="lk-hero__actions">
                        <button class="av-btn av-btn--primary" type="button" data-sheet-open="config-sheet">Получить конфигурацию</button>
                        <button class="av-btn av-btn--secondary" type="button" data-sheet-open="create-sheet">Создать ещё ключ</button>
                      </div>
                    </div>
                  </article>
                </div>
              </div>
              <button class="lk-hero__nav lk-hero__nav--prev" type="button" data-hero-prev aria-label="Предыдущее подключение"><svg class="av-icon" aria-hidden="true"><use href="#i-chevron-left"></use></svg></button>
              <button class="lk-hero__nav lk-hero__nav--next" type="button" data-hero-next aria-label="Следующее подключение"><svg class="av-icon" aria-hidden="true"><use href="#i-chevron-right"></use></svg></button>
            </div>
            <div class="lk-hero__footer" aria-hidden="true">
              <span class="lk-hero__dots" data-hero-dots><span class="lk-hero__dot is-active"></span><span class="lk-hero__dot"></span></span>
              <span class="lk-hero__count" data-hero-count>1 / 2</span>
            </div>
          </section>

          <section aria-labelledby="keys-title" id="keys">
            <div class="lk-section-head">
              <h2 id="keys-title">Мои ключи</h2>
              <a href="#create" data-sheet-open="create-sheet">+ Создать ключ</a>
            </div>

            <div class="av-tabs" role="tablist" aria-label="Фильтр ключей" data-key-tabs style="margin:12px 0 14px;">
              <button class="av-tab" type="button" role="tab" id="tab-all" aria-selected="true" aria-controls="keys-list" data-key-filter="all">Все <span class="av-tab__count">4</span></button>
              <button class="av-tab" type="button" role="tab" id="tab-active" aria-selected="false" aria-controls="keys-list" data-key-filter="active" tabindex="-1">Активные <span class="av-tab__count">2</span></button>
              <button class="av-tab" type="button" role="tab" id="tab-pending" aria-selected="false" aria-controls="keys-list" data-key-filter="pending" tabindex="-1">Ожидают <span class="av-tab__count">1</span></button>
              <button class="av-tab" type="button" role="tab" id="tab-archived" aria-selected="false" aria-controls="keys-list" data-key-filter="archived" tabindex="-1">Архив <span class="av-tab__count">1</span></button>
              <span class="av-tabs__indicator" aria-hidden="true"></span>
            </div>

            <div class="lk-keys" id="keys-list" role="tabpanel" aria-labelledby="tab-all">
              <article class="av-key-card" data-key-state="active" data-key-name="Ноутбук" data-key-protocol="AmneziaWG · Direct" data-key-server="Exit B · Финляндия" data-key-traffic="14,2 ГБ" data-key-activity="сегодня, 14:32" data-key-status="Применено">
                <div class="av-key-card__head">
                  <div class="av-key-card__device">
                    <span class="av-key-card__icon" aria-hidden="true"><svg class="av-icon"><use href="#i-laptop"></use></svg></span>
                    <div>
                      <h3>Ноутбук</h3>
                      <p>AmneziaWG · Direct</p>
                    </div>
                  </div>
                  <span class="av-badge av-badge--success"><span class="av-badge__dot"></span>Применено</span>
                </div>
                <div class="av-key-card__meta">
                  <div><span>Сервер</span><strong>Exit B · Финляндия</strong></div>
                  <div><span>Трафик за месяц</span><strong>14,2 ГБ</strong></div>
                  <div><span>Последняя активность</span><strong>сегодня, 14:32</strong></div>
                </div>
                <div class="av-key-card__actions">
                  <button class="av-btn av-btn--primary av-btn--sm" type="button" data-sheet-open="config-sheet">Получить конфигурацию</button>
                  <button class="av-btn av-btn--ghost av-btn--sm" type="button" data-sheet-open="details-sheet">Открыть</button>
                </div>
              </article>

              <article class="av-key-card" data-key-state="active" data-key-name="Домашний ПК" data-key-protocol="AmneziaWG · Double Hop" data-key-server="Entry A → Exit B" data-key-traffic="6,8 ГБ" data-key-activity="вчера, 22:10" data-key-status="Применено">
                <div class="av-key-card__head">
                  <div class="av-key-card__device">
                    <span class="av-key-card__icon" aria-hidden="true"><svg class="av-icon"><use href="#i-laptop"></use></svg></span>
                    <div>
                      <h3>Домашний ПК</h3>
                      <p>AmneziaWG · Double Hop</p>
                    </div>
                  </div>
                  <span class="av-badge av-badge--success"><span class="av-badge__dot"></span>Применено</span>
                </div>
                <div class="av-key-card__meta">
                  <div><span>Маршрут</span><strong>Entry A → Exit B</strong></div>
                  <div><span>Трафик за месяц</span><strong>6,8 ГБ</strong></div>
                  <div><span>Последняя активность</span><strong>вчера, 22:10</strong></div>
                </div>
                <div class="av-key-card__actions">
                  <button class="av-btn av-btn--primary av-btn--sm" type="button" data-sheet-open="config-sheet">Получить конфигурацию</button>
                  <button class="av-btn av-btn--ghost av-btn--sm" type="button" data-sheet-open="details-sheet">Открыть</button>
                </div>
              </article>

              <article class="av-key-card" data-key-state="pending" data-key-name="iPhone" data-key-protocol="AmneziaWG · Direct" data-key-server="Exit B · Финляндия" data-key-traffic="0 ГБ" data-key-activity="создан сегодня, 14:20" data-key-status="Ожидает узел-владелец">
                <div class="av-key-card__head">
                  <div class="av-key-card__device">
                    <span class="av-key-card__icon" aria-hidden="true"><svg class="av-icon"><use href="#i-phone"></use></svg></span>
                    <div>
                      <h3>iPhone</h3>
                      <p>AmneziaWG · Direct</p>
                    </div>
                  </div>
                  <span class="av-badge av-badge--warning"><span class="av-badge__dot"></span>Ожидает узел-владелец</span>
                </div>
                <div class="av-key-card__meta">
                  <div><span>Сервер</span><strong>Exit B · Финляндия</strong></div>
                  <div><span>Создан</span><strong>сегодня, 14:20</strong></div>
                  <div><span>Статус</span><strong>Команда принята локально</strong></div>
                </div>
                <div class="av-key-card__note">
                  <svg class="av-icon av-icon--sm"><use href="#i-clock"></use></svg>
                  <span>Конфигурация станет доступна после подтверждения узла-владельца.</span>
                </div>
                <div class="av-key-card__actions">
                  <button class="av-btn av-btn--secondary av-btn--sm" type="button" data-sheet-open="pending-sheet">Проверить статус</button>
                </div>
              </article>

              <article class="av-key-card" data-key-state="archived" data-key-name="Планшет" data-key-protocol="AmneziaWG · Direct" data-key-server="Exit A · Нидерланды" data-key-traffic="—" data-key-activity="отключён 18 дек, 09:12" data-key-status="Архив">
                <div class="av-key-card__head">
                  <div class="av-key-card__device">
                    <span class="av-key-card__icon" aria-hidden="true"><svg class="av-icon"><use href="#i-tablet"></use></svg></span>
                    <div>
                      <h3>Планшет</h3>
                      <p>AmneziaWG · Direct</p>
                    </div>
                  </div>
                  <span class="av-badge av-badge--neutral"><svg class="av-icon av-icon--sm"><use href="#i-archive"></use></svg>Архив</span>
                </div>
                <div class="av-key-card__meta">
                  <div><span>Сервер</span><strong>Exit A · Нидерланды</strong></div>
                  <div><span>Отключён</span><strong>18 дек, 09:12</strong></div>
                  <div><span>Причина</span><strong>Смена роли</strong></div>
                </div>
                <div class="av-key-card__note">
                  <svg class="av-icon av-icon--sm"><use href="#i-info"></use></svg>
                  <span>Отключён после смены роли. Восстановление недоступно — запись оставлена для истории.</span>
                </div>
              </article>
            </div>

            <div class="lk-empty" data-key-empty hidden>
              <strong>В этом разделе пока нет ключей</strong>
              Создайте ключ или выберите другой фильтр.
            </div>
          </section>
        </div>

        <aside class="lk-rail" aria-label="Сводка">
          <section class="av-card" id="billing" aria-labelledby="rail-billing-title">
            <div class="av-card__head">
              <div>
                <h2 class="av-card__title" id="rail-billing-title">Оплата</h2>
                <p class="av-card__sub">Траффик · 1 января</p>
              </div>
              <span class="av-badge av-badge--warning">К оплате</span>
            </div>
            <div class="av-balance" style="margin-bottom:14px;">
              <span class="av-balance__label">Баланс</span>
              <span class="av-amount av-amount--md av-balance__value av-balance__value--negative">
                <strong>−100</strong>
                <svg class="av-currency" viewBox="0 0 64 64" aria-hidden="true"><path fill="currentColor" d="M10 10h44l-4 9H38v37H26V19H14z"/><path fill="currentColor" fill-opacity=".55" d="M10 52C20 34 36 24 56 16 44 27 30 39 20 55c-3-3-6-4-10-3z"/></svg>
              </span>
              <span class="av-balance__meta">Списание 1 января — 320 ₮</span>
            </div>
            <div class="av-progress-stack" aria-label="Структура начисления: профили 37,5%, серверы 37,5%, трафик 25%"><span></span><span></span><span></span></div>
            <div class="av-legend" style="margin-top:10px;">
              <span><i style="background:var(--color-chart-profile)"></i>Профили 37,5%</span>
              <span><i style="background:var(--color-action-secondary)"></i>Серверы 37,5%</span>
              <span><i style="background:var(--color-text-muted)"></i>Трафик 25%</span>
            </div>
            <button class="av-btn av-btn--primary av-btn--sm av-btn--full" type="button" data-sheet-open="pay-sheet" style="margin-top:16px;">Пополнить и посмотреть расчёт</button>
          </section>

          <section class="av-card" id="monitoring" aria-labelledby="rail-monitoring-title">
            <div class="av-card__head">
              <div>
                <h2 class="av-card__title" id="rail-monitoring-title">Доступные серверы</h2>
                <p class="av-card__sub">Базовый мониторинг</p>
              </div>
              <span class="av-badge av-badge--success">2 из 3</span>
            </div>
            <div class="lk-server-list">
              <div class="lk-server-row"><span><span class="lk-dot lk-dot--healthy"></span>Финляндия · Exit B</span><strong>Доступен</strong></div>
              <div class="lk-server-row"><span><span class="lk-dot lk-dot--healthy"></span>Нидерланды · Exit A</span><strong>Доступен</strong></div>
              <div class="lk-server-row"><span><span class="lk-dot lk-dot--warning"></span>Германия · Exit C</span><strong>Проверка</strong></div>
            </div>
            <p class="av-small av-muted" style="margin-top:12px;">Доступность показана по последним проверкам. Полные детали — в админке.</p>
          </section>

          <section class="av-card" id="events" aria-labelledby="rail-events-title">
            <div class="av-card__head">
              <div>
                <h2 class="av-card__title" id="rail-events-title">События</h2>
                <p class="av-card__sub">Последние изменения аккаунта</p>
              </div>
            </div>
            <div class="lk-event">
              <span class="lk-event__dot" aria-hidden="true"></span>
              <div><span>Роль «Стандарт» установлена</span><time datetime="2026-12-20T12:04">20 дек, 12:04</time></div>
            </div>
            <div class="lk-event">
              <span class="lk-event__dot lk-event__dot--info" aria-hidden="true"></span>
              <div><span>Платёж 500 ₮ отправлен на проверку</span><time datetime="2026-12-19T18:40">19 дек, 18:40</time></div>
            </div>
            <div class="lk-event">
              <span class="lk-event__dot" style="background: var(--color-status-neutral);" aria-hidden="true"></span>
              <div><span>Ключ «Планшет» отключён после смены роли</span><time datetime="2026-12-18T09:12">18 дек, 09:12</time></div>
            </div>
          </section>
        </aside>
      </main>
    </div>

    <nav class="lk-bottom-nav" aria-label="Основная навигация">
      <a href="#overview" aria-current="page"><span class="av-nav-icon" data-nav-icon="home" aria-hidden="true"></span><span>Обзор</span></a>
      <a href="#keys"><span class="av-nav-icon" data-nav-icon="key" aria-hidden="true"></span><span>Ключи</span></a>
      <a class="lk-bottom-nav__primary" href="#create" data-sheet-open="create-sheet"><span class="lk-bottom-nav__plus" aria-hidden="true"><span class="av-nav-icon" data-nav-icon="plus"></span></span><span>Создать</span></a>
      <a href="#billing"><span class="av-nav-icon" data-nav-icon="wallet" aria-hidden="true"></span><span>Оплата</span></a>
      <a href="#settings" data-sheet-open="settings-sheet"><span class="av-nav-icon" data-nav-icon="sliders" aria-hidden="true"></span><span>Профиль</span></a>
    </nav>
  </div>

  <div class="av-overlay" id="sheet-overlay" aria-hidden="true"></div>

  <section class="av-sheet av-sheet--desktop" id="config-sheet" role="dialog" aria-modal="true" aria-labelledby="config-sheet-title" aria-hidden="true" data-overlay="sheet-overlay">
    <div class="av-sheet__handle" aria-hidden="true"></div>
    <div class="av-sheet__head">
      <div>
        <h2 class="av-sheet__title" id="config-sheet-title">Получить конфигурацию</h2>
        <p class="av-sheet__sub" data-config-target>Ноутбук · AmneziaWG · Direct · Exit B</p>
      </div>
      <button class="av-btn av-btn--icon" type="button" aria-label="Закрыть" data-sheet-close><svg class="av-icon"><use href="#i-close"></use></svg></button>
    </div>
    <div class="av-notice" style="margin-bottom:16px;">
      <svg class="av-icon"><use href="#i-shield"></use></svg>
      <div><strong>Выдача с узла-владельца</strong>Конфигурация запрашивается напрямую у узла-владельца. Это демонстрационный экран без реального секрета.</div>
    </div>
    <div class="av-scan-placeholder" aria-hidden="true">QR-код<br>демо</div>
    <div class="av-sheet__actions">
      <button class="av-btn av-btn--primary" type="button"><svg class="av-icon av-icon--sm"><use href="#i-download"></use></svg>Скачать файл</button>
      <button class="av-btn av-btn--secondary" type="button" data-copy="avari://demo/profile/laptop" data-config-copy><svg class="av-icon av-icon--sm"><use href="#i-copy"></use></svg><span data-copy-label>Скопировать ссылку</span></button>
      <button class="av-btn av-btn--ghost" type="button" data-sheet-close>Закрыть</button>
    </div>
  </section>

  <section class="av-sheet av-sheet--desktop" id="pending-sheet" role="dialog" aria-modal="true" aria-labelledby="pending-sheet-title" aria-hidden="true" data-overlay="sheet-overlay">
    <div class="av-sheet__handle" aria-hidden="true"></div>
    <div class="av-sheet__head">
      <div>
        <h2 class="av-sheet__title" id="pending-sheet-title">Ожидает узел-владелец</h2>
        <p class="av-sheet__sub" data-pending-target>iPhone · AmneziaWG · Direct</p>
      </div>
      <button class="av-btn av-btn--icon" type="button" aria-label="Закрыть" data-sheet-close><svg class="av-icon"><use href="#i-close"></use></svg></button>
    </div>
    <div class="av-notice av-notice--warning" style="margin-bottom:16px;">
      <svg class="av-icon"><use href="#i-clock"></use></svg>
      <div><strong>Команда принята локально</strong>Узел-владелец ещё не подтвердил применение. Конфигурация станет доступна после подтверждения.</div>
    </div>
    <div class="av-sheet__actions">
      <button class="av-btn av-btn--secondary" type="button" data-sheet-close><svg class="av-icon av-icon--sm"><use href="#i-refresh"></use></svg>Проверить снова</button>
      <button class="av-btn av-btn--ghost" type="button" data-sheet-close>Закрыть</button>
    </div>
  </section>

  <section class="av-sheet av-sheet--desktop" id="pay-sheet" role="dialog" aria-modal="true" aria-labelledby="pay-sheet-title" aria-hidden="true" data-overlay="sheet-overlay">
    <div class="av-sheet__handle" aria-hidden="true"></div>
    <div class="av-sheet__head">
      <div>
        <h2 class="av-sheet__title" id="pay-sheet-title">Пополнить баланс</h2>
        <p class="av-sheet__sub">Валюта «Траффик» · списание раз в месяц</p>
      </div>
      <button class="av-btn av-btn--icon" type="button" aria-label="Закрыть" data-sheet-close><svg class="av-icon"><use href="#i-close"></use></svg></button>
    </div>
    <div class="av-notice" style="margin-bottom:16px;">
      <svg class="av-icon"><use href="#i-card"></use></svg>
      <div><strong>Как работает пополнение</strong>Вы отмечаете оплату, администратор проверяет её вручную. После одобрения сумма попадает на виртуальный баланс.</div>
    </div>
    <form class="av-stack" data-pay-form>
      <div class="av-field">
        <label for="pay-amount">Сумма пополнения, ₮</label>
        <input class="av-input av-nums" id="pay-amount" name="amount" type="number" min="10" step="10" value="500" inputmode="numeric">
        <span class="av-help">Начисления округляются до 10 ₮. Отрицательный баланс допустим.</span>
      </div>
      <div class="av-notice av-notice--success" data-pay-status hidden></div>
      <div class="av-sheet__actions" style="margin-top:4px;">
        <button class="av-btn av-btn--primary" type="submit">Отметить оплату</button>
        <button class="av-btn av-btn--ghost" type="button" data-sheet-close>Закрыть</button>
      </div>
    </form>
  </section>

  <section class="av-sheet av-sheet--desktop" id="create-sheet" role="dialog" aria-modal="true" aria-labelledby="create-sheet-title" aria-hidden="true" data-overlay="sheet-overlay">
    <div class="av-sheet__handle" aria-hidden="true"></div>
    <div class="av-sheet__head">
      <div>
        <h2 class="av-sheet__title" id="create-sheet-title">Создать ключ</h2>
        <p class="av-sheet__sub">Роль «Стандарт» · лимит 6 ключей</p>
      </div>
      <button class="av-btn av-btn--icon" type="button" aria-label="Закрыть" data-sheet-close><svg class="av-icon"><use href="#i-close"></use></svg></button>
    </div>
    <div class="av-stack">
      <div class="av-segmented av-segmented--primary" role="group" aria-label="Режим выбора" data-segmented>
        <button type="button" aria-pressed="false">Авто</button>
        <button type="button" aria-pressed="true">Эксперт</button>
      </div>
      <div class="av-field">
        <span class="av-field__label">Для чего нужен ключ</span>
        <div class="av-choice-list">
          <label class="av-choice"><input type="radio" name="scenario" value="reliable" checked><span><strong>Надёжный VPN (каскад)</strong><span>Double Hop через Entry и Exit</span></span></label>
          <label class="av-choice"><input type="radio" name="scenario" value="games"><span><strong>Для игр</strong><span>Минимальная задержка</span></span></label>
          <label class="av-choice"><input type="radio" name="scenario" value="social"><span><strong>Для соцсетей</strong><span>Стабильные соединения</span></span></label>
        </div>
      </div>
      <div class="av-field">
        <label for="create-country">Страна</label>
        <select class="av-select" id="create-country">
          <option>Финляндия</option>
          <option>Нидерланды</option>
          <option>Германия</option>
        </select>
        <span class="av-help">Показываются только серверы, доступные вашей роли.</span>
      </div>
      <div class="av-notice">
        <svg class="av-icon"><use href="#i-info"></use></svg>
        <div><strong>Лимит роли</strong>Активных и ожидающих ключей — 3 из 6. Следующий ключ будет создан в пределах лимита.</div>
      </div>
      <div class="av-sheet__actions" style="margin-top:4px;">
        <button class="av-btn av-btn--primary" type="button" data-sheet-close>Продолжить</button>
        <button class="av-btn av-btn--ghost" type="button" data-sheet-close>Отмена</button>
      </div>
    </div>
  </section>

  <section class="av-sheet av-sheet--desktop" id="details-sheet" role="dialog" aria-modal="true" aria-labelledby="details-sheet-title" aria-hidden="true" data-overlay="sheet-overlay">
    <div class="av-sheet__handle" aria-hidden="true"></div>
    <div class="av-sheet__head">
      <div>
        <h2 class="av-sheet__title" id="details-sheet-title" data-details-title>Ноутбук</h2>
        <p class="av-sheet__sub" data-details-sub>AmneziaWG · Direct</p>
      </div>
      <button class="av-btn av-btn--icon" type="button" aria-label="Закрыть" data-sheet-close><svg class="av-icon"><use href="#i-close"></use></svg></button>
    </div>
    <div class="av-detail-grid">
      <div><span>Сервер</span><strong data-detail="server">Exit B · Финляндия</strong></div>
      <div><span>Трафик за месяц</span><strong data-detail="traffic">14,2 ГБ</strong></div>
      <div><span>Последняя активность</span><strong data-detail="activity">сегодня, 14:32</strong></div>
      <div><span>Статус</span><strong data-detail="status">Применено</strong></div>
    </div>
    <div class="av-notice">
      <svg class="av-icon"><use href="#i-shield"></use></svg>
      <div><strong>Только ваши данные</strong>В карточке показываются метаданные ключа. Секреты выдаются отдельно с узла-владельца.</div>
    </div>
    <div class="av-sheet__actions">
      <button class="av-btn av-btn--ghost" type="button" data-sheet-close>Закрыть</button>
    </div>
  </section>

  <section class="av-sheet av-sheet--desktop" id="settings-sheet" role="dialog" aria-modal="true" aria-labelledby="settings-sheet-title" aria-hidden="true" data-overlay="sheet-overlay">
    <div class="av-sheet__handle" aria-hidden="true"></div>
    <div class="av-sheet__head">
      <div>
        <h2 class="av-sheet__title" id="settings-sheet-title">Профиль и оформление</h2>
        <p class="av-sheet__sub">Алексей · @alexey · роль «Стандарт»</p>
      </div>
      <button class="av-btn av-btn--icon" type="button" aria-label="Закрыть" data-sheet-close><svg class="av-icon"><use href="#i-close"></use></svg></button>
    </div>
    <div class="lk-profile" style="margin-bottom:16px;">
      <span class="av-avatar" aria-hidden="true">А</span>
      <div class="lk-profile__info">
        <div class="lk-profile__name" title="Алексей">Алексей</div>
        <div class="lk-profile__meta">
          <span class="lk-profile__handle" title="@alexey">@alexey</span>
          <span class="av-badge av-badge--info" title="Роль: Стандарт">Стандарт</span>
        </div>
      </div>
    </div>
    <div class="av-notice" style="margin-bottom:16px;">
      <svg class="av-icon"><use href="#i-key"></use></svg>
      <div><strong>Роль «Стандарт»</strong>Доступны серверы из списка. Лимит — 6 ключей; сверх лимита ключ создаётся черновиком и ждёт одобрения администратора.</div>
    </div>
    <div class="av-field" style="margin-bottom:16px;">
      <span class="av-field__label">Тема оформления</span>
      <div class="av-theme-switch" role="group" aria-label="Тема оформления">
        <button type="button" data-set-theme="dark" aria-pressed="true">Dark</button>
        <button type="button" data-set-theme="light" aria-pressed="false">Light</button>
        <button type="button" data-set-theme="fantasy" aria-pressed="false">Fantasy</button>
      </div>
      <span class="av-help">Основная тема — тёмная. Акцентная палитра зафиксирована: Tide.</span>
    </div>
    <div class="av-row av-between" style="margin-bottom:8px;">
      <span class="av-small">Уведомления в Telegram</span>
      <label class="av-switch"><input type="checkbox" checked><span class="av-switch__track"></span><span class="av-sr-only">Уведомления в Telegram</span></label>
    </div>
    <div class="av-sheet__actions">
      <button class="av-btn av-btn--ghost" type="button" data-sheet-close>Закрыть</button>
    </div>
  </section>
</body>
</html>

```

## Admin shell (`design-system/admin.html`)

- Desktop >= 1280: `.ad-shell` = sidebar 240px + main; `.ad-sidebar` sticky 100dvh; `.ad-topbar` sticky 64px glass; `.ad-content` max-width 1440px centered.
- 1024-1279: sidebar collapses to 72px, icons only with accessible labels/titles, badges positioned at icon corner.
- <= 1023: sidebar becomes fixed off-canvas drawer with backdrop, focus trap, Escape close, body scroll lock; topbar gets menu button; inline search becomes icon opening search sheet.
- Topbar: chosen API node select + connection status, search form (desktop) or search icon (mobile), new-request counter, unread notifications counter, admin profile button.
- Sections/routes rendered as panels with `data-admin-panel`: monitoring, requests, users, roles, keys, nodes, cascades, billing, settings. Default panel is monitoring. Navigation links update hash, aria-current and topbar title.
- Full source: `design-system/admin.html`. Admin UI Kit: `design-system/admin-ui-kit.html`.
