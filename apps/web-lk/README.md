# Web ЛК — личный кабинет

Пользовательский кабинет первого публичного релиза Avari Cluster. React 19 + TypeScript + Vite, дизайн-система `@avari/ui` 1.0.0 (`design-system/package/index.css`) и общие компоненты `@avari/ui-react`.

## Запуск

```sh
npm run build -w @avari/web-lk
npm run preview -w @avari/web-lk     # http://127.0.0.1:4174/
```

- **Реальный API:** `/avari-config.json` или `window.__AVARI_CONFIG__` (см. Web Admin README); без конфигурации показывается ошибка, mock не подставляется.
- **Fixtures:** `/?fixtures=1` (+ `fixtureScenario=`), демо-доступ `user@avari / user-pass`.

## Реализованный контур

- **Публичная регистрация (v6):** форма логин/пароль/имя (`POST /api/v1/auth/register`), экран ожидания одобрения, понятные ошибки weak_password/rate_limited, duplicate возвращает generic Pending; вход до approval запрещён (`403 registration_pending`/`registration_rejected`) без cookie/сессий; после approval — обычный вход, self-профили и экспорт; passkey регистрируется после входа.
- Вход по логину/паролю; passkey — дополнительный способ при поддержке сервера; при попытке входа ролью администратора показывается отказ («требуется роль user»).
- **Только собственные ресурсы:** `GET /api/v1/self/profiles`, `GET /api/v1/self/profiles/{id}`; сервер отклоняет чужие профили (403); UI не показывает чужие профили и не запрашивает их.
- Обзор (активные подключения, сводка ключей), «Мои ключи» (фильтры Все/Активные/Ожидают/Черновик/Архив, поиск, состояния loading/empty/no-results/error/pending/draft/archived), **«Оплата»** (статус взноса due/paid/pending/snoozed, рекомендованные сумма/период/даты/дни, реквизиты, snooze, отправка подтверждения оплаты с заметкой, история pending/confirmed/rejected с причиной отклонения; только свои данные с сервера, XSS-безопасный вывод, loading/error/empty и a11y), «Доступность» (базовый статус серверов, stale/offline), «Операции», «Профиль».
- **Экспорт конфигурации:** только напрямую с доверенного origin Owner (`challenge` → `config`), `Cache-Control: no-store`, явные состояния «Owner недоступен»/отказ/истёкший challenge; секрет не кешируется и не сохраняется в localStorage; скачивание/копирование по явному действию.
- **Черновик и операция:** форма создания ключа сохраняет черновик без секретов (`stripSecrets`), черновик и `OperationID` переживают reload, смену API Node и повторный вход. После смены Node — подтверждение, 401 → повторный вход, продолжение с тем же OperationID.
- Потеря API Node: постоянный баннер, пометка данных как устаревших со временем последней синхронизации, подтверждаемое переключение на резервный доверенный Node, сообщение «VPN-подключение и маршрут Entry → Exit не изменились».
- Доступность: семантика, подписи, фокус, контраст, три темы, мобильная раскладка 375 px без горизонтальной прокрутки.

## Границы

- Биллинг/оплата первого релиза реализован в v7-срезе (см. [v7 notice](../../_docs/development/release/e06-contract-v7-notice.md), [billing evidence](../../_docs/development/release/billing-release-evidence.md)); v0.8 M19–M23 (usage/self-service/support/AI) в первый релиз не добавлены.
- Создание собственного профиля ограничено grant `self:profile:create` и серверными проверками; лимиты `profiles`/`keys` реально применяются Node (персональный сужает ролевой) с `409 limit_exceeded`; в «Профиле» доступно чтение своих лимитов через `GET /api/v1/self/limits` при grant `self:limit:read`.
- Реальные self-маршруты и session auth зависят от потока A (см. [_docs/development/client-contract-freeze.md](../../_docs/development/client-contract-freeze.md)).

## Проверки

- `npm run typecheck`, `npm run build -w @avari/web-lk`
- Fixtures E2E: `P10-S02-LK-04` (v6 регистрация/pending/errors), `P10-S02-LK-01`, `P10-S02-LK-02`, `P10-S02-LK-03` (биллинг v7), `P10-09/P10-10`, `P10-LK-A11Y` (`node tests/e2e/run-fixtures.mjs`, 21/21).
- Playwright Web ЛК: `npm run e2e:web:keys` — фокус в форме, Pending→Applied, 403-состояние, автоматический Owner при одном узле; сценарии и release-gate см. в [_docs/development/testing/web-key-regression.md](../../_docs/development/testing/web-key-regression.md).
- Реальный API: `P10-REAL-05`, `P10-REAL-08` — **pass** на `avari-node` (CORS direct, свои профили, создание→Applied, Owner export, 403 на чужие ресурсы, passkey register/login/step-up, self-list/export после rotate); `P10-REAL-12` — биллинг v7 (статус/реквизиты/snooze/pending/история/аудит); `P10-REAL-14/15` — v6 публичная регистрация → pending denied → approve → login → self create/export, reject, role:assign promote/demote/stale 409/self 403; `P10-MULTI-REAL-03/05/06` — **pass** two-node failover + v6 регистрация/одобрение/создание/Owner export/role:assign на node-b.
