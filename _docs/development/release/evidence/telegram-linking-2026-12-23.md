# Telegram-привязка в Web ЛК — свидетельство проверок (2026-12-23)

Статус: **PASS для контрактных/unit/fixtures/реальных синтетических проверок**; живой Telegram Login Widget с реальным ботом и `/setdomain` не проверялся (release-time). Окружение: macOS, локальные изолированные процессы и синтетические данные; реальные адреса, профили и секреты не использовались.

## Изменения

- Backend: `POST /api/v1/self/telegram/link` (session cookie + trusted `Origin` + `X-Avari-CSRF`, проверка `data` Telegram Login Widget через существующий fallback `cmd/avari-auth`, привязка к текущему аккаунту, `409 telegram_already_bound` / `telegram_already_linked`, идемпотентный повтор, аудит `telegram_link` без данных виджета); `GET /api/v1/session` дополнен `telegram_bound`; OpenAPI и `M03-accounts.md` обновлены; уведомление [`e06-contract-v9-notice.md`](../e06-contract-v9-notice.md) (тег не создавался).
- SDK: `AuthSession.linkTelegramAccount` / `AvariClient.linkTelegramAccount`, `SessionState.telegram_bound`, ответы/ошибки новых кодов, fixture-endpoint и синтетическое состояние привязки.
- Web ЛК: карточка Telegram в «Профиле» (статус, Login Widget при настроенном `telegramBotUsername`, явные сообщения для fixtures/ненастроенного сервера), модальное окно после входа при `telegram_bound=false` с преимуществами (быстрый вход через Telegram, уведомления о серверах, TMA для минимального управления ключами) и действиями «Перейти в настройки»/«Позже».
- Тесты: backend `TestLinkTelegramSelf`, SDK unit на привязку/конфликт/статус, fixture E2E `P10-LK-TELEGRAM`, реальный E2E проверяет `telegram_bound` в сессии и закрытие модального окна для нового unbound пользователя.

## Команды и результаты

- `cd backend && go test -race ./internal/node/auth/... ./internal/node/transport/httpapi -count=1` — **PASS** (`accounts`, `passkey`, `session`, `tma`, `transport/httpapi`).
- `cd backend && sh scripts/check-boundaries.sh` — **PASS** (без вывода).
- `npm run lint` — **PASS** с 0 ошибок (11 существующих warning в `apps/`/`ui-react`).
- `npm run typecheck` — **PASS**.
- `npm run test:sdk` — **PASS** 39/39.
- `npm run test:ui` — **PASS** 8/8.
- `npm run build:apps` — **PASS** (Web Admin, Web ЛК, TMA).
- `npm run e2e:fixtures` — **PASS** 22/22, включая `P10-LK-TELEGRAM` (модальное окно, переход в настройки, статус «Не привязан»/fixtures, отсутствие окна и статус «Привязан» для bound-аккаунта).
- `npm run e2e:real:single` — **PASS** 19/19 на локальном синтетическом `avari-node`; `P10-REAL-05` проверяет `session.telegram_bound=true`, `P10-REAL-14` — появление и закрытие модального окна для одобренного unbound пользователя.
- `node --check tests/e2e/run-fixtures.mjs tests/e2e/run-real.mjs` (отдельно) — **PASS**.

## Пропущенные проверки и ограничения

- `npm run e2e:real:multinode`, `npm run e2e:web`, полный `go test -race ./...` в этой задаче не запускались.
- Живой вход/привязка через реальный Telegram Login Widget и `cmd/avari-auth` требуют реального бота, домена `/setdomain` и выполняются на этапе release-time QA; синтетические подписи HMAC/Ed25519 в backend-тестах проверяют контракт, но не заменяют живую проверку.
- В real E2E сервер не сконфигурирован с ботом, поэтому UI-привязка через виджет проверена только в fixture/unit-контуре; реальный `P10-REAL-14` покрывает модальное окно и `telegram_bound`.
