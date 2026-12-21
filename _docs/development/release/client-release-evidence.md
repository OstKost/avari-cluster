# Пакет клиентских свидетельств для E08-S07 / E08-S08

[POC-010 отчёт](../poc-010-report.md) · [Заморозка контрактов](../client-contract-freeze.md) · [Контракт потока A: Ревизия v2](e06-contract-freeze.md#ревизия-v2-после-запроса-потока-b) · [Запрос контракта v3 потоку A](e06-contract-v3-request.md) · [Manual QA TMA (реальный Telegram)](tma-real-telegram-qa.md) · [ADR-037](../client-connection-adr.md) · [Артефакты](evidence/)

**Статус на 21.12.2026:** клиентский SDK, Web Admin, Web ЛК и TMA User
реализованы; контракт потока A `contracts/e06-v2` (`work/platform-release`
`261d624`) смержен в `feat/client-release`. Все автоматические проверки и
реальный E2E против `avari-node` пройдены: **11/11** одноузловой сценарий
(включая passkey через Chromium CDP virtual authenticator) и **5/5** двухузловой
сценарий (два реальных `avari-node`, подписанный discovery, RTT, Peers,
подтверждаемое переключение, 401 → повторный вход, сохранение
OperationID/статуса/черновика, Owner export). Открытый внешний блокер —
**реальный Telegram** (iOS/Android/Desktop/WebView, тестовый бот,
`signature`/fallback): среде потока B недоступен, подготовлены воспроизводимый
[manual QA чеклист и фикстуры](tma-real-telegram-qa.md), статус остаётся
**blocked**, не pass. Backend-пробелы вне v2 и найденные на реальном E2E
дефекты сведены в [запрос контракта v3 потоку A](e06-contract-v3-request.md).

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

- Ветка: `feat/client-release`; контракт: `contracts/e06-v2` / `work/platform-release` `261d624` (merge-коммит `4d4dd47`).
- Fixtures E2E: preview-серверы `127.0.0.1:4173/4174/4175`, headless Chrome, синтетические данные.
- Одноузловой реальный API E2E: собранные из `backend/` `avari-node`, `avari-membership`, `avari-auth`; синтетические PKI/trust, `Auth.Accounts` (`admin@lab.invalid`/`web-admin`, `user@lab.invalid`/`user` + `TelegramUserID`), `TrustedOrigins`, `avari-grant-v3` через `cmd/avari-membership issue-session-grant`, подписанный `Discovery`, локальный fake Unix runtime, same-origin HTTPS trusted-origin proxy; cookie `__Host-avari_session` + `X-Avari-CSRF`; passkey origin `https://localhost:29443` (RPID `localhost`), Chromium CDP `WebAuthn.enable` + `addVirtualAuthenticator` (CTAP2 internal, resident key, UV).
- Двухузловой реальный API E2E: два процесса `avari-node` (`node-a`, `node-b`) с общими синтетическими CA/root, взаимными mTLS Peers, подписанным discovery на два origin, отдельными data dir и fake Unix runtime; grant v3 выпущены отдельно для каждого owner; браузерные same-origin HTTPS proxy с test-only CORS и задержкой probe `node-b` 220 мс для детерминированного RTT-выбора; `node-a` останавливается `SIGKILL` для failover.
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
| Реальный API E2E, 1 узел | `npm run e2e:real:single` | **pass 11/11** | [real-api-summary.log](evidence/real-api-summary.log), [real-api-report.json](evidence/real-api-report.json), [real-node.log](evidence/real-node.log) |
| Реальный API E2E, 2 узла | `npm run e2e:real:multinode` | **pass 5/5** | [real-multinode-summary.log](evidence/real-multinode-summary.log), [real-multinode-report.json](evidence/real-multinode-report.json), [node-a.log](evidence/real-multinode-node-a.log), [node-b.log](evidence/real-multinode-node-b.log), [real-e2e-final.log](evidence/real-e2e-final.log) |
| Реальный Telegram (manual QA) | см. [чеклист](tma-real-telegram-qa.md) | **blocked** — внешний QA-стенд/бот/клиенты недоступны | [tma-real-telegram-qa.md](tma-real-telegram-qa.md), fixtures |

### Fixtures E2E (17/17 pass)

- Web Admin: `P10-S02-01` вход/ошибки/passkey-заглушка; `P10-S02-02` профили, Pending → Applied, Conflict/Revoked, критические подтверждения, аудит; `P10-S02-03` каталог пользователей; `P10-S02-04` membership/trust, stale-trust 403; `P10-S02-05` заявки/роли/узлы/каскады/биллинг; `P10-S02-06` мониторинг E07-S05 и Collector down; `P10-05/P10-09/P10-16` потеря/подтверждение смены Node, 401 reauth, тот же OperationID; `P10-A11Y`.
- Web ЛК: `P10-S02-LK-01` только свои профили; `P10-S02-LK-02` Owner export/owner-unavailable; `P10-09/P10-10` draft/reload/switch/reauth/OperationID; `P10-LK-A11Y` 375/1280 px.
- TMA: `P10-S04-01` initData и только свои профили; `P10-12/P10-15` Owner export + восстановление стартового URL; `P10-05/P10-09/P10-14` потеря Node, подтверждение смены, повторная Telegram-сессия, сохранение OperationID/черновика; `P10-07/P10-15` recovery-экран; `P10-TMA-A11Y` 390 px.
- Доступность (`accessibilityAudit`): один видимый `h1`, доступные имена контролов/полей, отсутствие дублирующихся `id`, отсутствие горизонтальной прокрутки, контраст текста по WCAG, переход фокуса по `Tab`; диалоги закрываются `Escape` с возвратом фокуса; начальный фокус подтверждения — на безопасной «Отмене».

### Реальный API E2E, один узел (11/11 pass, `avari-node` @ `contracts/e06-v2`)

| Сценарий | Проверено на реальном API | Результат |
|---|---|---|
| `P10-REAL-01` | `avari-node` запущен; `/api/v1/node` = 200 `node-a`; `/api/v1/discovery` = 200, подпись Ed25519 проверена pinned root; `/api/v1/operations/session-probe` operator mTLS = 404; `/api/v1/session` без cookie (operator) = 401, без сертификата = 403 | **pass** |
| `P10-REAL-02` | Web Admin: логин `admin@lab.invalid` (Argon2id, cookie `__Host-avari_session`, CSRF), `GET /api/v1/session` grants v3, создание профиля через `POST /api/v1/session/commands` `{grant, command, payload}`, Pending (`AcceptedLocally`) → Owner decision → runtime Ensure/Observe → `Applied`, список `GET /api/v1/profiles`, Owner export по session (`challenge` → `config`, `Cache-Control: no-store`), аудит `GET /api/v1/audit?operation_id=` | **pass** |
| `P10-REAL-03` | Web Admin Conflict: внешняя ротация версии → stale UI-ротация → Owner decision `Conflict` виден в OperationCard; отказ 403 на несовпадающий grant/action без автоповтора | **pass** |
| `P10-REAL-04` | Web Admin каталог: `user:write` session-команда, `GET /api/v1/operations/{id}?kind=catalog` = `Applied` с `user_result`, пользователь виден в `GET /api/v1/users` | **pass** |
| `P10-A11Y-REAL-ADMIN` | доступность/контраст/фокус/консоль на реальном API | **pass** |
| `P10-REAL-05` | Web ЛК: логин `user@lab.invalid`, `GET /api/v1/self/profiles`, создание своего профиля (`self:profile:create`) → `Applied`, Owner export по session, чужие профили отсутствуют, `GET /api/v1/profiles` для роли `user` = 403 | **pass** |
| `P10-A11Y-REAL-LK` | доступность/консоль Web ЛК на реальном API | **pass** |
| `P10-REAL-06` | TMA: Telegram `initData` с Ed25519-подписью синтетическим тестовым ключом → `POST /api/v1/auth/tma` = 200, только свои профили, создание ключа (`self:profile:create`) → `Applied`, Owner export по session, админский профиль не виден | **pass** |
| `P10-REAL-07` | TMA неверная подпись `initData` → реальный `POST /api/v1/auth/tma` = 403 без fallback/downgrade → recovery-экран | **pass** |
| `P10-REAL-08` | Passkey (Chromium CDP virtual authenticator, CTAP2 internal + UV): Web Admin регистрация `POST /api/v1/auth/passkey/register/challenge` = 200 → `register` = 201, вход после logout `login/challenge` 200 → `login` 200, step-up (`login/challenge/login` повторно) перед критическим действием `critical:rotate` с fresh checkpoint → операция `Applied`; Web ЛК регистрация 200/201 и вход по passkey 200; консоль без ошибок | **pass** |
| `P10-A11Y-REAL-TMA` | доступность/консоль/ширина TMA на реальном API | **pass** |

Скриншоты одноузлового прогона: [real-web-admin.png](evidence/real-web-admin.png), [real-web-admin-users.png](evidence/real-web-admin-users.png), [real-web-lk.png](evidence/real-web-lk.png), [real-tma.png](evidence/real-tma.png), [real-passkey-admin.png](evidence/real-passkey-admin.png), [real-passkey-lk.png](evidence/real-passkey-lk.png).

### Реальный API E2E, два узла (5/5 pass, `avari-node` @ `contracts/e06-v2`)

| Сценарий | Проверено на реальном двухузловом стенде | Результат |
|---|---|---|
| `P10-MULTI-REAL-01` | Оба `avari-node` живы; `/api/v1/discovery` каждого узла = 200 с одинаковым payload на два узла и валидной подписью root; `/api/v1/node` = `node-a`/`node-b`; Web Admin Settings: probes обоих узлов `Доступен`, RTT `node-a` 4 мс < `node-b` 225 мс (искусственная задержка probe), выбран `node-a`; запросы probe ушли на оба origin | **pass** |
| `P10-MULTI-REAL-02` | Web Admin на `node-a`: профиль owner `node-a` → `Applied`, Owner export с `node-a` (VPN config, no-store); межузловая команда `owner_id=node-b` (`create`) принята `node-a` (`202 AcceptedLocally`), но остаётся `AcceptedLocally` — на `node-b` audit показывает `admission/Denied` из-за потери `Name/Route/UserID/ServerID` в gRPC `PendingCommand`; точный gap зафиксирован для потока A | **pass** (с зафиксированным backend gap) |
| `P10-MULTI-REAL-03` | Web ЛК на `node-a`: логин `user@lab.invalid`, создание своего ключа → `Applied`, Owner export с `node-a`, черновик формы (`lk-create-profile`, имя + `Double Hop`) сохранён в localStorage без секретов | **pass** |
| `P10-MULTI-REAL-04` | `SIGKILL` `node-a`; Web Admin после 2 отказов показывает баннер потери и `Переключить на node-b`; диалог подтверждения с предупреждением про VPN-подключение и `node-a → node-b`; подтверждение → GET `session-probe` на `node-b` = **401** → экран повторного входа с сохранённым контекстом; вход на `node-b`; OperationID и статусы сохранены; межузловая операция тем же OperationID продолжена на owner `node-b` → `Applied`; профиль `node-b` виден и экспортируется (Owner export, no-store); создан и экспортирован новый профиль на `node-b`; runtime-состояние `node-a` с VPN-профилями сохранено, data dir `node-a` на месте | **pass** |
| `P10-MULTI-REAL-05` | Web ЛК: после отказа `node-a` и подтверждаемого переключения на `node-b` GET `session-probe` = **401**, экран входа с сообщением о сохранённом черновике/операциях; повторный вход; OperationID и статус `Applied` сохранены; открытие формы показывает сохранённый черновик (`Черновик через переключение`, `Double Hop`), после создания нового ключа на `node-b` → `Applied`, Owner export с `node-b`, черновик очищен | **pass** |

Скриншоты/логи двухузлового прогона: [real-multinode-probes.png](evidence/real-multinode-probes.png), [real-multinode-admin-node-b.png](evidence/real-multinode-admin-node-b.png), [real-multinode-lk-node-b.png](evidence/real-multinode-lk-node-b.png), [real-multinode-node-a.log](evidence/real-multinode-node-a.log), [real-multinode-node-b.log](evidence/real-multinode-node-b.log), [real-multinode-report.json](evidence/real-multinode-report.json).

Наблюдения двухузлового прогона (подробно — в [запросе v3](e06-contract-v3-request.md)):

- **Backend gap (Peers):** `POST /api/v1/session/commands` на не-владельце для `create` с owner-пиром проходит admission на API-узле, но gRPC `ListPendingCommands`/`PendingCommand` не передаёт `Name/Route/UserID/ServerID`, поэтому `trust.Verifier` на Owner отклоняет команду (`admission/Denied`), и операция остаётся `AcceptedLocally` до повторной отправки клиентом на owner. После failover тот же OperationID был повторно отправлен на `node-b` и применён.
- **CORS:** backend не отдаёт CORS-заголовки/`OPTIONS`; для браузерных запросов к другому origin в тестовом стенде использован proxy с CORS (доверенные Origin обоих узлов настроены в `Auth.TrustedOrigins`). В v3 нужно контрактное решение (CORS для trusted origins или явно same-origin развёртывание).
- **Owner export/Node-локальная сессия:** Owner export по session требует cookie на origin владельца; в тесте профиль `node-b` экспортируется после входа на `node-b`, а данные/профиль `node-a` сохраняются на `node-a` (VPN не удаляется), но недоступны для экспорта, пока `node-a` остановлен.

## Ворота E08-S07/S08 и оставшиеся ограничения

| Условие | Состояние |
|---|---|
| Клиентские сборки Web Admin, Web ЛК, TMA и SDK готовы и воспроизводимо собираются | **готово** |
| SDK unit-тесты, UI-тесты, lint, типы, production builds | **готово** |
| Fixtures E2E и проверка доступности (клавиатура/контраст/фокус/ширина) | **готово** (17/17) |
| E2E Web Admin/Web ЛК/TMA через реальный API от входа до подтверждённой операции | **готово** (11/11, `contracts/e06-v2`) |
| Passkey WebAuthn: регистрация, вход и step-up критического действия | **готово** (Chromium CDP virtual authenticator, реальный `avari-node`, Web Admin + Web ЛК) |
| Реальный multi-node failover (два `avari-node`, discovery/registry, RTT, Peers, подтверждаемое переключение, 401 reauth, сохранение OperationID/статуса/черновика, Owner export/VPN-профиль) | **готово** (5/5, `contracts/e06-v2`); выявлен backend gap `PendingCommand` для межузловой репликации create-команд и отсутствие CORS на Node — запрос v3 |
| Проверка TMA на реальных Telegram-клиентах (iOS/Android/Desktop/WebView, матрица `signature`/fallback, тестовый бот) | **blocked (внешний QA-блокер)**: чеклист и фикстуры подготовлены, реальное окружение недоступно; синтетический Ed25519 и отказ 403 проверены на реальном Node |
| Backend-срезы вне `contracts/e06-v2`: `block`/`unblock` (`400 unsupported_action`), session-мутации membership/trust/grants/roles/nodes/cascades/requests/billing, `billing:read/adjust`/`limit:read/write` в grant v3, Collector proxy для `monitoring/overview`, потеря metadata после rotate, gRPC `PendingCommand`, CORS, owner export session scope | **blocker потока A**; точные method/path/body/status/permissions и текущее клиентское использование — [e06-contract-v3-request.md](e06-contract-v3-request.md) |
| E08-S07/S08 приёмка | **клиентский пакет готов как вход**; итоговый go/no-go зависит от внешнего Telegram QA и backend-срезов v3 и других потоков E01–E08 |

## Точные наблюдения по контракту (поток A)

- `GET /api/v1/session` не возвращает `csrf_token` (ожидаемо: CSRF выдаётся при входе и хранится клиентом в sessionStorage); SDK не перезаписывает CSRF при refresh.
- `POST /api/v1/session/commands` принимает `payload` с точным набором полей (`create`: `protocol,name,route,owner_id,user_id,profile_id,server_id`) и сверяет `payload_sha256` по точным JSON-байтам — SDK выровнен и проверен реальным прогоном.
- `GET /api/v1/session` без аутентификации на уровне транспорта возвращает `403` (wrapper), с operator mTLS но без cookie — `401` (`AuthError`); клиент после смены Node различает 401 (повторный вход) и 403 (отказ).
- `GET /api/v1/profiles` для роли `user` = `403`; self-маршруты отдают только `user_id == actor_id`.
- Owner export по session работает без дополнительного grant v3 (проверяются сессия, роль/владение и challenge/`no-store`).
- **Найдено на реальном E2E:** после `critical:rotate` `GET /api/v1/profiles` теряет `name`/`user_id`/`server_id` профиля (`name` становится ID, `ProfileUserID` пуст) — `listProfileViews`/`ProfileUserID` берут метаданные из последней команды, а rotate-команда их не содержит; это ломает self-list/self-export после ротации. Включено в [запрос v3](e06-contract-v3-request.md#51-потеря-metadata-профиля-после-rotate-profileview--profileuserid).
- **Найдено на двух реальных узлах:** gRPC `PendingCommand` не передаёт `Name/Route/UserID/ServerID`, Owner отклоняет межузловой `create` (`admission/Denied`), операция остаётся `AcceptedLocally` до повтора клиентом на Owner. Включено в [запрос v3](e06-contract-v3-request.md#52-межузловая-репликация-session-команд-через-peers-pendingcommand).
- Passkey step-up реализован клиентом как повторная аутентификация через серверный `/api/v1/auth/passkey/login` перед критическим действием (отдельного step-up endpoint в v2 нет); включается при `passkeyEnabled` в runtime config и наличии passkey-credential у сессии.

Детали контракта: [e06-contract-freeze.md](e06-contract-freeze.md) (владелец — поток A), [client-contract-freeze.md](../client-contract-freeze.md), [e06-contract-v3-request.md](e06-contract-v3-request.md).
