# Уведомление: аддитивное дополнение контракта — привязка Telegram и тарифные роли

Статус: **рабочее дополнение 23.12.2026**, тег контракта `contracts/e06-v9` не создавался. Документ фиксирует изменения `backend/api/openapi.yaml` и backend, достаточные для привязки Telegram-аккаунта в настройках Web ЛК и модального окна после входа, а также возврат исходного списка тарифных ролей в матрицу `/roles` и лимиты.

## Изменения контракта

- `POST /api/v1/self/telegram/link` — session cookie + `X-Avari-CSRF` + доверенный `Origin`; body `{"data": {...}}` — callback-поля Telegram Login Widget (`id`, `auth_date`, `hash`, профиль, до 16 строковых полей). Подпись и срок проверяются существующим fallback `cmd/avari-auth` (HMAC Bot Token, без хранения токена на Node). Успех `200 {"telegram_bound": true}`; `400 invalid_request`; `401 invalid_telegram_data` (истёк `auth_date`) / `unauthenticated` (нет сессии); `403 invalid_telegram_data`, `telegram_login_unavailable`, `forbidden` (Origin/CSRF); `409 telegram_already_bound` (у аккаунта уже другой Telegram ID), `telegram_already_linked` (Telegram ID занят другим аккаунтом); повтор того же Telegram ID к тому же аккаунту идемпотентен (`200`). Аудит `telegram_link` содержит только actor/outcome/detail без данных виджета и секретов.
- `GET /api/v1/session` — аддитивное поле `telegram_bound: boolean` (привязан ли Telegram к текущей учётной записи).
- `GET /api/v1/roles` — список `roles[]` расширен исходными тарифными ролями `standard` (Стандарт, `keys: 6`), `premium` (Премиум, `keys: 20`), `exclusive` (Эксклюзив, назначенные серверы) и `test` (Тест, `keys: 1`, 1 профиль на 7 дней); у всех `kind: "tariff"`, `assignable: false`, серверы общие/эксклюзивные по метаданным узлов. Роли доступа `admin`/`user` сохраняются с `kind: "access"` и прежними правилами `role:assign` (`user ↔ admin`).
- `limit:write` — допустимыми субъектами-ролями лимитов наряду с `admin`/`user`/`operator` стали исходные тарифные роли `standard`/`premium`/`exclusive`/`test` (валидация backend и подсказки Admin). Лимиты по-прежнему применяются при создании профиля; персональный лимит сужает ролевой.

## Клиенты

- SDK: `AuthSession.linkTelegramAccount(data)` / `AvariClient.linkTelegramAccount(data)`, `SessionInfoResponse.telegram_bound`, `SessionState.telegram_bound`; ошибки `409` классифицируются как `conflict` с кодами `telegram_already_bound`/`telegram_already_linked`; fixtures поддерживают endpoint и синтетическое состояние привязки.
- Web ЛК: в «Профиле» карточка Telegram со статусом и Login Widget для привязки; после входа при `telegram_bound=false` — модальное окно с преимуществами (быстрый вход через Telegram, уведомления о серверах, TMA для минимального управления ключами) и действиями «Перейти в настройки»/«Позже».
- Admin: в «Ролях» матрица показывает тип роли (Доступ/Тариф), лимиты и серверы для исходных тарифных ролей (включая `admin`); назначение аккаунтам по-прежнему ограничено `user ↔ admin`. В «Лимитах» поле субъекта подсказывает `standard`/`premium`/`exclusive`/`test`/`admin` и роли доступа. SDK/fixtures: `RoleDefinition.kind`, исходный набор ролей и серверов восстановлен в fixtures.

## Совместимость

Изменения аддитивны: существующие auth/session/command-маршруты, grant actions, статусы и ответы сохранены; старые клиенты игнорируют новое поле `telegram_bound`, а новый маршрут не меняет существующие. Реальный Telegram Login Widget и домен бота остаются release-time проверкой; синтетические подписи и fixtures проверяют контракт и UI.
