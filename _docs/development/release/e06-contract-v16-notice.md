# Уведомление: вход через Telegram-бота (deep-link) вместо веб-формы Login Widget

Статус: **рабочее аддитивное дополнение 24.12.2026**, тег контракта `contracts/e06-v16` не создавался (baseline — v15 поверх v14).

## Изменения контракта

- `POST /api/v1/auth/telegram/bot/start` — публичный запуск входа через бота (доверенный `Origin` проверяется при наличии). Создаёт одноразовый запрос входа (TTL 10 минут), хранит в `auth.db` только SHA-256 хеши двух секретов и возвращает `200 {"token","poll_token","expires_at"}` с `Cache-Control: no-store`. `token` передаётся боту в deep-link `t.me/<bot>?start=login_<token>`, `poll_token` остаётся в браузере. Ошибки: `400 invalid_request`, `403 forbidden` (недоверенный Origin), `415 unsupported_media_type`, `500 unavailable`. Аудит `telegram_login_token` без секретов.
- `POST /api/v1/auth/telegram/bot/exchange` — публичный опрос запроса входа с `{"token","poll_token"}`. Пока бот не подтвердил вход — `202 {"status":"pending"}` без cookie. После подтверждения запрос атомарно потребляется и выдаётся Node-локальная сессия `200 {actor_id,role,csrf_token}` + cookie, как у остальных способов входа; роль проверяет приложение. Неверный `poll_token`/неизвестный/использованный `token` дают одинаковый `404 telegram_login_invalid`, истёкший — `410 telegram_login_expired`; `403 account_not_active` при деактивации, `400 invalid_request`, `415`, `500`. Повторный обмен невозможен. Аудит `telegram_bot_login` без секретов.
- `POST /admin/v1/telegram/login/claim` — operator mTLS (не session). Body `{"token":"...","telegram_user_id":<int64>}` от `avari-bot` после нажатия inline-кнопки «Подтвердить вход» в private-чате. Проверяет привязку Telegram user.id к активному аккаунту и переводит запрос в `approved`; успех `200 {"approved":true,"account":{"actor_id","login","name","role"}}`. Ошибки: `404 login_token_invalid`, `410 login_token_expired`, `403 account_not_bound`/`account_not_active`/`forbidden`, `400 invalid_request`. Неуспешное подтверждение потребляет запрос; привязанный Telegram ID валидируется до approve.
- `POST /api/v1/auth/telegram/web` сохранён без изменений для обратной совместимости; веб-экраны входа переведены на bot deep-link. Привязка Telegram в профиле по-прежнему поддерживает Login Widget и `link-token` через бота.

## Клиенты и бот

- SDK: `AuthSession.startTelegramLogin` / `pollTelegramLogin` и `AvariClient.startTelegramLogin` / `pollTelegramLogin`; новые типы `TelegramBotLoginStart`, маппинг `telegram_login_invalid`/`telegram_login_expired` в `classifyHttpError`; fixtures поддерживают запуск/подтверждение/обмен (контроллер `approveTelegramLogin`).
- `@avari/ui-react` `LoginScreen`: вместо Telegram Login Widget (внешняя форма с вводом телефона) кнопка «Войти через Telegram» запускает deep-link `https://t.me/<bot>?start=login_<token>`, опрашивает `exchange` до подтверждения и автоматически завершает вход. Кнопки «Войти через Telegram» и «Войти с passkey» размещены в одной строке (`.login-methods`), состояния/ошибки — под ними.
- `avari-bot`: блок `link` (тот же operator mTLS) теперь обслуживает и `/start login_<token>`: бот показывает inline-кнопки «Подтвердить вход»/«Отмена», подтверждает запрос только по нажатию кнопки, отвечает безопасным текстом и не логирует токен. Без блока `link` отвечает, что вход через бота не настроен.

## Совместимость

Изменения аддитивны: существующие auth-маршруты, ответы и привязка Telegram сохранены. Старые клиенты могут продолжать использовать `/api/v1/auth/telegram/web`; новые клиенты не загружают `telegram.org/js/telegram-widget.js` на экране входа. Новая таблица `auth_telegram_login_tokens` в `auth.db` создаётся идемпотентно; `node_storage_schema` остаётся `10`, старый бинарник игнорирует новую таблицу.
