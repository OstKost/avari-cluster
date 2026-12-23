# Уведомление: контракт `contracts/e06-v8`

[Admin-scope](admin-scope-first-release.md) · [Контракт v6](e06-contract-v6-notice.md) · [Контракт v7](e06-contract-v7-notice.md) · [Evidence](evidence.md)

Статус: **выпущен `contracts/e06-v8` поверх полного `contracts/e06-v7`**
(полный v7 включает `contracts/e06-v6` с регистрацией, `request:decide` и
`role:assign`; `git merge-base --is-ancestor contracts/e06-v7 HEAD` = 0).
Ветка `feat/admin-mutations` содержит merge полного v7 (обновлённый тег `50b684f` с исправлением OpenAPI session/commands) и
реализацию admin-мутаций v8; проверки регрессий v5/v6/v7 и v8 пройдены,
см. [свидетельства](evidence/admin-mutations-v8.md).

## Реализованные действия (вместо `400 unsupported_action`)

Все действия — через существующий `POST /api/v1/session/commands`: session
cookie + `X-Avari-CSRF` + доверенный `Origin`, `grant` v3, критический grant и
свежий trust checkpoint (300 с) для критических действий. Строгий JSON,
идемпотентность по `operation_id` + digest payload + `expected_version`,
`202 AcceptedLocally` + `Location`, опрос `GET /api/v1/operations/{id}`.
Ответ операции может содержать безопасное `result` (включая
`pending_authority` handoff). Аудит — `GET /api/v1/audit?operation_id=...`,
без секретов/приватных ключей.

### 1. Membership (`membership:write`)

Payload (strict):
`{subject, role, status: "Active|Pending|Revoked|Expired", node_id?, note?, expires_at?, authority_event?}`.
Роль валидируется по типу субъекта (actor: `web-admin|desktop-admin|user|operator`;
node: `node|Entry|Exit|Owner`), `expected_version` — оптимистичная версия
membership, повтор с тем же телом идемпотентен, другое тело — `409 Conflict`.
Без `authority_event` операция остаётся `AcceptedLocally`, в `result` возвращён
`pending_authority.signing_payload` типа `avari-membership-record-v1`.
Authority-подписанное событие (JWS EdDSA от authority root; поля `typ`,
`cluster`, `operation_id`, `actor_id`, `subject`, `node_id?`, `version`, `role`,
`status`, `note?`, `expires_at?`, `issued_at`, `expires`) проверяется на
подпись/кластер/срок действия (≤24 ч) и точное совпадение с операцией/версией.
`Revoked`/`Expired` блокирует ожидающие admin-операции субъекта (статус
`Conflict`) и новые session-команды субъекта (`403 forbidden`). Read
`GET /api/v1/membership` сохраняет совместимость и добавляет
`subject, actor_id?, node_id?, role, status, key_fingerprint?, note?, version,
updated_at?, expires_at?`; узлы trust-реестра по-прежнему попадают в ответ.

### 2. Trust checkpoint (`trust:checkpoint`)

Payload: `{}` (handoff) или `{checkpoint: "<compact JWS>"}`.
Без токена Node вызывает текущий `trust.Freshness.Challenge()` и сохраняет
`result.pending_authority.{challenge, node_id, cluster}`. Офлайн authority
подписывает payload `trust.CheckpointPayload` типом
`avari-trust-checkpoint-v1` (CLI:
`avari-membership checkpoint -challenge <challenge> -ttl <...>`), доставляет
через `POST /admin/v1/admin/events` или существующий operator mTLS
`POST /admin/v1/trust/checkpoint`. Node проверяет подпись authority root,
кластер, узел, challenge, срок/TTL и монотонность истории через
`Freshness.Accept`; неподписанный/чужой/просроченный/replay checkpoint
отклоняется (`403`/`409`), затем операция становится `Applied`, а
`GET /api/v1/trust` отражает `fresh:true`, `checkpoint_version`, `valid_until`.
Приватный authority-ключ и challenge не покидают офлайн-контур/Node-память;
чекпоинт-токен не пишется в аудит.

### 3. Grants (`grant:issue`, `grant:revoke`)

`grant:issue` payload: `{actor_id, action, role, owner_id?, profile_id?,
not_after?, ttl_seconds?, grant_id?, grant?, event?}`. Валидируются
`validGrantActions`, совместимость роль/действие, owner/profile (`*` или ID),
TTL >0 и ≤30 суток, запрет выдачи admin-роли самому себе; `grant` —
authority-signed `avari-grant-v3`, `event` — `avari-grant-event-v1`
(`issue`, version 1). Без grant/event возвращается handoff
`signing_request` с предложенным `grant_id` (детерминированный по
`operation_id`), `not_after`; офлайн CLI `issue-session-grant` формирует
подписанный grant + event, доставка — `POST /admin/v1/admin/events` или
существующий `POST /admin/v1/grants`. `grant:revoke` payload
`{grant_id, event?}`; event — `avari-grant-event-v1` (`revoke`, version 2),
привязанный к точному grant token; без event — handoff. После отзыва grant
`revoked:true` в `GET /api/v1/grants`, отзыв действует на новые команды
(существующий verifier/Owner re-check) и переводит ожидающие admin-операции с
этим `grant_id` в `Conflict`. Дубликат issue/revoke — `409`, неизвестный grant
— `404`.

### 4. Узлы (`node:write`)

Payload: `{id, role: "Entry|Exit|Owner", address, access:
"public|exclusive|admin", protocols: [...], authority_event?}`.
`expected_version` — версия metadata узла (0 для нового). Адрес строго
валидируется (hostname/IPv4/IPv6 без zone, host:port без userinfo, схемы,
path/query/fragment и мусора; лимиты длин), protocols — допустимый
непустой уникальный набор (`AmneziaWG`, `Hysteria 2`, `Mieru` и их
runtime-алиасы; `VLESS + REALITY` временно отклоняется с 23.12.2026).
Authority-подписанное событие
`avari-node-record-v1` (`node_id`, `version`, `role`, `address`, `access`,
`protocols`, `operation_id`, `actor_id`, сроки) проверяется и применяется
только при точном совпадении с handoff. Read `GET /api/v1/nodes` объединяет
метаданные с trust-реестром и отдаёт `id, role, address, access, protocols,
profiles, online, status, version, error?`. Identity enrollment/rotate/revoke
(TLS/result keys) остаётся отдельным authority-событием
`avari-node-event-v1` (operator mTLS `/admin/v1/membership`); discovery
публикуется существующим подписанным `Directory`/`/admin/v1/discovery` и не
подменяется неподписанным node:write.

### 5. Каскады (`cascade:write`)

Payload создания/редактирования: `{name, entry_id, exit_id, protocol:
"AmneziaWG|Hysteria 2|Mieru" (awg/hy2/mieru), mode: "Double Hop", policy?:
{version, rules:[{kind, value, action: "Direct|Cascade"}]}, exits?:
[{id, priority, enabled?}]}`; переключение (command.profile_id = cascade id):
`{exit_id, force?}`. Валидируются ID, дубли, приоритеты 1..1000, protocol,
version/policy version, правила `domain`, `domain-suffix`, `ip-cidr`, `port`, `transport` TCP/UDP; неизвестные правила/политики
отклоняются (`400`), default-действие — `Cascade` (fail closed). `force`
допускается только для явного break-glass переключения и требует
подтверждения/аудита. Durable intent сохраняется до вызова runtime; применяется
`RuntimePort.ApplyCascade`, подтверждение — только по `ObserveCascade`
(версия, policy version, статус, активный Exit). При недоступности/потере
наблюдения операция остаётся `Applying`, reconciliation повторяет только
наблюдение/идемпотентный Apply; конфликт версии/OperationID/нездоровый Exit —
`409`/`Conflict`. Read `GET /api/v1/cascades` возвращает реальные записи:
`id,name,entry_id,exit_id,protocol,mode,status,profiles_count,last_switch_at?,
version,policy_version,policy?,exits[{id,name,priority,enabled,status}]`.

### 6. Лимиты (`limit:write`, `limit:read`, `self:limit:read`)

- `GET /api/v1/limits` (grant `limit:read`): `{limits:[{subject_type:
  "role|user", subject, role?, user_id?, limit_key, value, version, updated_at,
  used?}], stale:false}`.
- `GET /api/v1/self/limits` (grant `self:limit:read` или `limit:read`):
  применимые лимиты пользователя/роли с `used` для профильных ключей.
- `limit:write` payload: `{role?, user_id?, limit_key, value:
  0..1000000, expected_version}` (ровно один из role/user_id, ключи
  `profiles|keys|requests`), критический grant + свежий trust, версия
  проверяется оптимистично, аудит.
- Реальное применение: ключи `profiles` и `keys` проверяются при
  `create`/`critical:create`/`self:profile:create`; эффективный лимит —
  минимум из персонального и ролевого (персональный только сужает ролевой);
  при превышении — `409 limit_exceeded` + аудит. `requests` зарезервирован под
  контракт заявок v6.

## Authority event delivery

Новый operator/signed маршрут:
`POST /admin/v1/admin/events` (`Content-Type: application/jose`, одна
компактная JWS в теле, ≤64 KiB). Принимаются типы
`avari-membership-record-v1`, `avari-node-record-v1`, `avari-grant-event-v1`,
`avari-trust-checkpoint-v1`; подпись проверяется pinned authority public key.
Существующие `POST /admin/v1/grants`, `/admin/v1/membership`,
`/admin/v1/trust/checkpoint`, `/admin/v1/trust/challenge`,
`/admin/v1/discovery` сохранены. Для подписи JSON membership/node record
добавлена CLI-команда `avari-membership sign-json -record-type <typ>
-record-file <file> -cluster <cluster> -authority <key>` (приватный ключ
читается только из защищённого `0600` файла и в Node не передаётся).

## Совместимость и ограничения

- Все изменения аддитивны к v5: существующие поля/маршруты/статусы не
  ломаются; `block/unblock`, profile/Owner export, catalog, auth/session,
  passkey/TMA и CORS сохранены.
- `request:decide`, регистрация/одобрение заявок и `role:assign` приходят из
  полного `contracts/e06-v6`; клиентский срез потока B реализовал UI заявок
  (роль `user` и baseline grants, обязательная причина отклонения) и UI
  назначения ролей (`user ↔ web-admin`, `desktop-admin` вне 1-го релиза),
  подтверждено реальным E2E (`P10-REAL-14/15`, `P10-MULTI-REAL-06`).
- Биллинг v7 (`self:billing:pay/snooze`, `billing:review/adjust/configure`,
  `/self/billing`, `/billing`, `/billing/payments/{id}`, `/billing/audit`)
  сохранён без изменений контракта; `billing:adjust` больше не возвращает
  `unsupported_action`. `GET /api/v1/billing` и UI Web Admin/Web ЛК «Оплата»
  работают в v7-срезе; v8 добавляет к ним limits/self-limits.
- Вне scope: `expires_at`/предел длительной изоляции (post-RC), Desktop
  Admin/Mobile Client, v0.8 M19–M23, импорт Avari Keys, реальный TMA QA/POC-006.
- Клиентский поток B перепрогнал реальный E2E на `avari-node` с
  authority-подписью и fake Unix runtime gate: **1 узел 19/19**, **2 узла 7/7**
  (`P10-REAL-16`, `P10-MULTI-REAL-07`: membership/trust checkpoint handoff и
  signed checkpoint, grant issue/revoke granting/signing_request, node:write,
  cascade:write с ApplyCascade/ObserveCascade, limit:write/read, stale_trust 403,
  conflict 409, invalid 400, аудит); fixtures E2E **21/21**, SDK **30/30**,
  UI **6/6**. Live runtime/VM для каскадов остаётся отдельным свидетельством
  E05; приватный authority-ключ в Node не передаётся. Биллинг v7 сохраняет
  собственные свидетельства потока Billing (15/15 + 5/5).
