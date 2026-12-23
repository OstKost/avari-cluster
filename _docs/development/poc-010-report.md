# POC-010 · Отчёт по Web Admin, Web ЛК и TMA (E06-S05/S02/S04)

[План POC-010](poc-010.md) · [ADR-037](client-connection-adr.md) · [Security ADR](security-adr.md) · [Контракт потока A v8](release/e06-contract-v8-notice.md) · [v7](release/e06-contract-v7-notice.md) · [v6](release/e06-contract-v6-notice.md) · [v5](release/e06-contract-v5-notice.md) · [Запрос контракта v3](release/e06-contract-v3-request.md) · [Пакет свидетельств E08-S07/S08](release/client-release-evidence.md) · [Manual QA TMA](release/tma-real-telegram-qa.md)

**Статус на 22.12.2026 (полный v6+v7+v8):** SDK, Web Admin, Web ЛК и TMA реализованы; в `feat/client-release` интегрирован полный контракт **`contracts/e06-v8` (`5b0de1a`) поверх v7 (`50b684f`, billing) и полного v6 (`6d1d0f2`, регистрация/одобрение/роли)**. Автоматические проверки: SDK unit **30/30**, UI **6/6**, fixtures E2E **21/21**, реальный E2E против `avari-node` — **19/19** одноузловой (v6 регистрация/pending/approve/reject/self create/export, role:assign promote/demote/stale 409/self 403/revoke session/no escalation; v7 billing admin/user/pending/confirm/reject/audit/403/XSS; v8 admin-мутации membership/trust checkpoint/grant issue+revoke/node/limit/cascade с authority handoff/signing, stale_trust 403, conflict 409, invalid 400, аудит; CORS без proxy, grant v3/v5/v6/v7/v8, Collector proxy, block/unblock, passkey CDP, rotate metadata/self-export, TMA Ed25519/403) и **7/7** двухузловой (failover, автодоставка `create` через Peers, v6 регистрация/одобрение/создание/Owner export/role:assign на node-b, v8 admin-мутации на node-b).

**Обновление координации (22.12.2026):** слои **v6** (регистрация, одобрение/отклонение заявок, `role:assign` `user ↔ web-admin`, desktop-admin вне 1-го релиза), **v7** (Billing: billing в ЛК и Web Admin) и **v8** (`membership:write`, `trust:checkpoint`, `grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write`, limits) опубликованы, интегрированы в клиенты и входят в первый релиз (не post-RC). Скрытых разделов вне релиза нет. Реальный Telegram QA — этап выпуска/хотфиксов, **не RC-блокер** (до ручного прогона не pass). `expires_at`/предел длительной изоляции и POC-006/30-дневные измерения — post-RC; импорт/экспорт пользователей Avari Keys отменён.

## Сборка и окружение

| Параметр | Значение |
|---|---|
| Ветка | `feat/client-release` |
| Контракт | полный `contracts/e06-v8` (`5b0de1a`) поверх v7 (`50b684f`) поверх v6 (`6d1d0f2`) |
| SDK | `@avari/client-sdk 0.1.0` |
| Приложения | `@avari/web-admin 0.1.0`, `@avari/web-lk 0.1.0`, `@avari/tma-user 0.1.0` (Vite production build) |
| UI | `@avari/ui 1.0.0` (`design-system/package/*`), `@avari/ui-react 0.1.0` |
| Fixtures | macOS, Node 26, Chrome headless (Playwright-core), preview `127.0.0.1:4173/4174/4175`, синтетические данные |
| Реальный API (1 узел) | `avari-node`, `avari-membership`, `avari-auth` из `backend/` на полном `contracts/e06-v8`; синтетические PKI, `Auth.Accounts`, `Auth.Registration`, `Auth.TrustedOrigins` (frontend origin), `Auth.TMA` (тестовый Ed25519 ключ), `Auth.Passkey` (`RPID=localhost`), `Monitoring` fake Collector, `avari-grant-v3/v5/v6/v7/v8`, подписанный `Discovery`, fake Unix runtime; отдельный статический HTTPS frontend origin `https://localhost:29443`, браузер ходит на реальный origin узла `https://localhost:28443` через Node CORS (без proxy); Chromium CDP virtual authenticator |
| Реальный API (2 узла) | два `avari-node` (`node-a`/`node-b`) на реальных HTTPS origin `https://localhost:28643`/`https://localhost:28743`, общие синтетические CA/root, mTLS Peers, discovery на два origin, отдельные data dir и fake runtime; frontend origin `https://localhost:29643`; браузер ходит к реальным узлам через Node CORS (без CORS proxy); детерминированный RTT: Playwright route delay только на probe `node-b /api/v1/node`; `node-a` остановлен `SIGKILL` |

## Матрица сценариев

| ID | Сценарий | Результат | Свидетельство |
|---|---|---|---|
| P10-01 | Discovery/RTT | **pass**: unit; fixtures UI; реальный `/api/v1/node` + подписанный `/api/v1/discovery` + CORS trusted 204/untrusted 403; реальный two-node discovery на два реальных origin и RTT-выбор (`node-a` < `node-b`) | `tests/registry.test.ts`, `node-selector.test.ts`; `real-api-report.json` P10-REAL-01/02; `real-multinode-report.json` P10-MULTI-REAL-01 |
| P10-02 | Registry errors (unsigned/expired/rollback/fork) | **pass** (unit + POC fixtures) | `tests/registry.test.ts` |
| P10-03 | Identity mismatch | **pass** (unit) | `tests/registry.test.ts` |
| P10-04 | Ротация/отзыв registry | **pass** (unit: delegated key, revoked) | `tests/registry.test.ts` |
| P10-05 | Потеря API Node, подтверждаемое переключение | **pass**: fixtures E2E Web Admin/ЛК/TMA; реальный two-node failover: `SIGKILL node-a` → 2 отказа → подтверждение смены на `node-b`; без скрытой смены | `fixtures-report.json`; `real-multinode-report.json` P10-MULTI-REAL-04/05 |
| P10-06 | Закреплённый узел | **pass** (unit) | `tests/node-selector.test.ts` |
| P10-07 | Все узлы недоступны | **pass** (unit + fixtures E2E TMA recovery-экран) | `tests/node-selector.test.ts`; `tma-recovery.png` |
| P10-08 | Устаревшее доверие | **pass** (fixtures Admin stale-trust 403; unit; реальный block без свежего trust → `403 stale_trust`) | P10-S02-04; `tests/client.test.ts`; `backend-v5-tests.log` |
| P10-09 | OperationID | **pass**: unit; fixtures reload/switch; реальный create → poll → Applied с тем же ID; two-node: межузловой `create` авто доставлен через Peers и `Applied` без ручного повтора, после failover OperationID/статус сохранены; черновик без секретов | `fixtures-report.json`; `real-api-report.json` P10-REAL-02/05/06; `real-multinode-report.json` P10-MULTI-REAL-02/04/05 |
| P10-10 | 401 | **pass**: реальный `/api/v1/session` без cookie = 401; fixtures switch/reauth сохраняют OperationID; реальный two-node: GET `session-probe` на `node-b` = 401 → повторный вход Web Admin/Web ЛК с сохранением OperationID/статуса/черновика | `real-api-report.json` P10-REAL-01; `real-multinode-report.json` P10-MULTI-REAL-04/05 |
| P10-11 | 403 | **pass**: реальный 403 на несовпадающий grant/action без автоповтора; v5 grant-проверка user без `membership:read` → `403 grant required`; Blocked export challenge → `403`; fixtures stale-trust/forbidden | `real-api-report.json` P10-REAL-03/05/10; `tests/client.test.ts` |
| P10-12 | Owner export | **pass**: реальный Owner export по session для Web Admin, Web ЛК и TMA (`no-store`, challenge 30 с, отказ чужому); v4/v5 metadata/self-export после rotate; Blocked не отдаёт экспорт (`403`), после unblock снова работает; two-node Owner export с `node-a`/`node-b`, runtime-профили `node-a` не удалены; Owner export — origin владельца | `real-api-report.json` P10-REAL-02/05/06/08/10; `real-multinode-report.json` P10-MULTI-REAL-02..05 |
| P10-13 | Локальное хранилище | **pass**: `stripSecrets`, storage dump, отсутствие пароля/initData/session token в JS-хранилище; Collector token не попадает в браузер/ответы; E2E без console errors | `tests/client.test.ts`; evidence отчётов |
| P10-14 | TMA Ed25519 | **partial**: реальный Node принимает Ed25519-подписанный синтетический initData и отклоняет неверную подпись (403); 22.12.2026 реальный прогон на **Telegram Desktop** — pass (`signature` присутствует, `/start`/Menu Button/TMA, аудит `tma_login Allowed`); iOS/Android/WebView — **pending (release-time, не RC-блокер)** | `real-api-report.json` P10-REAL-06/07; [tma-real-telegram-qa.md](release/tma-real-telegram-qa.md); [evidence](release/evidence/tma-real-telegram-qa-2026-12-22.md) |
| P10-15 | TMA fallback | **partial**: неверная подпись → 403 без downgrade проверено на реальном Node; 22.12.2026 реальный `avari-auth` fallback проверен синтетическим HMAC `initData` с реальным Bot Token на реальном Node (200, cookie, baseline grants, self-profiles); реальный клиент без `signature` — **pending (release-time, не RC-блокер)** | `real-api-report.json` P10-REAL-07; [tma-real-telegram-qa.md](release/tma-real-telegram-qa.md); [evidence](release/evidence/tma-real-telegram-qa-2026-12-22.md); `cmd/avari-auth` |
| P10-16 | Web login/passkey | **pass**: парольный вход + Node-локальная cookie/CSRF + CORS + 401/403; passkey E2E (Chromium CDP virtual authenticator): регистрация, вход и step-up критического rotate в Web Admin, регистрация/вход в Web ЛК; metadata/self-export после rotate | `real-api-report.json` P10-REAL-08; `real-passkey-admin.png`, `real-passkey-lk.png` |
| P10-REAL-09 / UI v6/v7/v8 | Все разделы первого релиза включены | **pass**: Заявки v6, Роли v6 (accounts/role:assign, desktop-admin не назначается), Trust/grants/membership v8, Узлы v8 (metadata), Каскады v8, Лимиты v8, Биллинг v7; скрытых `Вне 1-го релиза` разделов нет; Мониторинг через Collector proxy; панель состава релиза v6/v7/v8 в Настройках | `real-api-report.json` P10-REAL-09; `real-web-admin-monitoring.png`, `real-web-admin-backend-limits.png` |
| P10-REAL-10 | Block/unblock профиля | **pass**: критический grant + fresh trust, `Applied` → `Blocked` (версия +1), экспорт disabled и challenge `403`; unblock → `Applied` (версия +1), Owner export работает | `real-api-report.json` P10-REAL-10; `real-web-admin-blocked.png` |
| P10-REAL-11 | Grant-проверки read, формы v5 и Collector proxy | **pass**: membership (key fingerprint), trust (fresh/version/authority), grants (все для admin), roles, nodes, пустые cascades/requests/billing с grant-проверкой; Collector proxy `collector_available:true` sources/zones, Collector down → `200 collector_available:false`, Bearer token не утекает | `real-api-report.json` P10-REAL-11 |
| P10-REAL-12 | Billing v7 | **pass**: admin настроил реквизиты/сумму/период (critical grant + fresh trust), user видит статус due/реквизиты/историю, snooze → snoozed, отправка pending, повтор идемпотентен, изменённое тело → 409, admin confirm → paid 30 дней, reject с причиной, ручной платёж, чужой 403, аудит без секретов, XSS как текст | `real-api-report.json` P10-REAL-12; `real-web-lk-billing.png`, `real-web-admin-billing.png`, [billing-release-evidence.md](release/billing-release-evidence.md) |
| P10-REAL-13 | Регистрация v6 → approve → login → billing v7 | **pass**: `POST /api/v1/auth/register` 202 без cookie, pending login 403 `registration_pending`, admin approve (grant + fresh trust), login role user, baseline grants v6+v7, pending-заявка оплаты видна в admin billing | `real-api-report.json` P10-REAL-13 |
| P10-REAL-14 | Регистрация/одобрение/reject Web ЛК v6 | **pass**: публичная форма регистрации (login/password/name), pending, запрет входа `403 registration_pending` без cookie; weak_password 400, duplicate 202 generic без второй заявки, rate_limit 429; admin approve → login → self create Applied → Owner export; reject reason → `403 registration_rejected`; пароль не в storage | `real-api-report.json` P10-REAL-14; `real-web-lk-registration-pending.png`, `real-web-lk-registered.png` |
| P10-REAL-15 | Роли v6 `role:assign` | **pass**: promote user→web-admin (UI, expected_version, version 2, Audit ID в результате), stale-версия из второго admin-контекста → 409 conflict, сессия цели отозвана, promoted login без admin/user grants, demote web-admin→user (version 3), self-change → 403 self_role_change_forbidden | `real-api-report.json` P10-REAL-15; `real-web-admin-roles.png`, `real-web-lk-after-role.png` |
| P10-A11Y | Доступность | **pass**: клавиатура, фокус, подписи, семантика, контраст, без горизонтальной прокрутки — fixtures (1440/375/390) и реальные страницы Web Admin/ЛК/TMA | `fixtures-report.json`, `real-api-report.json` |
| P10-REAL-16 | v8 admin-мутации на реальном API | **pass**: UI limit write + `/limits`, stale version 409/invalid 400; membership form/handoff/`sign-json`/apply; trust checkpoint handoff + signed JWS form; grant issue/revoke handoff с authority grant/event; grant event → stale_trust 403 → refresh → тот же OperationID Applied; node:write handoff/`sign-json`; cascade create/switch ApplyCascade/ObserveCascade + аудит; invalid node/cascade 400 | `real-api-report.json` P10-REAL-16; `real-web-admin-v8.png` |
| P10-REAL-01..16 | Реальные срезы Web Admin/Web ЛК/TMA | **pass 19/19** (1 узел): CORS, login, Pending→Applied, Conflict, 403, каталог, Owner export, аудит, rotate metadata/self-export, read-формы/Collector proxy, block/unblock, v6 registration/approval/reject/roles, v7 billing, v8 admin mutations/limits/cascades/nodes с authority handoff, TMA Ed25519/403, passkey | `real-api-summary.log`, `real-api-report.json`, скриншоты `real-*.png` |
| P10-MULTI-REAL-07 | Двухузловой v8 на node-b | **pass**: limit/membership/grant issue+revoke handoff с authority signing, grant event → stale_trust 403 → refresh → retry Applied, node:write handoff, cascade create/switch + runtime observe, trust checkpoint handoff | `real-multinode-report.json` P10-MULTI-REAL-07; `real-multinode-v8-node-b.png` |
| P10-MULTI-REAL-01..07 | Реальный two-node failover + v6/v8 | **pass 7/7**: discovery на 2 реальных origin + CORS, RTT, автодоставка `create` через Peers → Owner Applied, переключение, 401 reauth, OperationID/статус/черновик, Owner export/VPN, v6 регистрация/approval/create/export/role:assign на node-b, v8 admin-мутации на node-b | `real-multinode-summary.log`, `real-multinode-report.json`, скриншоты/логи `real-multinode-*` |

## Матрица ошибок (проверена на клиенте и реальном API)

| Ответ/условие | `AvariError.kind` | UI-состояние | Автоповтор |
|---|---|---|---|
| 401 | `unauthorized` | повторный вход с сохранённым контекстом; операция `AuthRequired` | нет без входа; после входа тот же OperationID |
| 403 (`forbidden`, `grant required`) | `forbidden` | «Отказ прав»; операция `Forbidden`; разделы/кнопки без grant недоступны | нет |
| 403 `stale_trust` / `fresh trust required` | `stale-trust` | баннер «Требуется актуальное доверие» | нет до checkpoint |
| 409 | `conflict` | «Конфликт версии», обновить объект | нет |
| 422 `Rejected` | `rejected` | «Операция отклонена» | нет |
| 503 Owner/config | `owner-unavailable` | «Узел-владелец временно недоступен» | только явное «Повторить» |
| network/timeout | `network` | 2 отказа → предложение смены Node; offline | с тем же ID после подтверждения/входа |
| registry/startup | `no-trusted-nodes` | offline/recovery (TMA — инструкция стартового URL) | ручная проверка |
| 400 `unsupported_action` (admin-мутации) | `invalid` | UI не предлагает действие (read-only/скрыто) | нет |

## Логи и артефакты

Копии: [_docs/development/release/evidence/](release/evidence/).

- `fixtures-report.json`, `fixtures-summary.log`, `fixtures-commands.log`, `fixtures-run.log`, `preview-servers.log`
- `real-api-report.json`, `real-api-summary.log`, `real-api-run.log`, `real-node.log`
- `real-multinode-report.json`, `real-multinode-summary.log`, `real-multinode-run.log`, `real-multinode-node-a.log`, `real-multinode-node-b.log`
- `check-lint.log`, `check-typecheck.log`, `check-test.log`, `check-build.log`, `backend-v5-tests.log`, `build-info.json`
- скриншоты: `web-admin-login.png`, `web-admin-operations.png`, `web-lk-keys.png`, `tma-home.png`, `tma-recovery.png`, `real-web-admin.png`, `real-web-admin-users.png`, `real-web-admin-monitoring.png`, `real-web-admin-blocked.png`, `real-web-admin-backend-limits.png`, `real-web-lk.png`, `real-tma.png`, `real-passkey-admin.png`, `real-passkey-lk.png`, `real-multinode-*.png`

Воспроизведение:

```sh
npm install
npm run lint && npm run typecheck && npm run test && npm run build:apps
npm run e2e:fixtures
npm run e2e:real:single      # 19/19
npm run e2e:real:multinode   # 7/7
```

## Оставшиеся ограничения и backend-пробелы (не скрыты)

1. **Реальные Telegram-клиенты** (iOS/Android/Desktop/Web/WebView, тестовый бот, `signature`/fallback) — **проверены частично 22.12.2026**: Telegram Desktop P10-14 **pass** (реальный бот, `/start`/Menu Button, `signature` присутствует, Ed25519 на Node, аудит `tma_login Allowed`), fallback `cmd/avari-auth` **partial** (синтетический HMAC на реальном Node/боте); остальные клиенты и реальный клиент без `signature` — pending (release-time, не RC-блокер). Evidence: [tma-real-telegram-qa.md](release/tma-real-telegram-qa.md), [tma-real-telegram-qa-2026-12-22.md](release/evidence/tma-real-telegram-qa-2026-12-22.md).
2. **Admin-мутации и регистрация/одобрение — слоями в первый релиз (обновление 22.12.2026):** все три слоя опубликованы и интегрированы: **v6** — регистрация/одобрение/reject, роли `user ↔ web-admin`; **v7** — billing/оплата в ЛК и Web Admin; **v8** — `membership:write`, `trust:checkpoint`, `grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write`, limits. Скрытых разделов вне релиза нет; real E2E 1 узел 19/19 и 2 узла 7/7. `expires_at`/предел длительной изоляции и POC-006/30-дневные измерения — post-RC; SLO 99.5% за 30 дней утверждены (для справки); импорт/экспорт Avari Keys отменён.
3. **Owner export при смене API Node:** контракт v5 подтверждён — вход на origin владельца (без delegation); клиент показывает `owner-unavailable/401` и сохраняет OperationID/черновик.
4. Реализовано и подтверждено в v5: block/unblock (`P10-REAL-10`), grant-проверки read и полные формы membership/trust/grants/roles/nodes (`P10-REAL-11`, `P10-REAL-05`), Collector proxy для monitoring/overview available/down без утечки токена (`P10-REAL-11`, `P10-REAL-09`). Ранее исправленные metadata после rotate, `PendingCommand`, CORS, grant-действия подтверждены. В v6 добавлены и подтверждены регистрация/одобрение/reject, роли, guards и mock-аудит/лоббирование без секретов (`P10-REAL-12/13`, `P10-MULTI-REAL-06`); v8 admin-мутации подтверждены `P10-REAL-16` и `P10-MULTI-REAL-07`.
5. E06-S02/S04/S05 клиентски приняты по проверкам полного v6+v7+v8 выше. Полная приёмка E08-S07/S08 остаётся зависимой от других потоков E01–E08; admin-мутации/регистрация/роли/billing реализуются слоями v6/v7/v8 (не post-RC), TMA real QA — release-time (не RC-блокер), `expires_at`/длительная изоляция и POC-006/30-дневные измерения — post-RC.
