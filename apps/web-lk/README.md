# Web ЛК — личный кабинет

Пользовательский кабинет первого публичного релиза Avari Cluster. React 19 + TypeScript + Vite, дизайн-система `@avari/ui` 1.0.0 (`design-system/package/index.css`) и общие компоненты `@avari/ui-react`.

## Запуск

```sh
npm run build -w @avari/web-lk
npm run preview -w @avari/web-lk     # http://127.0.0.1:4174/
```

- **Реальный API:** `/avari-config.json` или `window.__AVARI_CONFIG__` (см. Admin README); без конфигурации показывается ошибка, mock не подставляется.
- **Fixtures:** `/?fixtures=1` (+ `fixtureScenario=`), демо-доступ `user@avari / user-pass`.

## Реализованный контур

- **Публичная регистрация (v6):** форма логин/пароль/имя (`POST /api/v1/auth/register`), экран ожидания одобрения, понятные ошибки weak_password/rate_limited, duplicate возвращает generic Pending; вход до approval запрещён (`403 registration_pending`/`registration_rejected`) без cookie/сессий; после approval — обычный вход, self-профили и экспорт; passkey регистрируется после входа. Политика пароля: 6–256 символов, минимум одна буква и одна цифра.
- **Сброс пароля:** на экране входа «Забыли пароль?» открывает форму логина и нового пароля (`POST /api/v1/auth/password/reset`, `requestPasswordReset`), показывает экран ожидания одобрения администратором; текущий пароль действует до approve, после approve старые сессии завершаются. Новый пароль не сохраняется в localStorage (fixtures хранят только digest).
- Вход по логину/паролю; passkey — дополнительный способ при поддержке сервера; при попытке входа ролью администратора показывается отказ («требуется роль user»).
- **Telegram-аккаунт:** в «Профиле» доступна привязка через Telegram Login Widget (`POST /api/v1/self/telegram/link`, session + CSRF + trusted Origin); статус берётся из `GET /api/v1/session.telegram_bound`. После входа, если аккаунт не привязан, показывается модальное окно с преимуществами (быстрый вход через Telegram, уведомления о серверах, TMA для минимального управления ключами) и переходами «Перейти в настройки»/«Позже». В fixtures виджет отключён (нужен реальный бот), но модальное окно и статусы привязан/не привязан проверяются E2E `P10-LK-TELEGRAM`; секреты/данные виджета не логируются и не сохраняются.
- **MCP-токены (W4):** в «Профиле» карточка `McpTokensCard` (`@avari/ui-react`) позволяет привязанному к Telegram пользователю создать MCP-токен с presets/scopes (`profiles:read`, `profiles:write`, `profiles:export`, «Управление ключами»), увидеть сырой токен один раз, скопировать его и отозвать. Токен не сохраняется в localStorage/sessionStorage и не возвращается после reload; список показывает активные/отозванные/истёкшие токены и `last_used`. Без привязки Telegram показывается предупреждение `mcp-telegram-required` без формы создания; сервер также возвращает `403 telegram_required`. Карточка содержит предупреждение о доставке экспорта/QR через Telegram-бота и отсутствии секретов в тексте MCP-инструментов.
- **Имя профиля:** в «Профиле» поле «Отображаемое имя» сохраняется через `PATCH /api/v1/self/account` (`updateAccountName`); имя показывается в боковом профиле и карточке учётной записи, пустое значение откатывает отображение к `actor_id`; логин, роль и ключи не меняются. Fixtures E2E: `P10-LK-NAME` (валидация, trim, reload-персистентность).
- **Только собственные ресурсы:** `GET /api/v1/self/profiles`, `GET /api/v1/self/profiles/{id}`; сервер отклоняет чужие профили (403); UI не показывает чужие профили и не запрашивает их.
- Обзор (активные подключения, сводка ключей, блок **«Архитектура»** — текущий кластер с серверами, именами, доступностью и тултипом «Установлено на сервере» + статус по наведению/фокусу; мобильная адаптация без горизонтальной прокрутки), «Мои ключи» (фильтры Все/Активные/Ожидают/Черновик/Архив, поиск, состояния loading/empty/no-results/error/pending/draft/archived), **«Оплата»** (статус взноса due/paid/pending/snoozed, рекомендованные сумма/период/даты/дни, реквизиты, snooze, отправка подтверждения оплаты с заметкой, история pending/confirmed/rejected с причиной отклонения; только свои данные с сервера, XSS-безопасный вывод, loading/error/empty и a11y), «Доступность» (базовый статус серверов, stale/offline), «Операции», «Профиль».
- **Экспорт конфигурации:** только напрямую с доверенного origin Owner (`challenge` → `config`), `Cache-Control: no-store`, явные состояния «Owner недоступен»/отказ/истёкший challenge; секрет не кешируется и не сохраняется в localStorage; скачивание/копирование по явному действию; QR-код конфигурации показывается по явному действию «Показать QR-код» (UTF-8, с понятным отказом при превышении ёмкости QR) и дублируется копированием/файлом, секрет не попадает в подписи и DOM как текст.
- **Черновик и операция:** форма создания ключа сохраняет черновик без секретов (`stripSecrets`), черновик и `OperationID` переживают reload, смену API Node и повторный вход. После смены Node — подтверждение, 401 → повторный вход, продолжение с тем же OperationID.
- Потеря API Node: постоянный баннер, пометка данных как устаревших со временем последней синхронизации, подтверждаемое переключение на резервный доверенный Node, сообщение «VPN-подключение и маршрут Entry → Exit не изменились».
- Доступность: семантика, подписи, фокус, контраст, три темы, мобильная раскладка 375 px без горизонтальной прокрутки.

## Границы

- Биллинг/оплата первого релиза реализован в v7-срезе (см. [v7 notice](../../_docs/development/release/e06-contract-v7-notice.md), [billing evidence](../../_docs/development/release/billing-release-evidence.md)); v0.8 M19–M23 (usage/self-service/support/AI) в первый релиз не добавлены.
- Создание собственного профиля разрешено ролью `user` (`self:profile:create` в `permissions`) и проверяется сервером; лимиты `profiles`/`keys` реально применяются Node (персональный сужает ролевой) с `409 limit_exceeded`; в «Профиле» доступно чтение своих лимитов через `GET /api/v1/self/limits` при праве роли `self:limit:read`.
- Реальные self-маршруты и session auth зависят от потока A (см. [_docs/development/client-contract-freeze.md](../../_docs/development/client-contract-freeze.md)).

## Проверки

- `npm run typecheck`, `npm run build -w @avari/web-lk`
- Fixtures E2E: `P10-S02-LK-04` (v6 регистрация/pending/errors), `P10-LK-PASSWORD-RESET` (заявка на сброс пароля и pending), `P10-S02-LK-01`, `P10-LK-TELEGRAM` (модальное окно при входе, Telegram-статус и `mcp-telegram-required` без формы для непривязанного аккаунта), `P10-LK-NAME` (собственное имя в профиле), `P10-LK-MCP` (MCP-токен: создание, показ один раз, отсутствие в storage, reload, отзыв, 375 px без overflow), `P10-S02-LK-02`, `P10-S02-LK-03` (биллинг v7), `P10-09/P10-10`, `P10-LK-A11Y` (`node tests/e2e/run-fixtures.mjs`, 28/28).
- Playwright Web ЛК: `npm run e2e:web:keys` — фокус в форме, Pending→Applied, 403-состояние, автоматический Owner при одном узле; сценарии и release-gate см. в [_docs/development/testing/web-key-regression.md](../../_docs/development/testing/web-key-regression.md).
- Реальный API: `P10-REAL-05`, `P10-REAL-08` — **pass** на `avari-node` (CORS direct, свои профили, создание→Applied, Owner export, 403 на чужие ресурсы, passkey register/login/step-up, self-list/export после rotate); `P10-REAL-12` — биллинг v7 (статус/реквизиты/snooze/pending/история/аудит); `P10-REAL-14/15` — v6 публичная регистрация → pending denied → approve → login → self create/export, reject, role:assign promote/demote/stale 409/self 403; `P10-MULTI-REAL-03/05/06` — **pass** two-node failover + v6 регистрация/одобрение/создание/Owner export/role:assign на node-b.

- Telegram в «Профиле»: привязка через Login Widget или кнопкой «Привязать через бота» (одноразовый deep-link `t.me/<bot>?start=link_<token>` с подтверждением в Telegram и проверкой статуса).
