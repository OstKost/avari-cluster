# Telegram bot deep-link вход и кнопки входа в одной строке — свидетельство проверок (2026-12-24)

Статус: **PASS для unit/контрактных/fixtures/реальных одноузловых проверок**; живой Telegram (реальный бот, deep-link и подтверждение на целевых клиентах) не проверялся (release-time).

## Изменения

- Backend/OpenAPI (аддитивно, без тега `contracts/e06-v16`, `node_storage_schema` остаётся `10`):
  - `POST /api/v1/auth/telegram/bot/start` — одноразовый запрос входа (TTL 10 минут, в `auth.db` только SHA-256 хеши `token` и `poll_token`; `token` для `t.me/<bot>?start=login_<token>`, `poll_token` остаётся в браузере);
  - `POST /api/v1/auth/telegram/bot/exchange` — `202 {"status":"pending"}` до подтверждения, затем атомарное потребление запроса и выдача сессии; `404 telegram_login_invalid`, `410 telegram_login_expired`, `403 account_not_active`;
  - operator mTLS `POST /admin/v1/telegram/login/claim` — подтверждение Telegram user.id ботом (`403 account_not_bound`/`account_not_active`), аудит `telegram_login_token`/`telegram_bot_login` без секретов;
  - таблица `auth_telegram_login_tokens`; `POST /api/v1/auth/telegram/web` сохранён для совместимости.
- `avari-bot`: `/start login_<token>` показывает inline-кнопки «Подтвердить вход»/«Отмена»; claim выполняется только по нажатию в private-чате; токен не печатается в сообщениях и логах; без блока `link` вход через бота не настроен.
- SDK: `AuthSession.startTelegramLogin`/`pollTelegramLogin`, `AvariClient.startTelegramLogin`/`pollTelegramLogin`, тип `TelegramBotLoginStart`, маппинг ошибок `telegram_login_invalid`/`telegram_login_expired`; fixtures поддерживают запуск/подтверждение (`approveTelegramLogin`)/обмен.
- `@avari/ui-react` `LoginScreen`: больше не загружает Telegram Login Widget (внешняя страница с телефоном); кнопка «Войти через Telegram» запускает deep-link, показывает ожидание, опрашивает `exchange` и автоматически завершает вход; кнопки Telegram и passkey размещены в одной строке (`.login-methods`).

## Команды и результаты

- `cd backend && sh scripts/check-boundaries.sh` — **PASS**.
- `cd backend && go test -race ./internal/node/auth/... ./internal/node/transport/httpapi ./internal/telegrambot ./cmd/avari-bot` — **PASS** (включая новые `TestTelegramLoginTokenLifecycle`, `TestTelegramBotLogin`, `TestStartDeepLinkConfirmsBrowserLoginAfterButton`, `TestStartDeepLinkLoginErrorsAreSafe`).
- `cd backend && go build ./cmd/avari-node ./cmd/avari-bot && go vet ...` — **PASS**.
- `npm run verify` — **PASS**: lint 0 errors (10 существующих warning), typecheck PASS, SDK unit 56/56, UI 19/19, production build Admin/Web ЛК/TMA PASS.
- `npm run e2e:fixtures` — **PASS** 31/31, включая проверку, что кнопки «Войти через Telegram» и «Войти с passkey» находятся в одной строке.
- `npm run e2e:real:single` — **PASS** 20/20 на реальном одноузловом `avari-node` (регресс входа/сессии/CSRF, passkey, регистрация, биллинг, MCP, TMA, доступность).

## Пропущенные проверки и ограничения

- Живой Telegram deep-link (`t.me/<bot>?start=login_...`), нажатие inline-кнопки в реальном боте и operator mTLS на стенде требуют тестового бота и публичного HTTPS — release-time QA.
- `e2e:real:multinode` в этой задаче не запускался; полный `go test -race ./...` и `npm run regression:release` дополнительно выполнены при подготовке релиза 2.5.0 — PASS (см. [2.5.0-release-2026-12-24.md](2.5.0-release-2026-12-24.md)).
- Изменение экрана входа не меняет старый `/api/v1/auth/telegram/web` и привязку Telegram в профиле (Login Widget остаётся для совместимости рядом с кнопкой «Привязать через бота»).
