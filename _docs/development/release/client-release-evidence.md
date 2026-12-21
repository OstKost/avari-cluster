# Пакет клиентских свидетельств для E08-S07 / E08-S08

[POC-010 отчёт](../poc-010-report.md) · [Заморозка контрактов](../client-contract-freeze.md) · [Контракт потока A v4 + уведомление](e06-contract-v4-notice.md) · [Запрос контракта v3 потоку A](e06-contract-v3-request.md) · [Manual QA TMA (реальный Telegram)](tma-real-telegram-qa.md) · [ADR-037](../client-connection-adr.md) · [Артефакты](evidence/)

**Статус на 21.12.2026:** клиентский SDK, Web Admin, Web ЛК и TMA User
реализованы; контракт потока A `contracts/e06-v4` (`work/platform-release`
`656a306`) смержен в `feat/client-release` (merge `ca5d848`) без правок
backend/OpenAPI/Proto/auth-схем. Все автоматические проверки и реальный E2E
против `avari-node` на **`contracts/e06-v4`** пройдены: **12/12** одноузловой
(включая passkey через Chromium CDP virtual authenticator, CORS trusted/untrusted,
rotate metadata + self-export, отключённые UI-разделы backend-заглушек) и
**5/5** двухузловой (два реальных `avari-node`, CORS без test-only proxy,
автоматическая доставка межузлового `create` через Peers → Owner `Applied`,
RTT-выбор, `SIGKILL node-a` → подтверждаемое переключение на `node-b` → 401 →
повторный вход, сохранение OperationID/статуса/черновика, Owner export/VPN).
Открытый внешний блокер — **реальный Telegram** (iOS/Android/Desktop/WebView,
тестовый бот, `signature`/fallback): среда недоступна, подготовлены
[manual QA чеклист и фикстуры](tma-real-telegram-qa.md), статус **blocked**, не
pass. Оставшиеся backend-пробелы (block/unblock handler, session-мутации и
полные read-формы admin-доменов, Collector proxy, Owner export при смене API
Node) отражены в [запросе v3](e06-contract-v3-request.md) и явно отключены/
помечены в UI Web Admin (`P10-REAL-09`).

## Версии сборок и окружение

Источник: [evidence/build-info.json](evidence/build-info.json).

| Компонент | Версия | Сборка | Где |
|---|---|---|---|
| `@avari/client-sdk` | 0.1.0 | `tsc` + demo `vite build` | `packages/client-sdk/dist`, `dist-demo` |
| `@avari/ui-react` | 0.1.0 | TypeScript source, tests | `packages/ui-react` |
| `@avari/ui` (дизайн-система) | 1.0.0 | CSS/JS package | `design-system/package` |
| `@avari/web-admin` | 0.1.0 | Vite production build | `apps/web-admin/dist` |
| `@avari/web-lk` | 0.1.0 | Vite production build | `apps/web-lk/dist` |
| `@avari/tma-user` | 0.1.0 | Vite production build | `apps/tma/dist` |

- Ветка: `feat/client-release`; контракт: тег `contracts/e06-v4`, `work/platform-release` `656a306` (merge в B `ca5d848`).
- Fixtures E2E: preview-серверы `127.0.0.1:4173/4174/4175`, headless Chrome, синтетические данные.
- Одноузловой реальный API E2E: `avari-node`, `avari-membership`, `avari-auth` из `backend/` на `contracts/e06-v4`; синтетические PKI/trust, `Auth.Accounts`, `Auth.TMA` (тестовый Ed25519 ключ), `Auth.Passkey` (`RPID=localhost`, origin фронтенда), `Auth.TrustedOrigins` = отдельный статический HTTPS frontend origin `https://localhost:29443`; браузер ходит на **реальный** origin узла `https://localhost:28443` через credentialed CORS Node (без API/CORS proxy); TLS-сертификаты узлов RSA (Chrome не принимает Ed25519 server cert), CA/root/result signing keys — Ed25519; grant v3/v4; Chromium CDP `WebAuthn.enable` + `addVirtualAuthenticator` (CTAP2 internal, resident key, UV).
- Двухузловой реальный API E2E: два процесса `avari-node` (`node-a`, `node-b`) на реальных HTTPS origin `https://localhost:28643`/`https://localhost:28743`, общие синтетические CA/root, взаимные mTLS Peers, подписанный discovery на два origin, отдельные data dir и fake runtime; статический frontend origin `https://localhost:29643`; браузер ходит к обоим реальным origin узлов через Node credentialed CORS (test-only CORS proxy удалён); для детерминированного RTT-выбора в Playwright route добавлена задержка 220 мс только на probe `node-b /api/v1/node` (запросы идут в реальный узел); `node-a` останавливается `SIGKILL`.
- Секреты: только синтетические данные; реальные профили, credentials, Bot Token, полные реальные initData и инфраструктурные адреса не использовались.

## Результаты проверок

| Проверка | Команда | Результат | Лог/отчёт |
|---|---|---|---|
| Линтер | `npm run lint` | pass (0 errors, 7 предупреждений fast-refresh/exhaustive-deps) | [check-lint.log](evidence/check-lint.log) |
| Типы | `npm run typecheck` | pass | [check-typecheck.log](evidence/check-typecheck.log) |
| Unit SDK | `npm run test:sdk` | pass 24/24 | [check-test.log](evidence/check-test.log), `packages/client-sdk/tests/*` |
| Unit UI | `npm run test:ui` | pass 5/5 | [check-test.log](evidence/check-test.log) |
| Production builds | `npm run build:apps` | pass | [check-build.log](evidence/check-build.log), `build-info.json` |
| Fixtures E2E + A11Y | `npm run e2e:fixtures` | pass 17/17 | [fixtures-summary.log](evidence/fixtures-summary.log), [fixtures-report.json](evidence/fixtures-report.json) |
| Реальный API E2E, 1 узел | `npm run e2e:real:single` | **pass 12/12** | [real-api-summary.log](evidence/real-api-summary.log), [real-api-report.json](evidence/real-api-report.json), [real-node.log](evidence/real-node.log), [real-api-run.log](evidence/real-api-run.log) |
| Реальный API E2E, 2 узла | `npm run e2e:real:multinode` | **pass 5/5** | [real-multinode-summary.log](evidence/real-multinode-summary.log), [real-multinode-report.json](evidence/real-multinode-report.json), [node-a.log](evidence/real-multinode-node-a.log), [node-b.log](evidence/real-multinode-node-b.log), [real-multinode-run.log](evidence/real-multinode-run.log) |
| Реальный Telegram (manual QA) | см. [чеклист](tma-real-telegram-qa.md) | **blocked** — внешний QA-стенд/бот/клиенты недоступны | [tma-real-telegram-qa.md](tma-real-telegram-qa.md), fixtures |

### Fixtures E2E (17/17 pass)

- Web Admin: `P10-S02-01` вход/ошибки/passkey-заглушка; `P10-S02-02` профили, Pending → Applied, Conflict/Revoked, критические подтверждения, аудит; `P10-S02-03` каталог пользователей; `P10-S02-04` membership/trust, stale-trust 403; `P10-S02-05` заявки/роли/узлы/каскады/биллинг; `P10-S02-06` мониторинг E07-S05 и Collector down; `P10-05/P10-09/P10-16` потеря/подтверждение смены Node, 401 reauth, тот же OperationID; `P10-A11Y`.
- Web ЛК: `P10-S02-LK-01` только свои профили; `P10-S02-LK-02` Owner export/owner-unavailable; `P10-09/P10-10` draft/reload/switch/reauth/OperationID; `P10-LK-A11Y` 375/1280 px.
- TMA: `P10-S04-01` initData и только свои профили; `P10-12/P10-15` Owner export + восстановление стартового URL; `P10-05/P10-09/P10-14` потеря Node, подтверждение смены, повторная Telegram-сессия, сохранение OperationID/черновика; `P10-07/P10-15` recovery-экран; `P10-TMA-A11Y` 390 px.
- Доступность (`accessibilityAudit`): один видимый `h1`, доступные имена контролов/полей, отсутствие дублирующихся `id`, отсутствие горизонтальной прокрутки, контраст текста по WCAG, переход фокуса по `Tab`; диалоги закрываются `Escape` с возвратом фокуса; начальный фокус подтверждения — на безопасной «Отмене».

### Реальный API E2E, один узел (12/12 pass, `avari-node` @ `contracts/e06-v4`)

| Сценарий | Проверено на реальном API | Результат |
|---|---|---|
| `P10-REAL-01` | `avari-node` запущен; `/api/v1/node` = 200 `node-a`; `/api/v1/discovery` = 200, подпись Ed25519 проверена pinned root; `/api/v1/operations/session-probe` operator mTLS = 404; `/api/v1/session` без cookie (operator) = 401, без сертификата = 403; CORS: preflight `OPTIONS /api/v1/session/commands` с trusted Origin = `204` + `Access-Control-Allow-Origin/Credentials` + `X-Avari-CSRF`/`Vary: Origin`, untrusted Origin = `403` без CORS-заголовков, GET `/api/v1/discovery` с trusted Origin возвращает CORS-заголовки | **pass** |
| `P10-REAL-02` | Web Admin через реальный origin узла (frontend origin отдельный): логин `admin@lab.invalid` (Argon2id, cookie `__Host-avari_session`, CSRF), `GET /api/v1/session` grants v3/v4, создание профиля через `POST /api/v1/session/commands` `{grant, command, payload}`, Pending → Owner decision → runtime → `Applied`, список `GET /api/v1/profiles`, Owner export по session (`challenge` → `config`, `Cache-Control: no-store`), аудит | **pass** |
| `P10-REAL-03` | Web Admin Conflict: внешняя ротация версии → stale UI-ротация → Owner decision `Conflict`; отказ 403 на несовпадающий grant/action без автоповтора | **pass** |
| `P10-REAL-04` | Web Admin каталог: `user:write` session-команда, `GET /api/v1/operations/{id}?kind=catalog` = `Applied` с `user_result`, пользователь виден в `GET /api/v1/users` | **pass** |
| `P10-REAL-09` | Web Admin UI-ограничения backend: разделы Мониторинг/Заявки/Доступ и доверие/Роли/Узлы/Каскады/Биллинг в реальном API имеют `aria-disabled`, бейдж `Недоступно` и пояснение; клик показывает notice без перехода; прямой `#billing` рендерит страницу «Биллинг: раздел недоступен» (не заглушку); на профилях кнопка «Заблокировать» disabled с причиной `400 unsupported_action` и notice; в Настройках панель `Ограничения backend contracts/e06-v4` перечисляет все ограничения | **pass** |
| `P10-A11Y-REAL-ADMIN` | доступность/контраст/фокус/консоль на реальном API | **pass** |
| `P10-REAL-05` | Web ЛК: логин `user@lab.invalid`, `GET /api/v1/self/profiles`, создание своего профиля (`self:profile:create`) → `Applied`, Owner export по session, чужие профили отсутствуют, `GET /api/v1/profiles` для роли `user` = 403 | **pass** |
| `P10-A11Y-REAL-LK` | доступность/консоль Web ЛК на реальном API | **pass** |
| `P10-REAL-06` | TMA: Telegram `initData` с Ed25519-подписью синтетическим тестовым ключом → `POST /api/v1/auth/tma` = 200, только свои профили, создание ключа (`self:profile:create`) → `Applied`, Owner export по session, админский профиль не виден | **pass** |
| `P10-REAL-07` | TMA неверная подпись `initData` → реальный `POST /api/v1/auth/tma` = 403 без fallback/downgrade → recovery-экран | **pass** |
| `P10-REAL-08` | Passkey (Chromium CDP virtual authenticator, CTAP2 internal + UV): Web Admin регистрация (`register 201`), вход по passkey, step-up перед критическим `critical:rotate` → `Applied`; v4 metadata: после rotate admin-профиля `GET /api/v1/profiles` сохраняет `name='Real Admin Profile'` и route, после rotate user-профиля `Real LK Key` сохраняются `name/user_id='user-main'/route/server_id='node-a'`; Web ЛК после admin-rotate видит свой профиль в self-list, Owner export работает, затем регистрация/вход по passkey | **pass** |
| `P10-A11Y-REAL-TMA` | доступность/консоль/ширина TMA на реальном API | **pass** |

Скриншоты одноузлового прогона: [real-web-admin.png](evidence/real-web-admin.png), [real-web-admin-users.png](evidence/real-web-admin-users.png), [real-web-admin-backend-limits.png](evidence/real-web-admin-backend-limits.png), [real-web-lk.png](evidence/real-web-lk.png), [real-tma.png](evidence/real-tma.png), [real-passkey-admin.png](evidence/real-passkey-admin.png), [real-passkey-lk.png](evidence/real-passkey-lk.png).

### Реальный API E2E, два узла (5/5 pass, `avari-node` @ `contracts/e06-v4`)

| Сценарий | Проверено на реальном двухузловом стенде | Результат |
|---|---|---|
| `P10-MULTI-REAL-01` | Оба `avari-node` живы; `/api/v1/discovery` каждого узла = 200 с одинаковым payload на два **реальных** origin узлов и валидной подписью root; на каждом узле CORS preflight trusted Origin = `204` + allow credentials, untrusted = `403`; Web Admin на отдельном frontend origin: probes обоих реальных узлов `Доступен`, RTT `node-a` < `node-b` (задержка probe через Playwright route только на `/api/v1/node`, не proxy), выбран `node-a`; запросы probe ушли на оба реальных origin | **pass** |
| `P10-MULTI-REAL-02` | Web Admin на `node-a`: межузловая команда `create` с `owner_id=node-b` принята `node-a` и **автоматически доставлена через gRPC Peers на `node-b`** (`Name/Route/UserID/ServerID` в `PendingCommand` v4) → операция `Applied` без ручного повтора на Owner (`lastNodeId=node-a`), `GET /admin/v1/confirmed/node-b/{id}` = 200, аудит `node-b` без `Denied` и с `Applied`; профиль owner `node-a` → `Applied` и Owner export с `node-a` | **pass** |
| `P10-MULTI-REAL-03` | Web ЛК на `node-a`: логин `user@lab.invalid`, создание своего ключа → `Applied`, Owner export с `node-a`, черновик формы сохранён в localStorage без секретов | **pass** |
| `P10-MULTI-REAL-04` | `SIGKILL node-a`; Web Admin после 2 отказов показывает баннер потери и `Переключить на node-b`; диалог подтверждения с предупреждением про VPN-подключение и `node-a → node-b`; подтверждение → GET `session-probe` на реальном `node-b` = **401** (CORS) → экран повторного входа с контекстом; вход на `node-b`; OperationID и статусы сохранены (`Applied` до и после failover); профиль `Peer Coordinated Profile` на owner `node-b` виден и экспортируется; создан/экспортирован новый профиль на `node-b`; runtime-состояние и data dir `node-a` сохранены | **pass** |
| `P10-MULTI-REAL-05` | Web ЛК: после отказа `node-a` и подтверждаемого переключения на `node-b` GET `session-probe` на `node-b` = **401**, экран входа с сообщением о сохранённом черновике/операциях; повторный вход; OperationID/статус `Applied` сохранены; форма показывает сохранённый черновик, после создания нового ключа на `node-b` → `Applied`, Owner export с `node-b`, черновик очищен | **pass** |

Скриншоты/логи двухузлового прогона: [real-multinode-probes.png](evidence/real-multinode-probes.png), [real-multinode-admin-node-b.png](evidence/real-multinode-admin-node-b.png), [real-multinode-lk-node-b.png](evidence/real-multinode-lk-node-b.png), [real-multinode-node-a.log](evidence/real-multinode-node-a.log), [real-multinode-node-b.log](evidence/real-multinode-node-b.log), [real-multinode-report.json](evidence/real-multinode-report.json).

## UI: недоступные backend-разделы (не показываются как заглушки)

В реальном API (`contracts/e06-v4`) Web Admin:
- В навигации разделы **Мониторинг, Заявки, Доступ и доверие, Роли, Узлы, Каскады, Биллинг** имеют `aria-disabled`, бейдж `Недоступно` и пояснение в `title`; клик показывает warning-notice с причиной и не открывает раздел; прямой hash рендерит страницу `«<раздел>: раздел недоступен»` с объяснением backend-среза (`data-testid="backend-unavailable-section"`), а не пустые read-заглушки.
- **Ключи и профили**: кнопка «Заблокировать» disabled с причиной `400 unsupported_action` и notice `Блокировка профиля недоступна` (`data-testid="backend-unavailable-block"`); создание, ротация, отзыв, экспорт остаются доступны (контракт v4).
- **Настройки**: панель `Ограничения backend contracts/e06-v4` (`data-testid="backend-limitations"`) перечисляет все скрытые/отключённые разделы и действия.
- **Fixtures-режим** (`?fixtures=1`) сохраняет демонстрационные экраны для UI/E2E; на них показывается бейдж fixtures, и они не являются свидетельством реализации backend.
- В Web ЛК и TMA все используемые маршруты (`self/profiles`, `self/availability`, Owner export, session) реализованы в v4 и не отключаются.

## Точные наблюдения и оставшиеся блокеры (поток A)

Подтверждено исправленным в `contracts/e06-v4`:
- **5.1 metadata после rotate** — `ProfileView`/`ProfileUserID` сохраняют `name/route/user_id/server_id`; self-list и Owner export работают после rotate (проверено `P10-REAL-08`).
- **5.2 `PendingCommand` metadata** — межузловой `create` автоматически доходит до Owner через Peers и применяется (`P10-MULTI-REAL-02`), без ручного перенаправления.
- **5.3 CORS/Origin** — браузер работает с реальными origin узлов без test-only proxy; trusted preflight `204`/CORS-заголовки, untrusted `403` без CORS.
- **Grant/критические действия** — `billing:read/adjust`, `limit:read/write`, `self:balance:read`, `critical:revoke` выпускаются через CLI (проверено issuance в E2E); критические действия помечены в grant v3/session. Клиент адаптирован: `HttpTransport` больше не отправляет request-header `Cache-Control` (использует fetch `cache: "no-store"` и проверяет `Cache-Control: no-store` ответа), т.к. статический allowlist CORS v4 его не содержит.

Остаётся открытым (backend/RC, не реализовано в v4; см. [запрос v3](e06-contract-v3-request.md)):
- `block`/`unblock` handler — `POST /api/v1/session/commands` возвращает `400 unsupported_action`; UI отключает кнопку с пояснением.
- Session-мутации и полные read-формы membership/trust/grants/roles/nodes/cascades/requests/billing/limits — UI разделы отключены/помечены, заглушки не показываются.
- Прокси Collector для `GET /api/v1/monitoring/overview` (`collector_available:false`) — раздел Мониторинг отключён в real API.
- Решение по Owner export при смене API Node (Node-локальная сессия): клиент ходит напрямую на origin владельца; профиль `node-b` экспортируется после входа на `node-b`, данные `node-a` сохраняются на `node-a`.
- Реальный Telegram (iOS/Android/Desktop/WebView, тестовый бот, `signature`/fallback `cmd/avari-auth`) — **blocked (внешний QA)**; чеклист/фикстуры готовы, синтетический Ed25519 и 403 без downgrade проверены на реальном Node.

## Ворота E08-S07/S08 и оставшиеся ограничения

| Условие | Состояние |
|---|---|
| Клиентские сборки Web Admin, Web ЛК, TMA и SDK готовы и воспроизводимо собираются | **готово** |
| SDK unit-тесты, UI-тесты, lint, типы, production builds | **готово** |
| Fixtures E2E и проверка доступности (клавиатура/контраст/фокус/ширина) | **готово** (17/17) |
| E2E Web Admin/Web ЛК/TMA через реальный API от входа до подтверждённой операции | **готово** (12/12, `contracts/e06-v4`) |
| Passkey WebAuthn: регистрация, вход и step-up критического действия | **готово** (Chromium CDP virtual authenticator, реальный `avari-node`, Web Admin + Web ЛК) |
| Реальный multi-node failover (два `avari-node`, discovery/registry, RTT, Peers, автоматическая доставка create, подтверждаемое переключение, 401 reauth, сохранение OperationID/статуса/черновика, Owner export/VPN-профиль) | **готово** (5/5, `contracts/e06-v4`, без CORS proxy) |
| UI не показывает backend-заглушки как рабочие данные | **готово**: разделы отключены/помечены с пояснением, панель ограничений в Настройках (`P10-REAL-09`) |
| Проверка TMA на реальных Telegram-клиентах (iOS/Android/Desktop/WebView, матрица `signature`/fallback, тестовый бот) | **blocked (внешний QA-блокер)**: чеклист/фикстуры подготовлены; синтетический Ed25519/403 проверены на реальном Node |
| Оставшиеся backend-срезы: block/unblock handler, session-мутации/read-формы admin-доменов, Collector proxy, решение Owner export при смене API Node | **blocker потока A**; точный запрос — [e06-contract-v3-request.md](e06-contract-v3-request.md) |
| E08-S07/S08 приёмка | **клиентский пакет готов как вход**; итоговый go/no-go зависит от внешнего Telegram QA и оставшихся backend-срезов, а также других потоков E01–E08 |

Детали контракта: [e06-contract-v4-notice.md](e06-contract-v4-notice.md), [e06-contract-freeze.md](e06-contract-freeze.md) (владелец — поток A), [client-contract-freeze.md](../client-contract-freeze.md), [e06-contract-v3-request.md](e06-contract-v3-request.md).
