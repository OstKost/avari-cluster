# Уведомление потоку B: контракт `contracts/e06-v6`

[Контракт потока A](e06-contract-freeze.md) · [v5](e06-contract-v5-notice.md) · [Запрос B](e06-contract-v3-request.md) · [Registration fixtures](../../poc-010/fixtures/registration-cases.json)

В `work/platform-release` выпущена ревизия **`contracts/e06-v6`** (тег
`contracts/e06-v6`, коммит фиксируется тегом). Она дополняет
`contracts/e06-v5` и возвращает в scope первого релиза самостоятельную
регистрацию пользователя Web ЛК и одобрение заявки в Web Admin. Остальные
ранее вынесенные admin-мутации остаются post-RC.

## Реализовано в v6

1. **Публичная регистрация `POST /api/v1/auth/register`** (`security: []`):
   body `{"login":"...","password":"...","name":"..."}` (`login` 3–128,
   `password` 12–256, `name` необязательно до 128). Успех/дубликат —
   `202 {"status":"Pending"}` без cookie/сессии. Пароль хранится только как
   Argon2id-хеш; действует политика пароля (12–256 символов, буквы и хотя бы
   один не-буквенный символ, не равен логину), rate limit по логину+IP
   (`429 rate_limited`), Origin/CORS как у auth, аудит без секретов.
   Дубликат валидного логина возвращает тот же generic `202 Pending`
   (защита от перечисления), второй аккаунт не создаётся.
2. **Вход до одобрения запрещён:** `POST /api/v1/auth/password/login`,
   `/auth/tma`, `/auth/passkey/login` для self-registered аккаунта в статусе
   Pending возвращают `403 registration_pending`, для Rejected —
   `403 registration_rejected`; cookie/сессия/grants не выдаются.
3. **`GET /api/v1/requests`** (grant `request:read`) возвращает реальные
   заявки на регистрацию в форме `AccessRequest`: `id`, `subject`, `username`,
   `name`, `kind:"registration"`, `status` `New|Approved|Rejected`,
   `created_at`, `decided_at`, `decided_by`, `reason`, `requested_role:"user"`.
   Пароли/хеши/секреты не возвращаются; операторские аккаунты из
   `Auth.Accounts` в список не попадают.
4. **`POST /api/v1/session/commands` action `request:decide`** (критический:
   grant `request:decide` + свежий trust, иначе `403 stale_trust`):
   `command.owner_id` — `"cluster"` (grant должен разрешать owner `cluster`
   или wildcard `"*"`), `command.profile_id` — `id` заявки из
   `GET /api/v1/requests`, payload `{"decision":"approve"|"reject",
   "reason":"..."}` (`reason` обязательна для reject; `role` можно не
   передавать, при передаче допустим только `"user"`). Ответ `202
   {"operation_id":"...","status":"Applied"}`. Approve переводит аккаунт в
   Active с ролью `user` и автоматически выдаёт baseline grants
   `self:profile:read`, `self:profile:create`, `self:profile:export`,
   `self:limit:read`; Reject переводит в Rejected, вход запрещён. Ошибки:
   `400` invalid, `403`/`stale_trust`, `404 not_found`, `409 conflict`
   (уже принято противоположное решение), `503 registration_unavailable`
   (issuer не настроен). Повтор того же решения идемпотентен.
5. **Конфигурация Node для автоматической выдачи baseline grants:**
   `Auth.Registration: {"AuthorityKeyFile":"/path/to/authority.key","GrantTTL":"720h"}`
   — Ed25519 PKCS#8 authority key (0600), публичная часть должна совпадать с
   `Root`; `GrantTTL` опционален (по умолчанию 30 дней). Для реального
   стенда/VM добавьте этот блок с тестовым authority key; без него
   approve возвращает `503 registration_unavailable` (аккаунт остаётся
   Pending). В `contracts/e06-v6` OpenAPI/Proto: **Proto не менялся**, изменения
   только HTTP/auth/fixtures; OpenAPI обновлён в `backend/api/openapi.yaml`
   (новые пути `/api/v1/auth/register`, схемы `RegistrationRequest`,
   `RegistrationAccepted`, `RegistrationRequestView`,
   `RegistrationDecision`, обновлён `/api/v1/requests` и описание
   `/api/v1/session/commands`). Фикстуры:
   `_docs/development/poc-010/fixtures/registration-cases.json`.
6. **Права и freshness:** `request:read` — обычный read grant; `request:decide`
   — критический (свежий trust checkpoint). Approve добавляет baseline grant
   events в trust registry, поэтому для следующего критического действия
   потребуется новый свежий trust checkpoint. Остальные admin-мутации
   (`membership:write`, `trust:checkpoint`, `grant:issue`, `grant:revoke`,
   `role:assign`, `node:write`, `cascade:write`, `billing:adjust`,
   `limit:write`) по-прежнему `400 unsupported_action`; внутренняя выдача
   baseline grants при approve не является пользовательской `grant:issue`.

## Что нужно потоку B

- Смержить тег `contracts/e06-v6` (контракты не менять).
- Web ЛК: публичная форма регистрации (логин/пароль/имя), экран/сообщение
  ожидания одобрения; обрабатывать `403 registration_pending` и
  `registration_rejected` понятным текстом, не показывая пустой экран.
- Web Admin: вернуть раздел «Заявки» в первый релиз — список
  `GET /api/v1/requests`, approve/reject через `decideRequest` (action
  `request:decide`, owner `cluster`, payload `decision`/`reason`; роль
  всегда `user`, без выбора админских ролей). Для approve нужен grant
  `request:decide` (owner `cluster` или `*`) и свежий trust checkpoint; для
  списка — `request:read`. Убрать `request:decide` из скрытых
  admin-мутаций/`backend-limits`, остальные оставить скрытыми.
- В реальном стенде `avari-node` добавить `Auth.Registration` с тестовым
  authority key; обновить `e2e:real` сценариями
  register→pending login denied→admin list/approve→login→self profile
  create/export, reject/duplicate/weak/rate limit/audit no secret; приложить
  отчёты. TMA остаётся release-time QA (не RC-блокер); POC-006 — post-RC;
  E08-S09/импорт отменён.
