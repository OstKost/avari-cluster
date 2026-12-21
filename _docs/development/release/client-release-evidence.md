# Пакет клиентских свидетельств для E08-S07 / E08-S08

[POC-010 отчёт](../poc-010-report.md) · [Заморозка контрактов](../client-contract-freeze.md) · [Контракт потока A: Ревизия v2](e06-contract-freeze.md#ревизия-v2-после-запроса-потока-b) · [ADR-037](../client-connection-adr.md) · [Артефакты](evidence/)

**Статус на 21.12.2026:** клиентский SDK, Web Admin, Web ЛК и TMA User реализованы; контракт потока A `contracts/e06-v2` (`work/platform-release` `261d624`) смержен в `feat/client-release`. Все обязательные проверки и **реальный E2E против `avari-node` (`10/10 pass`)** пройдены. Остаются явно отмеченные ограничения/блокеры для полной приёмки E08-S07/S08: реальные Telegram-клиенты, реальный passkey-credential, multi-node реальный failover и backend-срезы вне v2 (block/unblock, admin-мутации, Collector proxy).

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
- Реальный API E2E: собранные из `backend/` `avari-node`, `avari-membership`, `avari-auth`; синтетические PKI/trust, `Auth.Accounts` (`admin@lab.invalid`/`web-admin`, `user@lab.invalid`/`user` + `TelegramUserID`), `TrustedOrigins`, `avari-grant-v3` через `cmd/avari-membership issue-session-grant`, подписанный `Discovery` registry, локальный fake Unix runtime для RuntimePort и same-origin HTTPS trusted-origin proxy для браузеров; cookie `__Host-avari_session` + `X-Avari-CSRF`.
- Секреты: только синтетические данные; реальные профили, credentials, Bot Token, полные реальные initData и инфраструктурные адреса не использовались.

## Результаты проверок

| Проверка | Команда | Результат | Лог/отчёт |
|---|---|---|---|
| Линтер | `npm run lint` | pass (0 errors, 7 предупреждений fast-refresh/exhaustive-deps) | [check-lint.log](evidence/check-lint.log) |
| Типы | `npm run typecheck` | pass | [check-typecheck.log](evidence/check-typecheck.log) |
| Unit SDK | `npm run test:sdk` | pass 24/24 | [check-test.log](evidence/check-test.log), `packages/client-sdk/tests/*` |
| Unit UI | `npm run test:ui` | pass 5/5 | `check-test.log` |
| Production builds | `npm run build:apps` | pass | [check-build.log](evidence/check-build.log), `build-info.json` |
| Fixtures E2E + A11Y | `npm run e2e:fixtures` | pass 17/17 | [fixtures-summary.log](evidence/fixtures-summary.log), [fixtures-report.json](evidence/fixtures-report.json) |
| Реальный API E2E | `npm run e2e:real` | **pass 10/10** | [real-api-summary.log](evidence/real-api-summary.log), [real-api-report.json](evidence/real-api-report.json), [real-node.log](evidence/real-node.log) |

### Fixtures E2E (17/17 pass)

- Web Admin: `P10-S02-01` вход/ошибки/passkey-заглушка; `P10-S02-02` профили, Pending → Applied, Conflict/Revoked, критические подтверждения, аудит; `P10-S02-03` каталог пользователей; `P10-S02-04` membership/trust, stale-trust 403; `P10-S02-05` заявки/роли/узлы/каскады/биллинг; `P10-S02-06` мониторинг E07-S05 и Collector down; `P10-05/P10-09/P10-16` потеря/подтверждение смены Node, 401 reauth, тот же OperationID; `P10-A11Y`.
- Web ЛК: `P10-S02-LK-01` только свои профили; `P10-S02-LK-02` Owner export/owner-unavailable; `P10-09/P10-10` draft/reload/switch/reauth/OperationID; `P10-LK-A11Y` 375/1280 px.
- TMA: `P10-S04-01` initData и только свои профили; `P10-12/P10-15` Owner export + восстановление стартового URL; `P10-05/P10-09/P10-14` потеря Node, подтверждение смены, повторная Telegram-сессия, сохранение OperationID/черновика; `P10-07/P10-15` recovery-экран; `P10-TMA-A11Y` 390 px.
- Доступность (`accessibilityAudit`): один видимый `h1`, доступные имена контролов/полей, отсутствие дублирующихся `id`, отсутствие горизонтальной прокрутки, контраст текста по WCAG, переход фокуса по `Tab`; диалоги закрываются `Escape` с возвратом фокуса; начальный фокус подтверждения — на безопасной «Отмене».

### Реальный API E2E (10/10 pass, `avari-node` @ `contracts/e06-v2`)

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
| `P10-A11Y-REAL-TMA` | доступность/консоль/ширина TMA на реальном API | **pass** |

Скриншоты реальных прогонов: [real-web-admin.png](evidence/real-web-admin.png), [real-web-admin-users.png](evidence/real-web-admin-users.png), [real-web-lk.png](evidence/real-web-lk.png), [real-tma.png](evidence/real-tma.png).

## Ворота E08-S07/S08 и оставшиеся ограничения

| Условие | Состояние |
|---|---|
| Клиентские сборки Web Admin, Web ЛК, TMA и SDK готовы и воспроизводимо собираются | **готово** |
| SDK unit-тесты, UI-тесты, lint, типы, production builds | **готово** |
| Fixtures E2E и проверка доступности (клавиатура/контраст/фокус/ширина) | **готово** (17/17) |
| E2E Web Admin/Web ЛК/TMA через реальный API от входа до подтверждённой операции | **готово** (10/10, `contracts/e06-v2`) |
| Pending → Applied, Conflict, 403, каталог, Owner export по session, аудит | **готово** на реальном API |
| Проверка TMA на реальных Telegram-клиентах (iOS/Android/Desktop/WebView, матрица `signature`/fallback, тестовый бот) | **не выполнено** — нужен реальный Telegram-стенд/бот (QA + поток A); проверена только серверная Ed25519-проверка на синтетическом тестовом ключе |
| Реальный WebAuthn passkey login/step-up (дополнительный способ) | **не выполнено E2E** — серверные маршруты v2 реализованы, клиент вызывает challenge/login; нужен реальный/виртуальный authenticator и зарегистрированный passkey |
| Реальный multi-node API failover (два `avari-node`, подтверждение смены, 401 reauth с сохранением OperationID) | **fixtures + unit**; реальный стенд с двумя Node не запускался (P10-05/P10-06) |
| Backend-срезы вне `contracts/e06-v2`: `block`/`unblock` профиля (`400 unsupported_action`), session-мутации membership/trust/grants/roles/nodes/cascades/requests/billing, реальный Collector proxy для `monitoring/overview` | **blocker потока A** для соответствующих UI-кнопок/разделов; чтения возвращают пустую/неполную сводку |
| E08-S07/S08 приёмка | **клиентский пакет готов как вход**; итоговый go/no-go зависит от перечисленных ограничений и других потоков E01–E08 |

## Точные наблюдения по контракту v2 (поток A)

- `GET /api/v1/session` не возвращает `csrf_token` (ожидаемо: CSRF выдаётся при входе и хранится клиентом в sessionStorage); SDK не перезаписывает CSRF при refresh.
- `POST /api/v1/session/commands` принимает `payload` с точным набором полей (`create`: `protocol,name,route,owner_id,user_id,profile_id,server_id`) и сверяет `payload_sha256` по точным JSON-байтам — SDK выровнен и проверен реальным прогоном.
- `GET /api/v1/session` без аутентификации на уровне транспорта возвращает `403` (wrapper), с operator mTLS но без cookie — `401` (`AuthError`); клиент после смены Node различает 401 (повторный вход) и 403 (отказ).
- `GET /api/v1/profiles` для роли `user` = `403`; self-маршруты отдают только `user_id == actor_id`.
- Owner export по session работает без дополнительного grant v3 (проверяются сессия, роль/владение и challenge/`no-store`).

Детали контракта: [e06-contract-freeze.md](e06-contract-freeze.md) (владелец — поток A) и [client-contract-freeze.md](../client-contract-freeze.md).
