# Avari Cluster — дизайн-система

Статус: v1.0, зафиксировано 20.12.2026; дополнено 21.12.2026 (логотип Avari Keys v2.0, анимация воды, Desktop Admin, пакет `@avari/ui` и handoff).

## Быстрый вход

- **Правила для дизайна и агентов:** [MASTER.md](MASTER.md)
- **Пакет компонентов `@avari/ui`:** [package/README.md](package/README.md) — входы `index.css` / `core.js`, паттерны `admin.css`, `desktop.css`, `tma.css`, `mobile.css`, `example.html`; версия 1.0.0
- **Handoff для клиентской реализации:** [handoff/README.md](handoff/README.md) — API компонентов, состояния, адаптация, карта экранов и граница биллинга
- **Логотип Avari Keys v2.0 и анимация:** [brand.html](brand.html) — живой знак и слово `Avari.Keys` с анимацией воды, анатомия, размеры, пауза, палитра, три темы и правила.
- **Продуктовый бриф и интервью:** [product-brief.md](product-brief.md)
- **Формула оплаты:** [billing-model.md](billing-model.md)
- **Визуальная проверка:** [style-tile.html](style-tile.html) — откройте в браузере, переключайте темы и ширины 1024 / 768 / 375 px.
- **UI Kit личного кабинета:** [ui-kit.html](ui-kit.html) — компоненты, состояния и примеры с зафиксированной палитрой Tide.
- **Собранный личный кабинет:** [personal-cabinet.html](personal-cabinet.html) — адаптивный экран с фильтрами, шторками, биллингом и базовым мониторингом.
- **UI Kit админки:** [admin-ui-kit.html](admin-ui-kit.html) — мониторинг по зонам, заявки, пользователи, матрица ролей с редактированием, узлы, каскады, биллинг, подтверждения и состояния.
- **Собранный экран админки:** [admin.html](admin.html) — адаптивная админка с мониторингом по умолчанию, детальной проверкой, одобрением заявок, сменой ролей, биллингом и подтверждениями.
- **TMA-прототип:** [tma.html](tma.html) — Telegram Mini App: только пользовательские операции (подключения, ключи, оплата, базовый мониторинг), свайпы, нижние шторки и сценарий потери связи с API.
- **Спецификация TMA:** [tma-spec.md](tma-spec.md) — границы контура, каркас и safe-area, состояния, сценарий переключения API-узла и проверки.
- **Desktop Admin (после первого публичного релиза):** [desktop.html](desktop.html) — пост-релизный прототип удобной desktop-оболочки Web Admin без личного кабинета: оболочка окна, инспектор, операции, горячие клавиши, командная палитра, FR-12 и полный сценарий мониторинга; **не входит в первый публичный релиз**.
- **Спецификация Desktop Admin:** [desktop-spec.md](desktop-spec.md) — границы, плотность, адаптация окна, горячие клавиши, FR-12, состояния и проверки; статус — пост-релизный этап.
- **Mobile Client (черновик в бэклоге):** [mobile.html](mobile.html) — черновик-наработка: собственные профили, доступность, профиль и вход; бренд `Avari.Keys v2.0` подключён через пакет; **не входит в текущую приёмку**.
- **Спецификация Mobile Client:** [mobile-spec.md](mobile-spec.md) — статус черновика, допущения, каркас, состояния и открытые зависимости.
- **Критерии приёмки:** [acceptance.md](acceptance.md)

## Структура

```text
design-system/
├── MASTER.md                  # источник истины
├── product-brief.md           # интервью и продуктовые решения
├── billing-model.md           # формула, примеры, округление
├── acceptance.md              # чек-лист приёмки
├── foundations/               # цвет, типографика, сетка, отступы, движение, доступность
├── tokens/
│   ├── primitives.json
│   ├── semantic.json
│   ├── components.json
│   └── tokens.css             # точка входа для приложения
├── themes/
│   ├── dark.css               # тема по умолчанию
│   ├── light.css
│   └── fantasy.css
├── assets/
│   ├── avari-keys-mark.svg           # статический знак Avari Keys v2.0 (48 × 48)
│   ├── avari-keys-mark-animated.svg  # автономный знак с анимацией воды
│   └── traffic-currency.svg          # знак валюты «Траффик» (₮)
├── package/                    # пакет @avari/ui 1.0.0 (переиспользуемые входы)
│   ├── package.json
│   ├── README.md
│   ├── tokens.css / brand.css / core.css / index.css
│   ├── core.js                 # window.AvariUI: темы, шторки, селекты, вкладки, слайдер, иконки, toast, copy
│   ├── admin.css / desktop.css / tma.css / mobile.css
│   └── example.html            # демо только на входах пакета
├── handoff/                    # контракт для клиентской реализации
│   ├── README.md
│   ├── components-api.md       # API компонентов и паттернов
│   ├── states.md               # словарь состояний
│   ├── adaptation.md           # брейкпоинты, таблицы, safe-area, zoom
│   ├── screen-map.md           # карта экранов и компонентов, открытые зависимости
│   └── billing-boundary.md     # граница с биллингом
├── components/
│   ├── brand.css              # логотип Avari.Keys: знак, слово и анимация воды
│   ├── ui-kit.css             # общие компоненты и личный кабинет на токенах (входит в package/core.css)
│   ├── ui-kit.js              # legacy-ядро прототипов (заменено package/core.js)
│   ├── admin.css              # оболочка и паттерны админки (входит в package/admin.css)
│   ├── admin.js               # сценарии админки: зоны, матрица, заявки, биллинг
│   ├── tma.css                # каркас, safe-area, шторки и паттерны Telegram Mini App
│   ├── tma.js                 # TMA: разделы, связь с API, создание ключа, свайпы
│   ├── desktop.css            # Desktop Admin: оболочка окна, плотность, инспектор, палитра
│   ├── desktop.js             # Desktop: разделы, горячие клавиши, операции, FR-12
│   ├── mobile.css             # Mobile-черновик: каркас до 480px, safe-area, шторки
│   └── mobile.js              # Mobile-черновик: виды, вход/выход, экспорт, связь с API
├── brand.html                 # стенд логотипа и анимации Avari Keys v2.0
├── style-tile.html            # визуальный стенд
├── ui-kit.html                # UI Kit личного кабинета
├── personal-cabinet.html      # собранный адаптивный личный кабинет
├── admin-ui-kit.html          # UI Kit админки
├── admin.html                 # собранный адаптивный экран админки
├── tma.html                   # прототип Telegram Mini App
├── tma-spec.md                # спецификация Telegram Mini App
├── desktop.html               # прототип Desktop Admin
├── desktop-spec.md            # спецификация Desktop Admin
├── mobile.html                # черновик Mobile Client (в бэклоге)
└── mobile-spec.md             # спецификация Mobile-черновика
```

## Пакет компонентов и handoff

Прототипы переведены на входы [package/](package/README.md): общий базовый вход — `package/index.css` + `package/core.js`, контуры — `package/admin.css`, `package/desktop.css`, `package/tma.css`, `package/mobile.css` с reference-контроллерами `components/*.js`. Публичный API `window.AvariUI`, состояния, адаптация, карта экранов и граница с биллингом зафиксированы в [handoff/](handoff/README.md). Mobile Client остаётся черновиком в бэклоге и не входит в принятую область.

## Подключение токенов

```html
<link rel="stylesheet" href="design-system/tokens/tokens.css">
```

```html
<html data-theme="dark">  <!-- или light / fantasy -->
```

По умолчанию используется тёмная тема. Компоненты должны ссылаться на семантические переменные `--color-*`, `--space-*`, `--text-*`, `--radius-*`, `--duration-*`.

## Подключение логотипа

```html
<link rel="stylesheet" href="design-system/components/brand.css">
```

Подключайте `brand.css` после `tokens.css` или после `ui-kit.css`. Готовый компонент `.av-brand` содержит знак `.av-brand__mark`, слой воды `.av-brand__water`, слово `.av-brand__name[data-text="Avari.Keys"]` и акцент `.av-brand__accent`; подпись `v2.0 · Контекст` необязательна. Пример разметки и правила — в [brand.html](brand.html). Вода идёт за `--duration-brand` (7,2 с); при `prefers-reduced-motion: reduce` анимация статична.

## Superdesign

Файл `.superdesign/design-system.md` — ссылка на `design-system/MASTER.md`. Перед генерацией макетов в Superdesign используйте его как контекст дизайн-системы.
