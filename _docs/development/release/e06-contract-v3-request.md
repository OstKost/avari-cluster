# Запрос потока B к потоку A: контракт v3 (E06-S02/S04/S05)

[Пакет клиентских свидетельств](client-release-evidence.md) · [Контракт v2](e06-contract-freeze.md#ревизия-v2-после-запроса-потока-b) · [Клиентские заметки](../client-contract-freeze.md) · [POC-010 отчёт](../poc-010-report.md)

Статус: **запрос подготовлен потоком B 21.12.2026** по результатам реального E2E
против `contracts/e06-v2` (`work/platform-release` `261d624`, merge `4d4dd47`) и
двух реальных `avari-node`. Поток B не редактирует `backend/api/openapi.yaml`,
Proto, auth-схемы и backend-код. Ниже — что именно ожидают клиенты (SDK, Web
Admin, Web ЛК, TMA), какие запросы/ответы наблюдаются сейчас и какой контракт
нужен в v3/v4. Формат и имена полей можно уточнить в PR потока A; важно сохранить
стабильные `operation_id`, `pending → Applying → Applied`, `409/403/422/503` и
аудит.

## Статус после `contracts/e06-v4` (656a306, merge в B `ca5d848`)

Поток B перепроверил реальные E2E на `contracts/e06-v4`: одноузловой
`run-real.mjs` — **12/12 pass**, двухузловой `run-real-multinode.mjs` —
**5/5 pass**, браузер ходит на реальные origin узлов через Node credentialed
CORS (test-only CORS proxy удалён); межузловой `create` доставляется на Owner
автоматически через gRPC `PendingCommand` с metadata (без ручного повтора).

**Исправлено в v4 и подтверждено B:**

- 5.1 metadata `name/route/user_id/server_id` после `rotate`/`revoke`
  (`ProfileView`, `self/profiles`, Owner export) — проверено rotate admin- и
  user-профиля, self-list и Owner export после rotate.
- 5.2 gRPC `PendingCommand` metadata — межузловой `create` через не-владельца
  становится `Applied` на Owner автоматически; в аудите Owner нет `Denied`.
- 5.3 CORS/Origin для `Auth.TrustedOrigins` — trusted preflight `204` +
  `Access-Control-Allow-Origin/Credentials`, untrusted preflight `403` без
  CORS-заголовков; браузер работает с реальным origin узла без proxy. Клиент
  перестал отправлять request-header `Cache-Control` (использует fetch
  `cache: "no-store"` и полагается на `Cache-Control: no-store` ответа):
  статический allowlist v4 его не содержит.
- Grant/критические действия v4: `billing:read/adjust`, `limit:read/write`,
  `self:balance:read`, `critical:revoke` выпускаются через
  `avari-membership` (проверено issuance в E2E), `block/unblock/billing:adjust/
  limit:write` помечены критическими.

**Остаётся открытым (backend/RC, не реализовано в v4):** handler
`block`/`unblock` (`400 unsupported_action`), session-мутации и полные
read-формы membership/trust/grants/roles/nodes/cascades/requests/billing/
limits, прокси Collector для `/api/v1/monitoring/overview`, решение по Owner
export при смене API Node. В реальном API Web Admin эти разделы/действие
отключены/помечены `Недоступно` с пояснением, чтобы не показывать заглушки
(`P10-REAL-09`); в `fixtures`-режиме они остаются только для демонстрации UI.

## Статус после `contracts/e06-v6` (6d1d0f2, merge в B `a465066`)

**Реализовано и подтверждено B в v6:** публичная регистрация Web ЛК
(`POST /api/v1/auth/register`), запрет входа до одобрения
(`403 registration_pending`/`registration_rejected` без cookie/grants),
`GET /api/v1/requests` (`request:read`), approve/reject `request:decide`
(причина отказа обязательна; approve → роль user + baseline grants),
`GET /api/v1/roles` с `accounts[]`/`assignable` и `role:assign`
(`user ↔ web-admin`, optimistic concurrency/expected_version, guards
self/last-admin/conflict, отзыв сессий, без эскалации, desktop-admin вне
1-го релиза). Реальный E2E: 1 узел **16/16** (`P10-REAL-12/13`), 2 узла
**6/6** (`P10-MULTI-REAL-06`). Слои **v7** (Billing/Orca) и **v8** (Admin:
`membership:write`, `trust:checkpoint`, `grant:issue/revoke`, `node:write`,
`cascade:write`, `limit:write`) ожидают публикации — не post-RC; до них
Каскады/Биллинг скрыты, Trust/Nodes read-only. `expires_at`/длительная
изоляция и POC-006/30-дневные измерения — post-RC; TMA real QA — release-time
(не RC-блокер); импорт/экспорт Avari Keys отменён. Свидетельства:
[client-release-evidence.md](client-release-evidence.md).

## Статус после `contracts/e06-v5` (a2113db, merge в B `6d70f36`)

Поток B перепроверил реальные E2E на `contracts/e06-v5`: одноузловой
`run-real.mjs` — **14/14 pass**, двухузловой `run-real-multinode.mjs` —
**5/5 pass** (CORS без proxy, автодоставка `create` через Peers без ручного
повтора, passkey CDP, rotate metadata/self-export).

**Реализовано в v5 и подтверждено B:**

- `block`/`unblock` профиля (`POST /api/v1/session/commands`,
  `payload:{"access":"blocked"|"active"}`, critical grant + fresh trust,
  `Blocked` без Owner export, версия +1, runtime снятие/восстановление доступа,
  Owner result replication) — `P10-REAL-10`.
- Grant-проверки read-маршрутов (`401` без сессии, `403` без grant) —
  `P10-REAL-05` (`user` без `membership:read` → `403 grant required`).
- Read-формы `/membership` (`node_id/subject/role/status/key_fingerprint`),
  `/trust` (`checkpoint_version/authority/valid_until`), `/grants` (admin — все,
  user — свои), `/roles` (встроенная матрица + серверы реестра), `/nodes`
  (узлы реестра + фактические профили текущего узла) — `P10-REAL-09/11`.
- Collector proxy для `GET /api/v1/monitoring/overview` при
  `Monitoring: {CollectorURL, CollectorToken}`: sources/zones, Collector down →
  `200 collector_available:false`, Bearer-токен не отдаётся браузеру —
  `P10-REAL-09/11`.
- Owner export подтверждён контрактом на origin владельца (delegation не
  вводится); клиент показывает `owner-unavailable/401` и сохраняет
  OperationID/черновик.

**Сознательно вне первого релиза в v5 (решение A, `400 unsupported_action`):**
session-мутации `membership:write`, `trust:checkpoint`, `grant:issue`,
`grant:revoke`, `role:assign`, `node:write`, `cascade:write`, `request:decide`,
`billing:adjust`, `limit:write`. Read `/cascades`, `/requests`, `/billing` —
пустые формы с grant-проверкой; `/limits` маршрутов нет; `/roles` read-only;
`trust:checkpoint` остаётся operator mTLS. В Web Admin:
Trust/Roles/Nodes read-only с disabled-мутациями и notice, Заявки/Каскады/
Биллинг скрыты/помечены `Вне 1-го релиза` (без заглушек); панель ограничений в
Настройках. Решением владельца 21.12.2026 этот scope (включая admin-мутации и
`expires_at`/предел длительной изоляции) вынесен за первый релиз (post-RC); UI
помечает соответствующие разделы/кнопки как недоступные в первом релизе.
Реальный Telegram остаётся внешним QA-блокером ([чеклист](tma-real-telegram-qa.md)).

## Общие требования к v3

Все клиентские мутации уже отправляются через
`POST /api/v1/session/commands` (session cookie + `X-Avari-CSRF` + доверенный
`Origin`) телом:

```json
{
  "grant": "<JWS avari-grant-v3>",
  "command": {
    "v": "avari-session-command-v1",
    "cluster": "lab",
    "operation_id": "<stable ID>",
    "actor_id": "<session actor_id>",
    "grant_id": "<grant_id>",
    "action": "<action>",
    "owner_id": "<owner or cluster>",
    "profile_id": "<target or ->",
    "expected_version": 0,
    "payload_sha256": "<sha256 hex of exact payload JSON bytes>"
  },
  "payload": { }
}
```

Ожидаемые общие статусы для новых действий:

| Код | Когда | Ответ клиенту |
|---|---|---|
| `202` | Команда принята и сохранена с `operation_id` | `{"operation_id","status":"AcceptedLocally"}` + `Location: /api/v1/operations/{id}`; UI показывает Pending и опрашивает `GET /api/v1/operations/{id}` |
| `200` (poll) | `Applying` / `Applied` | `{"operation_id","status"}`; `Applied` обновляет список/сводку и показывает аудит |
| `401` | Нет/истекла Node-сессия | Повторный вход; черновик и OperationID сохраняются |
| `403` | Нет grant/роли, чужой `Origin`, неверный CSRF/actor/digest, `stale_trust` (`{"error":{"code":"stale_trust"}}`) | Отказ без автоповтора; UI показывает причину |
| `409` | Конфликт `operation_id`/версии/envelope | Конфликт без автоповтора |
| `415` | Не JSON | Ошибка запроса |
| `422` | Терминальный отказ Owner/домена | `Rejected`; аудит |
| `503` | Домен/владелец временно недоступен | Временная ошибка с повтором |

Требования к grant-действиям и правам:

- ~~Добавить в `trust.validGrantActions`~~ **исправлено в v4**: добавлены
  `billing:read`, `billing:adjust`, `limit:read`, `limit:write`,
  `self:balance:read`, `critical:revoke`.
- ~~Согласовать критические действия~~ **исправлено в v4**:
  `block`/`unblock`/`billing:adjust`/`limit:write` добавлены в
  `trust.IsCriticalGrantAction` и `session.IsCritical`; критические действия
  требуют свежий trust checkpoint и дают `403 stale_trust` без изменения
  состояния. Handler `block`/`unblock` при этом остаётся не реализован.
- Read-маршруты должны проверять grant action (`membership:read`, `trust:read`,
  `grant:read`, `node:read`, `cascade:read`, `request:read`, `billing:read`,
  `audit:read`, `operation:read`, профильные/каталожные как в v2): без grant —
  `403 {"error":{"code":"forbidden"}}`, с grant — `200`, без сессии — `401`.
  Сейчас часть read-маршрутов проверяет только наличие сессии/роль.
- Все ответы без кэширования: `Cache-Control: no-store`, `Content-Type:
  application/json`; секреты, grant tokens и initData не пишутся в аудит/логи.

## 1. Профили: block / unblock — **исправлено в v5**

**Сейчас (v4 → исправлено в v5):** в v4 `POST /api/v1/session/commands` с
`action:"block"`/`"unblock"` возвращал `400 unsupported_action`; в v5 handler
реализован (payload `{"access":"blocked"|"active"}`, `Blocked` не отдаёт export,
версия +1). Ниже — исходное наблюдение v4:

```http
HTTP/1.1 400 Bad Request
Content-Type: application/json

{"error":{"code":"unsupported_action","message":"block/unblock is not implemented in this release backend"}}
```

Гранты `block`/`unblock` уже входят в `validGrantActions`, но handler
`session_commands.go` отвергает действие до `Submit`.

**Что уже использует клиент** (`client.api.blockProfile` в Web Admin):

- `POST /api/v1/session/commands`;
- `command.action`: `block` или `unblock`;
- `command.owner_id`: `profile.owner_id`; `command.profile_id`: `profile.id`;
  `command.expected_version`: текущая версия профиля;
- `payload` сейчас: `{"access":"blocked"}` для `block` и `{"access":"active"}`
  для `unblock` (клиент может принять `profile_id` в payload, если нужно);
- grant action: `block` / `unblock`, роль `web-admin`/`desktop-admin`;
- UI: критическое подтверждение с passkey step-up, строка действия в таблице
  профилей, ожидание `Applying → Applied`.

**Нужный контракт v3:**

- Принимать `block`/`unblock` как профильные команды (owner — узел-владелец
  профиля), с проверкой свежести доверия (критическое действие), grant
  `block`/`unblock`, `expected_version` и payload `{profile_id?, access}`.
- `202 {"operation_id","status":"AcceptedLocally"}` + `Location`;
- poll `GET /api/v1/operations/{id}`: `Applying → Applied` только после
  runtime `Ensure/Observe`; в `GET /api/v1/profiles` статус `Blocked` для
  `block`, `Applied` для `unblock`; `version` увеличивается на 1;
- `409` при stale `expected_version`; `403 forbidden` без grant / чужой
  owner; `403 stale_trust` без свежего checkpoint; `422` терминальный отказ;
- аудит `operation_audit`/`GET /api/v1/audit` с `action=block|unblock`;
- профиль `Blocked` не отдаёт Owner export (`403` на challenge/config),
  профиль после `unblock` снова отдаёт конфигурацию.

## 2. Session-мутации административных доменов — **вне первого релиза в v5 (`400 unsupported_action`)**

Клиентский SDK уже формирует для каждой мутации `avari-session-command-v1` и
отправляет её в `POST /api/v1/session/commands`; атрибуты `method`/`path` в
`packages/client-sdk/src/api.ts` — логическое имя операции для UI/аудита, а не
отдельный HTTP-маршрут. Для всех перечисленных действий ожидается:

- `202` с `operation_id` и `Location`, `GET /api/v1/operations/{id}` с
  `AcceptedLocally → Applying → Applied` (или `Rejected`/`Conflict`);
- критический grant и свежий trust checkpoint (`403 stale_trust` без него);
- запись в аудит и отражение результата в соответствующем `GET`-маршруте;
- идемпотентный повтор с тем же `operation_id` и телом (`409` при другом
  содержимом).

### 2.1 Membership

- **Клиент:** `action:"membership:write"`, `owner_id:"cluster"`,
  `profile_id:"-"`, `expected_version:0`, payload:
  `{"subject":"<actor|node id>","role":"<role>","status":"Active|Pending|Revoked|Expired","note?":"..."}`.
- **Ожидается:** `202`; после `Applied` участник активен/отозван, изменение
  попадает в `GET /api/v1/membership` и в подписанную историю membership;
  отзыв участника блокирует его новые команды и перепроверяет ожидающие
  операции.
- **Read-контракт `GET /api/v1/membership`:** `{"memberships":[{node_id?,
  actor_id?, subject, role?, status, key_fingerprint?, updated_at?,
  expires_at?, last_seen?}], "stale":false}`. Сейчас возвращаются только
  `node_id` и `status` (без `actor_id`, `subject`, `role`, отпечатков,
  сроков), недостаточно для таблицы Web Admin.
- **Права:** `membership:write` (критический), `membership:read` (read).

### 2.2 Trust checkpoint

- **Клиент:** `action:"trust:checkpoint"`, `owner_id:"cluster"`,
  `profile_id:"-"`, payload `{}`; вызывается из Web Admin «Обновить доверие» /
  «Обновить checkpoint» с passkey step-up.
- **Ожидается:** `202`, затем `Applied` после того, как узел принял свежий
  подписанный checkpoint (или `Rejected`/ошибка, если подписанный снимок не
  доставлен). `GET /api/v1/trust` должен отражать `fresh:true`,
  `valid_until` и (желательно) `checkpoint_version`/`authority`. Сейчас
  read-маршрут возвращает `fresh:false, stale_reason:"trust checkpoint
  required"`, а mutation-действие не реализовано; операционный маршрут
  оператора `GET /admin/v1/trust/challenge` + `POST /admin/v1/trust/checkpoint`
  (mTLS) остаётся отдельным контуром и браузеру недоступен.
- **Права:** `trust:checkpoint` (критический), `trust:read` (read).

### 2.3 Grants: issue / revoke

- **Issue:** `action:"grant:issue"`, `owner_id`: `input.owner_id` (если задан,
  иначе `"cluster"`), `profile_id:"-"`, payload
  `{"actor_id":"...","action":"...","role":"web-admin|user","owner_id?":"...",
  "profile_id?":"...","not_after?":<unix>}`.
  Ожидается `202 → Applied` выпущенного `avari-grant-v3` (JWS в
  `GET /api/v1/session`/`GET /api/v1/grants`), аудит, проверка
  `validGrantActions` (см. общий раздел про `billing:*`/`limit:*`).
- **Revoke:** `action:"grant:revoke"`, `owner_id`: `grant.owner_id ??
  "cluster"`, `profile_id:"-"`, payload `{"grant_id":"..."}`.
  Ожидается `202 → Applied`; отзыв действует на новые команды и ожидающие
  операции (перепроверка при Owner decision), grant получает `revoked:true`.
- **Read `GET /api/v1/grants`:** секция Trust в Web Admin ожидает полный
  список действующих grants (или явно область администратора); сейчас
  `ListGrantV3(s.ActorID,"")` возвращает только grants текущего актора/роли.
  Нужно вернуть все доступные администратору grants (с `grant_id, token?,
  action, role, owner_id?, profile_id?, not_before, not_after, revoked?`,
  `trust_fresh?`), но без утечки чужих секретов/токенов вне роли.
- **Права:** `grant:issue`, `grant:revoke` (критические), `grant:read`.

### 2.4 Роли: назначение/матрица ролей

- **Клиент:** `action:"role:assign"`, `owner_id:"cluster"`,
  `profile_id:"-"`, payload `{"roles":[{id,name,description?,servers:[...],
  limits?:{...}}]}` (Web Admin отправляет изменённую матрицу ролей).
- **Ожидается:** `202 → Applied`; `GET /api/v1/roles` возвращает
  `{"roles":[{id,name,description?,servers:[],limits?}],
  "servers":[{id,name,exclusive?,free?}],"stale":false}` и отражает
  изменения; применение пересматривает доступ к серверам; аудит.
  Сейчас `GET /api/v1/roles` возвращает пустые `roles`/`servers`.
- **Права:** `role:assign` (критический), чтение — `user:read`/роль admin (как
  определено UI).

### 2.5 Узлы

- **Клиент:** `action:"node:write"`, `owner_id:"cluster"`, `profile_id:"-"`
  (targetId = новый node ID), payload
  `{"id":"node-e","role":"Entry|Exit|Owner","address":"...","access":
  "public|exclusive|admin","protocols":["AmneziaWG",...]}`.
- **Ожидается:** `202 → Applied`; узел появляется в `GET /api/v1/nodes` с
  `id, role, address, access, protocols, profiles, online, api_rtt_ms?,
  error?`; после добавления доступна проверка доступности/регистрация.
  Сейчас `GET /api/v1/nodes` возвращает только заглушку текущего узла с
  `profiles:0, online:true` и `api_rtt_ms:null`.
- **Права:** `node:write` (критический), `node:read` (read).

### 2.6 Каскады

- **Клиент:** `action:"cascade:write"`, `owner_id:"cluster"`,
  `profile_id`: `cascade.id`, payload `{"exit_id":"node-b"}` (переключение
  Exit); ожидается `202 → Applied` только после Owner/runtime, без
  автоматического возврата на прежний Exit; `GET /api/v1/cascades` должен
  возвращать `id,name,entry_id,exit_id,protocol,mode,status,profiles_count,
  last_switch_at?,exits?:[{id,name,status}]`.
- Сейчас `GET /api/v1/cascades` возвращает пустой список; мутация не
  реализована.
- **Права:** `cascade:write` (критический), `cascade:read` (read).

### 2.7 Заявки на доступ

- **Клиент:** `action:"request:decide"`, `owner_id:"cluster"`,
  `profile_id`: `request.id`, payload
  `{"decision":"approve|reject","role?":"standard","reason?":"..."}`.
  Ожидается `202 → Applied`; статус `Approved|Rejected`, `decided_at`,
  `decided_by`, `reason`; при approve применяется выбранная роль/пересмотр
  доступа; аудит.
- **Read `GET /api/v1/requests`:** `[{"id","subject","username?","kind",
  "status":"New|Approved|Rejected","created_at","decided_at?","decided_by?",
  "reason?","requested_role?"}]`; сейчас пустой список.
- **Права:** `request:decide` (критический), `request:read` (read).

## 3. Биллинг и лимиты: billing:read/adjust, limit:read/write — **read/billing:read в v5, mutations вне релиза**

**Сейчас (v5):**

- grant actions `billing:read/adjust`, `limit:read/write`, `self:balance:read`
  добавлены и выпускаются (issuance проверен в E2E);
- `GET /api/v1/billing` в v5 проверяет grant `billing:read` и возвращает пустую
  форму `{"summary":{"balance":0,"currency":"RUB","breakdown":[]},"topups":[]}`
  (UI Биллинг скрыт как вне первого релиза);
- `POST /api/v1/session/commands` с `billing:adjust`/`limit:write` в v5 вне
  первого релиза возвращает `400 unsupported_action`; `/limits` маршрутов нет.

**Что использует клиент:**

- **Billing read:** `GET /api/v1/billing` → `{"summary":{"balance":<number>,
  "currency":"TRY", "next_charge_at?", "next_charge_amount?",
  "breakdown":[{label,percent,amount}]}, "topups":[{id,actor_id,amount,
  status:"Pending|Approved|Rejected",created_at,decided_at?,decided_by?,
  reason?,operation_id?}]}`. UI показывает баланс/структуру начисления,
  очередь пополнений и историю; валюта в UI — виртуальный «Траффик»
  (показывается как есть из `currency`). Grant: `billing:read`.
- **Billing adjust:** `action:"billing:adjust"`, `owner_id:"cluster"`,
  `profile_id`: `topup.id`, payload `{"decision":"approve|reject",
  "reason?":"..."}`. Ожидается `202 → Applied`: `Pending → Approved|Rejected`,
  `balance` изменяется на сумму только при `approve`, повтор идемпотентен,
  аудит; `403 forbidden` без `billing:adjust`; `403 stale_trust` без свежего
  доверия; `409` при повторном решении/конфликте версии. Grant:
  `billing:adjust` (критический).
- **Limits (self/admin):** клиентские scope `self:limit:read`,
  `self:balance:read`, `limit:read`, `limit:write` уже заявлены в
  `session.validActions` и фикстурах. Нужно определить контракт:
  - read `GET /api/v1/limits` (admin, grant `limit:read`) и/или
    `GET /api/v1/self/limits` (user, grant `self:limit:read`) с лимитами по
    ролям/пользователям (`{subject, limit_key, value, used?, source?}`);
  - mutation `action:"limit:write"` (owner cluster, payload `{subject?,
    role?, user_id?, limit_key, value}`) → `202 → Applied`, критический grant
    `limit:write`; либо явно исключить limit-действия из первого релиза и
    согласовать `validGrantActions`. Ни один UI-экран сейчас не вызывает
    limit-мутацию, но grant-константы и Web Admin ожидают эти scope.

## 4. Monitoring overview и прокси Collector — **исправлено в v5**

**Сейчас (v5):** `GET /api/v1/monitoring/overview` проверяет grant
`node:read`/`audit:read` и при `Monitoring: {CollectorURL, CollectorToken}`
проксирует Collector (verified `P10-REAL-09/11`); без конфигурации возвращает
прежнюю заглушку:

```json
{
  "collected_at": "<RFC3339>",
  "stale": true,
  "partial": true,
  "collector_available": false,
  "collector_error": "Collector API is separate",
  "sources": [],
  "zones": []
}
```

Collector (`avari-collector`) — отдельный сервис с собственным Bearer API
token (`GET /api/v1/monitoring/status|connectivity|history|alerts`, probe
ingest `POST /api/v1/monitoring/observations|heartbeat`), Node его не
проксирует; session cookie Node не действует на Collector.

**Что использует Web Admin** (`MonitoringPage`, E07-S05):

- `GET /api/v1/monitoring/overview` с session cookie и grant (нужен
  `node:read`/`audit:read` или новый `monitoring:read` — согласовать).
- Ожидаемая форма:

```json
{
  "collected_at": "2026-12-21T15:00:00Z",
  "stale": false,
  "partial": false,
  "collector_available": true,
  "collector_error": null,
  "sources": [{"id":"local|remote|external","name":"Local Probe",
               "status":"ok|unavailable","at":"...","error":null}],
  "zones": [
    {"id":"critical|warning|healthy","title":"...","checks":[
      {"id":"...","source":"Local|Remote|External|Entry|Datapath",
       "kind":"TCP|UDP|TLS|Process|Connectivity","target":"...","path":"...",
       "protocol":"AWG","result":"ok|failed|unknown|stale","at":"...",
       "freshness_seconds":120,"detail":"..."}]}
  ]
}
```

- При недоступности Collector: `200`, `collector_available:false`,
  `collector_error` с причиной, `stale/partial` согласованы, локальные
  источники/наблюдения всё равно отдаются; `503` — только если узел не может
  дать даже локальные данные. UI уже показывает отдельный баннер
  `data-testid="collector-unavailable"` и не скрывает локальные проверки.
- **Нужно в v3 (выбрать один вариант, предпочтителен A):** прокси
  Node→Collector с отдельным server-side credential (Node хранит адрес и
  сервисный токен Collector, браузеру токен не выдаётся):
  `GET /api/v1/monitoring/overview` выполняет агрегацию
  `status/connectivity/history/alerts` + локальных наблюдений и возвращает
  форму выше; ошибки Collector отражаются как `collector_available:false`
  (`503` не обязателен). Альтернатива — отдельный контракт браузерного
  доступа к Collector с короткоживущим токеном/прокси и CORS, но это
  противоречит текущей модели session-only Node.
- Дополнительно нужны `CheckDetails`-поля (источник, свежесть, путь, время)
  уже присутствуют в форме; UI «Детальная проверка» открывает sheet по
  `MonitoringCheck`.

## 5. Дефекты/пробелы, найденные на реальном E2E (запрос к A)

### 5.1 Потеря metadata профиля после rotate (`ProfileView` / `ProfileUserID`) — **исправлено в v4**

**Статус:** исправлено в `contracts/e06-v4` (`profile_metadata`, БД v8 + backfill); подтверждено `P10-REAL-08` (rotate admin/user, self-list/export). Ниже — исходное наблюдение.

**Наблюдение:** после успешной ротации профиля (`critical:rotate`, операция
`Applied`) `GET /api/v1/profiles` возвращает для этого профиля
`name == profile.id` (вместо исходного имени) и пустые `user_id`/`server_id`;
`ProfileUserID(profile.id)` пуст. Для пользовательского профиля это ломает
`GET /api/v1/self/profiles` (фильтр по `UserID` последней команды) и
`GET /api/v1/profiles/{id}/config` по session для роли `user` (`403`, потому
что `allowedProfile` сравнивает `ProfileUserID` с `sessionActor`). Причина в
`backend/internal/node/storage/profile_views.go`:
- `listProfileViews` берёт `name/route/user_id/server_id` из **последней**
  команды (`operations` ORDER BY rowid DESC), а `ProfileUserID` — оттуда же;
- команда `rotate` не содержит `Name/Route/UserID/ServerID`.

**Запрос:** хранить метаданные (имя, маршрут, user_id, server_id) в
`profiles`/отдельной таблице либо выбирать последнюю команду, содержащую
метаданные (`create`/`rename`), и возвращать их в `ProfileView`/`ProfileUserID`
после `rotate/revoke/block/unblock`; покрыть тестом `create → rotate →
list/self/export` для admin и user.

### 5.2 Межузловая репликация session-команд через Peers (`PendingCommand`) — **исправлено в v4**

**Статус:** исправлено в `contracts/e06-v4` (proto `PendingCommand` поля 9–12 + trustgrpc); подтверждено `P10-MULTI-REAL-02` (автодоставка `create` → Owner `Applied`, audit без `Denied`). Ниже — исходное наблюдение.

**Наблюдение на двух реальных `avari-node` (`node-a` API → owner `node-b`):**
- `POST /api/v1/session/commands` на `node-a` с grant owner `node-b` и
  `action:"create"` возвращает `202 AcceptedLocally`, операция сохраняется на
  `node-a`;
- `node-b` получает команду через gRPC `ListPendingCommands`, но
  `commands.Service.Submit` на владельце отвечает отказом; в
  `GET /admin/v1/audit/{operation_id}` на `node-b` появляются повторяющиеся
  записи `stage:"admission", outcome:"Denied"`; `GET /api/v1/operations/{id}`
  на `node-a` остаётся `AcceptedLocally` (не `Applied`);
- причина: `PendingCommand` в `backend/api/proto/avari/cluster/v1/trust.proto`
  и `transport/trustgrpc/transport.go` передаёт только
  `cursor, operation_id, profile_id, owner_id, protocol,
  expected_version, kind, signed_envelope`. Поля `Name`, `Route`, `UserID`,
  `ServerID` (и будущие поля команд) теряются, а `trust.Verifier.verifySessionScoped`
  сверяет payload с полным `profiles.Command` — создание профиля не проходит
  проверку на Owner.
- после отказа `node-a` и повторного входа на `node-b` клиент повторно
  отправляет ту же команду с тем же `OperationID` на `node-b` (владелец), и
  она применяется (`Applied`), профиль доступен для Owner export.

**Запрос:** передавать в gRPC полный `profiles.Command` (или добавить
недостающие поля в `PendingCommand` и заполнять/проверять их в
`trustgrpc`-клиенте и сервере) и не допускать повторных admission-попыток с
тем же `Denied` без backoff; операция, принятая на не-владельце, должна
становиться `Applied` на владельце через Peers без ручного перенаправления
клиента.

### 5.3 CORS для браузерных запросов к другому origin/Node — **исправлено в v4**

**Статус:** исправлено в `contracts/e06-v4` (`cors.go`: credentialed CORS и
`OPTIONS` для `Auth.TrustedOrigins`; недоверенный origin `403` без CORS).
Подтверждено `P10-REAL-01` и `P10-MULTI-REAL-01` без test-only proxy;
клиент перестал отправлять request-header `Cache-Control` (fetch
`cache: "no-store"` + `Cache-Control: no-store` ответа), чтобы проходить
allowlist v4. Ниже — исходное наблюдение.

Backend v2 не отдавал CORS-заголовки и не обрабатывал `OPTIONS`. В реальном
браузере `fetch` с `credentials:"include"` на другой trusted origin
(`https://node-b...`) блокировался, если frontend и API Node — разные origins
(в E2E v2 это решал только тестовый same-origin/CORS proxy).

### 5.4 Owner export при смене API Node и Node-локальной сессии

Сессия Node-локальна (v2); Owner export по session требует cookie на origin
владельца. На двух реальных узлах подтверждено: профиль, принадлежащий
`node-b`, после переключения на `node-b` и повторного входа экспортируется
непосредственно с owner origin; профиль, принадлежащий `node-a`, недоступен для
экспорта, пока `node-a` остановлен (данные/runtime на `node-a` сохраняются; VPN
не удаляется). Нужно подтвердить контракт v3: либо фронтенд перед экспортом
профиля чужого владельца обязан иметь сессию на origin владельца/повторно
войти туда, либо Owner export должен принимать короткоживущее delegation
proof от выбранного Node/`critical:export` grant (без проксирования секретов
через Node). Сейчас клиент использует прямой запрос к owner origin с текущей
cookie и корректно показывает `owner-unavailable/401` — до решения A это не
блокирует сценарий «профиль владельца доступен после входа на его Node».

### 5.5 Прочие read-формы v2/v4 — **реализованы в v5 для membership/trust/grants/roles/nodes; cascades/requests/billing пустые (вне релиза)**

- `GET /api/v1/monitoring/overview`, `/api/v1/billing`, `/api/v1/cascades`,
  `/api/v1/requests`, `/api/v1/roles` возвращают заглушки; `GET
  /api/v1/nodes` — один synthetic узел; `GET /api/v1/grants` — grants только
  текущего актора; `GET /api/v1/membership` — только `node_id`/`status`.
  Нужны полные формы из разделов выше либо явное решение об исключении
  раздела из первого релиза (тогда UI скрывает/помечает раздел, а не
  показывает пустую сводку как рабочую).
- `GET /api/v1/trust` не отдаёт `checkpoint_version`/`authority`; `stale`
  после успешного checkpoint должен быть `fresh:true`.

## Воспроизведение наблюдений

- Одноузловой реальный E2E: `node tests/e2e/run-real.mjs` (14/14 pass на
  `contracts/e06-v5`), свидетельства в
  [`client-release-evidence.md`](client-release-evidence.md).
- Двухузловой реальный E2E: `node tests/e2e/run-real-multinode.mjs` (5/5 pass
  на `contracts/e06-v5`: два реальных origin + Node CORS без proxy,
  автодоставка `create` через Peers → Owner Applied, failover node-a→node-b,
  401 reauth, сохранение OperationID/статуса/черновика, Owner export). Логи и
  отчёт: `_docs/development/release/evidence/real-multinode-*`.
- Passkey E2E: `P10-REAL-08` в `run-real.mjs` (Chromium CDP virtual
  authenticator: регистрация, вход, step-up критического rotate в Web Admin,
  регистрация/вход в Web ЛК).
