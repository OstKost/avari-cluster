# @avari/ui — пакет компонентов Avari Cluster

Версия **1.0.0** · дизайн-система Avari Cluster · бренд **Avari.Keys v2.0**.

Пакет собирает переиспользуемые токены, бренд, общие компоненты и поведения на `tokens/tokens.css`, чтобы передать дизайнерское направление в клиентскую реализацию без копирования разметки из прототипов. Бизнес-логики биллинга в пакете нет — только презентационные элементы оплаты.

## Быстрый старт

Базовый вход — `index.css` (токены + бренд + core) и `core.js`. Для контура добавьте один вход паттерна:

```html
<!-- Web ЛК / общие компоненты -->
<link rel="stylesheet" href="design-system/package/index.css">
<script defer src="design-system/package/core.js"></script>

<!-- Web Admin -->
<link rel="stylesheet" href="design-system/package/admin.css">

<!-- TMA -->
<link rel="stylesheet" href="design-system/package/tma.css">

<!-- Desktop Admin -->
<link rel="stylesheet" href="design-system/package/desktop.css">

<!-- Mobile Client (черновик, в бэклоге) -->
<link rel="stylesheet" href="design-system/package/mobile.css">
```

Все входы паттернов уже включают `index.css` (токены, бренд и общие компоненты), поэтому подключать `index.css` отдельно не нужно. Для контроллеров паттернов (`components/admin.js`, `desktop.js`, `tma.js`, `mobile.js`) пакет предоставляет `window.AvariUI`.

Демо-страница пакета — [example.html](example.html): подключает только `index.css` и `core.js`, работает по HTTP и `file://`.

### Тема

```html
<html data-theme="dark"> <!-- dark по умолчанию; light / fantasy -->
```

Переключатели `[data-set-theme="dark|light|fantasy"]` и `AvariUI.theme.apply()` сохраняют выбор в `localStorage` (`avari-theme`) и обновляют `aria-pressed`.

### Явная и автоматическая инициализация

По умолчанию `core.js` сам инициализирует `document.documentElement` после разбора DOM — прототипам ничего вызывать не нужно. Для SPA / динамических контейнеров:

```js
const ui = AvariUI.init(rootElement, { themeKey: 'avari-theme' });
ui.destroy(); // снять слушатели и вернуть нативные контролы
```

Повторный `AvariUI.init()`/`AvariUI.init(root)` идемпотентен: дубли слушателей не создаются. Явный вызов отключает авто-инициализацию; `data-avari-auto="false"` на `<html>` отключает её без вызова `init`.

## Структура

| Файл | Назначение |
|---|---|
| `package.json` | локальные метаданные `@avari/ui@1.0.0`, `exports` и список входов |
| `tokens.css` | вход на `../tokens/tokens.css` (темы + семантические токены) |
| `brand.css` | вход на `../components/brand.css` (`Avari.Keys v2.0`) |
| `core.css` | вход на общие компоненты `../components/ui-kit.css` (токены приходят из его цепочки) |
| `index.css` | базовый вход: `tokens.css` + `brand.css` + `core.css` |
| `core.js` | публичный API `window.AvariUI`: темы, шторки, селекты, вкладки, слайдер, иконки, segmented, copy, toast |
| `example.html` | демо только на входах пакета |
| `admin.css` | вход Web Admin: `index.css` + `../components/admin.css` |
| `desktop.css` | вход Desktop Admin: `index.css` + `../components/desktop.css` |
| `tma.css` | вход Telegram Mini App: `index.css` + `../components/tma.css` |
| `mobile.css` | вход Mobile Client (черновик): `index.css` + `../components/mobile.css` |

Контроллеры паттернов остаются reference-реализациями в `../components/`: `admin.js` (Web Admin), `desktop.js` (Desktop Admin), `tma.js` (TMA), `mobile.js` (Mobile-черновик). Они используют `window.AvariUI` (`openSheet`, `closeSheet`, `syncActiveIcons`) и документированы в [handoff/components-api.md](../handoff/components-api.md).

## Ядро и паттерны

- **Ядро (`index.css` + `core.js`)** — переиспользуемые компоненты и поведения: темы, бренд, кнопки, поля, селекты (кастомный listbox на `≥ 768px`, нативный `select` на `< 768px`), вкладки/фильтры, segmented, switch, шторки с фокус-трапом, слайдер подключений, анимированные иконки навигации, copy, toast, состояния `loading / empty / error / stale`.
- **Паттерны (`admin.css`, `desktop.css`, `tma.css`, `mobile.css` + соответствующие JS)** — оболочки и сценарии конкретных контуров. Они не добавляют бизнес-правила в ядро и не заменяют токены. Desktop Admin вынесен за первый публичный релиз (пост-релизный прототип удобной desktop-оболочки Web Admin с теми же правами и входом, без ЛК); Mobile Client также вне первого релиза (черновик в бэклоге).
- **Биллинг** — вне пакета. Пакет содержит только презентационные элементы оплаты (сумма, `₮`, баланс, прогресс-структура, шторка оплаты). Формулы, округление, лимиты, стоимость серверов, перенос остатка и обработка платежей — отдельный поток; см. [handoff/billing-boundary.md](../handoff/billing-boundary.md) и [../billing-model.md](../billing-model.md).

## Публичный API `window.AvariUI`

| Метод | Назначение |
|---|---|
| `init(root, options)` | явная идемпотентная инициализация; `options`: `themeKey`, `persistTheme`, `restoreTheme`, `selectBreakpoint` |
| `destroy(root?)` / `instance.destroy()` | снять слушатели, вернуть select'ы, очистку SPA |
| `theme.apply(theme, persist?)`, `theme.get()` | применить/прочитать тему; событие `avari:change` |
| `sheets.open(target, trigger?)`, `sheets.close(target)`, `sheets.isOpen(target)` | шторки: фокус-трап, `Escape`, overlay, возврат фокуса, события `avari:sheet-open/close` |
| `selects.enhance(root?)` | прогрессивное усиление `select.av-select` / `select.ad-api__select` |
| `tabs.enhance(root?)` | `[data-key-tabs]` (фильтр карточек) и `[data-tabs]` (панели) |
| `slider.create(element, options?)`, `slider.enhance(root?)` | слайдер подключений `[data-hero]`; кнопки, стрелки, свайп, `inert`/`aria-hidden` |
| `icons.build(root?)`, `icons.sync(animate?)` | сборка и активация анимированных nav-иконок |
| `toast.show(message, options?)`, `toast.hide()` | краткое подтверждение; событие `avari:result` |
| `copy(textOrElement, options?)` | буфер обмена + `[data-copy]`; событие `avari:result` |

События — всплывающие `CustomEvent`: `avari:sheet-open`, `avari:sheet-close`, `avari:change`, `avari:result`. Нативные `change`/`submit` не отменяются. Контракт компонентов, состояний, адаптации и карты экранов — в [handoff/](../handoff/README.md).

## Версионирование

- Версия пакета — semantic versioning в `package.json` (`MAJOR.MINOR.PATCH`).
- `MAJOR` — несовместимые изменения классов, `data-*`, API или событий; `MINOR` — новые компоненты/паттерны и обратно совместимые API; `PATCH` — визуальные и документационные исправления без смены контракта.
- Изменения контракта компонентов, состояний или API сопровождаются обновлением `handoff/components-api.md`, `states.md` и `acceptance.md`. Идентификаторы FR/OQ/ADR/M/POC не перенумеровываются.
- Паттерны и контуры развиваются отдельно; общий `core` не должен получать правила конкретного контура или биллинга.

## Проверка

- `example.html` проверяется по HTTP и `file://` на `320 / 375 / 768 / 1440 px`, в темах `dark / light / fantasy`, без горизонтальной прокрутки и ошибок консоли.
- API: темы, шторки (`Escape`, фокус-трап, возврат фокуса), кастомный/нативный select на `768px`, вкладки, слайдер, copy, toast, повторный `init()` и `destroy()`.
- Прототипы после перевода на `package/core.js`: ключевые сценарии ЛК, админки, TMA, Desktop и Mobile, три темы, ширины, длинные строки, клавиатура, `prefers-reduced-motion`, 0 ошибок консоли.
- В пакете и `handoff/` нет формул и параметров биллинга.
