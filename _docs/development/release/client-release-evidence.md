# Пакет клиентских свидетельств для E08-S07 / E08-S08

[POC-010 отчёт](../poc-010-report.md) · [Заморозка контрактов](../client-contract-freeze.md) · [ADR-037](../client-connection-adr.md) · [Артефакты](evidence/)

**Статус на 21.12.2026:** клиентские сборки Web Admin, Web ЛК, TMA User и SDK собраны; unit/typecheck/lint/fixtures E2E/A11Y пройдены. **Пакет не закрывает E08-S07/S08:** реальный API E2E и проверка TMA на реальном Telegram-окружении заблокированы потоком A (маршруты discovery/auth/session/self/admin не подключены к `avari-node`). Непройденные пункты отмечены как блокеры, а не как готовность.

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

- Ветка: `feat/client-release` от `origin/main` `1b1a71c` (рабочее дерево потока B).
- Среда проверок: macOS, Node 26, npm 11, Google Chrome headless через Playwright-core, изолированные preview-серверы `127.0.0.1:4173/4174/4175`.
- Реальный Node: собранные `avari-node` и `avari-membership` из `backend/`, синтетические PKI и trust, loopback `127.0.0.1:28443`, операторский mTLS только для проверки доступности backend.
- Секреты: только синтетические данные; реальные профили, credentials, Bot Token, полные initData и инфраструктурные адреса не использовались.

## Результаты проверок

| Проверка | Команда | Результат | Лог/отчёт |
|---|---|---|---|
| Линтер | `npm run lint` | pass (0 errors, 7 предупреждений fast-refresh/exhaustive-deps) | [avari-verify.log](evidence/avari-verify.log) |
| Типы | `npm run typecheck` | pass | `avari-verify.log` |
| Unit SDK | `npm run test:sdk` | pass 24/24 | `avari-verify.log`, `packages/client-sdk/tests/*` |
| Unit UI | `npm run test:ui` | pass 5/5 | `avari-verify.log` |
| Production builds | `npm run build:apps`, `npm run build -w @avari/client-sdk` | pass | `avari-verify.log`, `build-info.json` |
| Fixtures E2E + A11Y | `npm run e2e:fixtures` | pass 17/17 | [fixtures-summary.log](evidence/fixtures-summary.log), [fixtures-report.json](evidence/fixtures-report.json) |
| Реальный API | `npm run e2e:real` | 1 pass, **5 blocked** | [real-api-summary.log](evidence/real-api-summary.log), [real-api-report.json](evidence/real-api-report.json), [real-node.log](evidence/real-node.log) |
| Demo SDK | `npm run build:demo -w @avari/client-sdk` + preview | smoke пройден (connect → login → operation → fail → confirm switch → reauth) | `packages/client-sdk/demo` |

### Fixtures E2E (17/17 pass)

- Web Admin: `P10-S02-01` вход/ошибки/passkey-заглушка; `P10-S02-02` профили, Pending → Applied, Conflict/Revoked, критические подтверждения, аудит; `P10-S02-03` каталог пользователей; `P10-S02-04` membership/trust, stale-trust 403; `P10-S02-05` заявки/роли/узлы/каскады/биллинг; `P10-S02-06` мониторинг E07-S05 и Collector down; `P10-05/P10-09/P10-16` потеря/подтверждение смены Node, 401 reauth, тот же OperationID; `P10-A11Y`.
- Web ЛК: `P10-S02-LK-01` только свои профили; `P10-S02-LK-02` Owner export/owner-unavailable; `P10-09/P10-10` draft/reload/switch/reauth/OperationID; `P10-LK-A11Y` 375/1280 px.
- TMA: `P10-S04-01` initData и только свои профили; `P10-12/P10-15` Owner export + восстановление стартового URL; `P10-05/P10-09/P10-14` потеря Node, подтверждение смены, повторная Telegram-сессия, сохранение OperationID/черновика; `P10-07/P10-15` recovery-экран при недоступности всех Node; `P10-TMA-A11Y` 390 px.
- Доступность (в каждом сценарии `accessibilityAudit`): один видимый `h1`, доступные имена контролов/полей, отсутствие дублирующихся `id`, отсутствие горизонтальной прокрутки, контраст текста по WCAG (тёмная тема) и переход фокуса по `Tab`; диалоги закрываются `Escape` с возвратом фокуса, начальный фокус подтверждения — на безопасном «Отмена».
- Скриншоты: [web-admin-login.png](evidence/web-admin-login.png), [web-admin-operations.png](evidence/web-admin-operations.png), [web-lk-keys.png](evidence/web-lk-keys.png), [tma-home.png](evidence/tma-home.png), [tma-recovery.png](evidence/tma-recovery.png).

### Реальный API (1 pass, 5 blocked)

- `P10-REAL-01` **pass**: реальный `avari-node` запущен; операторский mTLS `/live` и `/ready` = 204; `/api/v1/operations/session-probe` = 404 (authorized).
- `P10-REAL-02` **blocked**: `GET /api/v1/node` = 404, `GET /api/v1/discovery` = 404.
- `P10-REAL-03` **blocked**: `POST /api/v1/auth/password/login` = 404, `GET /api/v1/session` = 404, `GET /api/v1/profiles` = 405.
- `P10-REAL-04` **blocked**: login = 404, `/api/v1/self/profiles` = 404, Owner challenge = 404.
- `P10-REAL-05` **blocked**: `POST /api/v1/auth/tma` = 404.
- `P10-REAL-06` **blocked**: клиентские сборки не могут завершить реальный путь discovery/auth; фикстуры не являются доказательством.

**Синхронизация с потоком A:** в `work/platform-release` (`34fcce4`, `/Volumes/KingstonM2/Projects/avari-cluster-platform`) уже реализованы парольный/TMA/passkey вход и `POST /api/v1/session/commands` с телом `{grant, command, payload}` и grant v3; SDK выровнен по этому контракту (включая `payload_sha256` по точным JSON-байтам и passkey challenge/login). В общем baseline (`origin/main` `1b1a71c`) этих маршрутов ещё нет; после merge потока A прогон `AVARI_BACKEND_DIR=/Volumes/KingstonM2/Projects/avari-cluster-platform/backend npm run e2e:real` повторит проверку.

## Ворота E08-S07/S08

| Условие | Состояние |
|---|---|
| Клиентские сборки Web Admin, Web ЛК, TMA и SDK готовы и воспроизводимо собираются | **готово** (см. build-info.json) |
| SDK unit-тесты, UI-тесты, lint, типы, production builds | **готово** |
| Fixtures E2E и проверка доступности (клавиатура/контраст/фокус/ширина) | **готово** (17/17) |
| E2E каждого приложения через реальный API от входа до подтверждённой операции | **blocker потока A** |
| Проверка TMA на реальном Telegram-окружении (матрица клиентов, `signature`/fallback) | **blocker потока A/QA** |
| Passkey как дополнительный вход/step-up (серверные маршруты) | **blocker потока A** |
| E08-S07/S08 приёмка | **не принято** до снятия блокеров и повторного `npm run e2e:real` |

Условия снятия блокеров и ожидаемый контракт: [client-contract-freeze.md](../client-contract-freeze.md). После merge PR потока A повторяются `npm run e2e:real`, обновляются `real-api-report.json` и этот пакет; после этого E06-S02/S04/S05 могут быть переведены в принятые, а E08-S07/S08 — использовать пакет как вход.
