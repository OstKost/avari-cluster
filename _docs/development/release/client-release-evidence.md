# Пакет клиентских свидетельств для E08-S07 / E08-S08

[POC-010 отчёт](../poc-010-report.md) · [Заморозка контрактов](../client-contract-freeze.md) · [Контракт потока A v8 + уведомление](e06-contract-v8-notice.md) · [v7](e06-contract-v7-notice.md) · [v6](e06-contract-v6-notice.md) · [v5](e06-contract-v5-notice.md) · [Запрос контракта v3 потоку A](e06-contract-v3-request.md) · [Manual QA TMA (реальный Telegram)](tma-real-telegram-qa.md) · [ADR-037](../client-connection-adr.md) · [Артефакты](evidence/)

**Обновление 22.12.2026 (v6/v7/v8):** в `feat/client-release` интегрированы
опубликованные `contracts/e06-v6` (`6d1d0f2`), `contracts/e06-v7` (`50b684f`) и
`contracts/e06-v8` (`5b0de1a`) без правок backend/OpenAPI/Proto/auth-схем.
Клиентский контур включает: v6 публичную регистрацию Web ЛК, pending/rejected
login (`403 registration_pending`/`registration_rejected` без cookie/grants),
approve/reject заявок (`request:read`/`request:decide`), `role:assign`
(`user ↔ web-admin`, `desktop-admin` вне 1-го релиза, expected_version/guards,
revoke session/no escalation); v7 billing в Web ЛК и Web Admin (реквизиты,
pending/confirm/reject, ручная запись, история/аудит); v8 admin-мутации/лимиты/
каскады/метаданные узлов UI, handoff-подпись authority и signed checkpoint. Скрытых разделов вне релиза нет. `expires_at`/
предел длительной изоляции и POC-006/30-дневные измерения — post-RC. **Реальный
TMA QA — release-time, не RC-блокер** (до ручного прогона не pass).
Импорт/экспорт Avari Keys отменён: пользователи регистрируются заново.

**Текущий статус (22.12.2026, полный v6+v7+v8):** все автоматические проверки и
реальный E2E против `avari-node` (1 и 2 узла) на полном контракте v8 пройдены:
SDK unit **30/30**, UI **6/6**, fixtures **21/21**, реальный E2E **19/19**
одноузловой (v6 регистрация/одобрение/reject/роли, v7 billing, v8 admin-мутации:
membership/trust checkpoint/grant issue+revoke/node/limit/cascade с authority
handoff, stale_trust 403/conflict 409/invalid 400/аудит, block/unblock, read/grant,
Collector proxy, passkey, rotate metadata, TMA Ed25519/403) и **7/7** двухузловой
(failover + v6 регистрация/одобрение/создание/Owner export/role:assign + v8
admin-мутации на node-b). Реальный Telegram QA перенесён на этап
выпуска/хотфиксов и не является RC-блокером; до ручного прогона статус not pass.

**Историческое свидетельство v5 (21.12.2026).** Координация 22.12.2026:
v6 (регистрация/одобрение/роли), v7 Billing (billing/оплата в ЛК + минимальный
billing review) и v8 Admin (остальные admin-мутации) — все три слоя в scope
первого релиза, не post-RC. `expires_at`/длительная изоляция — post-RC; TMA —
release-time QA; E08-S09/импорт отменён.

**Статус на 21.12.2026:** клиентский SDK, Web Admin, Web ЛК и TMA User
реализованы; контракт потока A **`contracts/e06-v5`** (`work/platform-release`
`a2113db`) смержен в `feat/client-release` (merge `6d70f36`) без правок
backend/OpenAPI/Proto/auth-схем. Все автоматические проверки и реальный E2E
против `avari-node` на `contracts/e06-v5` пройдены: **14/14** одноузловой
(block/unblock профиля, grant-проверки и read-формы v5, Collector proxy,
CORS без proxy, passkey CDP, rotate metadata/self-export, UI-скрытие
admin-мутаций вне первого релиза) и **5/5** двухузловой (два реальных
`avari-node` на реальных origin с Node CORS, автоматическая доставка
межузлового `create` через Peers → Owner `Applied`, RTT, `SIGKILL node-a` →
подтверждаемое переключение, 401 → повторный вход, сохранение
OperationID/статуса/черновика, Owner export/VPN). Внешний блокер —
**реальный Telegram** (iOS/Android/Desktop/WebView, тестовый бот,
`signature`/fallback): среда недоступна, [manual QA чеклист и фикстуры](tma-real-telegram-qa.md)
подготовлены, статус **blocked**, не pass. Admin-мутации (membership/trust/
grants/roles/nodes/cascades/requests/billing/limits) сознательно вне первого
релиза (`400 unsupported_action`) и скрыты/помечены в UI с пояснением; read
`cascades/requests/billing` — пустые формы и соответствующие разделы скрыты.


## Scope первого релиза: решение владельца (обновлено 21.12.2026)

- **Admin-мутации, регистрация/одобрение, роли и billing — в первом релизе
  слоями v6/v7/v8 (обновление 22.12.2026): все три слоя опубликованы и
  интегрированы, не post-RC:**
  - **v6 (A):** самостоятельная регистрация Web ЛК, одобрение/отклонение
    заявок (`request:read`/`request:decide`), назначение ролей (`role:assign`,
    `user ↔ web-admin`, `desktop-admin` вне 1-го релиза).
  - **v7 (Billing/Orca):** биллинг/оплата в Web ЛК и Web Admin (реквизиты,
    pending/confirm/reject, ручная запись, история/аудит).
  - **v8 (Admin):** `membership:write`, `trust:checkpoint`,
    `grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write`, limits
    UI; `authority` handoff для offline-подписи.
  - Скрытых out-of-release разделов нет.
- **`expires_at` профиля и предел длительной изоляции (POC-009) вынесены за
  первый релиз (post-RC)** — не являются блокером первого релиза.
- **POC-006/30-дневные внешние измерения — post-RC**, SLO 99.5% за 30 дней
  утверждены владельцем (для справки).
- **Реальный Telegram QA — этап выпуска/хотфиксов, не RC-блокер** (до ручного
  прогона не pass): чеклист и фикстуры сохранены
  ([tma-real-telegram-qa.md](tma-real-telegram-qa.md)); регистрация+одобрение
  и роли подтверждены реальным E2E v6 (`P10-REAL-14/15`, `P10-MULTI-REAL-06`).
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

- Ветка: `feat/client-release`; контракт: полный `contracts/e06-v8` (`5b0de1a`) поверх v7 (`50b684f`) и v6 (`6d1d0f2`); предыдущие v5 `a2113db` / v4 `656a306`.
- Fixtures E2E: preview-серверы `127.0.0.1:4173/4174/4175`, headless Chrome, синтетические данные.
- Одноузловой реальный API E2E: `avari-node`, `avari-membership`, `avari-auth` из `backend/` на полном `contracts/e06-v8`; синтетические PKI/trust, `Auth.Accounts`, `Auth.Registration` (тестовый authority key `root.key`), `Auth.TMA` (тестовый Ed25519 ключ), `Auth.Passkey` (`RPID=localhost`, origin фронтенда), `Auth.TrustedOrigins` = отдельный статический HTTPS frontend origin `https://localhost:29443`; браузер ходит на **реальный** origin узла `https://localhost:28443` через credentialed CORS Node (без API/CORS proxy); TLS-сертификаты узлов RSA (Chrome не принимает Ed25519 server cert), CA/root/result signing keys — Ed25519; `Monitoring: {CollectorURL, CollectorToken}` на синтетический локальный fake Collector (Bearer token только server-side, в браузер/ответы не попадает); grant v3/v5/v6/v7/v8; Chromium CDP `WebAuthn.enable` + `addVirtualAuthenticator`.
- Двухузловой реальный API E2E: два процесса `avari-node` (`node-a`, `node-b`) на реальных HTTPS origin `https://localhost:28643`/`https://localhost:28743`, общие синтетические CA/root, взаимные mTLS Peers, подписанный discovery на два origin, отдельные data dir и fake runtime; статический frontend origin `https://localhost:29643`; браузер ходит к обоим реальным origin узлов через Node credentialed CORS (test-only CORS proxy отсутствует); для детерминированного RTT-выбора Playwright route добавляет задержку 220 мс только на probe `node-b /api/v1/node` (запрос идёт в реальный узел); `node-a` останавливается `SIGKILL`.
- Секреты: только синтетические данные; реальные профили, credentials, Bot Token, полные реальные initData и инфраструктурные адреса не использовались.

## Результаты проверок

| Проверка | Команда | Результат | Лог/отчёт |
|---|---|---|---|
| Линтер | `npm run lint` | pass (0 errors, 7 предупреждений fast-refresh/exhaustive-deps) | [check-lint.log](evidence/check-lint.log) |
| Типы | `npm run typecheck` | pass | [check-typecheck.log](evidence/check-typecheck.log) |
| Unit SDK | `npm run test:sdk` | pass 30/30 | [check-test.log](evidence/check-test.log), `packages/client-sdk/tests/*` |
| Unit UI | `npm run test:ui` | pass 6/6 | [check-test.log](evidence/check-test.log) |
| Production builds | `npm run build:apps` | pass | [check-build.log](evidence/check-build.log), `build-info.json` |
| Fixtures E2E + A11Y | `npm run e2e:fixtures` | pass 21/21 | [fixtures-summary.log](evidence/fixtures-summary.log), [fixtures-report.json](evidence/fixtures-report.json) |
| Реальный API E2E, 1 узел | `npm run e2e:real:single` | **pass 19/19** | [real-api-summary.log](evidence/real-api-summary.log), [real-api-report.json](evidence/real-api-report.json), [real-node.log](evidence/real-node.log), [real-api-run.log](evidence/real-api-run.log) |
| Реальный API E2E, 2 узла | `npm run e2e:real:multinode` | **pass 7/7** | [real-multinode-summary.log](evidence/real-multinode-summary.log), [real-multinode-report.json](evidence/real-multinode-report.json), [node-a.log](evidence/real-multinode-node-a.log), [node-b.log](evidence/real-multinode-node-b.log), [real-multinode-run.log](evidence/real-multinode-run.log) |
| Backend focused tests (v6-v8) | `go test ./internal/node/{auth/accounts,transport/httpapi,trust,transport/trustgrpc,storage,auth/session,ownerresult,profiles}` | pass (8 packages) | [backend-v8-tests.log](evidence/backend-v8-tests.log), [admin-mutations-v8.md](evidence/admin-mutations-v8.md) |
| Release tooling | `python3 -B backend/scripts/release/test_release.py`; `release_preflight.py --version 0.1.0-rc.1 --channel rc`; `bash -n backend/scripts/{lab,release}/*.sh`; `go test -race ./internal/updater ./cmd/avari-cluster-updater` | pass: 7 tests OK; `PREFLIGHT OK version=0.1.0-rc.1 channel=rc matching_pairs=2`; 0 syntax failures; updater ok | [release-scripts-test.log](evidence/release-scripts-test.log), [release-preflight.log](evidence/release-preflight.log), [updater-tests.log](evidence/updater-tests.log) |
| Реальный Telegram (manual QA) | см. [чеклист](tma-real-telegram-qa.md) | **release-time, не RC-блокер** — ручной прогон ещё не выполнен (не pass) | [tma-real-telegram-qa.md](tma-real-telegram-qa.md), fixtures |

### Fixtures E2E (21/21 pass)

- Web Admin: `P10-S02-01` вход/ошибки/passkey-заглушка; `P10-S02-02` профили, Pending → Applied, Conflict/Revoked, критические подтверждения, аудит; `P10-S02-03` каталог пользователей; `P10-S02-04` membership/trust, stale-trust 403 и **OperationCard `pending_authority` handoff (signing_payload)**; `P10-S02-05` **v6 заявки регистрации (approve/reject с обязательной причиной) и роли (accounts, promote → web-admin, self-change 403)**; `P10-S02-07` **v7 billing (stale trust 403 без изменения состояния, отклонение с причиной, ручная запись, настройка реквизитов)**; `P10-S02-08` **v8 лимиты и создание каскада**; `P10-S02-06` мониторинг E07-S05 и Collector down; `P10-05/P10-09/P10-16` потеря/подтверждение смены Node, 401 reauth, тот же OperationID; `P10-A11Y`.
- Web ЛК: `P10-S02-LK-04` **v6 публичная регистрация, pending-экран, weak/duplicate/rate-limit, pending/rejected login denied**; `P10-S02-LK-03` **v7 billing (статус/реквизиты/snooze/pending/история)**; `P10-S02-LK-01` только свои профили; `P10-S02-LK-02` Owner export/owner-unavailable; `P10-09/P10-10` draft/reload/switch/reauth/OperationID; `P10-LK-A11Y` 375/1280 px.
- TMA: `P10-S04-01` initData и только свои профили; `P10-12/P10-15` Owner export + восстановление стартового URL; `P10-05/P10-09/P10-14` потеря Node, подтверждение смены, повторная Telegram-сессия, сохранение OperationID/черновика; `P10-07/P10-15` recovery-экран; `P10-TMA-A11Y` 390 px.
- Доступность (`accessibilityAudit`): один видимый `h1`, доступные имена контролов/полей, отсутствие дублирующихся `id`, отсутствие горизонтальной прокрутки, контраст текста по WCAG, переход фокуса по `Tab`; диалоги закрываются `Escape` с возвратом фокуса; начальный фокус подтверждения — на безопасной «Отмене».

### Реальный API E2E, один узел (19/19 pass, `avari-node` @ `contracts/e06-v8`)

| Сценарий | Проверено на реальном API | Результат |
|---|---|---|
| `P10-REAL-01` | `avari-node` запущен; `/api/v1/node` = 200 `node-a`; `/api/v1/discovery` = 200, подпись Ed25519 проверена pinned root; `/api/v1/operations/session-probe` operator mTLS = 404; `/api/v1/session` без cookie (operator) = 401, без сертификата = 403; CORS: preflight `OPTIONS /api/v1/session/commands` с trusted Origin = `204` + `Access-Control-Allow-Origin/Credentials`/`Vary: Origin`, untrusted Origin = `403` без CORS-заголовков; GET `/api/v1/discovery` с trusted Origin возвращает CORS-заголовки | **pass** |
| `P10-REAL-02` | Web Admin через реальный origin узла (frontend origin отдельный): логин `admin@lab.invalid` (Argon2id, cookie `__Host-avari_session`, CSRF), `GET /api/v1/session` grants v3/v5, создание профиля через `POST /api/v1/session/commands`, Pending → Owner decision → runtime → `Applied`, список `GET /api/v1/profiles`, Owner export по session (`challenge` → `config`, `Cache-Control: no-store`), аудит | **pass** |
| `P10-REAL-03` | Web Admin Conflict: внешняя ротация версии → stale UI-ротация → Owner decision `Conflict`; отказ 403 на несовпадающий grant/action без автоповтора | **pass** |
| `P10-REAL-04` | Web Admin каталог: `user:write` session-команда, `GET /api/v1/operations/{id}?kind=catalog` = `Applied` с `user_result`, пользователь виден в `GET /api/v1/users` | **pass** |
| `P10-REAL-09` | UI полного v8: все разделы включены (Мониторинг через Collector proxy, Заявки v6, Роли v6 accounts+role:assign, Trust/grants/membership v8, Узлы v8 metadata, Каскады v8, Лимиты v8, Биллинг v7), скрытых `Вне 1-го релиза` разделов нет; панель состава релиза в Настройках перечисляет v6/v7/v8 и `expires_at`/длительную изоляцию вне scope | **pass** |
| `P10-REAL-10` | Block/unblock профиля: создан целевой профиль → `Applied` v1; block через UI/`POST /session/commands` с критическим grant и fresh trust → `Applied`, профиль `Blocked` v2, экспорт disabled, direct `POST /config/challenge` = `403`; unblock → `Applied`, профиль `Applied` v3, Owner export снова работает | **pass** |
| `P10-REAL-11` | Read-срезы v5 через admin session: `/membership` (`node-a`, `key_fingerprint SHA256:…`), `/trust` (`fresh:true`, `checkpoint_version`, `authority`, `valid_until`), `/grants` (все grants включая `self:profile:read`, `billing:read`), `/roles` (web-admin/desktop-admin/user + node-a), `/nodes` (`node-a`, Owner, protocols, profiles count), `/cascades`/`/requests`/`/billing` (пустые формы с grant-проверкой); Collector proxy `/monitoring/overview`: `collector_available:true`, sources/zones, Bearer token не попадает в браузер/ответ, Collector down → `200 collector_available:false` с ошибкой без токена | **pass** |
| `P10-REAL-12` | **v7 billing:** admin настраивает реквизиты/сумму/период (critical grant + fresh trust); user видит due/реквизиты/историю, snooze → snoozed, отправляет pending, повтор идемпотентен, изменённое тело → 409; admin confirm → paid 30 дней, reject с причиной, ручной платёж; чужой 403; аудит без секретов; XSS как текст; fixtures/UI stale trust на billing:review (403 без изменения состояния, затем retry после fresh trust) | **pass** |
| `P10-REAL-13` | **v6 регистрация → approve → v7 billing:** register 202 без cookie, pending login 403 `registration_pending`, admin approve (grant + fresh trust), login role user с baseline grants v6+v7, pending-заявка оплаты видна в admin billing; approve добавляет grant events → `billing:review` со старым checkpoint = `403 stale_trust` без изменения статуса, после refresh trust retry = `200 Applied`/payment confirmed | **pass** |
| `P10-REAL-14` | **v6 регистрация/одобрение/reject Web ЛК:** форма регистрации (login/password/name), pending-экран, запрет входа до approval `403 registration_pending` без cookie; API checks: `400 weak_password`, duplicate `202 Pending` без второй заявки, `429 rate_limited`; Web Admin approve (роль user, baseline grants) → login → self profile create → `Applied` → Owner export; reject с обязательной причиной → `403 registration_rejected`; пароль не в localStorage/sessionStorage | **pass** |
| `P10-REAL-15` | **v6 роли:** role:assign promote `user → web-admin` (UI, expected_version=1 → version=2, Audit ID в результате/OperationCard), stale-версия из второго admin-контекста → `409 conflict` в UI, сессия цели отозвана (403 wrapper), promoted login без автоматических admin grants и без старых user grants, demote `web-admin → user` (version=3), self-change → `403 self_role_change_forbidden` в UI | **pass** |
| `P10-REAL-16` | **v8 admin-мутации на реальном API:** UI-форма `limit:write` (user/profiles=5) → `Applied`, чтение `/limits`; stale version → `409 conflict`, невалидный payload → `400 invalid_request`; форма membership (operator-1 Pending) → `pending_authority` handoff `avari-membership-record-v1` → offline CLI `sign-json` → `/admin/v1/admin/events` → `Applied`; активация из UI (version 2) через handoff → CLI-подпись → `Applied`; trust checkpoint: UI handoff challenge → CLI `checkpoint` → signed delivery → `Applied`/`fresh:true`, затем форма «Применить checkpoint» с готовым signed JWS → `Applied`; `grant:issue` из UI → `signing_request` handoff → authority-signed grant v3 + `avari-grant-event-v1` → `Applied`/виден в `/grants`; grant event делает историю stale → `limit:write` = `403 stale_trust` без изменения состояния → refresh trust → тот же OperationID `Applied` (версия 2, значение 7); `grant:revoke` из UI → handoff → signed revoke event → `Applied`/`revoked:true`; `node:write` из UI (node-e2e) → handoff `avari-node-record-v1` → CLI `sign-json` → delivered → `Applied`, `/nodes` отражает metadata; невалидный адрес узла → `400`; `cascade:write` из UI (создание + policy) → `ApplyCascade`/`ObserveCascade` fake runtime → `Applied`, аудит `cascade:write` в OperationCard, переключение Exit → `Applied`/version 2/active exit в runtime; невалидная policy → `400` | **pass** |
| `P10-A11Y-REAL-ADMIN` | доступность/контраст/фокус/консоль на реальном API | **pass** |
| `P10-REAL-05` | Web ЛК: логин `user@lab.invalid`, `GET /api/v1/self/profiles`, создание своего профиля (`self:profile:create`) → `Applied`, Owner export по session, чужие профили отсутствуют, `GET /api/v1/profiles` для роли `user` = 403; grant-проверка: user без `membership:read` → `GET /api/v1/membership` = `403 grant required` | **pass** |
| `P10-A11Y-REAL-LK` | доступность/консоль Web ЛК на реальном API | **pass** |
| `P10-REAL-06` | TMA: Telegram `initData` с Ed25519-подписью синтетическим тестовым ключом → `POST /api/v1/auth/tma` = 200, только свои профили, создание ключа (`self:profile:create`) → `Applied`, Owner export по session, админский профиль не виден | **pass** |
| `P10-REAL-07` | TMA неверная подпись `initData` → реальный `POST /api/v1/auth/tma` = 403 без fallback/downgrade → recovery-экран | **pass** |
| `P10-REAL-08` | Passkey (Chromium CDP virtual authenticator, CTAP2 internal + UV): Web Admin регистрация (`register 201`), вход по passkey, step-up перед критическим `critical:rotate` → `Applied`; metadata после rotate admin/user-профилей сохранены (`name/route/user_id/server_id`); Web ЛК после admin-rotate видит свой профиль в self-list, Owner export работает; регистрация/вход по passkey в Web ЛК | **pass** |
| `P10-A11Y-REAL-TMA` | доступность/консоль/ширина TMA на реальном API | **pass** |

Скриншоты одноузлового прогона: [real-web-admin.png](evidence/real-web-admin.png), [real-web-admin-users.png](evidence/real-web-admin-users.png), [real-web-admin-monitoring.png](evidence/real-web-admin-monitoring.png), [real-web-admin-blocked.png](evidence/real-web-admin-blocked.png), [real-web-admin-backend-limits.png](evidence/real-web-admin-backend-limits.png), [real-web-admin-roles.png](evidence/real-web-admin-roles.png), [real-web-admin-v8.png](evidence/real-web-admin-v8.png), [real-web-lk.png](evidence/real-web-lk.png), [real-web-lk-registration-pending.png](evidence/real-web-lk-registration-pending.png), [real-web-lk-registered.png](evidence/real-web-lk-registered.png), [real-web-lk-after-role.png](evidence/real-web-lk-after-role.png), [real-tma.png](evidence/real-tma.png), [real-passkey-admin.png](evidence/real-passkey-admin.png), [real-passkey-lk.png](evidence/real-passkey-lk.png).

### Реальный API E2E, два узла (7/7 pass, `avari-node` @ `contracts/e06-v8`)

| Сценарий | Проверено на реальном двухузловом стенде | Результат |
|---|---|---|
| `P10-MULTI-REAL-01` | Оба `avari-node` живы; `/api/v1/discovery` каждого узла = 200 с одинаковым payload на два **реальных** origin узлов и валидной подписью root; на каждом узле trusted CORS preflight = `204`, untrusted = `403`; Web Admin на отдельном frontend origin: probes обоих реальных узлов `Доступен`, RTT `node-a` < `node-b` (Playwright route delay только на `/api/v1/node`, не proxy), выбран `node-a`; probe ушли на оба реальных origin | **pass** |
| `P10-MULTI-REAL-02` | Web Admin на `node-a`: межузловая команда `create` с `owner_id=node-b` автоматически доставлена через gRPC Peers на `node-b` (`Name/Route/UserID/ServerID` в `PendingCommand`) → `Applied` без ручного повтора на Owner (`lastNodeId=node-a`), `GET /admin/v1/confirmed/node-b/{id}` = 200, аудит `node-b` без `Denied` и с `Applied`; профиль owner `node-a` → `Applied` и Owner export с `node-a` | **pass** |
| `P10-MULTI-REAL-03` | Web ЛК на `node-a`: логин `user@lab.invalid`, создание своего ключа → `Applied`, Owner export с `node-a`, черновик формы сохранён в localStorage без секретов | **pass** |
| `P10-MULTI-REAL-04` | `SIGKILL node-a`; Web Admin после 2 отказов показывает баннер потери и `Переключить на node-b`; диалог подтверждения с предупреждением про VPN-подключение и `node-a → node-b`; подтверждение → GET `session-probe` на реальном `node-b` = **401** (CORS) → повторный вход; OperationID/статусы сохранены (`Applied`); профиль `Peer Coordinated Profile` на owner `node-b` виден и экспортируется; создан/экспортирован новый профиль на `node-b`; runtime-состояние и data dir `node-a` сохранены | **pass** |
| `P10-MULTI-REAL-05` | Web ЛК: после отказа `node-a` и подтверждаемого переключения на `node-b` GET `session-probe` = **401**, экран входа с сообщением о сохранённом черновике/операциях; повторный вход; OperationID/статус `Applied` сохранены; форма показывает сохранённый черновик, после создания нового ключа на `node-b` → `Applied`, Owner export с `node-b`, черновик очищен | **pass** |
| `P10-MULTI-REAL-06` | **v6 на node-b (после failover):** публичная регистрация Web ЛК → pending login denied без cookie → approve в Web Admin на node-b → refresh trust после baseline grants → login `user` → create → `Applied` → Owner export с `node-b` → role:assign promote `web-admin` (version 2) на node-b | **pass** |
| `P10-MULTI-REAL-07` | **v8 на node-b (после failover):** UI `limit:write` (user/profiles=4) → `Applied`/чтение `/limits`; UI membership-форма operator-multi → handoff `avari-membership-record-v1` → CLI-подпись → delivery на node-b → `Applied`; UI `grant:issue` → handoff → signed grant+event → delivery → `Applied`/виден в `/grants`; grant event делает trust node-b stale → direct `limit:write` = `403 stale_trust` без изменения состояния → `refreshTrustCheckpoint('node-b')` → тот же OperationID `Applied` (value 6); UI `grant:revoke` → handoff → signed revoke event → `Applied`/`revoked:true`; UI `node:write` node-multi → handoff `avari-node-record-v1` → CLI `sign-json` → delivery → `Applied`; UI `cascade:write` Multi Cascade → `Applied`, переключение Exit → `Applied`/v2/node-b runtime active exit; UI `trust:checkpoint` handoff challenge → CLI checkpoint → signed delivery → `Applied`/`fresh:true` | **pass** |

Скриншоты/логи двухузлового прогона: [real-multinode-probes.png](evidence/real-multinode-probes.png), [real-multinode-admin-node-b.png](evidence/real-multinode-admin-node-b.png), [real-multinode-lk-node-b.png](evidence/real-multinode-lk-node-b.png), [real-multinode-lk-registered.png](evidence/real-multinode-lk-registered.png), [real-multinode-roles.png](evidence/real-multinode-roles.png), [real-multinode-v8-node-b.png](evidence/real-multinode-v8-node-b.png), [real-multinode-node-a.log](evidence/real-multinode-node-a.log), [real-multinode-node-b.log](evidence/real-multinode-node-b.log), [real-multinode-report.json](evidence/real-multinode-report.json).

## UI: разделы Web Admin и Web ЛК в `contracts/e06-v8` (полный v6+v7+v8)

- **Web ЛК:** публичная форма регистрации (логин/пароль/имя, политика пароля 12–256, буквы + не-буква, не равен логину), экран ожидания одобрения, понятные ошибки `weak_password`/`rate_limited`/invalid, duplicate возвращает generic pending; запрет входа до approval (`registration_pending`/`registration_rejected`) без cookie/сессий; после approval — обычный вход, self-профили/создание/экспорт, passkey; billing v7 (статус/реквизиты/snooze/pending/история, XSS-safe текст), self-лимиты.
- **Web Admin — Заявки v6:** `GET /api/v1/requests` (`request:read`), approve/reject `request:decide` (критический grant + fresh trust), approve фиксирует роль `user` + baseline grants, reject требует причину и сохраняет её; обработка 403/stale_trust/409.
- **Web Admin — Роли v6:** аккаунты `GET /api/v1/roles` (`accounts[]` с ролью/статусом/версией), смена `user ↔ web-admin` через `role:assign` (owner cluster, expected_version, подтверждение/passkey step-up), обработка `403 self_role_change_forbidden`, `409 conflict` (stale), `409 last_web_admin`, `account_not_active`, 422; `desktop-admin` не предлагается; матрица ролей/серверов справочно read-only; результат/OperationCard показывают OperationID/Audit ID/роль/версию.
- **Web Admin — v7/v8:** Биллинг v7 (реквизиты, pending, confirm/reject с причиной, ручная запись, аудит/история); Trust — форма membership (`Добавить участника`/`Изменить`: subject/role/status/note/node_id, expected_version), активация/отзыв, trust checkpoint (handoff challenge, форма «Применить checkpoint» для signed JWS, отображение `pending_authority`), grants (issue form со всеми v6/v7/v8/self действиями, revoke, handoff `signing_request`); Узлы (add/edit metadata, handoff `avari-node-record-v1`); Каскады (create/edit/switch, статус/OperationCard poll + аудит); Лимиты (`limit:write`, read/limits). Скрытых `Вне 1-го релиза` разделов нет.
- **Настройки:** панель `Admin-мутации и состав релиза (contracts/e06-v8 поверх v7/v6)` перечисляет реализованное в v6, BILLING_ACTIONS_V7, вне scope (`expires_at`/длительная изоляция, Desktop Admin, Mobile Client, v0.8 M19–M23).
- **Fixtures-режим** (`?fixtures=1`) сохраняет демонстрационные интерактивные экраны; показывается бейдж fixtures.

## Оставшиеся блокеры и вопросы (поток A/B)

- **Реальный Telegram QA — этап выпуска/хотфиксов, не RC-блокер**: 22.12.2026 выполнен реальный прогон на Telegram Desktop (P10-14 **pass**: `signature` присутствует, Ed25519, `/start` + Menu Button + TMA, аудит `tma_login Allowed`); `avari-auth` fallback проверен синтетическим HMAC на реальном Node/боте (**P10-15 partial**); остальные целевые клиенты и клиент без `signature` остаются pending. Чеклист/фикстуры и [свидетельство](evidence/tma-real-telegram-qa-2026-12-22.md) ([tma-real-telegram-qa.md](tma-real-telegram-qa.md)).
- **`expires_at` и предел длительной изоляции (POC-009) — post-RC; POC-006/30-дневные внешние измерения — post-RC** (SLO 99.5%/30 дней утверждён для справки). **Импорт/экспорт Avari Keys отменён** — пользователи регистрируются заново.
- **Owner export при смене API Node:** контракт подтверждён — вход на origin владельца (delegation не вводится); клиент показывает `owner-unavailable/401` и сохраняет OperationID/черновик.
- **CORS allowlist:** клиент не отправляет request-header `Cache-Control` (использует fetch `cache: "no-store"` и проверяет `Cache-Control: no-store` ответа), т.к. allowlist v5–v8 его не содержит.
- **v6/v7/v8:** все слои опубликованы и интегрированы; отдельных блокеров клиентской зоны по ним нет, свидетельства v7/v8 — [billing-release-evidence.md](billing-release-evidence.md), [admin-mutations-v8.md](evidence/admin-mutations-v8.md).

## Ворота E08-S07/S08 и оставшиеся ограничения

| Условие | Состояние |
|---|---|
| Клиентские сборки Web Admin, Web ЛК, TMA и SDK готовы и воспроизводимо собираются | **готово** |
| SDK unit-тесты, UI-тесты, lint, типы, production builds | **готово** |
| Fixtures E2E и проверка доступности (клавиатура/контраст/фокус/ширина) | **готово** (21/21) |
| E2E Web Admin/Web ЛК/TMA через реальный API от входа до подтверждённой операции | **готово** (19/19, полный `contracts/e06-v8`: v6 reg/approval/roles, v7 billing, v8 admin-мутации/limits/cascades/trust с authority handoff; UI 6/6) |
| Passkey WebAuthn: регистрация, вход и step-up критического действия; metadata/self-export после rotate | **готово** (Chromium CDP virtual authenticator, реальный `avari-node`, Web Admin + Web ЛК) |
| Реальный multi-node failover (два `avari-node`, discovery/registry, RTT, Peers, автоматическая доставка create, переключение, 401 reauth, OperationID/статус/черновик, Owner export/VPN, v6 reg/approval/roles, v8 admin-мутации на node-b) | **готово** (7/7, полный `contracts/e06-v8`, без CORS proxy и ручного повтора) |
| v5 backend-срезы: block/unblock, grant-проверки read, read-формы membership/trust/grants/roles/nodes, Collector proxy | **готово** и подтверждено реальным E2E (`P10-REAL-09/10/11`) |
| v6: самостоятельная регистрация, approval/reject заявок, назначение ролей user ↔ web-admin, optimistic concurrency/guards, revoke sessions/no escalation | **готово** и подтверждено реальным E2E 1 и 2 узла (`P10-REAL-14/15`, `P10-MULTI-REAL-06`) |
| v7 billing: реквизиты, pending/confirm/reject, ручная запись, история/аудит, XSS-safe, 403/409 | **готово** и подтверждено реальным E2E (`P10-REAL-12/13`; [billing evidence](billing-release-evidence.md)) |
| v8 admin-мутации: membership/trust/grants/nodes/cascades/limits + authority handoff | **готово** в UI/SDK/fixtures (`P10-S02-04/08`, UI 6/6) и подтверждено реальным E2E на 1 и 2 узлах (`P10-REAL-16`, `P10-MULTI-REAL-07`: authority `sign-json`/`signing_request`/`checkpoint` delivery, `pending_authority`, stale_trust 403, conflict 409, invalid 400, аудит, cascade runtime apply/observe); backend evidence — [admin-mutations-v8.md](evidence/admin-mutations-v8.md) |
| UI не показывает заглушки/мутации вне первого релиза как рабочие | **готово**: скрытых out-of-release разделов нет, панель состава релиза в Настройках |
| Проверка TMA на реальных Telegram-клиентах (iOS/Android/Desktop/WebView, матрица `signature`/fallback, тестовый бот) | **частично выполнено 22.12.2026, не RC-блокер:** Telegram Desktop P10-14 **pass** (`signature` присутствует, `/start`/Menu Button/TMA, аудит `tma_login Allowed`); fallback `avari-auth` **partial** (синтетический HMAC на реальном Node/боте); iOS/Android/WebView и реальный клиент без `signature` — pending; [свидетельство](evidence/tma-real-telegram-qa-2026-12-22.md) |
| Scope первого релиза (обновление 22.12.2026) | **v6/v7/v8 опубликованы и интегрированы** (регистрация/одобрение/роли, billing, admin-мутации/лимиты). `expires_at`/предел длительной изоляции и POC-006/30-дневные измерения — post-RC; импорт/экспорт Avari Keys отменён; TMA real QA — release-time, не RC-блокер |
| E08-S07/S08 приёмка | **клиентский пакет v8 готов как вход**; v6/v7/v8 интегрированы и проверены реальным E2E; итоговый go/no-go зависит от других потоков E01–E08 (scope первого релиза зафиксирован владельцем, SLO 99.5%/30 дней утверждены для справки; TMA real QA — release-time) |

Детали контракта: [e06-contract-v8-notice.md](e06-contract-v8-notice.md), [e06-contract-v7-notice.md](e06-contract-v7-notice.md), [e06-contract-v6-notice.md](e06-contract-v6-notice.md), [e06-contract-freeze.md](e06-contract-freeze.md) (владелец — поток A), [client-contract-freeze.md](../client-contract-freeze.md), [e06-contract-v3-request.md](e06-contract-v3-request.md).
