# Редактирование собственного имени в профиле — свидетельство проверок (2026-12-23)

Статус: **PASS для контрактных/unit/fixtures/реальных синтетических проверок**. Окружение: macOS, локальные изолированные процессы и синтетические данные; реальные адреса, профили и секреты не использовались.

## Изменения

- Backend: `PATCH /api/v1/self/account` (session cookie + trusted `Origin` + `X-Avari-CSRF`, строгое тело `{name}`, trim, до 128 байт, без управляющих символов, пустая строка очищает имя, ответ `{actor_id,name}`, идемпотентный повтор, аудит `account_rename` без значения имени); `accounts.Store.UpdateDisplayName`; `GET /api/v1/session` дополнен полем `name`; OpenAPI и `M03-accounts.md` обновлены; уведомление [`e06-contract-v11-notice.md`](../e06-contract-v11-notice.md) (тег не создавался).
- SDK: `AuthSession.updateAccountName` / `AvariClient.updateAccountName`, `SessionState.name` / `SessionInfoResponse.name`, `SelfAccountResponse`; клиентская валидация длины/управляющих символов, fixture-endpoint `PATCH /api/v1/self/account` и `name` в fixture-сессии.
- Web ЛК: форма «Отображаемое имя» в «Профиле», сохранение, сообщение/ошибка, имя в боковом профиле и карточке учётной записи с fallback на `actor_id`.
- TMA: поле и сохранение имени в шторке «Профиль и настройки», fallback на `actor_id`.
- Тесты: backend `TestUpdateDisplayName`, `TestUpdateSelfAccountName`, `TestAuthOpenAPIContract` (request/response validation нового маршрута и `/session`); SDK unit на валидацию, trim, сохранение в сессии, logout/login и fixture state; fixtures E2E `P10-LK-NAME`; TMA fixtures-проверка имени в шторке; real E2E `P10-REAL-05` проверяет UI-сохранение и `GET /api/v1/session.name`.

## Команды и результаты

- `cd backend && sh scripts/check-boundaries.sh` — **PASS**.
- `cd backend && go vet ./...` — **PASS**.
- `cd backend && go test -race ./internal/node/auth/... ./internal/node/transport/httpapi -count=1` — **PASS** (`accounts`, `passkey`, `session`, `tma`, `transport/httpapi`).
- `npm run lint` — **PASS** (0 ошибок, 11 существующих warning).
- `npm run typecheck` — **PASS**.
- `npm run test` — **PASS** (SDK 40/40, UI 8/8).
- `npm run build:apps` — **PASS** (Web Admin, Web ЛК, TMA).
- `npm run e2e:fixtures` — `P10-LK-NAME` **PASS** (trim, сохранение, имя в профиле, reload-персистентность, fixture state); TMA-проверка имени в «Профиль и настройки» **PASS**. В том же прогоне 2 несвязанных падения: `P10-S02-06` и `P10-S02-LK-01` ожидают `/Установлено на сервере/`, а `innerText` возвращает `УСТАНОВЛЕНО НА СЕРВЕРЕ` после CSS `text-transform: uppercase` в параллельно изменённых стилях; к изменению имени не относятся.
- `npm run e2e:real:single` — **PASS 18/19**, включая `P10-REAL-05` (UI-редактирование имени и `session.name = "Real LK User"`); несвязанное падение `P10-REAL-13` (timeout `.ad-shell` при входе admin в сценарии регистрации/биллинга).
- `node --check tests/e2e/run-fixtures.mjs tests/e2e/run-real.mjs` — **PASS**.

## Пропущенные проверки и ограничения

- `cd backend && sh scripts/check-compatibility.sh "$BASE_API"` и `sh scripts/check-proto.sh` не запускались: в окружении нет `oasdiff`, `buf`, `protoc` (команды завершились `command not found`). Изменение аддитивно: новый PATCH-маршрут, новый response-объект и необязательное поле `name` в существующем ответе `/session`.
- `npm run e2e:web:keys`, `npm run e2e:real:multinode`, полный `go test -race ./...` не запускались.
