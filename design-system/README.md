# Avari Cluster — дизайн-система

Статус: v1.0, зафиксировано 20.12.2026; дополнено 21.12.2026 (логотип Avari Keys v2.0, анимация воды и Desktop Admin).

## Быстрый вход

- **Правила для дизайна и агентов:** [MASTER.md](MASTER.md)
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
- **Desktop Admin:** [desktop.html](desktop.html) — отдельный desktop-контур без личного кабинета: оболочка окна, инспектор, операции, горячие клавиши, командная палитра, FR-12 и полный сценарий мониторинга.
- **Спецификация Desktop Admin:** [desktop-spec.md](desktop-spec.md) — границы, плотность, адаптация окна, горячие клавиши, FR-12, состояния и проверки.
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
├── components/
│   ├── brand.css              # логотип Avari.Keys: знак, слово и анимация воды
│   ├── ui-kit.css             # общие компоненты и личный кабинет на токенах
│   ├── ui-kit.js              # темы, фильтры, шторки, анимированные иконки
│   ├── admin.css              # оболочка и паттерны админки
│   ├── admin.js               # сценарии админки: зоны, матрица, заявки, биллинг
│   ├── tma.css                # каркас, safe-area, шторки и паттерны Telegram Mini App
│   ├── tma.js                 # TMA: разделы, связь с API, создание ключа, свайпы
│   ├── desktop.css            # Desktop Admin: оболочка окна, плотность, инспектор, палитра
│   └── desktop.js             # Desktop: разделы, горячие клавиши, операции, FR-12
├── brand.html                 # стенд логотипа и анимации Avari Keys v2.0
├── style-tile.html            # визуальный стенд
├── ui-kit.html                # UI Kit личного кабинета
├── personal-cabinet.html      # собранный адаптивный личный кабинет
├── admin-ui-kit.html          # UI Kit админки
├── admin.html                 # собранный адаптивный экран админки
├── tma.html                   # прототип Telegram Mini App
├── tma-spec.md                # спецификация Telegram Mini App
├── desktop.html               # прототип Desktop Admin
└── desktop-spec.md            # спецификация Desktop Admin
```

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
