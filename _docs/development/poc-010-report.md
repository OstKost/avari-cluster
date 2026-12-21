# POC-010 · Отчёт по Web Admin, Web ЛК и TMA (E06-S05/S02/S04)

[План POC-010](poc-010.md) · [ADR-037](client-connection-adr.md) · [Security ADR](security-adr.md) · [Заморозка контрактов](client-contract-freeze.md) · [Пакет свидетельств E08-S07/S08](release/client-release-evidence.md)

**Статус на 21.12.2026:** клиентский SDK, Web Admin, Web ЛК и TMA реализованы; fixtures/unit/E2E и проверки доступности пройдены. **Реальный API E2E и реальное Telegram-окружение остаются заблокированы потоком A** — в `avari-node` (`origin/main` `1b1a71c`) не подключены публичные discovery/node маршруты, auth/session, self/admin и session-команды (см. `tests/e2e/artifacts/real-api-report.json` / `_docs/development/release/evidence/real-api-report.json`). Fixtures не считаются свидетельством готовности.

## Сборка и окружение

| Параметр | Значение |
|---|---|
| Ветка | `feat/client-release` от `origin/main` `1b1a71c` (рабочее дерево потока B) |
| SDK | `@avari/client-sdk 0.1.0` |
| Приложения | `@avari/web-admin 0.1.0`, `@avari/web-lk 0.1.0`, `@avari/tma-user 0.1.0` (Vite production build) |
| UI | `@avari/ui` 1.0.0 (`design-system/package/*`), `@avari/ui-react 0.1.0` |
| Среда fixtures | macOS, Node 26, headless Google Chrome (Playwright-core), изолированные preview-серверы `127.0.0.1:4173/4174/4175`, синтетические данные, никаких реальных профилей/credentials/инфраструктуры |
| Среда real API | macOS, собранный из `backend/` `avari-node` и `avari-membership`, синтетические PKI/trust, операторский mTLS, loopback `127.0.0.1:28443` |

## Матрица сценариев

| ID | Сценарий | Ожидаемый результат | Результат | Свидетельство |
|---|---|---|---|---|
| P10-01 | Discovery/RTT | RTT только среди доверенных Node после проверки identity; минимальный RTT не подменяет подлинность | **pass** (unit + fixture UI); real — **blocked** | `packages/client-sdk/tests/registry.test.ts`, `node-selector.test.ts`; `fixtures-report.json` P10-S02-01; `real-api-report.json` P10-REAL-02 |
| P10-02 | Registry errors (unsigned/expired/rollback/fork) | Не расширяют доверенные адреса | **pass** | `tests/registry.test.ts` (POC fixtures `registry-expired/rollback/revoked-node/valid`) |
| P10-03 | Identity mismatch | Узел с несовпавшим `GET /api/v1/node` исключается | **pass** | `tests/registry.test.ts` |
| P10-04 | Ротация/отзыв registry | Delegated key chain принимается; отозванный Node исключается | **pass** | `tests/registry.test.ts` |
| P10-05 | Потеря API Node (Web/TMA) | Уведомление; скрытой смены нет; переключение только после подтверждения; данные помечены устаревшими | **pass** (fixtures E2E Web Admin/ЛК/TMA); real — **blocked** | `fixtures-report.json` P10-05/P10-09/P10-16 (Admin), P10-09/P10-10 (ЛК), P10-05/P10-09/P10-14 (TMA); скриншоты `web-admin-*.png`, `tma-*.png` |
| P10-06 | Закреплённый узел | Автопереключение не уводит с закреплённого; подтверждённое переключение переносит закрепление | **pass** | `tests/node-selector.test.ts` |
| P10-07 | Все узлы недоступны | Offline; данные устаревшие со временем; критические действия заблокированы; TMA recovery-экран | **pass** (unit + fixtures E2E TMA recovery); real — **blocked** | `tests/node-selector.test.ts`; P10-07/P10-15 (`tma-recovery.png`) |
| P10-08 | Устаревшее доверие | Критическое действие отклоняется независимо от режима | **pass** | P10-S02-04 Admin (banner + 403 stale-trust); `tests/client.test.ts` |
| P10-09 | OperationID | Черновик и операция переживают смену Node/reload; повтор с тем же ID не создаёт дубль | **pass** (fixtures E2E все три приложения); real — **blocked** | `fixtures-report.json` P10-05/P10-09/P10-16, P10-09/P10-10 (ЛК), P10-05/P10-09/P10-14 (TMA); `tests/client.test.ts` |
| P10-10 | 401 | Требуется повторный вход; черновик/операция сохранены; продолжение с тем же ID | **pass** (fixtures E2E Admin/ЛК; TMA повторная initData-сессия); real — **blocked** | те же сценарии |
| P10-11 | 403 | Отказ без автоматического повтора; причина видна | **pass** | `tests/client.test.ts` (StaleTrust/Forbidden no auto-retry); P10-S02-04 |
| P10-12 | Owner export | Конфигурация только напрямую с Owner; не-Owner не проксирует; Owner unavailable явно | **pass** (unit + fixtures E2E ЛК/TMA/Admin); real — **blocked** | `tests/client.test.ts` (URL только `node-b`), P10-S02-LK-02, P10-12/P10-15 |
| P10-13 | Локальное хранилище | Черновик/OperationID без секретов; session token не в JS/localStorage; пароль/initData не логируются | **pass** (unit: `stripSecrets`, storage dump; E2E: UI/логи без секретов) | `tests/client.test.ts`, `fixtures-report.json` evidence `consoleErrors` |
| P10-14 | TMA Ed25519 | На целевых Telegram-клиентах `signature` присутствует/декодируется/проверяется | **partial/blocked** | Fixture E2E проверяет synthetic initData-вход и индикатор наличия `signature`; реальные Telegram iOS/Android/Desktop/WebView не проверены — нет подключённого `POST /api/v1/auth/tma` и тестового бота |
| P10-15 | TMA fallback | Fallback auth-сервис без downgrade при неверной подписи | **partial/blocked** | Unit: invalid/expired synthetic initData отклоняются (`tests/client.test.ts`), UI recovery-инструкция; реальный fallback auth-сервис не подключён |
| P10-16 | Web login/passkey | Пароль создаёт Node-локальную сессию; passkey дополнительно; после смены Node старый токен даёт 401 | **pass** (пароль/Node-local/401) + **blocked** (passkey) | P10-S02-01, P10-05/P10-09/P10-16; passkey-клиент реализован в SDK/UI, но серверные passkey-маршруты отсутствуют |
| P10-A11Y | Доступность | Клавиатура/фокус, подписи, семантика, контраст, без горизонтальной прокрутки | **pass** | `fixtures-report.json` `accessibilityAudit` для Web Admin/ЛК/TMA (1440/390/375 px) |
| P10-REAL-01 | Реальный `avari-node` | Процесс запущен, mTLS `/live`/`/ready` 204 | **pass** | `real-api-report.json`, `real-node.log` |
| P10-REAL-02..06 | Клиентские срезы через реальный API | Вход → подтверждённая операция через реальный API | **blocked** | `real-api-summary.log`: `/api/v1/node=404`, `/api/v1/discovery=404`, `/api/v1/auth/password/login=404`, `/api/v1/auth/tma=404`, `/api/v1/session=404`, `/api/v1/self/profiles=404`, `/api/v1/profiles=405` |

## Матрица ошибок (проверена)

| Ответ/условие | `AvariError.kind` | UI-состояние | Автоповтор |
|---|---|---|---|
| 401 | `unauthorized` | экран повторного входа с сохранённым контекстом; операция `AuthRequired` | нет без входа; после входа повтор с тем же ID |
| 403 | `forbidden` | «Отказ прав»; операция `Forbidden` | нет |
| 403 `fresh trust required` | `stale-trust` | баннер «Требуется актуальное доверие»; операция `StaleTrust` | нет до обновления checkpoint |
| 409 | `conflict` | «Конфликт версии», предложение обновить | нет |
| 422 | `rejected` | «Операция отклонена» | нет |
| 503 Owner/config | `owner-unavailable` | «Конфигурация временно недоступна» / Owner недоступен | только явное «Повторить» |
| network/timeout | `network` | счётчик 2 отказов → предложение смены Node; offline | только с тем же OperationID после подтверждения/входа |
| registry/startup | `no-trusted-nodes` | offline/recovery с инструкцией стартового URL (TMA) | ручная повторная проверка |

## Логи и артефакты

Копии для ревью/приёмки лежат в [_docs/development/release/evidence/](release/evidence/):

- `fixtures-report.json`, `fixtures-summary.log`, `fixtures-commands.log`, `preview-servers.log`
- `real-api-report.json`, `real-api-summary.log`, `real-node.log`
- скриншоты: `web-admin-login.png`, `web-admin-operations.png`, `web-lk-keys.png`, `tma-home.png`, `tma-recovery.png`
- `build-info.json` — версии, ОС, команды проверок и результаты

Воспроизведение:

```sh
npm install
npm run verify
npm run e2e:fixtures
npm run e2e:real
```

## Блокеры потока A (Release)

1. `avari-node` не монтирует `GET /api/v1/node`, `GET /api/v1/discovery` (реальный ответ 404).
2. Не подключены `POST /api/v1/auth/password/login`, `POST /api/v1/auth/tma`, `POST /api/v1/auth/logout`, `GET /api/v1/session` (404).
3. Не подключены session-мутации `avari-session-command-v1` для профилей/каталога/admin/self и списки `/api/v1/profiles`, `/api/v1/self/profiles`, admin/monitoring/audit маршруты; текущие `/api/v1/profiles` и `/api/v1/users` требуют operator mTLS/подписанный конверт.
4. Прямой Owner export для Web/TMA требует session/Owner-proof контракта; текущий маршрут — operator mTLS/ExportProof.
5. Passkey-маршруты (дополнительный вход/step-up) не определены в OpenAPI.
6. Реальное Telegram-окружение (iOS/Android/Desktop/WebView, тестовый бот, `signature`/fallback auth-сервис) не проверено.

Примечание: в ветке потока A `work/platform-release` (`34fcce4`) уже есть реализация password/TMA/passkey auth и `POST /api/v1/session/commands` (`{grant, command, payload}`, grant v3). Клиентский SDK выровнен по этому формату (см. [client-contract-freeze.md](client-contract-freeze.md)); в baseline `origin/main` маршруты ещё не смержены, поэтому реальные E2E остаются blocked до интеграции.

После merge PR потока A достаточно повторить `node tests/e2e/run-real.mjs` и заменить fixtures-прогон на реальный E2E без изменения экранов; детали ожидаемых путей и формата тела — в [client-contract-freeze.md](client-contract-freeze.md).
