# POC-010 · Отчёт по Web Admin, Web ЛК и TMA (E06-S05/S02/S04)

[План POC-010](poc-010.md) · [ADR-037](client-connection-adr.md) · [Security ADR](security-adr.md) · [Контракт потока A v2](release/e06-contract-freeze.md#ревизия-v2-после-запроса-потока-b) · [Пакет свидетельств E08-S07/S08](release/client-release-evidence.md)

**Статус на 21.12.2026:** SDK, Web Admin, Web ЛК и TMA реализованы; контракт потока A `contracts/e06-v2` (`work/platform-release` `261d624`) смержен; unit/fixtures E2E и **реальный E2E против `avari-node` (`10/10 pass`)** пройдены. Остаются ограничения: реальные Telegram-клиенты, реальный passkey-credential, реальный multi-node failover и backend-срезы вне v2 (см. ниже).

## Сборка и окружение

| Параметр | Значение |
|---|---|
| Ветка | `feat/client-release` |
| Контракт | тег `contracts/e06-v2`, `work/platform-release` `261d624`, merge `4d4dd47` |
| SDK | `@avari/client-sdk 0.1.0` |
| Приложения | `@avari/web-admin 0.1.0`, `@avari/web-lk 0.1.0`, `@avari/tma-user 0.1.0` (Vite production build) |
| UI | `@avari/ui 1.0.0` (`design-system/package/*`), `@avari/ui-react 0.1.0` |
| Fixtures | macOS, Node 26, Chrome headless (Playwright-core), preview `127.0.0.1:4173/4174/4175`, синтетические данные |
| Реальный API | `avari-node`, `avari-membership`, `avari-auth` из `backend/`; синтетические PKI, `Auth.Accounts`, `TrustedOrigins`, `avari-grant-v3` (`issue-session-grant`), подписанный `Discovery`, fake Unix runtime, same-origin HTTPS proxy; loopback `127.0.0.1:28443/29443` |

## Матрица сценариев

| ID | Сценарий | Результат | Свидетельство |
|---|---|---|---|
| P10-01 | Discovery/RTT | **pass**: unit; fixtures UI; реальный `/api/v1/node` + подписанный `/api/v1/discovery`; RTT только после identity | `tests/registry.test.ts`, `node-selector.test.ts`; `real-api-report.json` P10-REAL-01/02 |
| P10-02 | Registry errors (unsigned/expired/rollback/fork) | **pass** (unit + POC fixtures) | `tests/registry.test.ts` |
| P10-03 | Identity mismatch | **pass** (unit) | `tests/registry.test.ts` |
| P10-04 | Ротация/отзыв registry | **pass** (unit: delegated key, revoked) | `tests/registry.test.ts` |
| P10-05 | Потеря API Node, подтверждаемое переключение | **pass** (fixtures E2E Web Admin/ЛК/TMA, unit); реальный multi-node не запускался | `fixtures-report.json` P10-05/P10-09/P10-16, P10-09/P10-10, P10-05/P10-09/P10-14 |
| P10-06 | Закреплённый узел | **pass** (unit) | `tests/node-selector.test.ts` |
| P10-07 | Все узлы недоступны | **pass** (unit + fixtures E2E TMA recovery-экран) | `tests/node-selector.test.ts`; `tma-recovery.png` |
| P10-08 | Устаревшее доверие | **pass** (fixtures Admin stale-trust 403; unit) | P10-S02-04; `tests/client.test.ts` |
| P10-09 | OperationID | **pass**: unit; fixtures reload/switch; реальный create → poll → Applied с тем же ID; черновик без секретов | `fixtures-report.json`; `real-api-report.json` P10-REAL-02/05/06; `tests/client.test.ts` |
| P10-10 | 401 | **pass**: реальный `/api/v1/session` без cookie = 401; fixtures switch/reauth сохраняют OperationID; TMA повторная initData-сессия | `real-api-report.json` P10-REAL-01; fixtures P10-05/P10-09/P10-16, P10-09/P10-10 |
| P10-11 | 403 | **pass**: реальный 403 на несовпадающий grant/action без автоповтора; fixtures stale-trust/forbidden | `real-api-report.json` P10-REAL-03; `tests/client.test.ts` |
| P10-12 | Owner export | **pass**: реальный Owner export по session для Web Admin, Web ЛК и TMA (`no-store`, challenge 30 с, отказ чужому); unit direct Owner origin; fixtures multi-node Owner unavailable | `real-api-report.json` P10-REAL-02/05/06; `tests/client.test.ts`; P10-S02-LK-02 |
| P10-13 | Локальное хранилище | **pass**: `stripSecrets`, storage dump, отсутствие пароля/initData/session token в JS-хранилище; E2E без console errors | `tests/client.test.ts`; `fixtures-report.json`/`real-api-report.json` evidence |
| P10-14 | TMA Ed25519 | **partial**: реальный Node принимает Ed25519-подписанный синтетический initData и отклоняет неверную подпись (403); матрица реальных Telegram-клиентов iOS/Android/Desktop/WebView не выполнена | `real-api-report.json` P10-REAL-06/07; `tests/client.test.ts` |
| P10-15 | TMA fallback | **partial**: неверная подпись → 403 без downgrade проверено на реальном Node; выделенный `avari-auth` fallback-сервис в E2E не запускался | `real-api-report.json` P10-REAL-07; `cmd/avari-auth` |
| P10-16 | Web login/passkey | **pass** (логин/пароль, Node-локальная cookie, CSRF, 401/403); passkey: клиент и серверные маршруты v2 выровнены, реальный WebAuthn-credential E2E не выполнялся | `real-api-report.json`; `tests/client.test.ts` |
| P10-A11Y | Доступность | **pass**: клавиатура, фокус, подписи, семантика, контраст, без горизонтальной прокрутки — fixtures (1440/375/390) и реальные страницы Web Admin/ЛК/TMA | `fixtures-report.json`, `real-api-report.json` |
| P10-REAL-01..07 | Реальные срезы Web Admin/Web ЛК/TMA | **pass 10/10**: вход, Pending→Applied, Conflict, 403, каталог, Owner export, аудит, TMA Ed25519/отказ | `real-api-summary.log`, `real-api-report.json`, скриншоты `real-*.png` |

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
- `check-lint.log`, `check-typecheck.log`, `check-test.log`, `check-build.log`
- `build-info.json`
- скриншоты: `web-admin-login.png`, `web-admin-operations.png`, `web-lk-keys.png`, `tma-home.png`, `tma-recovery.png`, `real-web-admin.png`, `real-web-admin-users.png`, `real-web-lk.png`, `real-tma.png`

Воспроизведение:

```sh
npm install
npm run lint && npm run typecheck && npm run test && npm run build:apps
npm run e2e:fixtures
npm run e2e:real
```

## Оставшиеся ограничения и backend-пробелы (не скрыты)

1. **Реальные Telegram-клиенты** (iOS/Android/Desktop/WebView, тестовый бот, `signature`/fallback) — не проверялись; E2E использует синтетический Ed25519 initData и подменённый `window.Telegram.WebApp` в изолированном тесте. Нужен отдельный стенд QA/потока A.
2. **Реальный passkey login/step-up** — маршруты v2 (`/auth/passkey/login/challenge`, `/login`) и клиент готовы, но реальный/виртуальный authenticator и зарегистрированный passkey не проверялись.
3. **Реальный multi-node API failover** — P10-05/P10-06 проверены unit и fixtures E2E; стенд с двумя `avari-node` и подтверждаемым переключением/401 reauth не запускался.
4. **Backend-срезы вне v2:** `block`/`unblock` профиля возвращают `400 unsupported_action`; session-мутации membership/trust/grants/roles/nodes/cascades/requests/billing не реализованы (read-маршруты возвращают пустую/неполную сводку); `monitoring/overview` сообщает `collector_available:false` («Collector API is separate»). UI показывает эти состояния/ограничения явно.
5. E06-S02/S04/S05 клиентски приняты по проверкам выше; полная приёмка E08-S07/S08 остаётся зависимой от перечисленных пунктов и других потоков E01–E08.
