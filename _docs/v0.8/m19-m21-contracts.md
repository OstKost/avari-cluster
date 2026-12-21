# Контракты API и хранения M19–M21 (v0.8)

**Статус** · Контракт зафиксирован 2026-12-21 по поручению пользователя на основе [ADR-031–035](../development/billing-adr.md). Изменения — новой версией контракта. Реализация — задачи [v08-tasks.md](../development/release/v08-tasks.md).

[PRD v0.8](prd.md) · [Usage-billing](usage-billing.md) · [Self Service](self-service.md) · [API v0.7](../v0.7/api.md) · [Решения](../v0.7/decisions.md)

## 1. Общие правила

- Внешний API — REST/HTTPS с префиксом `/api/v1`; JSON UTF-8; внутренний межнодовый API — gRPC/Protobuf + mTLS. Существующие endpoints v1 не меняются, новые — аддитивны.
- Время — RFC3339 UTC; даты — `YYYY-MM-DD`; расчётный период — `period_id = "YYYY-MM"` в `Europe/Moscow`.
- Деньги — целые минимальные единицы: `*_minor` в `0,01 ₮` (валюта `TRAFFIC`, символ `₮`, пег `1 ₮ = 1 ₽`). Для неокруглённых компонент расчёта — `*_micros` в `0,000001 ₮`. Дроби не передаются в float.
- Все изменяющие запросы (POST/PUT/PATCH) требуют `operation_id` (стабильный UUID/ULID) и `expected_version` для изменяемого ресурса. Повтор того же `operation_id` с тем же телом возвращает прежний результат; другое тело — `409 operation_conflict`; несовпадение версии — `409 version_conflict`.
- Авторизация — сессия Node + CSRF + независимо выданный grant (Security ADR). Права: `self:*` — только собственный аккаунт; административные действия требуют соответствующего action и аудита.
- Асинхронные операции возвращают `202 Accepted` с `operation_id`, `status: pending|accepted`; подтверждённый результат доступен через `GET /api/v1/operations/{operation_id}`. Неопределённый исход остаётся `pending` и сверяется.
- При недоступности Account Authority изменяющие запросы возвращают `503 authority_unavailable`, если подтверждение обязательно; чтение с реплики возвращает `stale: true` и `as_of_version`.
- Формат ошибки: `{"error":{"code":"...","message":"...","details":{}}}`. Коды: `unauthenticated` 401, `forbidden` 403, `not_found` 404, `version_conflict` 409, `operation_conflict` 409, `limit_exceeded` 409, `period_incomplete` 409, `validation_failed` 422, `authority_unavailable` 503.
- Аудит: каждое административное изменение, решение по заявке, корректировка и закрытие периода пишутся в `operation_audit` с `actor_id`, `action`, `resource`, `operation_id`, `reason`, временем и результатом; секреты и ключи не пишутся.

## 2. M19 Usage Accounting

### 2.1 Внешние REST endpoints

| Метод | Endpoint | Право | Назначение |
|---|---|---|---|
| GET | `/api/v1/usage/periods/{period_id}` | self (свой аккаунт) | Агрегированная сводка своего периода: `state`, `profiles_average`, `active_profile_seconds`, `traffic_bytes_rx`, `traffic_bytes_tx`, `used_servers_count`, `source_version` |
| GET | `/api/v1/admin/usage/periods/{period_id}` | `usage:read` | Сводка и покрытие периода по аккаунтам/профилям/серверам/протоколам, `complete|incomplete|unknown`, пропущенные интервалы |
| POST | `/api/v1/admin/usage/periods/{period_id}/reconcile` | `usage:reconcile` | Аудируемая сверка/корректировка неполного периода: `operation_id`, `expected_version`, `adjustments:[{account_id, profile_id?, delta_bytes, reason}]` |

Сводка не раскрывает историю посещений, DNS, содержимое соединений и не отдаётся AI/LLM. Персональная статистика трафика в MCP/чате не предоставляется.

### 2.2 Внутренний gRPC: `UsageAccountingService`

| RPC | Вход | Выход | Правило |
|---|---|---|---|
| `IngestSamples` | `node_id`, `batch_id`, `samples[]` | `accepted_ids[]`, `rejected[{sample_id, code}]` | Идемпотентно по `sample_id`; повтор возвращает прежний результат; конфликтующий сэмпл отклоняется |
| `GetPeriodSummary` | `period_id`, `account_id?` | `state`, `generated_at`, `source_version`, `rows[]` | Только чтение агрегатов; неполнота не маскируется нулём |

Поля сэмпла: `sample_id`, `node_id`, `server_id`, `account_id`, `profile_id`, `credential_id`, `credential_generation`, `protocol`, `counter_epoch`, `seq`, `interval_start`, `interval_end`, `rx_bytes`, `tx_bytes`, `received_at` (см. [ADR-031](../development/usage-accounting-adr.md)).

### 2.3 Хранение (SQLite Account Authority)

```sql
CREATE TABLE usage_samples (
  sample_id TEXT PRIMARY KEY NOT NULL,
  node_id TEXT NOT NULL,
  server_id TEXT NOT NULL,
  account_id TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  credential_id TEXT NOT NULL,
  credential_generation INTEGER NOT NULL,
  protocol TEXT NOT NULL CHECK (protocol IN ('awg','hy2','mieru','vless-reality')),
  counter_epoch INTEGER NOT NULL,
  seq INTEGER NOT NULL,
  interval_start TEXT NOT NULL,
  interval_end TEXT NOT NULL,
  rx_bytes INTEGER NOT NULL CHECK (rx_bytes >= 0),
  tx_bytes INTEGER NOT NULL CHECK (tx_bytes >= 0),
  received_at TEXT NOT NULL,
  UNIQUE (node_id, profile_id, credential_generation, counter_epoch, seq, sample_id)
);

CREATE TABLE usage_aggregates (
  period_id TEXT NOT NULL,
  account_id TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  server_id TEXT NOT NULL,
  protocol TEXT NOT NULL,
  traffic_bytes_rx INTEGER NOT NULL,
  traffic_bytes_tx INTEGER NOT NULL,
  active_seconds INTEGER NOT NULL,
  update_version INTEGER NOT NULL,
  PRIMARY KEY (period_id, account_id, profile_id, server_id, protocol)
);

CREATE TABLE usage_period_state (
  period_id TEXT PRIMARY KEY NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('complete','incomplete','unknown')),
  source_version TEXT NOT NULL,
  computed_at TEXT NOT NULL,
  version INTEGER NOT NULL
);

CREATE TABLE usage_coverage (
  period_id TEXT NOT NULL,
  node_id TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  credential_generation INTEGER NOT NULL,
  expected_from TEXT NOT NULL,
  expected_to TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('complete','incomplete','unknown')),
  reason TEXT NOT NULL,
  PRIMARY KEY (period_id, node_id, profile_id, credential_generation)
);

CREATE TABLE usage_adjustments (
  adjustment_id TEXT PRIMARY KEY NOT NULL,
  period_id TEXT NOT NULL,
  account_id TEXT NOT NULL,
  profile_id TEXT,
  delta_bytes INTEGER NOT NULL,
  reason TEXT NOT NULL,
  actor_id TEXT NOT NULL,
  operation_id TEXT NOT NULL UNIQUE,
  created_at TEXT NOT NULL
);
```

На каждом узле-источнике — durable-буфер `usage_outbox(sample_id PRIMARY KEY, payload_json, created_at, delivered_at, attempts, last_error)` и локальные `usage_counter_state`/`usage_local_gaps` вне криптографического контура секретов; сырые сэмплы удаляются после подтверждения и закрытия периода, остаются агрегаты. Пропуск интервала фиксируется в `usage_local_gaps`, а не синтетическим нулевым сэмплом. Период считается полным для расчёта только при `usage_period_state.state = 'complete'` и отсутствии открытых `usage_coverage` с `incomplete|unknown`.

## 3. M20 Billing

### 3.1 Пользовательские endpoints

| Метод | Endpoint | Право | Назначение |
|---|---|---|---|
| GET | `/api/v1/billing/balance` | self | `account_id`, `balance_minor`, `currency: "TRAFFIC"`, `updated_at`, `version`, `stale?`, `as_of_version?` |
| GET | `/api/v1/billing/ledger?period_id=&cursor=&limit=` | self | Собственные проводки: `entry_id`, `kind`, `amount_minor` (знак: + пополнение/возврат/кредит, − списание/дебет), `period_id`, `operation_id`, `created_at` |
| GET | `/api/v1/billing/statements/{period_id}` | self | Расшифровка начисления: `state`, `charge_minor`, `components` (`*_micros`), `inputs` (`p_i`, `P`, `N`, `t_i`, `T`), `rounding_adjustment_minor`, `budget_version` |
| GET | `/api/v1/billing/recommendation` | self | `forecast_charge_minor`, `current_balance_minor`, `recommended_top_up_minor`, `basis` |

### 3.2 Административные endpoints

| Метод | Endpoint | Право | Назначение |
|---|---|---|---|
| GET, POST | `/api/v1/admin/billing/expenses` | `billing:read` / `billing:expense:write` | Список и создание статей справочника расходов |
| GET, PATCH | `/api/v1/admin/billing/expenses/{expense_id}` | `billing:read` / `billing:expense:write` | Чтение и изменение статьи с `expected_version`, аудитом; закрытые периоды не пересчитываются |
| POST | `/api/v1/admin/billing/topups` | `billing:adjust` | Регистрация ручного пополнения: `account_id`, `amount_minor`, `paid_at`, `payment_method`, `external_reference`, `note`, `operation_id`; администратор подтверждает факт оплаты |
| POST | `/api/v1/admin/billing/adjustments` | `billing:adjust` | Корректировка: `account_id`, `period_id?`, `amount_minor` (со знаком), `reason`, `external_reference?`, `operation_id` |
| GET | `/api/v1/admin/billing/ledger?account_id=&period_id=&cursor=` | `billing:read` | Журнал проводок по аккаунтам/периодам |
| GET | `/api/v1/admin/billing/periods/{period_id}/preview` | `billing:read` | Параметры периода, `C_sh`, бюджет, `P/T/N`, состояние полноты, предварительное распределение |
| POST | `/api/v1/admin/billing/periods/{period_id}/close` | `billing:close` | Закрытие периода: `operation_id`, `expected_version`, `confirm: true`; `409 period_incomplete` при неполноте; идемпотентно |
| GET | `/api/v1/admin/billing/fund?period_id=` | `billing:read` | Операции и остаток фондового счёта |
| GET | `/api/v1/admin/billing/debts` | `billing:read` | Реестр отрицательных балансов и уведомлений о длительной задолженности |
| POST | `/api/v1/admin/billing/debt-notices/{notice_id}/ack` | `billing:read` | Подтверждение прочтения уведомления; не ограничивает доступ автоматически |

Ограничение доступа при длительной отрицательной задолженности не выполняется автоматически: создаётся уведомление администратора; решение принимается вручную существующими операциями M04 (блокировка/ограничение профиля) с аудитом. Порог уведомления версионируется в параметрах периода (стартово: отрицательный баланс сохраняется 30 дней или два закрытых периода подряд; выбирается эксплуатационным решением до включения).

Платёжный провайдер отсутствует: `topups` создаёт только администратор после ручной проверки факта и суммы оплаты; вебхуков и автоматического зачисления нет.

### 3.3 Хранение (SQLite Account Authority)

```sql
CREATE TABLE billing_parameters (
  period_id TEXT PRIMARY KEY NOT NULL,
  reserve_rate_bp INTEGER NOT NULL,          -- 5000 = 50.00%
  model_version TEXT NOT NULL,
  forecast_weights_json TEXT NOT NULL,       -- [10,30,60]
  fx_rub_per_traffic_micros INTEGER NOT NULL DEFAULT 1000000,
  debt_notice_days INTEGER NOT NULL DEFAULT 30,
  version INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  created_by TEXT NOT NULL
);

CREATE TABLE expenses (
  expense_id TEXT PRIMARY KEY NOT NULL,
  node_id TEXT,
  purpose TEXT NOT NULL,
  contour TEXT NOT NULL CHECK (contour IN ('shared','exclusive')),
  original_amount_minor INTEGER NOT NULL CHECK (original_amount_minor >= 0),
  original_currency TEXT NOT NULL,
  fx_rate_micros INTEGER NOT NULL,
  amount_traffic_minor INTEGER NOT NULL CHECK (amount_traffic_minor >= 0),
  period_start TEXT NOT NULL,
  period_end TEXT NOT NULL,
  planned_change TEXT,
  status TEXT NOT NULL CHECK (status IN ('active','planned','completed')),
  version INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE billing_periods (
  period_id TEXT PRIMARY KEY NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('open','closed')),
  budget_minor INTEGER NOT NULL DEFAULT 0,
  params_version INTEGER NOT NULL,
  closed_at TEXT,
  closed_by TEXT,
  close_operation_id TEXT UNIQUE,
  version INTEGER NOT NULL
);

CREATE TABLE ledger_entries (
  entry_id TEXT PRIMARY KEY NOT NULL,
  account_id TEXT NOT NULL,
  period_id TEXT,
  kind TEXT NOT NULL CHECK (kind IN ('topup','charge','adjustment','refund')),
  amount_minor INTEGER NOT NULL,             -- знак: + увеличивает баланс, − уменьшает
  currency TEXT NOT NULL DEFAULT 'TRAFFIC',
  operation_id TEXT NOT NULL UNIQUE,
  actor_id TEXT NOT NULL,
  reason TEXT,
  payment_method TEXT,
  external_reference TEXT,
  paid_at TEXT,
  created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX ledger_one_charge_per_account_period
  ON ledger_entries(account_id, period_id) WHERE kind = 'charge';

CREATE TABLE period_charges (
  period_id TEXT NOT NULL,
  account_id TEXT NOT NULL,
  charge_minor INTEGER NOT NULL,
  components_micros_json TEXT NOT NULL,
  inputs_json TEXT NOT NULL,
  rounding_adjustment_minor INTEGER NOT NULL,
  PRIMARY KEY (period_id, account_id)
);

CREATE TABLE fund_entries (
  fund_entry_id TEXT PRIMARY KEY NOT NULL,
  period_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('reserve','deficit_cover','rounding','uncollected','adjustment')),
  amount_minor INTEGER NOT NULL,
  balance_minor_after INTEGER NOT NULL,
  operation_id TEXT,
  reason TEXT,
  created_at TEXT NOT NULL
);

CREATE TABLE account_balances (
  account_id TEXT PRIMARY KEY NOT NULL,
  balance_minor INTEGER NOT NULL,
  version INTEGER NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE debt_notices (
  notice_id TEXT PRIMARY KEY NOT NULL,
  account_id TEXT NOT NULL,
  period_id TEXT NOT NULL,
  balance_minor INTEGER NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('open','acknowledged')),
  created_at TEXT NOT NULL,
  acknowledged_by TEXT,
  acknowledged_at TEXT
);

CREATE TABLE billing_operations (
  operation_id TEXT PRIMARY KEY NOT NULL,
  payload_hash TEXT NOT NULL,
  kind TEXT NOT NULL,
  resource_id TEXT NOT NULL,
  result_json TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE TABLE billing_audit (
  sequence INTEGER PRIMARY KEY AUTOINCREMENT,
  at TEXT NOT NULL,
  operation_id TEXT NOT NULL,
  actor_id TEXT NOT NULL,
  action TEXT NOT NULL,
  resource_id TEXT NOT NULL,
  outcome TEXT NOT NULL,
  details_json TEXT
);
```

Проводки `ledger_entries` и `period_charges` append-only (обновление/удаление запрещено триггерами); исправление — новая корректирующая проводка. `account_balances` обновляется той же транзакцией, что и проводка. Начисление закрытия периода идёт транзакцией: проверка `usage_period_state = complete`, расчёт по версии параметров, запись `period_charges`, `ledger_entries` (одна на аккаунт+период), `fund_entries`, обновление `billing_periods` и `account_balances`.

## 4. M21 Self Service

### 4.1 Пользовательские endpoints

| Метод | Endpoint | Право | Назначение |
|---|---|---|---|
| GET | `/api/v1/self-service/limits` | `self:limit:read` | `limit`, `active_profiles`, `reserved`, `available`, `unlimited`, `role`, `version` |
| POST | `/api/v1/self-service/profiles` | `self:profile:create` | Создание в пределах лимита: `operation_id`, `expected_limit_version`, `profile` (без секретов); атомарный резерв → команда M04/M05; `202` |
| GET, POST | `/api/v1/self-service/requests` | `self:request:read` / `self:request:create` | Список/создание заявки сверх лимита: `operation_id`, `requested_profile` без секретов, `reason`, `device?`, `user_confirmation: true` |
| GET | `/api/v1/self-service/requests/{request_id}` | `self:request:read` | Статус, решение, срок разового разрешения; только свой аккаунт |

### 4.2 Административные endpoints

| Метод | Endpoint | Право | Назначение |
|---|---|---|---|
| GET, PUT | `/api/v1/admin/self-service/limits/{account_id}` | `limit:read` / `limit:write` | Чтение/изменение лимита: `operation_id`, `expected_version`, `limit?`, `unlimited?`, `reason`; индивидуальные исключения аудируются |
| GET | `/api/v1/admin/self-service/requests?status=&cursor=` | `request:read` | Очередь заявок с контекстом (использование лимита, параметры без секретов, баланс) |
| POST | `/api/v1/admin/self-service/requests/{request_id}/decide` | `request:decide` | `operation_id`, `expected_version`, `decision` (`one_time`/`increase_limit`/`reject`), `new_limit?`, `reason`; `one_time` по умолчанию 7 дней или до первого использования |

Решение по заявке не является полномочием само по себе: применение проверяет актуальный лимит/роль/отзыв. Снижение лимита сохраняет активные профили и освобождает неразрешённые резервы сверх нового лимита. Telegram не вызывает create-операции: канал поддержки/статусов/заявок.

### 4.3 Хранение (SQLite Account Authority)

```sql
CREATE TABLE account_limits (
  account_id TEXT PRIMARY KEY NOT NULL,
  limit_count INTEGER,                      -- NULL при unlimited = 1
  unlimited INTEGER NOT NULL DEFAULT 0 CHECK (unlimited IN (0,1)),
  role_policy_version TEXT NOT NULL,
  version INTEGER NOT NULL,
  updated_at TEXT NOT NULL,
  updated_by TEXT NOT NULL
);

CREATE TABLE limit_reservations (
  reservation_id TEXT PRIMARY KEY NOT NULL,
  account_id TEXT NOT NULL,
  operation_id TEXT NOT NULL UNIQUE,
  request_id TEXT,
  state TEXT NOT NULL CHECK (state IN ('reserved','committed','released','expired','pending')),
  reason TEXT,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE profile_requests (
  request_id TEXT PRIMARY KEY NOT NULL,
  account_id TEXT NOT NULL,
  operation_id TEXT NOT NULL UNIQUE,
  requested_profile_json TEXT NOT NULL,     -- без ключей/секретов
  reason TEXT NOT NULL,
  device TEXT,
  balance_snapshot_minor INTEGER,
  limit_snapshot_json TEXT,
  status TEXT NOT NULL CHECK (status IN ('pending','approved','rejected','expired','applied')),
  decision TEXT CHECK (decision IN ('one_time','increase_limit','reject')),
  decision_reason TEXT,
  decided_by TEXT,
  decided_at TEXT,
  created_at TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
);

CREATE TABLE request_grants (
  grant_id TEXT PRIMARY KEY NOT NULL,
  request_id TEXT NOT NULL,
  account_id TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  used_at TEXT,
  used_operation_id TEXT,
  created_at TEXT NOT NULL
);

CREATE TABLE selfservice_audit (
  sequence INTEGER PRIMARY KEY AUTOINCREMENT,
  at TEXT NOT NULL,
  operation_id TEXT NOT NULL,
  actor_id TEXT NOT NULL,
  action TEXT NOT NULL,
  resource_id TEXT NOT NULL,
  outcome TEXT NOT NULL,
  details_json TEXT
);
```

Резерв создаётся транзакцией с проверкой `active_profiles + reserved < limit` (или `unlimited = 1`) и ожидаемой версии `account_limits`; параллельные запросы через разные Node сериализуются у Account Authority. При окончательном отказе резерв освобождается; при неизвестном исходе остаётся `pending` до reconciliation. Команда создания передаётся в M04/M05 с тем же `operation_id`; успешное применение переводит резерв в `committed` и активный профиль.

## 5. Права и MCP

- MCP-инструменты — только read/prepare: `account.get_balance`, `billing.get_recommendation`, `billing.explain_policy`, `limits.get`, `requests.get_status`, `operations.get_status`; они вызывают внутренние read-эндпоинты, не создают проводки/резервы/лимиты и не отдают персональную статистику трафика.
- Административные действия требуют grant с actions из §3.2/§4.2; новые actions (`usage:read`, `usage:reconcile`, `billing:expense:write`, `billing:close`) добавляются в OpenAPI/Security-реестр при реализации.
- Пользователь не может читать/менять чужой аккаунт, баланс, лимит и заявки; проверка выполняется на сервере, а не в UI.

## 6. Совместимость и миграция

- Все новые endpoints — под `/api/v1` с новыми путями; существующие REST/Protobuf v1 не меняются.
- Таблицы M19–M21 создаются в отдельной области SQLite Account Authority (префикс модуля/отдельная БД) без изменения таблиц v1; миграция — идемпотентная схема + фича-флаг включения v0.8.
- Секреты в новые таблицы и API не попадают; персональные данные поддержки не смешиваются с биллингом.

[ADR-031](../development/usage-accounting-adr.md) · [ADR-032](../development/billing-adr.md) · [ADR-033](../development/self-service-adr.md) · [ADR-035](../development/account-authority-adr.md) · [Task Contracts](../development/release/v08-tasks.md)
