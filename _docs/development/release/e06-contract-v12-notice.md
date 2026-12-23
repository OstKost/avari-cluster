# Уведомление: привязка Telegram через deep-link бота и Admin TMA

Статус: **рабочее аддитивное дополнение 23.12.2026**, тег контракта `contracts/e06-v12` не создавался.

## Изменения контракта

- `POST /api/v1/self/telegram/link-token` — session cookie + `X-Avari-CSRF` + доверенный `Origin`. Создаёт одноразовый deep-link токен для текущего аккаунта (TTL 10 минут, в БД только SHA-256 хеш, предыдущие неиспользованные токены аккаунта аннулируются). Ответ `200 {"token":"...","expires_at":"<RFC3339>"}` с `Cache-Control: no-store`; `401 unauthenticated`, `403 forbidden` (Origin/CSRF), `404 account_not_found`, `500 unavailable`. Аудит `telegram_link_token` без значения токена.
- `POST /admin/v1/telegram/link/claim` — operator mTLS (не session). Body `{"token":"...","telegram_user_id":<int64>}` от `avari-bot` после команды `/start link_<token>`: токен всегда потребляется при первом обращении; успех `200 {"telegram_bound":true,"account":{"actor_id","login","name","role"}}` (safe projection без секретов), повтор для уже привязанного того же Telegram ID идемпотентен; `404 link_token_invalid`, `410 link_token_expired`, `403 account_not_active`, `409 telegram_already_bound`/`telegram_already_linked`, `400 invalid_request`. Аудит `telegram_link` (`bot_deep_link` при успехе) без токена и данных Telegram.
- `POST /api/v1/auth/tma` — допускает привязанные аккаунты ролей `user` и `admin` (ранее только `user`). Для `admin` Mini App показывает минимальный экран заявок/trust; серверная авторизация действий остаётся по роли сессии (`request:read`, `request:decide` + свежий trust), непривязанный Telegram ID по-прежнему получает `403 account_not_bound`.

## Клиенты и бот

- SDK: `AuthSession.createTelegramLinkToken` / `AvariClient.createTelegramLinkToken`; fixtures поддерживают новый маршрут и админский TMA-вход (`fixture-admin`).
- Web ЛК: в карточке Telegram кнопка «Привязать через бота» открывает `https://t.me/<bot>?start=link_<token>`, затем «Проверить привязку» перечитывает сессию.
- `avari-bot`: опциональный блок `link` (operator mTLS к Node) обрабатывает `/start link_<token>`, отвечает кнопкой Mini App; ошибки безопасны, токен не логируется. Добавлен `web_lk_url` для кнопки «Личный кабинет».
- TMA: роль `admin` после Telegram initData видит trust, новые заявки, одобрение/отклонение с обязательной причиной и последние решения.

## Совместимость

Изменения аддитивны: существующие auth/session/command-маршруты и ответы сохранены; старые клиенты игнорируют новый маршрут. Изменение допуска роли `admin` в TMA расширяет доступ только для уже привязанного администратора и не меняет проверки прав на административных действиях.
