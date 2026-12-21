# API компонентов `@avari/ui`

Контракт компонентов дизайн-системы Avari Cluster. Все классы и поведения работают на `design-system/tokens/tokens.css`. Примеры — в [package/example.html](../package/example.html), [ui-kit.html](../ui-kit.html), [admin-ui-kit.html](../admin-ui-kit.html), [personal-cabinet.html](../personal-cabinet.html), [tma.html](../tma.html), [desktop.html](../desktop.html), [mobile.html](../mobile.html).

## 0. Общие правила и JS API

- **Пространство имён:** общие компоненты — `.av-*`, ЛК — `.lk-*`, Web Admin — `.ad-*`, TMA — `.tma-*`, Desktop — `.dt-*`, Mobile-черновик — `.mb-*`.
- **Токены:** цвета, отступы, радиусы, тени, длительности и типошкала берутся только из `tokens/tokens.css` (семантические `--color-*`, `--space-*`, `--text-*`, `--radius-*`, `--duration-*`, `--ease-*`). Hex и произвольные px в компонентах не задаются; `color-mix()` на токенах допустим.
- **Состояния:** default / hover / focus-visible / active / disabled / loading / error. Фокус — `outline: 2px solid var(--color-focus-ring)` или `box-shadow: var(--shadow-focus)`; фокус не отключается. Статус передаётся текстом и формой, не только цветом.
- **Длинные строки:** у контейнеров `min-width: 0` и `minmax(0, 1fr)`, у текстовых значений `overflow-wrap: anywhere`; у бейджей, кнопок действий и вкладок `word-break: normal; hyphens: manual` — перенос только по пробелам; короткие подписи в таблицах остаются в одну строку.
- **Касания:** интерактивные цели ≥ `44×44 CSS px` (на coarse/мобильных — медиа-правила и расширенные `::after`-области у компактных кнопок).
- **Reduced motion:** при `prefers-reduced-motion: reduce` отключаются вода бренда, вращение Priority-кнопки, дрейф фона, shimmer skeleton, переходы шторок/тостов и reveal-сдвиги; сценарии, свайпы и фокус работают.

### `window.AvariUI`

| Метод | Аргументы | Поведение |
|---|---|---|
| `init(root?, options?)` | `root` — элемент/селектор (по умолчанию `document.documentElement`); `options`: `themeKey`, `persistTheme`, `restoreTheme`, `selectBreakpoint` | Идемпотентная инициализация; возвращает API экземпляра с `destroy()`. Повторный вызов для того же root возвращает существующий экземпляр. Явный вызов отключает авто-инициализацию |
| `destroy(root?)` / `instance.destroy()` | `root` или экземпляр | Снимает слушатели, закрывает открытые шторки/снимает scroll-lock, возвращает нативные `select`, удаляет собранные иконки, очищает таймеры. После `destroy()` можно вызвать `init()` снова |
| `theme.apply(theme, persist?)` | `dark \| light \| fantasy`; `persist` по умолчанию `true` | Ставит `data-theme` на `<html>`, синхронизирует `aria-pressed` всех `[data-set-theme]`, сохраняет в `localStorage`(`themeKey`). Событие `avari:change` `{type:'theme', value, previous}` |
| `theme.get()` | — | Текущая тема из `data-theme` (по умолчанию `dark`) |
| `sheets.open(target, trigger?)` | элемент или `id` шторки; триггер для возврата фокуса | Открывает шторку, подложку, блокирует скролл, заполняет демо-привязки, ставит фокус через 80 ms (`[data-autofocus]` или первый фокусируемый). Событие `avari:sheet-open` `{sheet, id, trigger}` |
| `sheets.close(target)` | элемент или `id` | Закрывает шторку и подложку, разблокирует скролл, возвращает фокус на триггер. Событие `avari:sheet-close` `{sheet, id, returnTo}` |
| `sheets.isOpen(target)` | элемент или `id` | `boolean` |
| `selects.enhance(root?)` | область | Прогрессивно усиливает `select.av-select` и `select.ad-api__select` на `≥ 768px` (кастомный combobox/listbox) и возвращает нативные `select` на `< 768px`; повторный вызов не дублирует контролы |
| `tabs.enhance(root?)` | область | Инициализирует `[data-key-tabs]` (фильтр карточек) и `[data-tabs]` (вкладки-панели) |
| `slider.create(element, options?)` | `[data-hero]` или селектор | Создаёт/возвращает контроллер `{element, next(), prev(), goTo(i), getIndex(), getTotal(), destroy()}` |
| `slider.enhance(root?)` | область | Создаёт слайдеры для всех `[data-hero]` |
| `icons.build(root?)` | область | Строит SVG для `[data-nav-icon]`; повторно не дублирует уже собранные |
| `icons.sync(animate?)` | — | Синхронизирует активное состояние иконок по `aria-current="page"` |
| `toast.show(message, options?)` | `options`: `duration` (по умолчанию 2400 ms), `kind` | Показывает/обновляет `.av-toast` (`role="status" aria-live="polite"`), создаёт его при необходимости. Событие `avari:result` `{type:'toast', message, kind}` |
| `toast.hide()` | — | Скрывает toast и очищает таймеры |
| `copy(textOrElement, options?)` | строка или элемент с `data-copy`; `options`: `trigger`, `toast` | Копирует в буфер (с fallback через `textarea` + `execCommand`), меняет `[data-copy-label]` на «Скопировано» на 1,6 с. Возвращает `Promise<boolean>`. Событие `avari:result` `{type:'copy', ok, text}` |
| `syncActiveIcons(animate?)`, `openSheet(...)`, `closeSheet(...)` | — | Совместимые алиасы для reference-контроллеров паттернов (`components/*.js`) |

**События** — всплывающие `CustomEvent`:

| Событие | Где | `detail` |
|---|---|---|
| `avari:sheet-open` | шторка | `{ sheet, id, trigger }` |
| `avari:sheet-close` | шторка | `{ sheet, id, returnTo }` |
| `avari:change` | `html` (тема), селект/поле/switch/choice, `[data-key-tabs]`, `[data-tabs]`, `[data-segmented]`, слайдер | `{ type, name?, value, previous?, index?, total?, slideName? }` |
| `avari:result` | toast (на `html`), copy-триггер, демо-форма оплаты | `{ type, ok?, message?, kind?, text?, status? }` |

**Нативные события:** `select`/`input`/`textarea`/checkbox продолжают испускать нативные `change`/`input`; `change` не отменяется. После нативного `change` дополнительно всплывает `avari:change` (для `select.av-select`, `select.ad-api__select`, `.av-switch input`, `.av-choice input`, `input.av-input`, `textarea.av-textarea`). `[data-pay-form]` перехватывает `submit` только как презентационный демо-хук (показывает `[data-pay-status]` и меняет кнопку на «На проверке»); бизнес-логики оплаты нет.

**Автоинициализация:** `core.js` вызывает инициализацию на `document.documentElement`, если на `<html>` не стоит `data-avari-auto="false"` и не было явного `AvariUI.init(...)`.

---

## 1. Токены, темы и foundations

- **Вход:** `package/index.css` → `tokens/tokens.css` → `themes/dark.css`, `themes/light.css`, `themes/fantasy.css`. Тема задаётся `<html data-theme="dark|light|fantasy">`, по умолчанию `dark`.
- **Ключевые группы токенов:** поверхности `--color-bg-canvas`, `--color-bg-subtle`, `--color-surface-default/raised/overlay/hover/selected`, `--color-glass-bg/border`; текст `--color-text-primary/secondary/muted/disabled/link`; действия `--color-action-primary*`, `--color-action-on-primary`, `--color-fx-hover/loading/attention`; статусы `--color-status-success/warning/danger/info/neutral` и их `-soft`; зоны `--color-monitoring-critical/warning/healthy`; радиусы `--radius-xs…2xl/full`; отступы `--space-1…13`; длительности `--duration-*`; кривые `--ease-*`; `--duration-brand` (7,2 с); `--color-focus-ring`; тени `--shadow-sm/md/lg/focus`; z-index `--z-sticky/dropdown/overlay/modal/toast`.
- **Типографика:** `--font-display` (Manrope) — заголовки/бренд, `--font-body` (Inter) — интерфейс, `--font-mono` (JetBrains Mono) — ID, метки, технические значения. Шкала `--text-xs…5xl`, `--weight-*`, `--tracking-*`, `--leading-*`.
- **Переключение темы:** `.av-theme-switch` (`role="group" aria-label="Тема оформления"`) с кнопками `<button type="button" data-set-theme="dark" aria-pressed="true">Dark</button>`. `AvariUI.theme.apply()` обновляет все переключатели на странице. `prefers-reduced-motion` сокращает `--duration-*` до `1ms`.
- **Пример:** [style-tile.html](../style-tile.html), [brand.html](../brand.html), [package/example.html](../package/example.html).

## 2. Бренд Avari.Keys v2.0

**Назначение:** фирменный знак и слово в шапках, сайдбарах, TMA/Mobile/Desktop и на стенде бренда.

**Разметка:**

```html
<a class="av-brand" href="..." aria-label="Avari Keys v2.0 — контекст">
  <span class="av-brand__mark" aria-hidden="true"><span class="av-brand__water"></span></span>
  <span class="av-brand__text">
    <span class="av-brand__name" data-text="Avari.Keys">Avari<span class="av-brand__accent">.Keys</span></span>
    <small>v2.0 · Контекст</small>
  </span>
</a>
```

- **Обязательные части:** `.av-brand`, `.av-brand__mark` с `.av-brand__water`, `.av-brand__name[data-text="Avari.Keys"]`, `.av-brand__accent` вокруг `.Keys`; `small` необязательна. Для некликабельного стенда допустим `<div>`.
- **Размеры:** через локальные переменные `--av-brand-mark-size` (по умолчанию `34px`), `--av-brand-word-size` (`21px`), `--av-brand-caption-size` (`10px`), `--av-brand-gap` (`10px`). В интерфейсе знак `26–34px` (TMA/Mobile `32px`, Desktop `26px`), на стенде `48/64px`. Минимум знака в интерфейсе — `22–26px`.
- **Варианты контекста:** `small` — `v2.0 · Личный кабинет` / `v2.0 · UI Kit` / `v2.0 · Mini App` / `v2.0 · Mobile` / `v2.0 · Desktop Admin`; в компактной шапке `small` можно скрыть или оставить.
- **Состояния:** ссылка `a.av-brand:hover` даёт мягкое свечение контура знака без подъёма; фокус — общее кольцо; вода идёт постоянно за `--duration-brand` (`7,2s linear infinite`) двумя слоями (глубокий синий и светящийся гребень) по маске буквы и `background-clip: text`; при `prefers-reduced-motion: reduce` — статична. Знак не перекрашивается темами (фиксированные `--color-brand-mark-*`), слово и `.Keys` следуют теме (`--color-brand-word`, `--color-brand-accent`).
- **ARIA/клавиатура:** ссылка имеет `aria-label` или доступное слово; декоративные слои `aria-hidden="true"`. Вода — единственный допустимый бесконечный цикл в админке.
- **Адаптация/строки:** `min-width: 0; max-width: 100%`; слово `white-space: nowrap`, на очень узком экране допустимо скрыть `small`/сжать за счёт переменных; заголовки контекста не ломают строку знака.
- **Пример:** [brand.html](../brand.html), `personal-cabinet.html`, `admin.html`, `tma.html`, `desktop.html`, `mobile.html`.

## 3. Кнопки

**Классы:** `.av-btn` (база: `inline-flex`, `min-height` 44 px, радиус `var(--radius-sm)`, перенос по словам), `.av-btn--primary`, `--secondary`, `--ghost`, `--soft`, `--danger`, `--priority`, `--sm` (мин. 36 px), `--lg` (48 px), `--full` (100% ширины), `--icon` (44×44 круг), иконочные модификаторы `--icon-info` / `--icon-attention` / `--icon-success` / `--icon-danger` / `--icon-neutral`.

| Вариант | Когда |
|---|---|
| `--primary` | Одно основное действие на шаг; фон `--color-action-primary` |
| `--secondary` | Альтернативное действие с границей |
| `--ghost` | Третьестепенное/отмена без фона |
| `--soft` | Мягкое акцентное действие (`--color-fx-hover`) |
| `--danger` | Необратимое/опасное действие; только с подтверждением |
| `--priority` | Одно особо важное действие на экран (например, подтверждение оплаты); в покое как Primary, при hover/focus-visible вращается conic-градиент Tide (`--duration-spin`, 4s) и свечение; при reduced motion кольцо статично |
| `--icon` | Только иконка: обязателен `aria-label`, область 44×44; цвет hover задаётся `--icon-hover-color` (Tide — общие/заявки, внимание — уведомления, успех — пополнение, danger — опасные, neutral — текст) |

- **Состояния:** `:hover` — цвет/свечение без `translateY`; `:active` — `translateY(1px)`; `:disabled`/`aria-disabled="true"` — `opacity: .48`, `cursor: not-allowed`, `pointer-events: none`; загрузка — `<span class="av-btn__spinner" aria-hidden="true"></span>` + текст («Проверяем…»), кнопка `disabled`. Ошибка кнопки не заменяет inline-сообщение рядом.
- **ARIA/клавиатура:** нативный `<button type="button">` для действий, `<a>` для перехода; `Enter`/`Space` работают нативно; иконочная кнопка имеет `aria-label`; `aria-expanded`/`aria-controls` у триггеров поповеров/шторок; переключатели темы — `aria-pressed`.
- **Адаптация/строки:** на мобильном `min-height: 44px` для `.av-btn--sm` и `.av-theme-switch button`; в таблицах кнопки не переносятся внутри слова; текст кнопок переносится только по границам слов.
- **Пример:** [ui-kit.html#actions](../ui-kit.html), [package/example.html](../package/example.html).

## 4. Поля, input, select, textarea, поиск

- **`.av-field`** — сетка `label + control + help/error`, `gap: 8px`, `min-width: 0`; `label`/`.av-field__label` — постоянная подпись (`--text-sm`, 500). Placeholder — только пример, не замена label.
- **`.av-input`, `.av-select`, `.av-textarea`** — высота 44 px, padding `10px 12px`, радиус `var(--radius-md)`, фон `--color-surface-raised`, граница `--color-border-default`, `color: var(--color-text-primary)`; `:hover` — `--color-border-strong`; `:focus` — `--color-border-focus` + `--shadow-focus`; `:disabled` — `opacity: .55`; `[aria-invalid="true"]` — danger-граница. `.av-textarea` — `min-height: 112px`, `resize: vertical`.
- **Подсказки/ошибки:** `.av-help` (muted, 13 px), `.av-error` (danger, 13 px; называет проблему и способ исправления; связывается через `aria-describedby`). `.av-search` — иконка слева (`padding-left: 42px`), поле поиска; явная очистка (`.ad-search__clear`) на админке. Поиск различает пусто и «Ничего не найдено».
- **Select `.av-select`:**
  - `<select class="av-select" id="...">` + `<label for="...">`.
  - На `≥ 768px` `core.js` прогрессивно создаёт `.av-select-wrap` с кнопкой `.av-select-trigger[role="combobox"][aria-haspopup="listbox"][aria-expanded]` и списком `ul.av-select-menu[role="listbox"]`, опции `li.av-select-option[role="option"][aria-selected]` с галочкой `.av-select-option__check`; появляется класс `.is-open`; при нехватке места меню получает `.av-select-menu--up`. Клавиатура: `↑/↓` (открыть/переместить), `Enter/Space` (выбрать), `Home/End`, `Escape` (закрыть и вернуть фокус на триггер), `Tab` (закрыть), typeahead по буквам; клик вне — закрыть; `aria-activedescendant` на активной опции; `label[for]` переключается на `id` триггера и восстанавливается при `destroy()`.
  - На `< 768px` остаётся нативный `select` без обёртки; при ресайзе через `768px` режим переключается и контролы пересоздаются без потери значения. `selects.enhance(root)` усиливает динамически добавленные селекты.
  - Выбор меняет `select.selectedIndex` и испускает нативный `change` (bubbles) + `avari:change` `{type:'select', name, value, index}`. `form.reset()` синхронизирует триггер.
  - Спец-вариант `.ad-api__select` (в `.ad-api`) использует `.ad-api__trigger` и `.ad-api__select--custom-hidden`; на `< 768px` в админке API-селект остаётся нативным/скрытым по правилам `admin.css`.
- **Адаптация:** поля в одну колонку, форма максимум `640px`; на мобильном `16px` шрифт не уменьшается ниже читаемого; фиксированной высоты у textarea с длинным текстом нет; длинные значения переносятся.
- **ARIA/клавиатура:** обязательные label; ошибка через `aria-invalid` + `aria-describedby`; `autocomplete` по смыслу; select-контролы — см. выше.
- **Пример:** [ui-kit.html#fields](../ui-kit.html), [admin-ui-kit.html](../admin-ui-kit.html), `admin.html`, `personal-cabinet.html`, `package/example.html`.

## 5. Бейджи и подсказки статуса

- **`.av-badge`** — `inline-flex`, `min-height: 28px`, `padding: 4px 12px`, `border-radius: var(--radius-full)`, шрифт 12/600, `white-space: normal; overflow-wrap: anywhere; word-break: normal; hyphens: manual`. Модификаторы: `--success`, `--warning`, `--danger`, `--info`, `--neutral`. Внутри — текст; точка `.av-badge__dot` (`aria-hidden="true"`) или иконка; статус не передаётся только цветом.
- **Компактный бейдж-подсказка `.av-hint`:** контейнер `data-detail="..."`, внутри `.av-hint__trigger` (бейдж/текст с `tabindex="0"`, `role="note"`, `aria-label`, `aria-describedby`) и `.av-hint__pop[role="tooltip"]`. Детали показываются по hover/focus-within на десктопе; на `≤ 767px` и `hover: none` `.av-hint::after` выводит `data-detail` inline, popover скрыт. Триггер имеет расширенную область `::after` (вертикальную) и не обрезается контейнером.
- **Состояния:** бейдж сам по себе статичен; loading/pending-текст задаётся текстом («Ожидает…», «Проверка»), без бесконечного мигания; ошибка — `--danger` + текст; архив — `--neutral` + иконка. `.av-tab__count` — счётчик вкладки.
- **ARIA:** бейдж — обычный текст/`span`; интерактивный бейдж-подсказка фокусируем; `role="tooltip"` и `aria-describedby`; статусные live-объявления — через `role="status"` у результата/баннера.
- **Адаптация/строки:** в таблицах и карточках бейдж не рвётся внутри слова; в узких строках переносится целиком по пробелам; на мобильном длинные статусы остаются читаемыми и не создают горизонтальный скролл.
- **Пример:** [ui-kit.html#status-title](../ui-kit.html), [admin-ui-kit.html](../admin-ui-kit.html), `admin.html` (таблица проверок), `tma.html`.

## 6. Уведомления (inline notice)

- **`.av-notice`** — flex-блок `padding: 14px 16px`, радиус `var(--radius-md)`, фон `--color-surface-raised`, иконка `.av-icon` + `<div>` с `<strong>` и текстом. Модификаторы: `--warning`, `--danger`, `--success`; по умолчанию info (`--color-status-info`).
- **Назначение/правила:** долгоживущее сообщение рядом с контекстом; ошибка и ожидание не заменяются toast; `strong` — короткий заголовок, текст — причина/последствие/действие. Для критического обрыва связи — `role="alert"`; для фоновых обновлений/статуса — `role="status"` + `aria-live="polite"`.
- **Кнопки действий:** внутри notice/баннера (`--secondary`, `--ghost`, `--primary`), действия дублируют жесты; при unavailable критическое действие disabled с видимой причиной.
- **Адаптация/строки:** `div` — `min-width: 0; flex: 1 1 auto; overflow-wrap: anywhere`; на мобильном кнопки переносятся в отдельную строку; иконка не сжимается.
- **Пример:** [package/example.html](../package/example.html), [ui-kit.html#status-title](../ui-kit.html), `admin.html`, `tma.html`, `mobile.html`, `desktop.html`.

## 7. Карточки

- **`.av-card`** — поверхность `--color-surface-default`, граница `--color-border-default`, радиус `var(--radius-lg)` (20 px), `padding: var(--space-6)`, `min-width: 0`. Варианты: `--raised` (`--color-surface-raised`), `--compact` (`padding: 16px`, радиус `--radius-md`), `--glass` (полупрозрачная + `backdrop-filter: blur(16px)`), `--interactive` (кликабельная с hover-свечением Tide без подъёма).
- **Структура:** `.av-card__head` (flex, wrap, gap 12–16px, `min-width: 0` у детей), `.av-card__title` (Manrope 600, 20px, `overflow-wrap: anywhere`), `.av-card__sub` (muted, 14px). Конкретные карточки: `.av-key-card` (см. §18), `.ad-issue`, `.ad-request`, `.ad-health-row`, `.dt-card`, `.dt-op-card`, `.tma-card`, `.mb-card`.
- **Состояния:** hover/focus только у интерактивных; disabled/архив — приглушение; loading — skeleton внутри карточки; ошибка — notice/state-card внутри. Высота не фиксируется — карточка растёт по контенту; действия не прячутся в hover на мобильном.
- **Адаптация:** на узком экране `padding` уменьшается (админка/Desktop — по своим медиа-правилам); сетки карточек используют `repeat(auto-fit, minmax(min(100%, 290px), 1fr))` или `minmax(0, 1fr)`.
- **Пример:** все прототипы; [ui-kit.html#keys](../ui-kit.html).

## 8. Аватар

- **`.av-avatar`** — круг `44×44`, grid-центрирование, фон `color-mix(fx-hover 16%)`, цвет `--color-fx-hover`, шрифт Manrope 600 16px, fallback — инициалы (`aria-hidden="true"`, если имя есть рядом). Размеры: `--sm` 36×36, `--lg` 56×56; в компактных шапках допустимы локальные размеры (32–36 px), но кнопка-обёртка сохраняет область 44×44.
- **ARIA:** декоративный аватар `aria-hidden="true"`; кнопка-аватар имеет `aria-label="Профиль и настройки"`; аватар не единственный идентификатор пользователя — рядом имя/`@username`/роль.
- **Адаптация/строки:** `flex: none`, не сжимается; длинные имена рядом переносятся/обрезка только в однострочных шапках с доступным полным значением (`title`/`aria-label`).
- **Пример:** `personal-cabinet.html`, `admin.html`, `admin-ui-kit.html`, `tma.html`, `desktop.html`, `mobile.html`.

## 9. Валюта, суммы, баланс, прогресс-структура

**Назначение:** только презентация оплаты (см. [billing-boundary.md](billing-boundary.md)); формулы и лимиты не входят.

- **`.av-amount`** — `inline-flex`, `align-items: baseline`, `gap: 6px`, `font-variant-numeric: tabular-nums`, `white-space: nowrap`; внутри `<strong>` с числом и `<svg class="av-currency" aria-hidden="true">` (знак `₮` из `assets/traffic-currency.svg`/инлайн). Размеры: `--lg` (44px), `--md` (28px), `--sm` (18px). Сумма и символ не разрываются; длинное число внутри `strong` допускает перенос (`overflow-wrap: anywhere`).
- **`.av-balance`** — сетка `minmax(0,1fr)`, `gap: 6px`; `.av-balance__label` (12px muted), `.av-balance__value` + модификатор `--negative` (danger-цвет, знак минус сохраняется), `.av-balance__meta` (12px muted). Отрицательный баланс не скрывается.
- **`.av-progress-stack`** — три `span` в CSS-сетке компонента, height 10px, скруглённые края, мягкое свечение; цвета сегментов: `--color-chart-profile`, `--color-action-secondary`, `--color-text-muted`. Это визуальная структура долей «профили / серверы / трафик»; расчёт — вне пакета. Рядом `.av-legend` с подписями (`i` — цветовой квадрат) и `aria-hidden="true"` у декоративной полосы (текст легенды несёт смысл).
- **Текст:** валюта «Траффик», символ `₮`; для скринридера сумма читается с текстом «траффиков» или пояснением рядом; декоративный SVG `aria-hidden`.
- **Адаптация:** суммы в таблицах — `tabular-nums`, выравнивание вправо, `white-space: nowrap` для коротких; на мобильном суммы и бейджи переносятся по правилам строк.
- **Пример:** [ui-kit.html#billing](../ui-kit.html), `personal-cabinet.html`, `admin.html`, `tma.html`, `desktop.html`, `package/example.html`.

## 10. Segmented control

- **`.av-segmented`** — `inline-flex`, `flex-wrap: wrap`, `padding: 4px`, `gap: 4px`, `border: 1px solid var(--color-border-default)`, `border-radius: var(--radius-full)`, фон `--color-surface-raised`; `--primary` — активный сегмент `--color-action-primary` + `--color-action-on-primary`. Кнопки `button` внутри; активная имеет `aria-pressed="true"` (или `aria-selected="true"`), остальные `false`. Контейнер `role="group" aria-label="..." data-segmented`.
- **JS/события:** клик `core.js` переключает `aria-pressed` и испускает `avari:change` на группе `{type:'segmented', name, value, index}`. Используется для 2–4 взаимоисключающих режимов (Авто/Вручную, темы и т.п.).
- **Клавиатура:** нативные кнопки `Tab`/`Enter`/`Space`; при необходимости группы можно расширить стрелками силами приложения (в прототипах клик + стандартный Tab).
- **Адаптация/строки:** `max-width: 100%`; на coarse-устройствах кнопки `min-height: 44px`; текст сегментов переносится только по словам/не выходит за экран; на узком экране `flex-wrap` переносит сегменты на строку.
- **Пример:** [ui-kit.html](../ui-kit.html), `personal-cabinet.html`, `tma.html`, `package/example.html`.

## 11. Switch (переключатель)

- **Разметка:** `<label class="av-switch"><input type="checkbox"><span class="av-switch__track"></span><span class="av-sr-only">Подпись</span></label>` (видимая подпись рядом или в `label`). Трек `44×26`, радиус full, бегунок `20×20`; checked — фон `--color-action-primary` с внутренним контуром `--color-fx-hover`; `:focus-visible` — кольцо на треке; `input` визуально скрыт, но остаётся нативным.
- **Состояния:** checked/unchecked, disabled (`input:disabled`), ошибка — через подпись/notice рядом. Смысл не только цветом: положение бегунка + текст.
- **JS/события:** `change` нативного checkbox + `avari:change` `{type:'switch', checked, name}`. Нативный `change` сохраняется.
- **Адаптация:** область label ≥ 44px по высоте на мобильном; подпись не скрывается за иконкой; длинный текст переносится.
- **Пример:** [ui-kit.html](../ui-kit.html), `personal-cabinet.html`, `tma.html`, `mobile.html`, `desktop.html`, `admin.html`.

## 12. Вкладки и фильтры

### Фильтр карточек `[data-key-tabs]`

```html
<div class="av-tabs" role="tablist" aria-label="Фильтр ключей" data-key-tabs>
  <button class="av-tab" type="button" role="tab" id="tab-all" aria-selected="true"
          aria-controls="keys-list" data-key-filter="all">Все <span class="av-tab__count">4</span></button>
  <button class="av-tab" type="button" role="tab" id="tab-active" aria-selected="false"
          aria-controls="keys-list" data-key-filter="active" tabindex="-1">Активные <span class="av-tab__count">2</span></button>
  <span class="av-tabs__indicator" aria-hidden="true"></span>
</div>
<div id="keys-list" role="tabpanel" aria-labelledby="tab-all">
  <article data-key-state="active">…</article>
</div>
<div class="av-state-card" data-key-empty hidden>
  <strong data-empty-title></strong><p data-empty-text></p>
  <button class="av-btn av-btn--primary av-btn--sm" type="button" data-key-reset hidden>Показать все</button>
</div>
```

- **Классы/атрибуты:** `.av-tabs` (flex, горизонтальный скролл без полосы, нижняя граница), `.av-tab` (мин. высота 44, `aria-selected`, `tabindex` roving), `.av-tabs__indicator` (2px линия, `transform/width`, `.is-ready`), `.av-tab__count`. Карточки фильтруются по `data-key-state` (`active / pending / draft / archived` и т.п.), пустое состояние — `[data-key-empty]` с `data-empty-title/text` и `[data-key-reset]`.
- **JS/события:** `core.js` обновляет `aria-selected`, `tabindex`, `aria-labelledby` панели (только на активную вкладку), `hidden` карточек, пустое состояние (различает «пусто» и «нет результатов») и позицию индикатора; испускает `avari:change` `{type:'tabs', name, value, previous}`. Клик/сброс двигает фокус на активную вкладку. `resize` и `document.fonts.ready` пересчитывают индикатор. Анимация карточек (FLIP) отключается при reduced motion.
- **Клавиатура:** `←/→`, `Home`, `End` перемещают фокус и выбор; `Tab` уходит из группы; фокус-кольцо inset (`outline-offset: -2px`), чтобы не обрезалось скроллом.
- **Вторая форма — `[data-tabs]`:** контейнер с `role="tablist"`, кнопки `role="tab"` c `aria-controls`, панели по `id`; активная панель видима, остальные `hidden`; те же стрелки/`Home/End` и `avari:change` `{type:'tabs', value, index}`.
- **Адаптация/строки:** `.av-tabs` прокручивается горизонтально внутри себя; подписи вкладок не рвутся внутри слов; длинные счётчики не распирают таб; на мобильном вкладки остаются в одну строку с внутренним скроллом, без прокрутки страницы.
- **Пример:** `personal-cabinet.html#keys`, `tma.html`, `mobile.html`, `package/example.html`.

## 13. Шторки и диалоги

- **Разметка:** overlay `<div class="av-overlay" id="..."></div>`, затем `<section class="av-sheet [av-sheet--desktop] [av-sheet--wide]" id="..." role="dialog" aria-modal="true" aria-labelledby="..." aria-hidden="true" data-overlay="...">` с `.av-sheet__handle`, `.av-sheet__head` (`.av-sheet__title`, `.av-sheet__sub`, кнопка закрытия `data-sheet-close`), телом и `.av-sheet__actions`. Триггеры: `<button data-sheet-open="sheet-id">`; закрывающие: `data-sheet-close`. `data-autofocus` задаёт предпочтительную точку фокуса (для опасных подтверждений — безопасное действие «Отмена»/«Остаться»).
- **Поведение:** `core.js` вешает триггеры, кнопки закрытия и клик по overlay; `Escape` закрывает; `Tab`/`Shift+Tab` удерживаются в шторке (фокус-трап); при открытии блокируется скролл body с компенсацией скроллбара; фокус ставится на `[data-autofocus]` или первый фокусируемый через 80 ms; при закрытии фокус возвращается на триггер; `aria-hidden` и `.is-open` переключаются. `av-sheet--desktop` на десктопе центрируется, на мобильном превращается в нижнюю шторку с ручкой; `av-sheet--wide` — до 720 px (админка).
- **События:** `avari:sheet-open` / `avari:sheet-close` (см. §0). `core.js` не блокирует нативные `change`/`submit` внутри шторок. Демо-привязки: карточка с `data-key-state`/`data-key-slide` + `data-key-name/protocol/server/traffic/activity/status` заполняет `[data-config-target]`, `[data-config-copy]`, `[data-pending-target]`, `[data-details-title]`, `[data-details-sub]`, `[data-detail="..."]`.
- **ARIA/клавиатура:** `role="dialog"`, `aria-modal="true"`, `aria-labelledby`; кнопка закрытия с `aria-label="Закрыть"`; начальный фокус не на разрушительном действии; `Esc` и overlay дублируют кнопку; свайп вниз за ручку (TMA/Mobile) дублируется кнопкой закрытия. Внутри шторки select на `≥768px` — кастомный listbox, на `<768px` — нативный.
- **Адаптация/строки:** `max-height: min(88dvh, …)`, внутренняя прокрутка; `padding-bottom` учитывает `env(safe-area-inset-bottom)` в TMA/Mobile; радиус сверху 28 px; заголовки/подзаголовки `overflow-wrap: anywhere`, `min-width: 0` у flex/grid-детей; кнопки в `av-sheet__actions` переносятся.
- **Пример:** все прототипы; [ui-kit.html](../ui-kit.html) (`demo-sheet`), [package/example.html](../package/example.html).

## 14. Toast

- **Класс:** `.av-toast` (создаётся `core.js` при вызове `toast.show` или может быть в разметке с `data-avari-toast`), `role="status"`, `aria-live="polite"`, `hidden` в покое, `.is-open` при показе. Позиция fixed внизу по центру с `env(safe-area-inset-bottom)`, `z-index: var(--z-toast)`, `max-width: min(440px, calc(100vw - 32px))`, радиус full, фон `--color-surface-overlay`, тень `--shadow-lg`.
- **Правила:** только краткие подтверждения («Данные обновлены», «Скопировано», «Роль изменена»); не заменяет постоянную ошибку, результат операции или offline-баннер. Автоскрытие по умолчанию 2400 ms (в паттернах — свои 2,4–3,4 с). При reduced motion переход отключён.
- **JS/события:** `AvariUI.toast.show(message, {duration, kind})`, `toast.hide()`; испускает `avari:result` `{type:'toast', message, kind}`.
- **Адаптация/строки:** длинный текст переносится (`overflow-wrap: anywhere`), max-width не даёт выйти за экран; `pointer-events: none`, чтобы не блокировать действия.
- **Пример:** [package/example.html](../package/example.html), `tma.html` (`.tma-toast`), `mobile.html` (`.mb-toast`), `desktop.html` (`.dt-toast`).

## 15. Copy (копирование)

- **Разметка:** `<button class="av-btn ..." type="button" data-copy="avari://demo/profile/laptop"><svg ...></svg><span data-copy-label>Скопировать ссылку</span></button>`.
- **Поведение:** клик копирует `data-copy` через `navigator.clipboard.writeText` с fallback; `[data-copy-label]` (или текст кнопки) меняется на «Скопировано» на 1,6 с; испускает `avari:result` `{type:'copy', ok, text}`. Если `data-copy` обновляется приложением (например, `[data-config-copy]` в шторке), берётся актуальное значение.
- **API:** `AvariUI.copy(textOrElement, {trigger, toast})` возвращает `Promise<boolean>`. `aria-label` кнопки остаётся осмысленным; при ошибке буфера текст не меняется на «Скопировано».
- **Пример:** `personal-cabinet.html` (шторка конфигурации), `tma.html`, `mobile.html`, `package/example.html`.

## 16. Анимированные иконки навигации

- **Разметка:** `<span class="av-nav-icon" data-nav-icon="home" aria-hidden="true"></span>` внутри `.av-nav__item` или нижней навигации; поддерживаемые имена: `home`, `key`, `plus`, `wallet`, `sliders`, `monitor`, `inbox`, `users`, `roles`, `nodes`, `route` (неизвестное имя падает на `home`).
- **Поведение:** `core.js` собирает SVG `.av-nav-svg` из stroke/fill/вырезающих масок; при `pointerenter` мышью штрихи перерисовываются по очереди (`90 ms`), иконка доворачивается `-6° → 0°` и по контуру бежит светящаяся точка; активный пункт (`aria-current="page"`) получает `.is-active` — fill проявляется с задержкой, вырезающие линии скрываются, при смене активного — pop `is-activated`; при reduced motion анимации отключены. Повторный `icons.build()` не дублирует SVG; `icons.sync(animate)` синхронизирует активность.
- **Навигация:** клик по `.av-nav a[href^="#"]`/`.lk-bottom-nav a[href^="#"]` (кроме `[data-sheet-open]`) обновляет `aria-current="page"` у совпадающих ссылок и синхронизирует иконки; если цели-якоря нет — переход не перехватывается.
- **ARIA/адаптация:** контейнер иконки `aria-hidden="true"`, доступное имя — у ссылки/кнопки (`aria-label` в свёрнутом сайдбаре + `title`); размер 22 px, слот `.av-nav-icon` `22×22`; иконка не является единственным носителем активного состояния (текст/фон/`aria-current`).
- **Пример:** `personal-cabinet.html`, `admin.html`, `tma.html`, `mobile.html`, `ui-kit.html`.

## 17. Skeleton, empty, error (состояния-заглушки)

- **`.av-skeleton`** — сетка `gap: 10px`, три `span` разной ширины (42/78/58%), высота 14 px, shimmer 1.6 с (`prefers-reduced-motion` отключает), `aria-label="Загрузка ..."` (или `role="status"` с текстом). Сохраняет геометрию контента; если загрузка > 400 ms, рядом показывается текст ожидания.
- **`.av-state-card`** — центрированная карточка с пунктирной границей: иконка `.av-icon`, `<strong>` заголовок, `<p>` причина/подсказка, действие `.av-btn`. Для empty: «Ключей пока нет» + «Создать ключ»; для no-results: «По выбранному фильтру ключей нет» + «Показать все»; для error: «Не удалось загрузить ключи» + «Повторить» (иконка danger).
- **Различие состояний:** empty — данных ещё нет (действие создать/начать); no-results — фильтр/поиск ничего не нашёл (действие сбросить); error — загрузка/операция не удалась (действие повторить, ошибка остаётся inline). Skeleton — только загрузка, не путать с пустым списком.
- **ARIA/адаптация:** заголовок/текст читаются как обычный контент; для live-ошибок — `role="alert"`/`role="status"`; карточка `max-width` и внутренние отступы не создают горизонтальный скролл; длинные сообщения переносятся.
- **Пример:** `ui-kit.html#keys`, `admin-ui-kit.html`, `package/example.html`.

## 18. Карточка ключа/профиля и слайдер подключений

### Карточка `.av-key-card`

- **Атрибуты:** `data-key-state="active|pending|draft|archived"`, демо-данные `data-key-name`, `data-key-protocol`, `data-key-server`, `data-key-owner` (Mobile), `data-key-traffic`, `data-key-activity`, `data-key-status`, `data-key-version` (Mobile). Используются для заполнения шторок и фильтра `[data-key-tabs]`.
- **Структура:** `.av-key-card__head` → `.av-key-card__device` (`.av-key-card__icon` + `h3`/`p`), бейдж статуса; `.av-key-card__meta` (пары label/value); `.av-key-card__note` (пояснение с иконкой); `.av-key-card__actions` (кнопки). Цвет hover-свечения зависит от состояния (`--hover-glow`: success для active, warning для pending, info для draft, neutral для archived); archived приглушён, не предлагает восстановление/конфигурацию.
- **Адаптация:** на мобильном одна колонка; действия переносятся, основные кнопки не перекрывают футер; длинные имена/серверы переносятся `overflow-wrap: anywhere`; в бейджах слова не рвутся.
- **События:** выбор вкладки/шторки через `data-sheet-open`; данные карточки передаются в шторку. В TMA/Mobile свайп-слайдер и карточки используют одни и те же атрибуты.

### Слайдер подключений `[data-hero]`

```html
<section class="av-card av-card--glass lk-hero" data-hero aria-labelledby="hero-title">
  <span class="av-sr-only" data-hero-live aria-live="polite"></span>
  <div class="lk-hero__viewport" data-hero-viewport>
    <div class="lk-hero__track" data-hero-track>
      <article class="lk-hero__slide" data-hero-slide data-key-slide data-key-name="…" aria-roledescription="слайд">…</article>
      …
    </div>
  </div>
  <button class="lk-hero__nav lk-hero__nav--prev" type="button" data-hero-prev aria-label="Предыдущее подключение">…</button>
  <button class="lk-hero__nav lk-hero__nav--next" type="button" data-hero-next aria-label="Следующее подключение">…</button>
  <div class="lk-hero__footer">
    <span class="lk-hero__dots" data-hero-dots></span>
    <span class="lk-hero__count" data-hero-count>1 / 2</span>
  </div>
</section>
```

- **Поведение:** `core.js` создаёт контроллер (или `slider.create(el)`), переключает трек `translate3d`, активному слайду убирает `inert`/`aria-hidden`, остальным ставит `inert` и `aria-hidden="true"`; обновляет точки `.lk-hero__dot.is-active`, счётчик, `aria-labelledby` по `id` заголовка активного слайда, live-регион (`data-hero-live`) при смене; кнопки `44×44` по бокам, стрелки клавиатуры `←/→` на кнопках, свайп по треку (порог 40 px, горизонталь преобладает над вертикалью). Один слайд → кнопки и футер скрываются.
- **События:** смена слайда испускает `avari:change` `{type:'slider', value:index, index, total, slideName}`. Контроллер: `next()`, `prev()`, `goTo(i)`, `getIndex()`, `getTotal()`, `destroy()`.
- **ARIA/адаптация:** скрытые слайды недоступны фокусу (`inert`) и скрыты от AT; кнопки имеют `aria-label`; контейнер не даёт горизонтальную прокрутку страницы; на TMA/Mobile слайды карточек и свайпы дублируются кнопками; reduced motion не мешает переключению.

## 19. Зона мониторинга (Web Admin / Desktop)

- **Web Admin `.av-zone`** (`<details class="av-zone av-zone--critical|--warning|--healthy" open>`) + `admin.js`: `summary` с `.av-zone__title` (бейдж-счётчик + название), `.av-zone__head-right` (`.av-zone__meta`, `.av-zone__chevron`), `.av-zone__body`. Левая акцентная линия и мягкое свечение цветом зоны (`--color-monitoring-critical/warning/healthy`), плавное раскрытие/сворачивание через `body.animate` по длительностям токенов (reduced motion — нативный `details`). Порядок зон: критическая → предупреждение → здоровые; внутри — `.ad-issue`/`.ad-health-row`.
- **Desktop `.dt-zone`**: аналогичные свёртываемые секции с `.dt-zone__mark`, `.dt-zone__count`, `.dt-zone__meta`, `.dt-zone__chevron`, `.dt-zone__body`, `.dt-zone__empty`; тот же порядок зон и свечение токенами.
- **ARIA/клавиатура:** нативный `summary` фокусируем, `Enter/Space` раскрывают; счётчик озвучивается текстом; кнопки действий внутри карточек доступны с клавиатуры; пустая зона показывает `dt-zone__empty`/пустой текст, а не исчезает молча; `focus-visible` внутри зон не обрезается (`outline-offset: -2px`).
- **Адаптация/строки:** заголовок/мета переносятся; на `≤767px` зона занимает одну колонку, мета-блоки перестраиваются в одну колонку; внутренние таблицы проверок скроллятся в подписанной области или превращаются в подписанные записи.

## 20. Карточка проблемы (Issue card)

- **Web Admin `.ad-issue`:** `.ad-issue__head` → `.ad-issue__identity` (`.ad-issue__icon`, `.ad-issue__title`, `.ad-issue__consequence`), бейдж зоны/статуса; `.ad-issue__meta` (`dl` из 3 колонок: источник, время, затронутые сервисы/порт и т.п.); `.ad-issue__actions` (кнопки), `.ad-issue__note`/`.ad-issue__confirmed` (постоянный результат). Секции детальной проверки открываются в шторке `#check-sheet` (таблица `.ad-table` с проверками и `.av-hint` деталями).
- **Desktop `.dt-issue`** — компактная кнопка-объект в списке мониторинга (`aria-pressed`, `data-dt-issue`, `.is-selected`): `.dt-issue__top`, `.dt-issue__title`, `.dt-issue__meta`, `.dt-issue__sub`; выбор обновляет инспектор.
- **Состояния:** `.is-selected`, `.is-stale`, `.is-processed`/результат; Owner недоступен/конфликт версии показываются бейджем и текстом, а не только цветом; критическое действие disabled с причиной.
- **События:** в Web Admin — кнопки открывают шторки `check-sheet`, `switch-exit-sheet` и т.п.; результат — постоянный `[data-result-notice]`/`role="status"`. В Desktop выбор объекта и действия обрабатывает `desktop.js`, события операций/FR-12 — `dt-live` (`role="status"`), результат операции — `.dt-result` с фокусом.
- **Адаптация/строки:** мета-сетка на мобильном в одну колонку; длинные названия/источники/ID переносятся; кнопки действий `flex: 1 1 auto` на узком экране.

## 21. Матрица ролей

- **Разметка Web Admin:** `.ad-matrix-panel` (`.is-editing` в режиме правки), `.ad-matrix__toolbar`, `.ad-matrix__legend`, `.ad-matrix__scroll` (подписанная область с `role="region"`/`aria-label` при скролле, `tabindex="0"`), `table.ad-matrix`: строки — роли, колонки — серверы. Ячейка — `.ad-matrix__cell` с `input.ad-matrix__check` (визуально скрыт) + `.ad-matrix__ui` (квадратный чекбокс 24×24 в области 44×44); подписи серверов `.ad-matrix__server` (`.is-free` для эксклюзивных, `small` «бесплатно»), роли `.ad-matrix__role`.
- **Состояния:** просмотр — чекбоксы `disabled`, ✓/—; редактирование — активные чекбоксы, отмеченные с зелёным свечением, hover-подсказка ▢/✓, заблокированные ячейки (админ, эксклюзивный сервер для других ролей) `disabled` + `.ad-matrix__locked-note`; «Сохранить» открывает подтверждение со списком изменений, «Отмена» возвращает снимок; статус `.ad-matrix__status[role="status"]`.
- **ARIA/клавиатура:** `aria-label` чекбокса «Роль — Сервер»; `Space` переключает; таблица доступна с клавиатуры; при редактировании фокус на первый чекбокс; подтверждение — диалог с фокус-трапом.
- **Desktop:** `.dt-matrix`/`.dt-table--matrix` — компактная таблица с `.dt-matrix__check` и `.dt-matrix__free`, та же логика подтверждения; матрица в `dt-table-wrap` с внутренним скроллом.
- **Адаптация:** на `<768px` Web Admin матрица прокручивается внутри подписанной области (не страница) либо показывается как подписанные карточки ролей с чипами серверов; на Desktop и узком окне — внутренний скролл; длинные имена серверов переносятся в заголовках/подписях, не растягивая страницу.

## 22. Desktop Admin: оболочка, палитра, инспектор, операции, FR-12

### Desktop shell

- **Классы:** `.dt-app` (корень, локальные токены плотности `--dt-*`), `.dt-workspace`, `.dt-titlebar` (`.dt-titlebar__left/center/right`, `.dt-brand`, `.dt-command-trigger`, `.dt-count`), `.dt-sidebar` / `.dt-sidebar-backdrop` (`.dt-nav__item[aria-current="page"]`, `.dt-nav__group`, `.dt-sidebar__footer`, `.dt-sidebar__hotkeys`, `.dt-sidebar__version`), `.dt-main`, `.dt-content` → `.dt-view` (`.dt-view-head`), `.dt-statusbar` (`.dt-status-item`, `.dt-status-sync`, `.dt-status-owner`, `.dt-status-trust`, `.dt-status-hotkeys`), `.dt-banners`/`.dt-banner`, `.dt-inspector` + `.dt-inspector-backdrop`, `.dt-search`, `.dt-profile-btn`, `.dt-popover`/`.dt-option`, `.dt-zone`, `.dt-table-wrap`/`.dt-table`, `.dt-card`, `.dt-stat`, `.dt-request`, `.dt-op-card`, `.dt-toast`, `.dt-live` (`#dt-live`, `role="status"`).
- **Плотность:** базовый текст 13px, заголовки 16–22px, строки 36–40px, поля/кнопки 36px с расширенной областью, иконочные 44×44; карточки padding 16 (12 на узком), радиус 12px. Desktop — удобная оболочка Web Admin с теми же правами и входом; системные кнопки окна не рисуются — Desktop Admin вынесен за первый публичный релиз; окно будущей оболочки Desktop (Tauri v2 / Wails + Go, [ADR-037](../../_docs/development/client-connection-adr.md)) — пост-релизная задача.
- **Адаптация:** `≥1440px` — сайдбар 232/64px + инспектор 440px одновременно; `1024–1439px` — инспектор выезжает справа по выбору объекта; `<1024px` — выдвижное меню, одна колонка, таблицы в подписанные строки/внутренний скролл; `512px` (200% zoom) — одна колонка, инспектор почти на весь экран. Горизонтальной прокрутки страницы нет.
- **ARIA/клавиатура:** активный раздел `aria-current="page"`, один видимый `h1` на раздел, фокус при переходе на `h1`; сайдбар сворачивается `⌘/Ctrl+B`; статусная строка «?»/`?` открывает справку горячих клавиш; модальные окна/палитра удерживают фокус и возвращают его.

### Command palette

- **Классы/ARIA:** `.dt-palette-layer`, `.dt-palette__backdrop`, `.dt-palette` с полем `.dt-palette__search` (`role="combobox"`, `aria-expanded`, `aria-controls`, `aria-activedescendant`), списком `.dt-palette__list` (`role="listbox"`), опциями `.dt-palette__option` (`role="option"`), группами `.dt-palette__group`, `.dt-palette__empty` («Ничего не найдено»). Открытие: `⌘/Ctrl+K` или кнопка в шапке; фокус в поле; `↑/↓`, `Home/End`, `Enter`, `Esc`, `Tab` остаётся в поле; клик по опции выполняет команду. Опасные действия только открывают подтверждение.
- **События:** `desktop.js` управляет; `dt-live` объявляет результат. Глобальные одиночные клавиши (`/`, `G`, `J/K`, `R`, `?`) не работают в полях/модальных окнах; `⌘/Ctrl+K/B/,` работают, но не в открытом модальном окне. Отдельной клавиши подтверждения критического действия нет.

### Inspector

- **Классы:** `.dt-inspector` (`.dt-inspector__head`, `__title`, `__sub`, `__close`, `__meta` `dl`, `__section`, `__section-head`, `__actions`, `__reason`), `[data-dt-inspector-content]`; закрытие кнопкой, `Esc`, кликом по `.dt-inspector-backdrop`; на `<1440px` выезжает справа, на `>=1440px` закреплён (`sticky`). Содержит метаданные, последствия, действия (включая «Переключить Exit» с `data-dt-critical`), таблицу проверок `.dt-table--checks`, карточку операции.
- **Доступность:** заголовок `tabindex="-1"` получает фокус при открытии/выборе; возврат фокуса на выбранный объект/кнопку; причина блокировки критического действия — `.av-notice--warning` с `data-dt-critical-reason`; длинные значения переносятся.

### Operation tracker

- **Классы:** `.dt-op-card`, `.dt-op-card__head`, `.dt-op-card__title`, `.dt-op-card__sub`, `.dt-op-meta` (`dl`), `.dt-op-stages`/`.dt-op-stage` (`is-done`, `is-active`, `is-error`, `is-warning`, `is-pending`), `.dt-op-stage__dot/label/detail/side`, `.dt-result` (`role="status"`, `tabindex="-1"`, `--danger`/`--warning`), `.dt-op-item`/`.dt-op-detail`, `.dt-ops-list`. Этапы «Принято локально → Реплицировано → Применяется → Применено» раздельные; Pending/Conflict/Error не маскируются под применённое; результат остаётся в контексте и получает фокус (toast только дополняет).
- **События:** обновления `desktop.js` (статусы `accepted/replicated/applying/applied/pending/conflict/error/rejected`), live-объявления `#dt-live`; журнал операций хранится в памяти прототипа.

### FR-12 notice (Связь с API)

- **Элементы:** `.dt-banner` модификаторы `--danger`/`--warning`/`--success`, `.dt-banner__body`, `.dt-banner__actions`, `.dt-banner__spinner`; зона `#dt-banners`; настройки «Связь с API» в разделе «Настройки» (радио-карточки `.dt-radio-card` / `.dt-option` с `aria-pressed`/нативными radio), журнал переключений `.dt-log-list`, закрепление узла `.dt-status-*`/`.dt-pin-row`.
- **Правила:** при обрыве — постоянный баннер `role="alert"` с причиной, временем последней синхронизации, действиями «Переключить на Узел B»/«Повторить проверку»/«Выбрать узел»; автопереключение — постоянное `role="status"` уведомление (не исчезает само, можно скрыть; журнал доступен в настройках), VPN-подключения и маршрут Entry → Exit не меняются, операция продолжается по стабильному ID; автовозврата нет, ручной возврат закрепляет узел; при недоступности всех узлов — `.dt-banner--danger` «Нет связи с API-узлами», пометка устаревших данных и disabled критических действий с причиной. Параметры FR-12 утверждены [ADR-037](../../_docs/development/client-connection-adr.md) (таймаут 5 с, 2 проверки, cooldown 30 с, проверка узла до 10 с, свежесть доверия 300 с, автовозврат запрещён) и уточняются POC-010; дизайн-состояния bootstrap/повторной аутентификации остаются отдельной задачей.
- **Доступность:** `role="alert"` для обрыва, `role="status"` для автопереключения/восстановления, фокус на действии/результате, `aria-live` через `#dt-live`; не полагаться только на цвет точки.

## 23. TMA: оболочка, offline-баннер, переключение API, создание ключа

- **Оболочка `.tma-shell`:** одна колонка до `600px`, `.tma-topbar` (`calc(8px + env(safe-area-inset-top))` padding, `.av-brand.tma-brand`, `.tma-api` с точкой, `.tma-avatar-btn` 44×44), `.tma-banner-slot`, `.tma-main`, секции `.tma-view[data-tma-view]` (hash-роутер `tma.js`), `.tma-tabbar` (`60px + env(safe-area-inset-bottom)`, 4 пункта `data-tma-nav`: Обзор/Ключи/Мониторинг/Оплата, `aria-current="page"`), `.tma-toast`, нижние `.tma-sheet` (`max-height: 88dvh`, `.av-sheet__handle` со свайпом вниз + кнопка закрытия).
- **Offline/восстановление:** `.tma-offline` (`role="alert"`, `[data-tma-offline]`, текст `[data-tma-offline-text]`, действия `[data-tma-open-switch]` и `[data-demo-retry]`), успех `.tma-offline--success` (`role="status"`, `[data-tma-sync-result]`, кнопка «Скрыть»). Индикатор `.tma-api.is-offline` — красная точка + текст; постоянного селекта API-узла нет. Метки свежести `[data-tma-freshness].is-stale` → «Данные могут быть устаревшими · последняя синхронизация 14:30».
- **Подтверждение переключения API:** шторка `#api-switch-sheet` (`role="dialog"`), содержит объект/причину/предупреждение и блок «VPN-подключение и маршрут Entry → Exit не изменятся»; основная кнопка `[data-api-switch-confirm]` (и `data-autofocus`), отказ `[data-sheet-close]`; после подтверждения — `API · Узел B`, постоянный результат и фокус на «Скрыть», затем возврат фокуса на активную вкладку нижней навигации.
- **Создание ключа:** шторка `#create-sheet` с режимами `.av-segmented`/`[data-tma-create-mode]` («Авто/Вручную»), формой `.tma-mode-panel`, полем имени, селектом страны `.av-select` (на `≥768px` — кастомный listbox, `<768px` — нативный), предупреждением о лимите и результатом `.av-notice` о черновике «Ожидает одобрения»; повторное открытие сбрасывает форму (`tma.js`); архивные ключи без действия восстановления.
- **Оплата:** `.tma-pay-card`, `.tma-pay-breakdown` (визуальные строки долей, `₮`), `.tma-balance-card`, форма `[data-pay-form]` со статусом `[data-pay-status]` и disabled-кнопкой «На проверке» — только презентация, без расчётов.
- **Мониторинг:** `.tma-monitor-card`/`.tma-monitor-list` — базовый статус доступности и время проверки; полная диагностика отсутствует; обновление показывает loading-кнопку и toast только для краткого подтверждения.
- **FM/доступность:** `role="dialog" aria-modal="true"` у шторок, фокус-трап/`Esc`/возврат фокуса через `core.js`; свайпы дублируются кнопками/стрелками; касания ≥44×44; на широком окне колонка центрируется; safe-area учитывается шапкой, таббаром, шторками и тостом.

## 24. Mobile Client (черновик в бэклоге)

Статус: **наработка в бэклоге**, не входит в текущую приёмку дизайн-системы; см. [mobile-spec.md](../mobile-spec.md).

- **Оболочка `.mb-shell`:** колонка до `480px`, `.mb-topbar` с `.av-brand.mb-brand` (полноценный бренд `Avari.Keys v2.0` из `brand.css`: `.av-brand__mark` + `.av-brand__water` + слово; подпись `v2.0 · Mobile`), `.mb-api` (не селект; индикатор `API · Узел A/B`), `.mb-avatar-btn` 44×44, `.mb-main`, виды `[data-mb-view]` (`#profiles`, `#availability`, `#profile`, `#signin`; hash-роутер `mobile.js`), `.mb-tabbar` (`60px + safe-area`, 3 пункта `data-mb-nav`: Профили/Доступность/Профиль), `.mb-toast`; при `data-mb-auth="out"` нижняя навигация и элементы аккаунта скрываются.
- **Профили:** `.mb-summary` (роль/лимит/шкала), `.av-tabs.mb-tabs[data-key-tabs]` (Все/Активные/Ожидают/Архив через `core.js`), карточки `.av-key-card.mb-profile-card` (`.mb-profiles`): активный (кнопки «Получить конфигурацию» / «Детали»), ожидающий узел-владелец (бейдж warning, «Проверить статус»), архив (без действий получения/восстановления). На узких экранах карточки и шторки переносятся без горизонтального скролла.
- **Доступность `.mb-server-list`:** карточка «Ваши серверы» с `.lk-dot`/`.lk-server-row`, кнопка «Обновить» (loading-состояние `.mb-loading`, `.av-btn__spinner`, disabled, «Проверяю…»), отметка свежести `.mb-freshness`; в offline не запускает ложную загрузку, показывает toast «Нет связи с API…», помечает данные устаревшими.
- **Профиль/настройки:** `.mb-account`, `.mb-connection`, `.mb-theme-switch`, `.mb-demo` (демо-блок прототипа: обрыв связи, недоступность Owner — в продукт не переносится), `.mb-about`; кнопка выхода открывает `#mb-signout-sheet` (`role="dialog"`, безопасное «Остаться» с `data-autofocus`).
- **Экспорт конфигурации `#mb-export-sheet`:** состояния ready → loading → done/owner-down; постоянный результат, предупреждение о секрете, действия «Открыть в VPN-приложении» / «Поделиться файлом» / «Скопировать ссылку» (демо-заглушки), `role="status"` результат «Передано в VPN-приложение»; при недоступном Owner — постоянная ошибка «Узел-владелец недоступен» с «Повторить» и «Закрыть». Детали `#mb-details-sheet` (`.av-detail-grid`), ожидание `#mb-pending-sheet`, переключение API `#mb-api-sheet` (те же правила подтверждения и неизменности VPN/Entry → Exit, что в TMA).
- **Вход `#signin` (черновик):** `data-mb-auth`, форма `[data-mb-signin-form]`, поле `#mb-signin-code` с постоянным label/подсказкой/ошибкой `.av-error` и `aria-invalid="true"` при пустом значении (фокус в поле), состояние «Проверяем…», переход к профилям после непустого кода. OQ-08 решён ADR-037; дизайн-состояния bootstrap/повторной аутентификации и способ входа/привязки устройства остаются отдельной задачей (Security ADR / E06-S07-T01/T02).
- **Доступность/адаптация:** `role="dialog"`/`aria-modal`/фокус-трап/`Esc`/возврат фокуса через `core.js`; свайп вниз ручки шторки (`mobile.js`) дублирован кнопкой; safe-area top/bottom; касания ≥44×44; темы `dark/light/fantasy`; длинные строки переносятся; reduced motion отключает анимации.

## Контроллеры паттернов (reference-реализации)

Эти скрипты остаются в `design-system/components/` как справочные реализации для соответствующих входов пакета и не входят в `package/core.js`.

| Файл | Контур | Зависимости от `window.AvariUI` | Собственный API/ответственность |
|---|---|---|---|
| `components/admin.js` | Web Admin | `openSheet(sheet, trigger)`, `closeSheet(sheet)`, `syncActiveIcons(animate)` | hash-роутер разделов и панелей, выдвижное меню сайдбара, зоны/шторки проверки, заявки, роли, матрица (просмотр/редактирование/подтверждение), биллинг и настройки; использует `data-admin-*`, `data-approve-*`, `data-matrix-*` |
| `components/tma.js` | TMA | `openSheet`, `closeSheet`, `syncActiveIcons` | hash-роутер 4 разделов (`data-tma-view/nav`), индикатор связи и offline-сценарий, подтверждаемое переключение API, создание ключа/сброс формы, свайп-закрытие нижних шторок, тосты |
| `components/desktop.js` | Desktop Admin | не требует обязательных вызовов `AvariUI`; использует `openSheet`/`closeSheet` для шторок-подтверждений, если они разметены как `.av-sheet`; опирается на `core.js` для темы/иконок/событий | hash-роутер 10 разделов, горячие клавиши, палитра команд, инспектор, операции, FR-12 state machine, модальные подтверждения `#dt-confirm-modal`, демо-режим; `dt-live` и `dt-toast` |
| `components/mobile.js` | Mobile-черновик | `openSheet`, `closeSheet`, `syncActiveIcons` | hash-роутер 4 видов и вход/выход (`data-mb-auth`), фильтры через `core.js`, получение конфигурации ready/loading/done/owner-down, детали/ожидание, обрыв связи и подтверждаемое переключение API, свайп шторок, тосты |

**Правила для интеграции:** паттерн-контроллер не должен переопределять обработчики `core.js`; для новых действий используйте `AvariUI.openSheet/closeSheet` и события `avari:*`; при повторной инициализации контейнера (SPA) сначала `destroy()`, затем `init(root)`, либо инициализируйте новый контейнер после `AvariUI.init(newRoot)`.

## Быстрые ссылки на примеры

- Базовые компоненты, темы, шторка, состояния: [package/example.html](../package/example.html).
- ЛК: [personal-cabinet.html](../personal-cabinet.html), [ui-kit.html](../ui-kit.html).
- Web Admin: [admin.html](../admin.html), [admin-ui-kit.html](../admin-ui-kit.html).
- TMA: [tma.html](../tma.html), [tma-spec.md](../tma-spec.md).
- Desktop Admin: [desktop.html](../desktop.html), [desktop-spec.md](../desktop-spec.md).
- Mobile-черновик: [mobile.html](../mobile.html), [mobile-spec.md](../mobile-spec.md).
- Бренд: [brand.html](../brand.html).
