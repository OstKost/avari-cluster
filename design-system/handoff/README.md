# Handoff дизайн-системы Avari Cluster

Статус: **пакет `@avari/ui` 1.0.0 готов к передаче в клиентскую реализацию · 21.12.2026**.

Этот каталог фиксирует контракт дизайнерского направления: API компонентов, словарь состояний, правила адаптации и карту экранов. Он дополняет [MASTER.md](../MASTER.md) и [acceptance.md](../acceptance.md) и ссылается на рабочий пакет [package/](../package/README.md).

## Что входит в handoff

| Документ | Содержание |
|---|---|
| [components-api.md](components-api.md) | Контракт каждого компонента: классы, `data-*`, варианты, состояния, ARIA, клавиатура, JS-методы, события, адаптация, длинные строки, примеры |
| [states.md](states.md) | Единый словарь состояний `loading / empty / no-results / error / stale / offline / partial / success / confirmed / pending / draft / archived / disabled / submitting` |
| [adaptation.md](adaptation.md) | Брейкпоинты, контейнеры, таблицы → карточки, матрица, шторки, селекты, safe-area TMA/Mobile, 200% zoom, длинные строки, reduced motion |
| [screen-map.md](screen-map.md) | Карта экранов Web-ЛК, Web-админки, TMA, Desktop Admin и Mobile-черновика, таблица «компонент → где используется» и открытые зависимости |
| [billing-boundary.md](billing-boundary.md) | Граница с биллингом: что презентационного входит в дизайн и что вынесено в отдельный поток |

## Быстрый старт для клиентской реализации

```html
<link rel="stylesheet" href="design-system/package/index.css">
<script defer src="design-system/package/core.js"></script>
```

Для конкретного контура добавьте вход паттерна: `package/admin.css`, `package/tma.css`, `package/desktop.css` или `package/mobile.css` (каждый включает `index.css`). Контроллеры паттернов — reference-реализации в `design-system/components/*.js`; их зависимости от `window.AvariUI` описаны в [components-api.md](components-api.md#контроллеры-паттернов-reference-реализации).

- Явная инициализация: `AvariUI.init(root, options)`; повторный вызов идемпотентен; `instance.destroy()` / `AvariUI.destroy()` очищает слушатели и возвращает нативные контролы.
- Прототипы используют автоматическую инициализацию на `document.documentElement` через `package/core.js`.
- Демо только на входах пакета: [package/example.html](../package/example.html).

## Область и статусы контуров

| Контур | Прототип | Статус |
|---|---|---|
| Web ЛК | [personal-cabinet.html](../personal-cabinet.html), [ui-kit.html](../ui-kit.html) | Принят; переведён на `package/index.css` + `package/core.js` |
| Web Admin | [admin.html](../admin.html), [admin-ui-kit.html](../admin-ui-kit.html) | Принят; переведён на `package/admin.css` + `package/core.js` |
| TMA | [tma.html](../tma.html), [tma-spec.md](../tma-spec.md) | Принят; переведён на `package/tma.css` + `package/core.js` |
| Desktop Admin | [desktop.html](../desktop.html), [desktop-spec.md](../desktop-spec.md) | **Вынесен за первый публичный релиз** (пост-релизный прототип); удобная оболочка Web Admin без ЛК, проверен отдельно; переведён на `package/desktop.css` + `package/core.js` |
| Mobile Client | [mobile.html](../mobile.html), [mobile-spec.md](../mobile-spec.md) | **Черновик в бэклоге**, не входит в текущую приёмку; бренд `Avari.Keys` и вход `package/mobile.css` синхронизированы |

**Открытые зависимости, не блокирующие handoff:**

- **OQ-08** решён [ADR-037](../../_docs/development/client-connection-adr.md) (вариант B); дизайн-состояния bootstrap/повторной аутентификации остаются отдельной задачей.
- **FR-12 и Client Connection ADR-037** — параметры пилота утверждены (таймаут 5 с, 2 проверки, cooldown 30 с, проверка узла до 10 с, свежесть доверия 300 с, автовозврат запрещён) и уточняются POC-010; UI показывает режимы, подтверждение, постоянные уведомления и блокировки.
- **Desktop Admin** — **вынесен за первый публичный релиз 21.12.2026** (как и Mobile Client); сохраняется как пост-релизный прототип удобной оболочки Web Admin. Выбор Tauri v2 / Wails + Go, FR-12 и подпись/поставка — после релиза. Web Admin — основной полный админ-контур первого релиза; вход Web — логин и пароль, passkey дополнительно (ADR-037, редакция 21.12.2026).
- **Mobile-допущения** — вход/привязка устройства, формат передачи конфигурации, secure storage и платформенные соглашения требуют решений (см. [mobile-spec.md](../mobile-spec.md#2-допущения-черновика-требуют-решения)); черновик не объявлен принятым контуром.
- **Биллинг** — формулы, округление, лимиты, стоимость серверов, перенос остатка и обработка платежей в дизайн-пакет не входят; см. [billing-boundary.md](billing-boundary.md).

## Проверки готовности

Выполнено в headless Chromium на локальном HTTP-сервере и `file://` (21.12.2026):

- `package/example.html` открывается по HTTP и `file://`, подключает только входы пакета; ширины `320 / 375 / 768 / 1440`, три темы, 0 ошибок консоли, `scrollWidth <= clientWidth`, один видимый `h1`.
- Проверены API: темы, шторки (`Escape`, фокус-трап, возврат фокуса), кастомный селект `≥ 768px` и нативный `< 768px`, вкладки/фильтры, слайдер, copy, toast, повторный `init()` без дублей событий, `destroy()` и повторная инициализация.
- Прототипы (`personal-cabinet`, `admin`, `admin-ui-kit`, `tma`, `desktop`, `mobile`, `ui-kit`, `package/example`) на `320 / 375 / 768 / 1024 / 1440 px` × `dark / light / fantasy` (120 комбинаций): горизонтальной прокрутки нет, один видимый `h1`, 0 ошибок консоли.
- Проверены ключевые сценарии ЛК, админки, TMA, Desktop и Mobile после перевода на `package/core.js`; Mobile использует `.av-brand` с водой `av-brand-water` и `package/mobile.css`.
- В `package/` и `handoff/` нет формул, округления, лимитов или параметров биллинга.
- Известные ограничения те же, что в [acceptance.md](../acceptance.md): headless safe-area/zoom эмулируются, демо-данные синтетические, реальная сеть/аутентификация/VPN не проверяются.
