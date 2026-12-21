# POC-010 · Отчёт по Web Admin, Web ЛК и TMA (E06-S05/S02/S04)

[План POC-010](poc-010.md) · [ADR-037](client-connection-adr.md) · [Security ADR](security-adr.md) · [Контракт потока A v4](release/e06-contract-v4-notice.md) · [Запрос контракта v3](release/e06-contract-v3-request.md) · [Пакет свидетельств E08-S07/S08](release/client-release-evidence.md) · [Manual QA TMA](release/tma-real-telegram-qa.md)

**Статус на 21.12.2026:** SDK, Web Admin, Web ЛК и TMA реализованы; контракт потока A **`contracts/e06-v4` (`work/platform-release` `656a306`, merge в B `ca5d848`)** смержен; unit/fixtures E2E и реальный E2E против `avari-node` пройдены — **12/12** одноузловой (включая passkey через Chromium CDP virtual authenticator, CORS без proxy, rotate metadata + self-export, отключённые UI-разделы без заглушек) и **5/5** двухузловой (два реальных `avari-node` на реальных origin с Node CORS, автоматическая доставка `create` через Peers → Owner `Applied`, failover). Внешний блокер — **реальные Telegram-клиенты/тестовый бот** (manual QA чеклист и фикстуры подготовлены, статус `blocked`); оставшиеся backend-срезы и вопросы — в [запросе контракта v3](release/e06-contract-v3-request.md).

## Сборка и окружение

| Параметр | Значение |
|---|---|
| Ветка | `feat/client-release` |
| Контракт | тег `contracts/e06-v4`, `work/platform-release` `656a306`, merge `ca5d848` |
| SDK | `@avari/client-sdk 0.1.0` |
| Приложения | `@avari/web-admin 0.1.0`, `@avari/web-lk 0.1.0`, `@avari/tma-user 0.1.0` (Vite production build) |
| UI | `@avari/ui 1.0.0` (`design-system/package/*`), `@avari/ui-react 0.1.0` |
| Fixtures | macOS, Node 26, Chrome headless (Playwright-core), preview `127.0.0.1:4173/4174/4175`, синтетические данные |
| Реальный API (1 узел) | `avari-node`, `avari-membership`, `avari-auth` из `backend/` на `contracts/e06-v4`; синтетические PKI, `Auth.Accounts`, `Auth.TrustedOrigins` (frontend origin), `Auth.TMA` (тестовый Ed25519 ключ), `Auth.Passkey` (`RPID=localhost`), `avari-grant-v3/v4`, подписанный `Discovery`, fake Unix runtime; отдельный статический HTTPS frontend origin `https://localhost:29443`, браузер ходит на реальный origin узла `https://localhost:28443` через Node CORS (без proxy); Chromium CDP virtual authenticator |
| Реальный API (2 узла) | два `avari-node` (`node-a`/`node-b`) на реальных HTTPS origin `https://localhost:28643`/`https://localhost:28743`, общие синтетические CA/root, mTLS Peers, discovery на два origin, отдельные data dir и fake runtime; frontend origin `https://localhost:29643`; браузер ходит к реальным узлам через Node CORS (без CORS proxy); задержка probe `node-b` только через Playwright route для детерминированного RTT; `node-a` остановлен `SIGKILL` |

## Матрица сценариев

| ID | Сценарий | Результат | Свидетельство |
|---|---|---|---|
| P10-01 | Discovery/RTT | **pass**: unit; fixtures UI; реальный `/api/v1/node` + подписанный `/api/v1/discovery` + CORS trusted 204/untrusted 403; реальный two-node: discovery на два реальных узла, RTT-выбор (`node-a` < `node-b`), оба probe доступны | `tests/registry.test.ts`, `node-selector.test.ts`; `real-api-report.json` P10-REAL-01/02; `real-multinode-report.json` P10-MULTI-REAL-01 |
| P10-02 | Registry errors (unsigned/expired/rollback/fork) | **pass** (unit + POC fixtures) | `tests/registry.test.ts` |
| P10-03 | Identity mismatch | **pass** (unit) | `tests/registry.test.ts` |
| P10-04 | Ротация/отзыв registry | **pass** (unit: delegated key, revoked) | `tests/registry.test.ts` |
| P10-05 | Потеря API Node, подтверждаемое переключение | **pass**: fixtures E2E Web Admin/ЛК/TMA; **реальный two-node failover**: `SIGKILL node-a` → 2 отказа → подтверждение смены на `node-b`; без скрытой смены | `fixtures-report.json`; `real-multinode-report.json` P10-MULTI-REAL-04/05; скриншоты `real-multinode-*.png` |
| P10-06 | Закреплённый узел | **pass** (unit) | `tests/node-selector.test.ts` |
| P10-07 | Все узлы недоступны | **pass** (unit + fixtures E2E TMA recovery-экран) | `tests/node-selector.test.ts`; `tma-recovery.png` |
| P10-08 | Устаревшее доверие | **pass** (fixtures Admin stale-trust 403; unit) | P10-S02-04; `tests/client.test.ts` |
| P10-09 | OperationID | **pass**: unit; fixtures reload/switch; реальный create → poll → Applied с тем же ID; в two-node: межузловой `create` автоматически доставлен через Peers и `Applied` (без ручного повтора), после failover OperationID/статус сохранены; черновик без секретов | `fixtures-report.json`; `real-api-report.json` P10-REAL-02/05/06; `real-multinode-report.json` P10-MULTI-REAL-02/04/05; `tests/client.test.ts` |
| P10-10 | 401 | **pass**: реальный `/api/v1/session` без cookie = 401; fixtures switch/reauth сохраняют OperationID; реальный two-node: GET `session-probe` на `node-b` = 401 → повторный вход Web Admin/Web ЛК с сохранением OperationID/статуса/черновика | `real-api-report.json` P10-REAL-01; `real-multinode-report.json` P10-MULTI-REAL-04/05; fixtures P10-05/P10-09/P10-16, P10-09/P10-10 |
| P10-11 | 403 | **pass**: реальный 403 на несовпадающий grant/action без автоповтора; fixtures stale-trust/forbidden | `real-api-report.json` P10-REAL-03; `tests/client.test.ts` |
| P10-12 | Owner export | **pass**: реальный Owner export по session для Web Admin, Web ЛК и TMA (`no-store`, challenge 30 с, отказ чужому); v4: metadata/self-export после rotate; two-node: Owner export с `node-a` до отказа и с `node-b` после входа/создания профилей; runtime-профили `node-a` не удалены | `real-api-report.json` P10-REAL-02/05/06/08; `real-multinode-report.json` P10-MULTI-REAL-02..05; `tests/client.test.ts` |
| P10-13 | Локальное хранилище | **pass**: `stripSecrets`, storage dump, отсутствие пароля/initData/session token в JS-хранилище; E2E без console errors | `tests/client.test.ts`; `fixtures-report.json`/`real-api-report.json`/`real-multinode-report.json` evidence |
| P10-14 | TMA Ed25519 | **partial**: реальный Node принимает Ed25519-подписанный синтетический initData и отклоняет неверную подпись (403); матрица реальных Telegram-клиентов iOS/Android/Desktop/WebView **blocked** — чеклист/фикстуры подготовлены | `real-api-report.json` P10-REAL-06/07; `tests/client.test.ts`; [tma-real-telegram-qa.md](release/tma-real-telegram-qa.md) |
| P10-15 | TMA fallback | **partial**: неверная подпись → 403 без downgrade проверено на реальном Node; реальный `avari-auth` fallback на тестовом боте и клиентах без `signature` **blocked** (внешний QA); фикстуры/чеклист готовы | `real-api-report.json` P10-REAL-07; [tma-real-telegram-qa.md](release/tma-real-telegram-qa.md); `cmd/avari-auth` |
| P10-16 | Web login/passkey | **pass**: парольный вход + Node-локальная cookie/CSRF + CORS + 401/403; **passkey E2E** против реального Node через Chromium CDP virtual authenticator: регистрация, вход и step-up критического rotate в Web Admin, регистрация/вход в Web ЛК; v4 metadata после rotate и self-export | `real-api-report.json` P10-REAL-08; `real-passkey-admin.png`, `real-passkey-lk.png`; `tests/client.test.ts` |
| P10-REAL-09 / UI limits | Отключённые backend-разделы | **pass**: в реальном API разделы Мониторинг/Заявки/Доступ и доверие/Роли/Узлы/Каскады/Биллинг disabled с бейджем `Недоступно` и пояснением; прямой hash показывает страницу «раздел недоступен»; block/unblock disabled с причиной; панель ограничений в Настройках | `real-api-report.json` P10-REAL-09; [real-web-admin-backend-limits.png](release/evidence/real-web-admin-backend-limits.png) |
| P10-A11Y | Доступность | **pass**: клавиатура, фокус, подписи, семантика, контраст, без горизонтальной прокрутки — fixtures (1440/375/390) и реальные страницы Web Admin/ЛК/TMA | `fixtures-report.json`, `real-api-report.json` |
| P10-REAL-01..09 | Реальные срезы Web Admin/Web ЛК/TMA | **pass 12/12** (1 узел): CORS, вход, Pending→Applied, Conflict, 403, каталог, Owner export, аудит, rotate metadata/self-export, TMA Ed25519/403, passkey register/login/step-up, UI-ограничения | `real-api-summary.log`, `real-api-report.json`, скриншоты `real-*.png` |
| P10-MULTI-REAL-01..05 | Реальный two-node failover | **pass 5/5**: discovery на 2 реальных origin + CORS, RTT, автодоставка `create` через Peers → Owner Applied, подтверждаемое переключение, 401 reauth, OperationID/статус/черновик, Owner export/VPN | `real-multinode-summary.log`, `real-multinode-report.json`, скриншоты/логи `real-multinode-*` |

## Матрица ошибок (проверена на клиенте и реальном API)

| Ответ/условие | `AvariError.kind` | UI-состояние | Автоповтор |
|---|---|---|---|
| 401 | `unauthorized` | повторный вход с сохранённым контекстом; операция `AuthRequired` | нет без входа; после входа тот же OperationID |
| 403 (`forbidden`) | `forbidden` | «Отказ прав»; операция `Forbidden` | нет |
| 403 `stale_trust` / `fresh trust required` | `stale-trust` | баннер «Требуется актуальное доверие» | нет до checkpoint |
| 409 | `conflict` | «Конфликт версии», обновить объект | нет |
| 422 `Rejected` | `rejected` | «Операция отклонена» | нет |
| 503 Owner/config | `owner-unavailable` | «Узел-владелец временно недоступен» | только явное «Повторить» |
| network/timeout | `network` | 2 отказа → предложение смены Node; offline | с тем же ID после подтверждения/входа |
| registry/startup | `no-trusted-nodes` | offline/recovery (TMA — инструкция стартового URL) | ручная проверка |

## Логи и артефакты

Копии: [_docs/development/release/evidence/](release/evidence/).

- `fixtures-report.json`, `fixtures-summary.log`, `fixtures-commands.log`, `preview-servers.log`
- `real-api-report.json`, `real-api-summary.log`, `real-node.log`
- `real-multinode-report.json`, `real-multinode-summary.log`, `real-multinode-node-a.log`, `real-multinode-node-b.log`
- `check-lint.log`, `check-typecheck.log`, `check-test.log`, `check-build.log`, `build-info.json`
- скриншоты: `web-admin-login.png`, `web-admin-operations.png`, `web-lk-keys.png`, `tma-home.png`, `tma-recovery.png`, `real-web-admin.png`, `real-web-admin-users.png`, `real-web-admin-backend-limits.png`, `real-web-lk.png`, `real-tma.png`, `real-passkey-admin.png`, `real-passkey-lk.png`, `real-multinode-probes.png`, `real-multinode-admin-node-b.png`, `real-multinode-lk-node-b.png`

Воспроизведение:

```sh
npm install
npm run lint && npm run typecheck && npm run test && npm run build:apps
npm run e2e:fixtures
npm run e2e:real   # run-real.mjs (12/12) + run-real-multinode.mjs (5/5)
```

## Оставшиеся ограничения и backend-пробелы (не скрыты)

1. **Реальные Telegram-клиенты** (iOS/Android/Desktop/Web/WebView, тестовый бот, `signature`/fallback) — **не проверялись**; автоматический E2E использует синтетический Ed25519 initData и подменённый `window.Telegram.WebApp`. Подготовлены воспроизводимый manual QA чеклист и фикстуры ([tma-real-telegram-qa.md](release/tma-real-telegram-qa.md), `poc-010/fixtures/tma-real-qa-*`), явный внешний QA-блокер; fallback `cmd/avari-auth` на реальном боте не запускался.
2. **Оставшиеся backend-срезы в v4** ([запрос v3](release/e06-contract-v3-request.md)): `block`/`unblock` handler — `400 unsupported_action`; session-мутации и полные read-формы membership/trust/grants/roles/nodes/cascades/requests/billing/limits не реализованы; `monitoring/overview` сообщает `collector_available:false` (нужен прокси Collector); решение по Owner export при смене API Node. UI в реальном API отключает/помечает эти разделы и действие с пояснением, не показывая заглушки (`P10-REAL-09`).
3. **Исправлено и подтверждено в v4:** metadata `ProfileView`/`ProfileUserID` после rotate/revoke (`P10-REAL-08`); gRPC `PendingCommand` metadata и автоматическая доставка межузлового `create` через Peers → Owner `Applied` (`P10-MULTI-REAL-02`); credentialed CORS/Origin без test-only proxy (`P10-REAL-01`, `P10-MULTI-REAL-01`); grant actions `billing:*`/`limit:*`/`self:balance:read`/`critical:revoke` выпускаются (issuance в E2E); клиент больше не отправляет request-header `Cache-Control` (использует fetch `cache: "no-store"` и ответ `Cache-Control: no-store`).
4. E06-S02/S04/S05 клиентски приняты по проверкам выше; полная приёмка E08-S07/S08 остаётся зависимой от внешнего Telegram QA и оставшихся backend-срезов, а также других потоков E01–E08.
