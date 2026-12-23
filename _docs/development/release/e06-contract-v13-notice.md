# Уведомление: сброс пароля с одобрением администратора и упрощённая политика пароля

Статус: **рабочее аддитивное дополнение 23.12.2026**, тег контракта `contracts/e06-v13` не создавался.

## Изменения контракта

- **Политика пароля:** для регистрации и сброса пароля требуется 6–256 символов, минимум одна буква и одна цифра (`unicode.IsLetter` / `unicode.IsDigit`). Требование не-буквенного символа, запрет пробелов по краям и проверка совпадения с логином сняты; сообщение `400 weak_password` обновлено. Существующие пароли не перепроверяются и продолжают работать.
- `POST /api/v1/auth/password/reset` — публичная заявка на сброс пароля (`security: []`, Origin/CORS как у auth). Body `{"login":"...","password":"..."}`; `login` проходит ту же проверку, что регистрация, новый пароль проверяется политикой. Для активного аккаунта в `auth.db` сохраняется только Argon2id-хеш нового пароля в pending-заявке `auth_password_resets`; повторная pending-заявка того же аккаунта заменяет предложенный хеш и переиспользует `id`. Успех и любой валидный запрос для неизвестного/неактивного логина возвращают единый generic `202 {"status":"Pending"}` без cookie/сессии (анти-перечисление). Ошибки: `400 invalid_request`, `400 weak_password`, `403 forbidden` (Origin), `415 unsupported_media_type`, `429 rate_limited` (rate limit по логину+IP), `500 unavailable`. Аудит `password_reset_request` без пароля/хеша.
- `GET /api/v1/requests` (`request:read`) возвращает и заявки регистрации (`kind:"registration"`), и заявки сброса пароля (`kind:"password_reset"`), newest first. Для сброса: `id` вида `reset-...`, `subject`, `username`, `name`, `status` `New|Approved|Rejected`, `created_at`, `decided_at`, `decided_by`, `reason`; `requested_role` не передаётся. Пароли/хеши/секреты не возвращаются. Схема `RegistrationRequestView` допускает `kind: registration|password_reset`, `requested_role` стал необязательным.
- `request:decide` (`POST /api/v1/session/commands`, критическое действие со свежим trust checkpoint) принимает `command.profile_id` любой заявки из `GET /api/v1/requests`. Для заявки сброса payload `{"decision":"approve"|"reject","reason":"..."}`: `role` запрещена (кроме пустой), при `reject` причина обязательна. Approve атомарно заменяет `password_hash` аккаунта на предложенный и отзывает все сессии целевого аккаунта; reject сохраняет текущий пароль. В обоих терминальных решениях предложенный хеш очищается; аудит `password_reset_decided` без секретов. Повтор того же решения идемпотентен, противоположное решение — `409 conflict`, отсутствующая заявка — `404 not_found`, неактивный аккаунт — `409 conflict`, ошибки payload — `400 invalid_request`.

## Клиенты и хранилище

- SDK: `AuthSession.requestPasswordReset(login, password)` / `AvariClient.requestPasswordReset`; `AvariApi.decideRequest` различает регистрацию и сброс в заголовке операции и запрещает `role` для сброса; `classifyHttpError` обновляет текст `weak_password`; fixtures поддерживают новый маршрут, хранят только детерминированный digest нового пароля до одобрения и отзывают сессии при approve.
- Web ЛК и Admin (общий `LoginScreen`): кнопка «Забыли пароль?», форма логина и нового пароля, экран ожидания одобрения; валидация политики 6–256 + буква + цифра.
- Admin «Заявки»: отображает `kind:"password_reset"`, подтверждение approve/reject с текстами о сохранении старого пароля/отзыве сессий и обязательной причиной отклонения; история решений содержит тип заявки.
- TMA Admin: минимальный экран заявок показывает тип «Сброс пароля» и использует тот же `request:decide`.
- `auth.db`: аддитивная таблица `auth_password_resets` с уникальным pending-индексом по `actor_id`; миграция существующих баз выполняется `CREATE TABLE/INDEX IF NOT EXISTS` без изменения `auth_accounts`.

## Совместимость

Изменения аддитивны: существующие auth/session/command-маршруты, grants/role policy и ответы сохранены; старые клиенты игнорируют новый маршрут и `kind:"password_reset"`, а упрощённая политика пароля только расширяет допустимые новые пароли. `node_storage_schema` (`node.db`) не меняется: новая таблица относится к отдельной `auth.db`.
