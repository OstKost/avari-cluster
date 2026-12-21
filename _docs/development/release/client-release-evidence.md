# Пакет клиентских свидетельств для E08-S07 / E08-S08

[POC-010 отчёт](../poc-010-report.md) · [Заморозка контрактов](../client-contract-freeze.md) · [Контракт потока A v6 + уведомление](e06-contract-v6-notice.md) · [v5](e06-contract-v5-notice.md) · [Запрос контракта v3 потоку A](e06-contract-v3-request.md) · [Manual QA TMA (реальный Telegram)](tma-real-telegram-qa.md) · [ADR-037](../client-connection-adr.md) · [Артефакты](evidence/)

> **Обновление v6 (22.12.2026):** контракт потока A **`contracts/e06-v6`**
> (`6d1d0f2`) смержен в `feat/client-release` (`a465066`) без правок
> backend/OpenAPI/Proto/auth-схем. Реализованы и проверены на реальном
> `avari-node` (1 и 2 узла): публичная регистрация Web ЛК
> (`POST /api/v1/auth/register`), запрет входа до одобрения
> (`403 registration_pending`/`registration_rejected`, без cookie/grants),
> заявки Web Admin (`GET /api/v1/requests`, `request:read`, approve/reject
> `request:decide` с обязательной причиной отказа), назначение ролей
> `role:assign` (`user ↔ web-admin`, optimistic concurrency/expected_version,
> `desktop-admin` вне 1-го релиза, обработка 403/`self_role_change_forbidden`/
> 409 `conflict`/`last_web_admin`/422, отзыв сессий цели, без эскалации
> grants). Слои **v7** (Billing/Orca) и **v8** (Admin: остальные
> admin-мутации) ещё не опубликованы — их разделы/мутации остаются скрыты/
> read-only и в v6 не реализуются. `expires_at`/предел длительной изоляции и
> POC-006/30-дневные измерения — post-RC. **Реальный TMA QA — release-time,
> не RC-блокер** (до ручного прогона не pass). Импорт/экспорт Avari Keys
> отменён: пользователи регистрируются заново.

**Статус на 22.12.2026 (v6):** клиентский SDK, Web Admin, Web ЛК и TMA User
реализованы; контракт потока A **`contracts/e06-v6`** (`6d1d0f2`, merge в
`feat/client-release` `a465066`). Автоматические проверки и реальный E2E против
`avari-node` на v6 пройдены: **16/16** одноузловой (включая v6
register→pending login denied→admin approve→login→self create→Applied→Owner
export, reject с причиной, duplicate/weak/rate-limit, role:assign promote/
demote, stale 409, self-change 403, revoke session/no old-role grants) и
**6/6** двухузловой (включая v6 регистрацию/одобрение/создание/Owner
export/role:assign на node-b после failover). Реальный Telegram QA
(iOS/Android/Desktop/WebView, тестовый бот, `signature`/fallback) перенесён на
этап выпуска/хотфиксов и **не является RC-блокером**; [manual QA чеклист и
фикстуры](tma-real-telegram-qa.md) подготовлены, до ручного прогона статус
**not pass** (pending). В v6 остаются скрытыми/read-only: Каскады, Биллинг,
Trust-мутации (`membership:write`, `trust:checkpoint`, `grant:issue/revoke`) и
`node:write` — до contracts/e06-v7/v8.

## Scope первого релиза: решение владельца (обновлено 21.12.2026)

- **Admin-мутации и регистрация/одобрение — в первом релизе слоями v6/v7/v8
  (обновление 22.12.2026):**
  - **v6 (A) — опубликован и реализован:** самостоятельная регистрация,
    одобрение/отклонение заявок (`request:read`/`request:decide`), назначение
    ролей (`role:assign`, `user ↔ web-admin`, `desktop-admin` вне 1-го релиза).
  - **v7 (Billing/Orca) — ожидает публикации:** биллинг/оплата в Web ЛК и
    минимальный admin review (если будет в контракте v7).
  - **v8 (Admin) — ожидает публикации:** остальные admin-мутации —
    `membership:write`, `trust:checkpoint`, `grant:issue/revoke`,
    `node:write`, `cascade:write`, `limit:write`.
  - В v6 соответствующие разделы (Каскады/Биллинг) скрыты, Trust/Nodes —
    read-only; после v7/v8 UI/SDK/fixtures/E2E и свидетельства обновляются
    по notice.
- **`expires_at` профиля и предел длительной изоляции (POC-009) вынесены за
  первый релиз (post-RC)** — не являются блокером первого релиза.
- **POC-006/30-дневные внешние измерения — post-RC**, SLO 99.5% за 30 дней
  утверждены владельцем (для справки).
- **Реальный Telegram QA — этап выпуска/хотфиксов, не RC-блокер** (до ручного
  прогона не pass): чеклист и фикстуры сохранены
  ([tma-real-telegram-qa.md](tma-real-telegram-qa.md)); регистрация+одобрение
  и роли подтверждены реальным E2E v6 (`P10-REAL-12/13`, `P10-MULTI-REAL-06`).
- **Импорт/экспорт пользователей Avari Keys отменён** — пользователи
  регистрируются заново.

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

- Ветка: `feat/client-release`; контракт: тег `contracts/e06-v6` (`6d1d0f2`, merge в B `a465066`); предыдущие v5 `a2113db` / v4 `656a306`.
- Fixtures E2E: preview-серверы `127.0.0.1:4173/4174/4175`, headless Chrome, синтетические данные.
- Одноузловой реальный API E2E: `avari-node`, `avari-membership`, `avari-auth` из `backend/` на `contracts/e06-v6`; синтетические PKI/trust, `Auth.Accounts`, `Auth.Registration` (тестовый authority key `root.key`), `Auth.TMA` (тестовый Ed25519 ключ), `Auth.Passkey` (`RPID=localhost`, origin фронтенда), `Auth.TrustedOrigins` = отдельный статический HTTPS frontend origin `https://localhost:29443`; браузер ходит на **реальный** origin узла `https://localhost:28443` через credentialed CORS Node (без API/CORS proxy); TLS-сертификаты узлов RSA (Chrome не принимает Ed25519 server cert), CA/root/result signing keys — Ed25519; `Monitoring: {CollectorURL, CollectorToken}` на синтетический локальный fake Collector (Bearer token только server-side, в браузер/ответы не попадает); grant v3/v5/v6; Chromium CDP `WebAuthn.enable` + `addVirtualAuthenticator`.
- Двухузловой реальный API E2E: два процесса `avari-node` (`node-a`, `node-b`) на реальных HTTPS origin `https://localhost:28643`/`https://localhost:28743`, общие синтетические CA/root, взаимные mTLS Peers, подписанный discovery на два origin, отдельные data dir и fake runtime; статический frontend origin `https://localhost:29643`; браузер ходит к обоим реальным origin узлов через Node credentialed CORS (test-only CORS proxy отсутствует); для детерминированного RTT-выбора Playwright route добавляет задержку 220 мс только на probe `node-b /api/v1/node` (запрос идёт в реальный узел); `node-a` останавливается `SIGKILL`.
- Секреты: только синтетические данные; реальные профили, credentials, Bot Token, полные реальные initData и инфраструктурные адреса не использовались.

## Результаты проверок

| Проверка | Команда | Результат | Лог/отчёт |
|---|---|---|---|
| Линтер | `npm run lint` | pass (0 errors, 7 предупреждений fast-refresh/exhaustive-deps) | [check-lint.log](evidence/check-lint.log) |
| Типы | `npm run typecheck` | pass | [check-typecheck.log](evidence/check-typecheck.log) |
| Unit SDK | `npm run test:sdk` | pass 27/27 | [check-test.log](evidence/check-test.log), `packages/client-sdk/tests/*` |
| Unit UI | `npm run test:ui` | pass 5/5 | [check-test.log](evidence/check-test.log) |
| Production builds | `npm run build:apps` | pass | [check-build.log](evidence/check-build.log), `build-info.json` |
| Fixtures E2E + A11Y | `npm run e2e:fixtures` | pass 18/18 | [fixtures-summary.log](evidence/fixtures-summary.log), [fixtures-report.json](evidence/fixtures-report.json) |
| Реальный API E2E, 1 узел | `npm run e2e:real:single` | **pass 16/16** | [real-api-summary.log](evidence/real-api-summary.log), [real-api-report.json](evidence/real-api-report.json), [real-node.log](evidence/real-node.log), [real-api-run.log](evidence/real-api-run.log) |
| Реальный API E2E, 2 узла | `npm run e2e:real:multinode` | **pass 6/6** | [real-multinode-summary.log](evidence/real-multinode-summary.log), [real-multinode-report.json](evidence/real-multinode-report.json), [node-a.log](evidence/real-multinode-node-a.log), [node-b.log](evidence/real-multinode-node-b.log), [real-multinode-run.log](evidence/real-multinode-run.log) |
| Backend v6 focused tests | `go test ./internal/node/{auth/accounts,transport/httpapi,trust,transport/trustgrpc,storage,auth/session,ownerresult,profiles}` | pass (8 packages) | [backend-v6-tests.log](evidence/backend-v6-tests.log) |
| Реальный Telegram (manual QA) | см. [чеклист](tma-real-telegram-qa.md) | **release-time, не RC-блокер** — ручной прогон ещё не выполнен (не pass) | [tma-real-telegram-qa.md](tma-real-telegram-qa.md), fixtures |

### Fixtures E2E (18/18 pass)

- Web Admin: `P10-S02-01` вход/ошибки/passkey-заглушка; `P10-S02-02` профили, Pending → Applied, Conflict/Revoked, критические подтверждения, аудит; `P10-S02-03` каталог пользователей; `P10-S02-04` membership/trust, stale-trust 403; `P10-S02-05` **v6 заявки регистрации (approve/reject с обязательной причиной) и роли (accounts, promote → web-admin, self-change 403)**, плюс fixtures-демо узлов/каскадов/биллинга; `P10-S02-06` мониторинг E07-S05 и Collector down; `P10-05/P10-09/P10-16` потеря/подтверждение смены Node, 401 reauth, тот же OperationID; `P10-A11Y`.
- Web ЛК: `P10-S02-LK-03` **v6 публичная регистрация, pending-экран, weak/duplicate/rate-limit, pending/rejected login denied**; `P10-S02-LK-01` только свои профили; `P10-S02-LK-02` Owner export/owner-unavailable; `P10-09/P10-10` draft/reload/switch/reauth/OperationID; `P10-LK-A11Y` 375/1280 px.
- TMA: `P10-S04-01` initData и только свои профили; `P10-12/P10-15` Owner export + восстановление стартового URL; `P10-05/P10-09/P10-14` потеря Node, подтверждение смены, повторная Telegram-сессия, сохранение OperationID/черновика; `P10-07/P10-15` recovery-экран; `P10-TMA-A11Y` 390 px.
- Доступность (`accessibilityAudit`): один видимый `h1`, доступные имена контролов/полей, отсутствие дублирующихся `id`, отсутствие горизонтальной прокрутки, контраст текста по WCAG, переход фокуса по `Tab`; диалоги закрываются `Escape` с возвратом фокуса; начальный фокус подтверждения — на безопасной «Отмене».

### Реальный API E2E, один узел (16/16 pass, `avari-node` @ `contracts/e06-v6`)

| Сценарий | Проверено на реальном API | Результат |
|---|---|---|
| `P10-REAL-01` | `avari-node` запущен; `/api/v1/node` = 200 `node-a`; `/api/v1/discovery` = 200, подпись Ed25519 проверена pinned root; `/api/v1/operations/session-probe` operator mTLS = 404; `/api/v1/session` без cookie (operator) = 401, без сертификата = 403; CORS: preflight `OPTIONS /api/v1/session/commands` с trusted Origin = `204` + `Access-Control-Allow-Origin/Credentials`/`Vary: Origin`, untrusted Origin = `403` без CORS-заголовков; GET `/api/v1/discovery` с trusted Origin возвращает CORS-заголовки | **pass** |
| `P10-REAL-02` | Web Admin через реальный origin узла (frontend origin отдельный): логин `admin@lab.invalid` (Argon2id, cookie `__Host-avari_session`, CSRF), `GET /api/v1/session` grants v3/v5, создание профиля через `POST /api/v1/session/commands`, Pending → Owner decision → runtime → `Applied`, список `GET /api/v1/profiles`, Owner export по session (`challenge` → `config`, `Cache-Control: no-store`), аудит | **pass** |
| `P10-REAL-03` | Web Admin Conflict: внешняя ротация версии → stale UI-ротация → Owner decision `Conflict`; отказ 403 на несовпадающий grant/action без автоповтора | **pass** |
| `P10-REAL-04` | Web Admin каталог: `user:write` session-команда, `GET /api/v1/operations/{id}?kind=catalog` = `Applied` с `user_result`, пользователь виден в `GET /api/v1/users` | **pass** |
| `P10-REAL-09` | UI v6: **Заявки и Роли включены** (Роли — accounts+role:assign, матрица справочно read-only; Заявки — approve/reject, причина обязательна); **Trust/Nodes** read-only (мутации ждут v8); **Каскады/Биллинг** скрыты/disabled `Вне 1-го релиза` до v7/v8, прямой hash рендерит страницу «недоступен в первом релизе»; **Мониторинг** через Collector proxy (`probe-local-1`, `avari.local/healthz`) без утечки token; панель `Ограничения первого релиза (contracts/e06-v6)` в Настройках перечисляет слои v6/v7/v8 и оставшиеся мутации | **pass** |
| `P10-REAL-10` | Block/unblock профиля: создан целевой профиль → `Applied` v1; block через UI/`POST /session/commands` с критическим grant и fresh trust → `Applied`, профиль `Blocked` v2, экспорт disabled, direct `POST /config/challenge` = `403`; unblock → `Applied`, профиль `Applied` v3, Owner export снова работает | **pass** |
| `P10-REAL-11` | Read-срезы v5 через admin session: `/membership` (`node-a`, `key_fingerprint SHA256:…`), `/trust` (`fresh:true`, `checkpoint_version`, `authority`, `valid_until`), `/grants` (все grants включая `self:profile:read`, `billing:read`), `/roles` (web-admin/desktop-admin/user + node-a), `/nodes` (`node-a`, Owner, protocols, profiles count), `/cascades`/`/requests`/`/billing` (пустые формы с grant-проверкой); Collector proxy `/monitoring/overview`: `collector_available:true`, sources/zones, Bearer token не попадает в браузер/ответ, Collector down → `200 collector_available:false` с ошибкой без токена | **pass** |
| `P10-REAL-12` | **v6 регистрация Web ЛК:** форма регистрации (login/password/name), pending-экран, запрет входа до approval `403 registration_pending` без cookie; API checks: `400 weak_password`, duplicate `202 Pending` без второй заявки, `429 rate_limited`; Web Admin approve (роль user, baseline grants) → login → self profile create → `Applied` → Owner export; reject с обязательной причиной → `403 registration_rejected`; пароль не в localStorage/sessionStorage | **pass** |
| `P10-REAL-13` | **v6 роли:** role:assign promote `user → web-admin` (UI, expected_version=1 → version=2, Audit ID в результате/OperationCard), stale-версия из второго admin-контекста → `409 conflict` в UI, сессия цели отозвана (403 wrapper), promoted login без автоматических admin grants и без старых user grants, demote `web-admin → user` (version=3), self-change → `403 self_role_change_forbidden` в UI | **pass** |
| `P10-A11Y-REAL-ADMIN` | доступность/контраст/фокус/консоль на реальном API | **pass** |
| `P10-REAL-05` | Web ЛК: логин `user@lab.invalid`, `GET /api/v1/self/profiles`, создание своего профиля (`self:profile:create`) → `Applied`, Owner export по session, чужие профили отсутствуют, `GET /api/v1/profiles` для роли `user` = 403; grant-проверка: user без `membership:read` → `GET /api/v1/membership` = `403 grant required` | **pass** |
| `P10-A11Y-REAL-LK` | доступность/консоль Web ЛК на реальном API | **pass** |
| `P10-REAL-06` | TMA: Telegram `initData` с Ed25519-подписью синтетическим тестовым ключом → `POST /api/v1/auth/tma` = 200, только свои профили, создание ключа (`self:profile:create`) → `Applied`, Owner export по session, админский профиль не виден | **pass** |
| `P10-REAL-07` | TMA неверная подпись `initData` → реальный `POST /api/v1/auth/tma` = 403 без fallback/downgrade → recovery-экран | **pass** |
| `P10-REAL-08` | Passkey (Chromium CDP virtual authenticator, CTAP2 internal + UV): Web Admin регистрация (`register 201`), вход по passkey, step-up перед критическим `critical:rotate` → `Applied`; metadata после rotate admin/user-профилей сохранены (`name/route/user_id/server_id`); Web ЛК после admin-rotate видит свой профиль в self-list, Owner export работает; регистрация/вход по passkey в Web ЛК | **pass** |
| `P10-A11Y-REAL-TMA` | доступность/консоль/ширина TMA на реальном API | **pass** |

Скриншоты одноузлового прогона: [real-web-admin.png](evidence/real-web-admin.png), [real-web-admin-users.png](evidence/real-web-admin-users.png), [real-web-admin-monitoring.png](evidence/real-web-admin-monitoring.png), [real-web-admin-blocked.png](evidence/real-web-admin-blocked.png), [real-web-admin-backend-limits.png](evidence/real-web-admin-backend-limits.png), [real-web-admin-roles.png](evidence/real-web-admin-roles.png), [real-web-lk.png](evidence/real-web-lk.png), [real-web-lk-registration-pending.png](evidence/real-web-lk-registration-pending.png), [real-web-lk-registered.png](evidence/real-web-lk-registered.png), [real-web-lk-after-role.png](evidence/real-web-lk-after-role.png), [real-tma.png](evidence/real-tma.png), [real-passkey-admin.png](evidence/real-passkey-admin.png), [real-passkey-lk.png](evidence/real-passkey-lk.png).

### Реальный API E2E, два узла (6/6 pass, `avari-node` @ `contracts/e06-v6`)

| Сценарий | Проверено на реальном двухузловом стенде | Результат |
|---|---|---|
| `P10-MULTI-REAL-01` | Оба `avari-node` живы; `/api/v1/discovery` каждого узла = 200 с одинаковым payload на два **реальных** origin узлов и валидной подписью root; на каждом узле trusted CORS preflight = `204`, untrusted = `403`; Web Admin на отдельном frontend origin: probes обоих реальных узлов `Доступен`, RTT `node-a` < `node-b` (Playwright route delay только на `/api/v1/node`, не proxy), выбран `node-a`; probe ушли на оба реальных origin | **pass** |
| `P10-MULTI-REAL-02` | Web Admin на `node-a`: межузловая команда `create` с `owner_id=node-b` автоматически доставлена через gRPC Peers на `node-b` (`Name/Route/UserID/ServerID` в `PendingCommand`) → `Applied` без ручного повтора на Owner (`lastNodeId=node-a`), `GET /admin/v1/confirmed/node-b/{id}` = 200, аудит `node-b` без `Denied` и с `Applied`; профиль owner `node-a` → `Applied` и Owner export с `node-a` | **pass** |
| `P10-MULTI-REAL-03` | Web ЛК на `node-a`: логин `user@lab.invalid`, создание своего ключа → `Applied`, Owner export с `node-a`, черновик формы сохранён в localStorage без секретов | **pass** |
| `P10-MULTI-REAL-04` | `SIGKILL node-a`; Web Admin после 2 отказов показывает баннер потери и `Переключить на node-b`; диалог подтверждения с предупреждением про VPN-подключение и `node-a → node-b`; подтверждение → GET `session-probe` на реальном `node-b` = **401** (CORS) → повторный вход; OperationID/статусы сохранены (`Applied`); профиль `Peer Coordinated Profile` на owner `node-b` виден и экспортируется; создан/экспортирован новый профиль на `node-b`; runtime-состояние и data dir `node-a` сохранены | **pass** |
| `P10-MULTI-REAL-05` | Web ЛК: после отказа `node-a` и подтверждаемого переключения на `node-b` GET `session-probe` = **401**, экран входа с сообщением о сохранённом черновике/операциях; повторный вход; OperationID/статус `Applied` сохранены; форма показывает сохранённый черновик, после создания нового ключа на `node-b` → `Applied`, Owner export с `node-b`, черновик очищен | **pass** |
| `P10-MULTI-REAL-06` | **v6 на node-b (после failover):** публичная регистрация Web ЛК → pending login denied без cookie → approve в Web Admin на node-b → refresh trust после baseline grants → login `user` → create → `Applied` → Owner export с `node-b` → role:assign promote `web-admin` (version 2) на node-b | **pass** |

Скриншоты/логи двухузлового прогона: [real-multinode-probes.png](evidence/real-multinode-probes.png), [real-multinode-admin-node-b.png](evidence/real-multinode-admin-node-b.png), [real-multinode-lk-node-b.png](evidence/real-multinode-lk-node-b.png), [real-multinode-lk-registered.png](evidence/real-multinode-lk-registered.png), [real-multinode-roles.png](evidence/real-multinode-roles.png), [real-multinode-node-a.log](evidence/real-multinode-node-a.log), [real-multinode-node-b.log](evidence/real-multinode-node-b.log), [real-multinode-report.json](evidence/real-multinode-report.json).

## UI: разделы Web Admin и Web ЛК в `contracts/e06-v6`

- **Web ЛК:** публичная форма регистрации (логин/пароль/имя, политика пароля 12–256, буквы + не-буква, не равен логину), экран/состояние ожидания одобрения, понятные ошибки `weak_password`/`rate_limited`/invalid, duplicate возвращает generic pending (анти-перечисление), запрет входа до approval (`registration_pending`/`registration_rejected`) без cookie/сессий; после approval — обычный вход, self-профили/создание/экспорт, passkey после входа.
- **Web Admin — Заявки (включено в v6):** список `GET /api/v1/requests` (grant `request:read`), approve/reject через `request:decide` (критический grant + fresh trust), роль при approve — только `user`, причина отказа обязательна и сохраняется, показ OperationID/Audit ID, обработка 403/stale_trust/409 conflict; после approve — baseline grants.
- **Web Admin — Роли (включено в v6):** список аккаунтов из `GET /api/v1/roles` (`accounts[]` с текущей ролью/статусом/версией), смена роли `user ↔ web-admin` через `role:assign` (owner cluster, expected_version, подтверждение, passkey step-up при наличии), обработка `403 self_role_change_forbidden`, `409 conflict` (stale version), `409 last_web_admin`, `account_not_active`, 422; `desktop-admin` не предлагается; матрица ролей/серверов — справочно read-only. Смена роли отзывает сессии цели и пишет аудит `role_assign`; результат/OperationCard показывают OperationID, Audit ID (если вернул сервер) и роль/версию.
- **Только чтение в v6:** Доступ и доверие (membership/trust/grants read; мутации ждут v8), Узлы (node:write ждёт v8); на страницах notice с причиной `400 unsupported_action` до contracts/e06-v8.
- **Скрыто/помечено `Вне 1-го релиза` в v6:** Каскады/Биллинг — ждут contracts/e06-v8/v7; nav `aria-disabled`, прямой hash рендерит страницу «раздел недоступен в первом релизе».
- **Настройки:** панель `Ограничения первого релиза (contracts/e06-v6)` перечисляет слои v6/v7/v8, реализованное в v6, read-only/hidden разделы и оставшиеся admin-мутации (`membership:write`, `trust:checkpoint`, `grant:issue/revoke`, `node:write`, `cascade:write`, `billing:adjust`, `limit:write`).
- **Fixtures-режим** (`?fixtures=1`) сохраняет демонстрационные интерактивные экраны; на них показывается бейдж fixtures, и они не являются свидетельством готовности backend.

## Оставшиеся блокеры и вопросы (поток A/B)

- **Реальный Telegram QA — этап выпуска/хотфиксов, не RC-блокер** (до ручного прогона не pass): iOS/Android/Desktop/WebView, тестовый бот, матрица `signature`/fallback `cmd/avari-auth`; чеклист/фикстуры готовы ([tma-real-telegram-qa.md](tma-real-telegram-qa.md)).
- **Ожидают публикации контрактов и клиентской интеграции (не post-RC, в первый релиз):**
  - **v7 (Billing/Orca):** billing/оплата в Web ЛК, минимальный admin review по контракту; до публикации Биллинг скрыт в UI, `/api/v1/billing` совместимая заглушка.
  - **v8 (Admin):** `membership:write`, `trust:checkpoint`, `grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write`; до публикации соответствующие разделы/формы скрыты или read-only.
  После публикации v7/v8 — интеграция UI/SDK/fixtures/E2E и обновление свидетельств по notice.
- **`expires_at` и предел длительной изоляции (POC-009) — post-RC; POC-006/30-дневные внешние измерения — post-RC** (SLO 99.5%/30 дней утверждён для справки). **Импорт/экспорт Avari Keys отменён** — пользователи регистрируются заново.
- **Owner export при смене API Node:** контракт подтверждён — вход на origin владельца (delegation не вводится); клиент показывает `owner-unavailable/401` и сохраняет OperationID/черновик.
- **Вопрос по CORS allowlist:** клиент не отправляет request-header `Cache-Control` (использует fetch `cache: "no-store"` и проверяет `Cache-Control: no-store` ответа), т.к. allowlist v5/v6 его не содержит.

## Ворота E08-S07/S08 и оставшиеся ограничения

| Условие | Состояние |
|---|---|
| Клиентские сборки Web Admin, Web ЛК, TMA и SDK готовы и воспроизводимо собираются | **готово** |
| SDK unit-тесты, UI-тесты, lint, типы, production builds | **готово** |
| Fixtures E2E и проверка доступности (клавиатура/контраст/фокус/ширина) | **готово** (18/18) |
| E2E Web Admin/Web ЛК/TMA через реальный API от входа до подтверждённой операции | **готово** (16/16, `contracts/e06-v6`; v6 reg/approval/roles включены) |
| Passkey WebAuthn: регистрация, вход и step-up критического действия; metadata/self-export после rotate | **готово** (Chromium CDP virtual authenticator, реальный `avari-node`, Web Admin + Web ЛК) |
| Реальный multi-node failover (два `avari-node`, discovery/registry, RTT, Peers, автоматическая доставка create, переключение, 401 reauth, OperationID/статус/черновик, Owner export/VPN, v6 reg/approval/roles) | **готово** (6/6, `contracts/e06-v6`, без CORS proxy и ручного повтора) |
| v5 backend-срезы: block/unblock, grant-проверки read, read-формы membership/trust/grants/roles/nodes, Collector proxy | **готово** и подтверждено реальным E2E (`P10-REAL-09/10/11`) |
| v6: самостоятельная регистрация, approval/reject заявок, назначение ролей user ↔ web-admin, optimistic concurrency/guards, revoke sessions/no escalation | **готово** и подтверждено реальным E2E 1 и 2 узла (`P10-REAL-12/13`, `P10-MULTI-REAL-06`) |
| UI не показывает заглушки/мутации вне первого релиза как рабочие | **готово**: read-only/disabled/скрыто с пояснениями, панель ограничений в Настройках |
| Проверка TMA на реальных Telegram-клиентах (iOS/Android/Desktop/WebView, матрица `signature`/fallback, тестовый бот) | **release-time (этап выпуска/хотфиксов), не RC-блокер**; до ручного прогона не pass. Чеклист/фикстуры подготовлены; синтетический Ed25519/403 проверены на реальном Node |
| Scope первого релиза (обновление 22.12.2026) | **v6 реализован и подтверждён** (регистрация/одобрение/роли). Остаются в первом релизе слоями: v7 Billing (Billing/Orca), v8 Admin-мутации (Admin). `expires_at`/предел длительной изоляции и POC-006/30-дневные измерения — post-RC; импорт/экспорт Avari Keys отменён; TMA real QA — release-time, не RC-блокер |
| E08-S07/S08 приёмка | **клиентский пакет v6 готов как вход**; после публикации v7/v8 требуется интеграция и реальный прогон; итоговый go/no-go зависит от других потоков E01–E08 (scope первого релиза зафиксирован владельцем, SLO 99.5%/30 дней утверждены для справки; TMA real QA — release-time) |

Детали контракта: [e06-contract-v6-notice.md](e06-contract-v6-notice.md), [e06-contract-freeze.md](e06-contract-freeze.md) (владелец — поток A), [client-contract-freeze.md](../client-contract-freeze.md), [e06-contract-v3-request.md](e06-contract-v3-request.md).
