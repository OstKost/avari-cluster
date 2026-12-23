# Уведомление потоку B: контракт `contracts/e06-v6`

> **Обновление v10 (23.12.2026):** одобрение регистрации переведено на
> роль-based права `user`; `Auth.Registration` (`AuthorityKeyFile`/`GrantTTL`) и
> baseline grants больше не требуются (блок игнорируется). См.
> [v10 notice](e06-contract-v10-notice.md).
>
> **Обновление v13 (23.12.2026):** политика пароля упрощена до 6–256 символов
> (минимум одна буква и одна цифра), добавлен сброс пароля с одобрением
> администратора. См. [v13 notice](e06-contract-v13-notice.md).

[Контракт потока A](e06-contract-freeze.md) · [v5](e06-contract-v5-notice.md) · [Запрос B](e06-contract-v3-request.md) · [Registration fixtures](../../poc-010/fixtures/registration-cases.json) · [Role fixtures](../../poc-010/fixtures/role-assign-cases.json)

В `work/platform-release` выпущена ревизия **`contracts/e06-v6`** (тег
`contracts/e06-v6`, коммит фиксируется тегом). Она дополняет
`contracts/e06-v5` и возвращает в scope первого релиза самостоятельную
регистрацию пользователя Web ЛК, одобрение заявки в Admin и **назначение
ролей существующим аккаунтам (`role:assign`)**. **Координация 22.12.2026:**
остальные admin-мутации не post-RC, а в scope первого релиза отдельными
потоками: billing/оплата в ЛК + минимальный billing review — поток Billing
(`contracts/e06-v7`); `membership:write`, `trust:checkpoint`,
`grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write` — поток
Admin (`feat/admin-mutations`, `contracts/e06-v8`). В v6 backend эти действия
пока возвращают `400 unsupported_action` до v8; теги v7/v8 нами не заняты;
заглушка `/api/v1/billing` совместима.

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
6. **Назначение ролей `role:assign` (критический grant + свежий trust):**
   `POST /api/v1/session/commands`, `command.action="role:assign"`,
   `command.profile_id=<actor_id целевого аккаунта>`, `command.owner_id="cluster"`
   (grant owner `cluster` или wildcard), `command.expected_version` (или
   дублирующий `payload.expected_version`) — текущая версия роли аккаунта из
   `GET /api/v1/roles` (`accounts[].version`). Payload — `RoleAssignment`:
   `{"role":"user"|"admin"}`; неизвестная роль и
   отклоняется `400 invalid_role`. Успех — `202 {"operation_id":"...",
   "status":"Applied","role":"...","version":N}`. Approve/смена роли меняет
   `auth_accounts.role`, увеличивает `role_version`, отзывает действующие
   сессии целевого аккаунта и пишет аудит `role_assign` без секретов.
   Optimistic concurrency: несовпадение версии → `409 conflict`; повтор с
   актуальной версией идемпотентен при той же роли. Запреты: смена
   собственной роли → `403 self_role_change_forbidden`; снятие последнего
   активного `admin` → `409 last_admin`; неактивный/несуществующий
   аккаунт → `409 account_not_active`/`404 not_found`. **Без эскалации:**
   старые grants другого role не возвращаются в `/session`/`/grants` и не
   проходят role-aware проверки read/export; новые admin grants при
   назначении роли автоматически не выдаются. `GET /api/v1/roles` дополнен
   `accounts` (`actor_id`, `login`, `name`, `role`, `status`, `version`,
   `self_registered`) и `roles[].assignable` (`user` и `admin` = true).
   Внутренняя выдача baseline grants при approve не открывает общий
   `grant:issue`.
7. **Права и freshness:** `request:read`/`user:read` — обычные read grants;
   `request:decide`/`role:assign` — критические (свежий trust checkpoint). Approve добавляет baseline grant
   events в trust registry, поэтому для следующего критического действия
   потребуется новый свежий trust checkpoint. Остальные admin-мутации
   (`membership:write`, `trust:checkpoint`, `grant:issue`, `grant:revoke`,
   `node:write`, `cascade:write`, `billing:adjust`, `limit:write`)
   по-прежнему `400 unsupported_action` **в v6**; это не post-RC — они в
   scope первого релиза отдельными потоками: v7 Billing (billing/оплата в
   ЛК + минимальный billing review) и v8 Admin (`feat/admin-mutations`:
   `membership:write`, `trust:checkpoint`, `grant:issue/revoke`, `node:write`,
   `cascade:write`, `limit:write`). Внутренняя выдача baseline grants при
   approve не является пользовательской `grant:issue`. Billing-домен/маршруты
   не добавлены; `/api/v1/billing` совместим, тег `contracts/e06-v7` — за
   потоком Billing, `contracts/e06-v8` — за потоком Admin.

## Что нужно потоку B

- Смержить тег `contracts/e06-v6` (контракты не менять).
- Web ЛК: публичная форма регистрации (логин/пароль/имя), экран/сообщение
  ожидания одобрения; обрабатывать `403 registration_pending` и
  `registration_rejected` понятным текстом, не показывая пустой экран.
- Admin: вернуть раздел «Заявки» в первый релиз — список
  `GET /api/v1/requests`, approve/reject через `decideRequest` (action
  `request:decide`, owner `cluster`, payload `decision`/`reason`; роль
  всегда `user`, без выбора админских ролей). Для approve нужен grant
  `request:decide` (owner `cluster` или `*`) и свежий trust checkpoint; для
  списка — `request:read`. Вернуть назначение ролей в разделе «Роли»:
  список аккаунтов из `GET /api/v1/roles` (`accounts[]` с `version`),
  действие `role:assign` (owner `cluster`, `command.profile_id=actor_id`,
  `command.expected_version=account.version`, payload `{role}`; только
  `user`↔`admin`, другие роли не предлагать), критический grant +
  свежий trust, обработка `self_role_change_forbidden`, `last_admin`,
  `conflict` и принудительный повторный вход после смены роли. Убрать
  `request:decide` и `role:assign` из скрытых admin-мутаций/`backend-limits`.
  Остальные разделы пока остаются скрытыми/помеченными в v6; они в scope
  первого релиза и будут включены после v7 Billing (billing/оплата в ЛК +
  минимальный billing review) и v8 Admin (`membership:write`,
  `trust:checkpoint`, `grant:issue/revoke`, `node:write`, `cascade:write`,
  `limit:write`). Billing UI/маршруты не добавлять в v6 — отдельный поток
  Billing выпустит `contracts/e06-v7`; Admin — `contracts/e06-v8`.
- В реальном стенде `avari-node` добавить `Auth.Registration` с тестовым
  authority key; обновить `e2e:real` сценариями
  register→pending login denied→admin list/approve→login→self profile
  create/export, reject/duplicate/weak/rate limit/audit no secret, а также
  role:assign (promote user→admin / demote admin→user, stale version,
  self/last-admin guards, revoke session, no old-role grant use); приложить
  отчёты. TMA остаётся release-time QA (не RC-блокер); POC-006 — post-RC;
  E08-S09/импорт отменён.
