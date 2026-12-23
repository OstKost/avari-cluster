# E06-S02/S04/S05 · Заморозка контрактов для потока B

Статус: **заморожено 2026-12-21** для потока B (клиенты, `feat/client-release`).
Источник истины: `backend/api/openapi.yaml` (OpenAPI 3.0.3, `info.version: 0.1.0-draft`)
в ветке `work/platform-release`, тег `contracts/e06-v1`.
Владелец записи в OpenAPI/Proto/auth/fixtures — поток A. Поток B не редактирует
эти файлы; любое изменение контракта — отдельный PR потока A с уведомлением
потока B.

## Что брать

- Ветка: `work/platform-release` (не `origin/main` и не `wip/v08-local`).
- Тег: `contracts/e06-v1` (SHA фиксируется тегом; см. `git show contracts/e06-v1`).
- OpenAPI: `backend/api/openapi.yaml`.
- Auth/сессия/CSRF/grant v3/TMA/passkey/Owner export: код и тесты в
  `backend/internal/node/auth/`, `backend/internal/node/transport/httpapi/`,
  `backend/internal/node/trust/grantv3.go`, `backend/cmd/avari-auth/`.
- Fixtures POC-010: `_docs/development/poc-010.md` и
  `_docs/development/poc-010/fixtures/*.json` (`errors.json`,
  `registry-valid.json`, `registry-expired.json`, `registry-rollback.json`,
  `registry-revoked-node.json`, `tma-initdata-cases.json`).
- Свидетельства серверной части: `_docs/development/release/evidence.md`,
  `_docs/development/release/poc-reports.md`.
- `wip/v08-local` содержит только ранние примитивы auth и v0.8 M19–M23; его
  OpenAPI неполный (нет каталога/части контрактов) — для клиентов не использовать.

## Реализованные HTTP-маршруты (backend на `work/platform-release`)

### Публичные и health

| Метод и путь | Доступ | Ответ |
|---|---|---|
| `GET /api/v1/node` | публичный, без клиентского сертификата | `200 {"node_id"}` |
| `GET /api/v1/discovery` | публичный | `200 {"payload","signature"}` (Ed25519 `avari.discovery.v1`); `503` если нет проверенного registry |
| `GET /live` | публичный | `204` |
| `GET /healthz` | публичный read-only | `204`/`503` (готовность runtime, пустое тело) |
| `GET /ready` | операторский mTLS **или** валидная session cookie | `204`/`503` |
| `GET /ready/runtime` | операторский mTLS **или** session cookie | `204`/`503` |
| `GET /ready/trust` | операторский mTLS (session wrapper также пропускает cookie) | `204`/`503` |

### Аутентификация Web Admin / Web ЛК / TMA

| Метод и путь | Доступ | Контракт |
|---|---|---|
| `POST /api/v1/auth/password/login` | публичный; `Content-Type: application/json`; `Origin` если передан должен быть доверенным | body `{login,password}` → `200 {actor_id,role,csrf_token}` + `Set-Cookie: __Host-avari_session=...; Secure; HttpOnly; SameSite=Lax; Path=/`; `Cache-Control: no-store`; `400/401/415/429` |
| `POST /api/v1/auth/tma` | публичный | body `{init_data}` → `200 {actor_id,role,csrf_token}` + cookie; Ed25519 проверяется на Node; `signature` при наличии обязательна (неверная → `403`, без downgrade); без `signature` допускается только настроенный fallback `cmd/avari-auth`; replay `query_id`/initData → `403`; `auth_date` старше 5 мин → `401`; несвязанный Telegram ID → `403` |
| `POST /api/v1/auth/logout` | session cookie + `X-Avari-CSRF` + доверенный `Origin` | `204` + очистка cookie; без сессии `401`; неверный Origin/CSRF `403` |
| `POST /api/v1/auth/passkey/login/challenge` | публичный | body `{login}` → `200 {challenge_id,challenge,rp_id}` |
| `POST /api/v1/auth/passkey/login` | публичный | WebAuthn assertion (base64url поля) → `200 {actor_id,role,csrf_token}` + cookie; ошибка `401` |
| `POST /api/v1/auth/passkey/register/challenge` | session cookie + CSRF + Origin | `200 {challenge_id,challenge,rp_id}` |
| `POST /api/v1/auth/passkey/register` | session cookie + CSRF + Origin | `201 {credential_id}`; `400/401/403/415` |

Пароли: только Argon2id-хеш; login rate limit 5 неудач/30 с (`429`);
сессия Node-локальная (cluster_id + node_id), idle 30 мин, absolute 8 ч;
cookie Max-Age = absolute TTL (8 ч). `actor_id`/`role` в ответе login — для
отображения; права определяются authority grant, а не ролью из UI.

### Команды Web/TMA в сессии и grant v3

`POST /api/v1/session/commands` — session cookie + `X-Avari-CSRF` + доверенный
`Origin`, body:

```json
{
  "grant": "<компактный JWS avari-grant-v3>",
  "command": {
    "v": "avari-session-command-v1",
    "cluster": "...",
    "operation_id": "...",
    "actor_id": "...",
    "grant_id": "...",
    "action": "create|revoke|rotate|critical:create|critical:rotate|...",
    "owner_id": "...",
    "profile_id": "...",
    "expected_version": 0,
    "payload_sha256": "<sha256 hex точных байтов payload>"
  },
  "payload": { "protocol": "awg" }
}
```

- Успех: `202 {"operation_id"}` + `Location: /api/v1/operations/{id}`.
- `payload_sha256` должен совпадать с SHA-256 точных байтов JSON `payload`;
  `actor_id` команды обязан совпадать с `actor_id` сессии.
- Реализованные действия: `create`/`critical:create` (`payload={"protocol":"..."}`),
  `revoke`, `rotate`/`critical:rotate`. Для критических действий (`critical:*`,
  `node:write`, `cascade:write`, `membership:write`, `trust:checkpoint`,
  `grant:issue/revoke`, `role:assign`, `request:decide`) требуется свежий trust
  checkpoint (300 с), иначе `403` без изменения состояния.
- Ошибки: `400` invalid/unsupported action, `401` нет/истекла сессия, `403`
  Origin/CSRF/actor/payload digest/просроченный/отозванный grant/нет прав,
  `409` конфликт OperationID/envelope, `415` не JSON.
- `grant` — JWS EdDSA с header `typ=avari-grant-v3` и JSON payload полей
  `typ,cluster,grant_id,actor_id,owner_id,profile_id,action,role,not_before,not_after`.
- Повтор с тем же `operation_id` и тем же payload идемпотентен; другое
  содержимое под тем же `operation_id` → `409 Conflict`.

### Профили, операции и Owner export (текущий статус)

| Метод и путь | Текущая реализация | Для потока B |
|---|---|---|
| `POST /api/v1/profiles` | операторский mTLS (или session wrapper), но body требует подписанный `envelope` v2/`avari-command-v1` | **использовать `/api/v1/session/commands`**, не этот маршрут |
| `DELETE /api/v1/profiles/{id}` | то же, подписанный envelope v2 | **использовать `/api/v1/session/commands`** (action `revoke`) |
| `POST /api/v1/profiles/{id}/rotate` | то же, критический grant v2 | **использовать `/api/v1/session/commands`** (action `critical:rotate`) |
| `GET /api/v1/operations/{id}` | операторский mTLS **или** session cookie | `200 {operation_id,status}`; статусы `AcceptedLocally` (Pending), `Applying`, `Applied`, `Failed`, `Conflict`; терминальный отказ Owner — `422 {"operation_id","status":"Rejected"}`; `404`, `403` |
| `GET /api/v1/operations/{id}?kind=catalog` | то же | статус операции каталога; `Applied` содержит `user_result:{user_id,version}`, `Rejected` → `422` |
| `POST /api/v1/profiles/{id}/config/challenge` | **только операторский mTLS** (проверяется peer cert), headers `X-Avari-Owner`; body пустой | `200 {"Nonce","Version"}`, `Cache-Control: no-store`; `400/403/404/421/429/503` |
| `GET /api/v1/profiles/{id}/config` | **только операторский mTLS** + `X-Avari-Owner` + `X-Avari-Challenge` + `Authorization: Avari <base64url proof>` | `200 application/octet-stream`, `Cache-Control: no-store`; `400/403/421/503` |

**Owner export:** только прямой запрос к Owner; не-Owner отвечает `421`;
чужая/отозванная версия/неверный proof → `403`; недоступный runtime/Owner →
`503`; ответ никогда не кэшируется. Секреты не проксируются через другие Node
и не попадают в логи/БД. **Сессионный (cookie + grant v3) вариант Owner export
для Web/TMA ещё не реализован** — это запланированный backend-срез; до него
клиентский SDK должен держать экспорт за интерфейсом и использовать mock/fixture
до появления маршрута.

### Каталог пользователей (E03-S02)

| Метод и путь | Текущая реализация | Примечание для SDK |
|---|---|---|
| `GET /api/v1/users`, `GET /api/v1/users/{id}` | операторский mTLS + одноразовый challenge `POST /api/v1/users/challenge` и подписанный `Authorization: Avari <base64url([nonce,grantJWS,proofJWS])>` (каталоговый grant `avari-catalog-grant-v1`) | Ответ `UserPage`/`UserDetail` со `stale`; это отдельный контракт каталога, не session grant v3 |
| `POST /api/v1/users`, `PATCH /api/v1/users/{id}`, `DELETE /api/v1/users/{id}` | body с `CatalogEnvelope` (`[grantJWS,commandJWS]`, `avari-catalog-command-v1`) | Для Web Admin через session+grant v3 пока не подключено — запланировано |
| `POST /api/v1/users/challenge` | операторский mTLS | одноразовый nonce 30 с, ёмкость 256 |

### Monitoring API (отдельный Collector, не Node)

Подаётся `avari-collector` (не проксируется Node):
- `POST /api/v1/monitoring/observations` — Bearer probe token, batch observations.
- `POST /api/v1/monitoring/heartbeat` — Bearer probe token.
- `GET /api/v1/monitoring/status|connectivity|history|alerts` — Bearer collector API token (read-only).
- `GET /healthz`, `GET /readyz` — без авторизации.

Для E07-S05 SDK нужен базовый URL Collector и отдельный API token (или
будущий проксирующий контракт); session cookie Node не действует на Collector.

### Admin-маршруты (не для браузерного SDK)

`/admin/v1/confirmed/{owner}/{id}`, `/admin/v1/audit/{id}`,
`/admin/v1/trust/challenge`, `/admin/v1/trust/checkpoint`,
`/admin/v1/catalog/epoch`, `/admin/v1/catalog/reconcile`,
`/admin/v1/membership`, `/admin/v1/grants`, `/metrics` — операторский mTLS
(сертификат оператора из `OperatorCert`), не session cookie. Поток B не должен
использовать их в Web/TMA.

## Формат ошибок и 401/403

- Auth/session endpoints возвращают `{"error":{"code":"...","message":"..."}}`
  (`AuthError` в OpenAPI).
- Остальные Node endpoints (profiles/users/operations/legacy) возвращают
  `{"error":"..."}` (`Error` в OpenAPI); monitoring — `{"error":"..."}`.
- `401` — только отсутствие/недействительность/истечение сессии или неверные
  учётные данные (повторный вход). `403` — отказ без автоматического повтора:
  недоверенный Origin, отсутствие/неверный CSRF, несовпадение actor/payload,
  просроченный/отозванный/недостаточный grant, чужая область, запрещённая
  операция. `409` — конфликт OperationID/версии; `415` — не JSON; `422` —
  семантическая ошибка/терминальный `Rejected`; `429` — rate limit; `503` —
  временная недоступность Owner/runtime/каталога/Collector.
- Клиент после смены API Node: `401` → повторная аутентификация; `403` → показать
  отказ, не повторять автоматически; черновик и `operation_id` сохраняются.

## Запланированные backend-срезы (появятся в `work/platform-release`)

Ниже — не реализовано на `contracts/e06-v1`; точные пути/схемы будут
зафиксированы отдельным PR потока A с уведомлением потока B:

1. Session+grant v3 endpoints для чтения/списка профилей (`profile:read`,
   `self:profile:read`), self-профилей TMA (`GET /api/v1/me/profiles` или
   согласованный аналог), block/unblock (`PATCH /api/v1/profiles/{id}`).
2. Session+grant v3 Owner export для Web/TMA (`self:profile:export`/
   `critical:export`) с сохранением прямого обращения только к Owner.
3. Session+grant v3 операции каталога пользователей (create/rename/delete)
   вместо catalog grant v1.
4. Read API для E07-S05 и/или проксирующий контракт Collector для Web Admin;
   сейчас доступен только Collector API с отдельным bearer token.
5. Web/TMA сценарии E2E и passkey UI — поток B; серверные контракты уже
   заморожены для auth/session/passkey/session-command.

## Правило изменений после заморозки

Любое изменение OpenAPI/Proto/auth-схем/OperationID/статусов/export/fixtures —
только PR потока A в `backend/api`/`backend/internal/node/transport`/`_docs/development/poc-010`
с явным уведомлением потока B и новой версией тега контракта
(`contracts/e06-v2`). Поток B результаты E2E привязывает к тегу/SHA контракта
и к фактическому SHA backend-сборки.

## Ревизия v2 (после запроса потока B)

Формат `POST /api/v1/session/commands` подтверждён: тело `{grant, command, payload}`,
`payload_sha256` — SHA-256 точных байтов JSON `payload`; `grant` — JWS
`avari-grant-v3`. Дополнительно подключено в `avari-node`:

- `GET /api/v1/node` и `GET /api/v1/discovery` смонтированы в `main.go`.
  `/api/v1/discovery` отдаёт только проверенный подписанный registry; без
  `Discovery`/опубликованного registry отвечает `503` (неподписанный реестр не
  выдаётся). Для стенда подписанный реестр передаётся в конфигурации
  `Discovery: {Payload: <base64 JSON>, Signature: <base64 Ed25519 sig>}` или
  публикуется оператором через `POST /admin/v1/discovery` (operator mTLS,
  `{"payload":"<base64>","signature":"<base64>"}`). Payload:
  `{"cluster":"lab","version":1,"expires":<unix>,"nodes":[{"id":"node-a","url":"https://127.0.0.1:28443"}]}`,
  подпись Ed25519 по `avari.discovery.v1\0 + payload`.
- `GET /api/v1/session` — session cookie; возвращает `actor_id, role, node_id,
  cluster, grants[]` (`grant_id, token, action, role, owner_id?, profile_id?,
  not_before, not_after, revoked?`). `csrf_token` в GET не возвращается (он уже
  выдан при входе и хранится только как хеш); SDK его не перезаписывает.
- `GET /api/v1/operations/session-probe` — `401` без сессии/оператора,
  `404` при принятой сессии или операторском mTLS (для SDK-проверки после
  смены Node).
- `GET /api/v1/profiles` (session, роль `web-admin`/`desktop-admin`) — список
  профилей с `id,name,owner_id,protocol,route,user_id?,status,version,
  operation_id?`; `status` = `Pending|Applied|Conflict|Failed|Revoked`.
- `GET /api/v1/self/profiles`, `GET /api/v1/self/profiles/{id}`,
  `GET /api/v1/self/availability` — только собственные профили пользователя
  (`user_id == actor_id`), 403 на чужой профиль.
- `GET /api/v1/audit?operation_id=...` — session; возвращает `{entries:[...]}`
  с `id,operation_id,actor_id,action,target,result,at,detail` (без секретов).
- `GET /api/v1/users`, `GET /api/v1/users/{id}` — session с ролью admin (или
  прежний operator mTLS + signed catalog read).
- `GET /api/v1/membership`, `/api/v1/trust`, `/api/v1/grants`, `/api/v1/nodes`,
  `/api/v1/cascades`, `/api/v1/requests`, `/api/v1/roles`, `/api/v1/billing`,
  `/api/v1/monitoring/overview` — session read-маршруты; billing/monitoring
  возвращают пустую/неполную сводку (v0.8/Collector не входят в этот срез).
- `POST /api/v1/session/commands` дополнительно принимает:
  - `create`/`critical:create`/`self:profile:create` с payload
    `{protocol, name?, route?, owner_id?, user_id?, profile_id?, server_id?}`
    (лишние поля по-прежнему отклоняются; `protocol` обязателен);
  - `revoke`/`critical:revoke`, `rotate`/`critical:rotate`;
  - `user:write` с payload `{name?, catalog_epoch}` для создания/переименования/
    удаления карточки каталога (Owner-узел; операция видна через
    `GET /api/v1/operations/{id}?kind=catalog`).
- Ошибки отказа по свежести доверия: `403` с кодом `stale_trust` и сообщением
  `fresh trust required` (SDK распознаёт как `stale-trust`).
- Owner export: `POST /api/v1/profiles/{id}/config/challenge` и
  `GET /api/v1/profiles/{id}/config` теперь работают и по session cookie
  (`web-admin`/`desktop-admin` — любой профиль; `user` — только свой профиль
  по `user_id`), с теми же `X-Avari-Owner`/`X-Avari-Challenge`, одноразовым
  challenge 30 с и `Cache-Control: no-store`. Прежний operator mTLS + proof
  сохранён.
- `GET /api/v1/auth/tma` с заведомо некорректным `init_data` без `hash` и
  `signature` возвращает `400`; неверная `signature` — `403` без downgrade.

**Что нужно добавить в стенд потока B (fixturegen/config), чтобы реальный
E2E прошёл:**

1. `Auth.TrustedOrigins` — origin Web Admin/ЛК/TMA (например
   `http://127.0.0.1:4173`); без него POST-сессии/логин с чужим Origin
   отклоняются.
2. `Auth.Accounts` — синтетические аккаунты (`admin@lab.invalid` роль
   `web-admin`, `user@lab.invalid` роль `user`); `PasswordHash` получить
   командой `go run ./cmd/avari-auth -hash-password` (пароль из stdin).
   `TelegramUserID` для TMA-аккаунта.
3. `Grants` — события выдачи `avari-grant-v3`, например через
   `avari-membership issue-session-grant -grant g -actor admin-main -role web-admin -node node-a -profile '*' -scope create -ttl 1h`
   (owner/profile `*` — wildcard; в `/api/v1/session` они отдаются пустыми).
   Для критических действий нужен принятый trust checkpoint (300 с).
4. `Discovery` — подписанный root-ключом реестр (см. формат выше) или
   `POST /admin/v1/discovery` после старта.

**Ещё не реализовано в backend (не блокирует auth/session/profiles/self/catalog
срез, но отмечено для следующих PR):** `block`/`unblock` профиля (возвращает
`400 unsupported_action`), session-мутации membership/trust/grants/roles/nodes/
cascades/requests/billing (нужны соответствующие доменные модули/ADR), реальный
прокси Collector для `monitoring/overview` (Collector API уже отдельный), и
полный UI-сценарий E2E на реальных Telegram-клиентах.


## Ревизия v3 (совместимость OpenAPI)

CI `oasdiff` отклонил добавление `Failed` в существующий `enum` ответа
`GET /api/v1/operations/{id}` (200) как breaking change для клиентов v1.
Контракт возвращён к базовому enum `AcceptedLocally|Applying|Applied|Conflict`;
терминальный отказ Owner по-прежнему `422 {"operation_id","status":"Rejected"}`.
`Failed` остаётся клиентским/локальным состоянием SDK и не приходит в ответе
200. Новые поля/маршруты/схемы (session/self/admin/Profile.status) аддитивны и
совместимость не нарушают.


## Ревизия v4 (исправления по реальному E2E потока B)

Тег: `contracts/e06-v4`. Основание — запрос потока B
`_docs/development/release/e06-contract-v3-request.md` и реальные E2E 11/11
(один узел) + 5/5 (два узла) на `contracts/e06-v2`.

- **CORS для доверенных origin.** Node отдаёт credentialed CORS только для
  `Auth.TrustedOrigins`: `Access-Control-Allow-Origin: <origin>`,
  `Access-Control-Allow-Credentials: true`, `Vary: Origin`; `OPTIONS`-preflight
  для `Content-Type`, `X-Avari-CSRF`, `X-Avari-Request`, `X-Avari-Owner`,
  `X-Avari-Challenge`, `Authorization` возвращает `204` (доверенный origin)
  или `403` (недоверенный). Незнакомый origin CORS-заголовков не получает.
  Клиент может ходить к API Node с другого доверенного origin без тестового
  proxy; same-origin развёртывание также поддерживается.
- **Метаданные профиля после rotate/revoke.** `name`, `route`, `user_id`,
  `server_id` хранятся в БД Node (схема v8, таблица `profile_metadata`,
  backfill из существующих операций) и возвращаются в `GET /api/v1/profiles`,
  `GET /api/v1/self/profiles`, `GET /api/v1/self/profiles/{id}` и Owner export
  (`ProfileUserID`) после `rotate`/`revoke`. Раньше после `critical:rotate`
  имя подменялось ID, а `user_id`/`server_id` терялись.
- **Межузловая репликация session-команд.** gRPC `PendingCommand`
  (`trust.proto`, поля 9–12) передаёт `name`, `route`, `user_id`, `server_id`;
  `trustgrpc` заполняет и проверяет их, поэтому `create` через не-владельца
  проходит проверку на Owner и применяется без ручного перенаправления клиента.
  Изменение proto аддитивно (buf breaking PASS).
- **Действия grant v3 / OpenAPI.** В `avari-grant-v3`, `SessionCommand` и
  OpenAPI добавлены `billing:read`, `billing:adjust`, `limit:read`,
  `limit:write`, `self:balance:read`, `critical:revoke`; критические действия
  единообразно требуют свежий trust checkpoint: `block`, `unblock`,
  `billing:adjust`, `limit:write` добавлены в `IsCritical` и
  `IsCriticalGrantAction`.
- **Что остаётся вне v4 (не реализовано в backend):** обработчики
  `block`/`unblock` профиля (по-прежнему `400 unsupported_action`),
  session-мутации и полные read-формы membership/trust/grants/roles/nodes/
  cascades/requests/billing/limits, прокси Collector для
  `/api/v1/monitoring/overview`, контракт Owner export при смене API Node.
  Это блокеры RC/следующих PR, перечисленные в запросе B; для UI разделы
  должны скрываться/помечаться, если не входят в scope релиза.


## Ревизия v5 (block/unblock, trust/read-срезы, Collector proxy)

Тег: `contracts/e06-v5`. Уведомление потоку B:
[e06-contract-v5-notice.md](e06-contract-v5-notice.md).

- **`block`/`unblock` профиля реализованы.** `POST /api/v1/session/commands`
  принимает `action:"block"|"unblock"` с payload `{profile_id?, access:
  "blocked"|"active"}`; оба действия критические (grant `block`/`unblock` +
  свежий trust checkpoint, иначе `403 stale_trust`), `expected_version`
  обязателен, версия увеличивается на 1. После `Applied` профиль в
  `GET /api/v1/profiles` имеет `status:"Blocked"`; после `unblock` —
  `status:"Applied"` (или `Pending` до runtime). `Blocked`-профиль не отдаёт
  Owner export (`403` на challenge/config), после `unblock` экспорт снова
  доступен. Runtime-адаптеры снимают доступ (AWG peer удаляется, Hy2/Mieru/
  VLESS credential деактивируется) и восстанавливают его при `unblock`;
  подписанный Owner result реплицирует флаг `blocked` (11 полей).
- **Read-маршруты проверяют grant action:** без сессии `401`, без активного
  grant `403 {"error":{"code":"forbidden"}}`. Маппинг: `/profiles` —
  `profile:read`; `/self/profiles*`, `/self/availability` —
  `self:profile:read` (или `profile:read`); `/audit` — `audit:read`;
  `/membership` — `membership:read`; `/trust` — `trust:read`; `/grants` —
  `grant:read`; `/nodes` — `node:read`; `/cascades` — `cascade:read`;
  `/requests` — `request:read`; `/roles` — `user:read`/`role:assign`;
  `/billing` — `billing:read`; `/monitoring/overview` — `node:read`/`audit:read`.
- **Read-формы:** `/membership` отдаёт узлы реестра с `node_id`, `subject`,
  `role:"node"`, `status`, `key_fingerprint` (SHA-256 SPKI); `/trust` —
  `fresh`, `valid_until`, `checkpoint_version`, `authority`; `/grants` —
  полный список для `web-admin`/`desktop-admin` и только свои grants для
  `user`; `/roles` — встроенная матрица ролей (`web-admin`, `desktop-admin`,
  `user`) и серверы из реестра; `/nodes` — узлы реестра и фактическое число
  профилей текущего узла.
- **`GET /api/v1/monitoring/overview` — Collector proxy.** При конфигурации
  `Monitoring: {CollectorURL, CollectorToken}` Node server-side запрашивает
  `status`/`connectivity` Collector с Bearer-токеном (браузеру токен не
  выдаётся) и возвращает `sources`/`zones` с `collector_available:true`; при
  недоступности Collector — `200`, `collector_available:false`,
  `collector_error`, локальные/пустые данные не маскируются под pass.
- **CORS/Origin:** credentialed CORS и preflight для `Auth.TrustedOrigins`
  (см. v4); тестовый CORS proxy больше не нужен.
- **Owner export при смене API Node:** подтверждён контракт Node-локальной
  сессии — экспорт выполняется на origin владельца после входа/переключения;
  delegation proof в первом релизе не вводится. Клиент показывает
  `owner-unavailable/401` и сохраняет данные/профили на узле.
- **Явно вне первого релиза backend (не pass):** session-мутации
  `membership:write`, `trust:checkpoint`, `grant:issue`, `grant:revoke`,
  `role:assign`, `node:write`, `cascade:write`, `request:decide`,
  `billing:adjust`, `limit:write` возвращают `400 unsupported_action`
  (нет доменных модулей/хранилищ; `trust:checkpoint` требует подписи
  офлайн-authority и остаётся operator mTLS потоком
  `/admin/v1/trust/challenge` + `/admin/v1/trust/checkpoint`). Чтение
  `/cascades`, `/requests`, `/billing` остаётся пустой формой с проверкой
  grant; `/limits` маршрутов нет; матрица ролей только для чтения; роли/адреса
  узлов в trust-реестре не хранятся. Эти пункты должны быть скрыты/помечены в
  UI или закрыты следующими PR до полного admin-среза v3.


## Admin-мутации: распределение по потокам (обновлено 22.12.2026)

Точный перечень и условия включения:
[admin-scope-first-release.md](admin-scope-first-release.md). Ревизия v5
остаётся базой для клиентов; ревизия v6 возвращает регистрацию/одобрение
заявок и `role:assign` (см. ниже). **Решением владельца 22.12.2026 остальные
admin-мутации возвращены в scope первого релиза и реализуются отдельными
потоками поверх v6:** billing/оплата в ЛК + минимальный billing review —
`contracts/e06-v7` (Billing); `membership:write`, `trust:checkpoint`,
`grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write` —
`contracts/e06-v8` (Admin, `feat/admin-mutations`). В v6 backend эти действия
пока возвращают `400 unsupported_action` до v8; теги v7/v8 нами не заняты.


## Утверждённые решения владельца (2026-12-21)

**Обновление координации 22.12.2026:** перечисленные ниже admin-мутации
больше не вынесены за первый релиз: `request:read`/`request:decide`/
`role:assign` реализованы в v6, billing/оплата в ЛК + минимальный billing
review — v7 (Billing), остальные (`membership:write`, `trust:checkpoint`,
`grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write`) — v8
(Admin). В v6 backend остальные пока `400 unsupported_action` до v8; см.
[admin-scope-first-release.md](admin-scope-first-release.md).

1. **Session-мутации админ-доменов** (`membership:write`, `trust:checkpoint`,
   `grant:issue/revoke`, `role:assign`, `node:write`, `cascade:write`,
   `request:decide`, `billing:adjust`, `limit:write`) вынесены за первый релиз
   (post-RC). Backend оставляет `400 unsupported_action`; клиентские разделы
   скрываются/помечаются ([admin-scope-first-release.md](admin-scope-first-release.md)).
2. **`expires_at` профиля и предельный срок длительной изоляции**
   (E02/POC-009) отложены в post-RC; в первом релизе не реализуются и
   зафиксированы как известное ограничение/вне scope, не RC-блокер.
3. **SLO E08-S02/POC-006 утверждён:** доступность **99.5% за 30-дневное окно
   наблюдения**. Реальные 30-дневные измерения остаются RC-блокером до
   накопления данных (внешний/временной блокер, не pass).


## Ревизия v6 (самостоятельная регистрация и одобрение заявок)

Тег: `contracts/e06-v6`. Уведомление потоку B:
[e06-contract-v6-notice.md](e06-contract-v6-notice.md). Фикстуры:
`_docs/development/poc-010/fixtures/registration-cases.json`.

- **Публичная регистрация:** `POST /api/v1/auth/register` body
  `{login,password,name?}` → `202 {"status":"Pending"}` без сессии; Argon2id,
  политика пароля (12–256, буквы + не-буква), rate limit, Origin/CORS,
  аудит без секретов, generic `202` для дубликата (анти-перечисление).
- **Вход до одобрения:** password/TMA/passkey login возвращают `403
  registration_pending` или `403 registration_rejected` без cookie/grants.
- **Заявки Web Admin:** `GET /api/v1/requests` (grant `request:read`) отдаёт
  self-registered заявки в форме `AccessRequest` (`New|Approved|Rejected`,
  `id`, `subject`, `username`, `name`, `kind:"registration"`, `created_at`,
  `decided_at`, `decided_by`, `reason`, `requested_role:"user"`).
- **Решение:** `POST /api/v1/session/commands` action `request:decide`
  (критический grant + свежий trust; owner `cluster` или wildcard; payload
  `{decision:"approve"|"reject",reason?,role?}`) → `202
  {"operation_id","status":"Applied"}`. Approve: Active + роль `user` +
  автоматические baseline grants `self:profile:read/create/export` и
  `self:limit:read`; reject: вход запрещён. Ошибки `400/403 stale_trust/404/
  409/503 registration_unavailable`.
- **Конфигурация:** `Auth.Registration.AuthorityKeyFile` (Ed25519 PKCS#8,
  0600, совпадает с `Root`) и опциональный `GrantTTL` (по умолчанию 30 дней)
  для автоматической выдачи baseline grants. Proto не менялся.
- **Назначение ролей `role:assign`:** `POST /api/v1/session/commands`,
  `action:"role:assign"`, `command.profile_id` — actor_id аккаунта,
  `command.owner_id:"cluster"`, `command.expected_version` (или
  `payload.expected_version`) — версия роли из `GET /api/v1/roles`
  (`accounts[].version`), payload `RoleAssignment {role:"user"|"web-admin"}`
  (`desktop-admin` → `400 invalid_role`). Критический grant + свежий trust;
  успех `202 {"operation_id","status":"Applied","role","version"}`; смена
  роли меняет `auth_accounts.role`, увеличивает `role_version`, отзывает
  сессии цели и пишет аудит `role_assign` без секретов. Запреты:
  self-change → `403 self_role_change_forbidden`, последний активный
  web-admin → `409 last_web_admin`, stale version → `409 conflict`,
  неактивный/неизвестный аккаунт → `409 account_not_active`/`404 not_found`.
  Старые grants другого role не возвращаются и не проходят role-aware
  проверки; новые admin grants автоматически не выдаются (без эскалации).
  `GET /api/v1/roles` дополнен `accounts[]` (`actor_id,login,name,role,
  status,version,self_registered`) и `roles[].assignable`
  (`desktop-admin=false`).
- **Billing:** billing-домен/маршруты в v6 не добавлялись; заглушка
  `/api/v1/billing` сохранена совместимой; следующий контракт
  `contracts/e06-v7` — за потоком Billing.
- **Вне v6 (но в scope первого релиза отдельными потоками):** остальные
  admin-мутации `membership:write`, `trust:checkpoint`, `grant:issue`,
  `grant:revoke`, `node:write`, `cascade:write`, `billing:adjust`,
  `limit:write` → в v6 backend `400 unsupported_action` до v8; v7 Billing —
  billing/оплата в ЛК + минимальный billing review; v8 Admin
  (`feat/admin-mutations`) — `membership:write`, `trust:checkpoint`,
  `grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write`.
  `request:read`/`request:decide`/`role:assign` — в v6.
