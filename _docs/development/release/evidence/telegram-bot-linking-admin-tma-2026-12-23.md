# Telegram bot deep-link, Admin TMA — свидетельство проверок (2026-12-23)

Статус: **PASS для unit/контрактных/fixtures и сборочных проверок**; живой Telegram (реальный бот, deep-link и вход на целевых клиентах) не проверялся (release-time).

## Изменения

- Backend: таблица `auth_telegram_link_tokens` (SHA-256 хеш, TTL 10 минут, один активный токен на аккаунт), `POST /api/v1/self/telegram/link-token`, operator mTLS `POST /admin/v1/telegram/link/claim` (идемпотентность, конфликты, аудит без токена), OpenAPI, TMA-вход для роли `admin`, тесты.
- SDK/fixtures: `createTelegramLinkToken`, fixtures нового маршрута и админского TMA-входа, unit-тест.
- Web ЛК: кнопка «Привязать через бота» (deep-link) + «Проверить привязку» в карточке Telegram.
- `avari-bot`: блок `link` (operator mTLS), `/start link_<token>`, `web_lk_url`, безопасные ответы/логи, unit-тесты; примеры конфигов и README.
- TMA: минимальный экран администратора (trust, новые заявки, approve/reject с причиной, последние решения); README.

## Команды и результаты

- `cd backend && go test ./internal/node/auth/... ./internal/node/transport/httpapi ./internal/telegrambot ./cmd/avari-bot -count=1` — **PASS**.
- `cd backend && sh scripts/check-boundaries.sh` — **PASS**.
- `npm run typecheck` — **PASS**.
- `npm run test:sdk` — **PASS** 40/40.
- `npm run lint` — **PASS** 0 errors (11 существующих warning).
- `npm run build:apps` — **PASS** (Admin, Web ЛК, TMA).
- `npm run e2e:fixtures` — **PASS** 23/23, включая новый `P10-TMA-ADMIN` (минимальный экран администратора: trust и заявки).

## Пропущенные проверки и ограничения

- `e2e:web`, `e2e:real:*`, полный `go test -race ./...` в этой задаче не запускались.
- Живой Telegram deep-link (`t.me/<bot>?start=link_...`) и реальный вход Admin TMA требуют тестового бота, публичного HTTPS и operator mTLS на стенде; выполняются на этапе release-time QA.
- Admin TMA намеренно минимален: нет управления ролями, grants, billing, узлами и каскадами.
