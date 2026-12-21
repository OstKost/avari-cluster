# Уведомление потоку B: контракт `contracts/e06-v7` (биллинг первого релиза)

Статус: **выпущен поверх `contracts/e06-v6`** (`6d1d0f2`, ветка
`work/platform-release`; включает регистрацию/одобрение и `role:assign`) в
ветке `feat/billing`; тег `contracts/e06-v7` = `0cd8d05`
(`git show contracts/e06-v7`). Финальный коммит ветки после тега добавляет
только обновлённые evidence-логи/артефакты.
База — `origin/main` `460b205` (E05) + `contracts/e06-v5` + v6
(регистрация/одобрение) + billing-слой v7. v6-контракт не изменён:
регистрация/одобрение и их поля/коды сохранены; v7 только добавляет
billing-маршруты/действия и расширяет baseline grants одобренного
пользователя billing-действиями (аддитивно).

Связанные документы:
[billing ownership ADR](billing-ownership-adr.md) ·
[billing evidence](billing-release-evidence.md) ·
[v5 notice](e06-contract-v5-notice.md) ·
[admin scope](admin-scope-first-release.md).

Решением владельца от 22.12.2026 биллинг/оплата выведены из post-RC и
реализуются в первом релизе отдельным слоем Node. Остальные admin-мутации
(`membership:write`, `trust:checkpoint`, `grant:issue`, `grant:revoke`,
`node:write`, `cascade:write`, `limit:write`) выделены отдельному потоку
`Admin` и будут реализованы в `contracts/e06-v8` поверх v7; в v7 они
по-прежнему возвращают `400 unsupported_action`. `request:decide` и
`role:assign` уже реализованы в v6 и в billing-срез v7 не смешиваются.

## Что добавлено в v7

### 1. Grant actions

К существующим `billing:read`, `billing:adjust`, `self:balance:read`
добавлены:

| Действие | Роль/критичность | Назначение |
|---|---|---|
| `billing:review` | web-admin/desktop-admin, **критическое** (fresh trust) | подтвердить/отклонить заявку на оплату |
| `billing:configure` | web-admin/desktop-admin, **критическое** (fresh trust) | настроить реквизиты, рекомендуемую сумму/период |
| `billing:adjust` | web-admin/desktop-admin, **критическое** (fresh trust) | ручная запись подтверждённого платежа |
| `self:billing:pay` | только `user`, не критическое | отправить подтверждение оплаты (pending) |
| `self:billing:snooze` | только `user`, не критическое | отложить напоминание о взносе |

`billing:read` — чтение admin-сводки, аудита и любой карточки платежа;
`self:balance:read` — чтение собственного статуса/истории и только своего
платежа. `validGrantActions`/`validGrantV3` (`internal/node/trust/grantv3.go`),
`validActions`/`IsCritical` (`internal/node/auth/session/command.go`) и
OpenAPI enums обновлены. Критические действия проходят штатную проверку
`freshness.CheckCritical` и без свежего trust дают `403` с кодом
`stale_trust` без изменения состояния.

**Связка с v6:** `trust.RegistrationBaselineActions` (v6 approve) дополнены
аддитивно `self:balance:read`, `self:billing:pay`, `self:billing:snooze`, чтобы
одобренный self-registered пользователь сразу мог войти и работать с
биллингом (register→approve→login→billing). Остальные baseline grants v6
(`self:profile:read/create/export`, `self:limit:read`) не менялись; approve
по-прежнему требует свежий trust, а новые grant events делают прежний
checkpoint неактуальным (нужен новый checkpoint для следующего критического
действия — как и в v6).

### 2. HTTP endpoints

Все ответы `Content-Type: application/json`, `Cache-Control: no-store`.
Ошибки — в существующем формате `{"error":{"code":"...","message":"..."}}`.
Деньги — **только целые копейки** (`integer`, int64): `amount_kopecks`,
`recommended_amount_kopecks`, `collected_kopecks`; float/строки/отрицательные/
нулевые/переполнение отклоняются `400 invalid_request`.

#### `GET /api/v1/self/billing`

Роль `user`, grant `self:balance:read`; только actor из сессии (чужой
`actor_id` не принимается параметром). `200` — `BillingStatus`:

```json
{
  "owner_id": "node-a",
  "actor_id": "user-main",
  "status": "due|paid|pending|snoozed",
  "is_due": true,
  "currency": "RUB",
  "recommended_amount_kopecks": 25000,
  "period_days": 30,
  "next_due_at": "2026-12-22T00:00:00Z",
  "days_remaining": 0,
  "last_paid_at": null,
  "snoozed_until": null,
  "requisites": {"sbp_phone": "...", "sbp_bank": "...", "payment_note": "..."},
  "history": [BillingPayment],
  "checked_at": "2026-12-22T00:00:00Z"
}
```

`status=due` при `next_due_at <= now` и отсутствии активного snooze/pending;
`pending` при наличии заявки `pending` (is_due=false); `snoozed` если due
отложен; `paid` если `next_due_at > now`. `days_remaining` — целые сутки
вверх по данным сервера. История — только записи `actor_id` из сессии,
новые сверху, `note` и `rejection_reason` возвращаются как текст (клиент
обязан выводить их как текст, без `innerHTML`).

#### `GET /api/v1/billing/payments/{id}`

- admin (`web-admin`/`desktop-admin`) + `billing:read` — любой платёж;
- `user` + `self:balance:read` — только если `payment.actor_id == session.actor_id`,
  иначе `403 forbidden`;
- `id` не положительное целое → `400`; нет записи → `404`;
- `200` — `BillingPayment`:

```json
{
  "id": 1,
  "operation_id": "op-...",
  "owner_id": "node-a",
  "actor_id": "user-main",
  "submitted_by": "user-main",
  "source": "user|admin",
  "amount_kopecks": 25000,
  "currency": "RUB",
  "period_days": 30,
  "status": "pending|confirmed|rejected",
  "note": "...",
  "created_at": "2026-12-22T00:00:00Z",
  "reviewed_at": null,
  "reviewed_by": "",
  "rejection_reason": "",
  "period_start": null,
  "period_end": null
}
```

`id` в JSON — integer int64; `reviewed_at`, `period_start`, `period_end` —
RFC3339 или `null`.

#### `GET /api/v1/billing`

Роль admin + grant `billing:read`. `200` — `BillingAdminOverview`:

```json
{
  "owner_id": "node-a",
  "summary": {
    "balance": 0,
    "currency": "RUB",
    "breakdown": [],
    "collected_kopecks": 25000,
    "pending_count": 1,
    "confirmed_count": 1,
    "rejected_count": 0,
    "total_payments": 2,
    "users_with_pending": 1,
    "recommended_amount_kopecks": 25000,
    "period_days": 30
  },
  "topups": [],
  "payments": [BillingPayment],
  "settings": {
    "currency": "RUB",
    "recommended_amount_kopecks": 25000,
    "period_days": 30,
    "requisites": {"sbp_phone": "...", "sbp_bank": "...", "payment_note": "..."},
    "updated_at": "2026-12-22T00:00:00Z",
    "updated_by": "admin-main"
  }
}
```

Обратная совместимость v5: `summary.balance` (0), `summary.currency`,
`summary.breakdown` ([]) и `topups` ([]) сохранены с прежними типами.
Фактические данные — в `payments` и `settings`; `topups` устаревшее пустое
поле, новые клиенты его не используют. `GET /api/v1/billing` для роли `user`
— `403`.

#### `GET /api/v1/billing/audit?after=<seq>`

Роль admin + grant `billing:read`. `after` — необязательное целое >= 0;
`200` — `{"owner_id":"node-a","entries":[BillingAuditEntry]}` (до 100
событий по возрастанию `id`):

```json
{
  "id": 1,
  "at": "2026-12-22T00:00:00Z",
  "actor_id": "admin-main",
  "action": "payment_confirmed",
  "payment_id": 1,
  "outcome": "Allowed",
  "detail": "payment_id=1 actor_id=user-main decision=confirm period_start=... period_end=..."
}
```

События: `payment_submitted`, `payment_confirmed`, `payment_rejected`,
`payment_recorded_admin`, `settings_updated`, `reminder_snoozed`. В аудит не
пишутся session/CSRF/grant токены, пароли, initData, текст заметок
пользователя и значения реквизитов (только имена изменённых полей).

### 3. Мутации через `POST /api/v1/session/commands`

Формат запроса не меняется: session cookie + `X-Avari-CSRF` + доверенный
`Origin`, тело `{grant, command, payload}`, `payload_sha256` = SHA-256 точных
байтов JSON `payload`, `actor_id` команды = actor сессии. Все billing-действия
выполняются синхронно на Node-локальном журнале и возвращают **`200`**:

```json
{"operation_id":"op-...","status":"Applied","payment_id":1}
```

`payment_id` присутствует для `self:billing:pay`, `billing:review`,
`billing:adjust`. Опрос `GET /api/v1/operations/{id}` не нужен; клиентский
`OperationTracker` получает `status:"Applied"` из ответа и сразу завершает
операцию. Повтор того же `operation_id` с тем же payload/действием/актором
возвращает `200 Applied` с тем же `payment_id` (идемпотентно, без дубля
записи/аудита). Другой payload под тем же `operation_id` → `409 Conflict`.

| Действие | `payload` (strict JSON, unknown fields → 400) | Условия/коды |
|---|---|---|
| `self:billing:pay` | `{"amount_kopecks":25000,"note":"..."}`; `note` до 1000 символов | роль `user`, grant `self:billing:pay`; `amount_kopecks` 1..100000000; одна pending-заявка на actor (вторая → `409` `pending payment already exists`); rate limit 5 валидных попыток за 5 минут на actor (6-я → `429 rate_limited`); сохраняет `period_days`/`currency` из текущих настроек; `source:"user"`, `status:"pending"` |
| `self:billing:snooze` | `{"days":3}` | роль `user`, grant `self:billing:snooze`; `days` 1..30; ставит `snoozed_until = now + days`; `400` при неверном `days` |
| `billing:review` | `{"payment_id":1,"decision":"confirm"\|"reject","reason":""}` | admin + grant `billing:review` + fresh trust; `confirm` требует пустой `reason`, продлевает `paid_until` от `max(now, paid_until)` на `payment.period_days` дней, очищает snooze; `reject` требует непустой `reason` (до 500 символов), период не меняет; не-pending → `409`; нет платежа → `404` |
| `billing:adjust` | `{"actor_id":"user-main","amount_kopecks":25000,"note":"...","period_days":0}` | admin + grant `billing:adjust` + fresh trust; `period_days` 0..365 (0 = текущий период настроек); target actor должен существовать в `Auth.Accounts` (иначе `404`); создаёт сразу `confirmed` платёж `source:"admin"`, продлевает период; `payment_id` в ответе |
| `billing:configure` | `{"currency":"RUB","recommended_amount_kopecks":25000,"period_days":30,"sbp_phone":"...","sbp_bank":"...","payment_note":"..."}` | admin + grant `billing:configure` + fresh trust; `currency` — 3 заглавные латинские буквы; сумма 1..100000000; период 1..365; строки реквизитов/комментария валидируются по длине/control chars (без NUL); повтор идемпотентен |

Прочие коды: `400 invalid_request` (не JSON/неизвестное поле/неверные
значения/неизвестное действие), `401 unauthenticated`, `403 forbidden`
(роль/Origin/CSRF/actor/digest/grant), `403 stale_trust` (критическое
действие без свежего trust), `404 not_found` (нет платежа/актора),
`409 conflict` (повтор OperationID с другим payload, повторное решение,
вторая pending-заявка), `429 rate_limited`, `500 unavailable`.
`415` при не-JSON Content-Type. `billing:adjust` больше не входит в
`400 unsupported_action`; остальные список unsupported не изменён.

**Совместимость с v5/v6 (`POST /api/v1/session/commands`):** существующие
ответы статусов `400`, `404`, `409`, `415` сохраняют прежнюю схему
`Error{error: string}` (без изменения типа `error`); новые billing-ответы
добавляются аддитивно: `200 BillingMutationApplied`, `429 TooManyRequests`,
`500 AuthUnavailable`. Billing-мутации возвращают для `400/404/409`
плоский `{"error":"..."}` (как в существующей схеме), для `403/429/5xx` —
`AuthError`. `oasdiff` против `main`/v6 не видит breaking changes.

## Модель данных и ownership (кратко; подробно в ADR)

- Node-локальный durable SQLite-журнал в `operations.db`, миграция
  `PRAGMA user_version` **9 → 10** (`billing_settings`, `billing_payments`,
  `billing_user_state`, `billing_operations`, `billing_audit`).
- Owner записи — текущий API Node (`owner_id` = `NodeID`); другие доверенные
  Node не видят журнал в v7 (репликации нет), сессия тоже Node-локальна.
  Смена API Node требует повторного входа и показывает журнал выбранного
  Node. Внешние секреты/номера карт/платёжные провайдеры не хранятся.
- Идемпотентность: таблица `billing_operations(operation_id PK, kind, actor_id,
  request_digest, payment_id)`; переходы `pending→confirmed|rejected` и
  продление `paid_until` выполняются в одной SQLite-транзакции с проверкой
  текущего статуса (`WHERE status='pending'`), поэтому параллельные решения и
  повторное подтверждение дают один переход и `409` для второго.
- `PRAGMA user_version` теперь 10; старые Node (< schema 10) отвергают БД
  (`unsupported database version 10`). `MaintenanceSnapshot` и E08 upgrade
  скрипт обновлены на schema 10; VM-перепроверка 9→10 — ожидаемый пункт
  релизного прогона (см. evidence/ADR).

## Изменения клиентов/UI (уже в этой ветке)

- `@avari/client-sdk`: типы `BillingStatus`, `BillingPayment`,
  `BillingSettings`, `BillingAdminOverview`, `BillingAuditEntry`;
  `getOwnBilling`, `getBilling`, `getBillingAudit`, `getBillingPayment`,
  `submitOwnPayment`, `snoozeOwnReminder`, `reviewBillingPayment`,
  `recordBillingPayment`, `updateBillingSettings` (через `client.mutate` →
  `session/commands`). Fixtures и unit-тесты обновлены.
- Web ЛК: раздел «Оплата» — статус/due/pending/paid/snoozed, рекомендуемая
  сумма/период/даты/дни, реквизиты, snooze, форма подтверждения оплаты
  (сумма в рублях → целые копейки), история со статусами и причиной
  отклонения, loading/error/empty, XSS-безопасный вывод, a11y.
- Web Admin: раздел «Биллинг» доступен (снят из `Вне 1-го релиза`): список
  заявок, подтверждение/отклонение с причиной, ручная запись платежа,
  настройка реквизитов/суммы/периода, история и аудит; действия требуют
  соответствующих grant и свежего trust. В `Настройках` обновлена панель
  ограничений (биллинг v7 реализован; остальные admin-мутации относятся к
  потоку Admin / `contracts/e06-v8` в рамках первого релиза; post-RC —
  только `expires_at`/POC-006/Telegram QA/E08-S09).

## Что нужно потоку B после мержа v6/v7

1. Смержить `contracts/e06-v6` (если ещё не в ветке) и `contracts/e06-v7`
   поверх v6. Billing-файлы не пересекаются с регистрацией/ролями; в
   `session_commands.go`, `grantv3.go`, `session/command.go`, `openapi.yaml`,
   `client_routes.go` и `admin-scope-first-release.md` уже выполнено
   объединение v6+v7 — при необходимости разрешить конфликт с изменениями
   клиентской ветки аккуратно, сохранив оба контракта.
2. Для ролей `user`/admin выдавать grants на новые действия
   (`self:balance:read`, `self:billing:pay`, `self:billing:snooze`,
   `billing:read`, `billing:review`, `billing:adjust`, `billing:configure`);
   одобренный через v6 self-registered пользователь получает baseline grants
   включая billing-действия автоматически. Для критических admin-действий —
   свежий trust checkpoint.
3. Обновить клиентские фикстуры/E2E и проверить связку
   register→approve→login→billing (бэкенд-связка проверена в
   `P10-REAL-13`); повторить `npm run e2e:fixtures`,
   `npm run e2e:real:single`, `npm run e2e:real:multinode`.
4. Учесть schema 10 в релизном upgrade/rollback прогоне (backup/restore
   consistent DB), schema 9-сборка не должна запускаться на БД schema 10.
