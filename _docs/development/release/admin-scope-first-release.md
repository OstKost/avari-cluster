# Scope первого релиза: v6 (регистрация/одобрение/роли), v7 (Billing), v8 (Admin)

[Контракт v6](e06-contract-v6-notice.md) · [Контракт v7](e06-contract-v7-notice.md) · [Контракт v8](e06-contract-v8-notice.md) · [Evidence](evidence.md) · [Go/no-go](go-no-go-e08-s07.md)

Статус: **обновлено решениями владельца 21–22.12.2026** — в первый релиз
возвращены самостоятельная регистрация Web ЛК, одобрение заявки и назначение
ролей (`contracts/e06-v6`), биллинг/оплата (`contracts/e06-v7`, обновлённый тег `50b684f` с исправлением OpenAPI session/commands) и остальные
ранее вынесенные admin-мутации (`contracts/e06-v8`: membership, trust
checkpoint, grants, узлы, каскады, лимиты). Ветка `feat/admin-mutations`
содержит полный v7 поверх полного v6 и срез v8.

## В scope первого релиза

| Область | Действия | Контракт / поток | Статус |
|---|---|---|---|
| Регистрация/заявки | `POST /api/v1/auth/register`, `GET /api/v1/requests`, `request:decide` (approve/reject, baseline grants) | `contracts/e06-v6`, поток A | Реализовано и смержено; UI «Заявки» обновлён (роль `user`, обязательная причина reject) |
| Роли | `role:assign` (user ↔ web-admin, optimistic concurrency, no-escalation, отзыв сессий, аудит), `GET /roles` (`accounts[]`) | `contracts/e06-v6`, поток A | Реализовано и смержено; UI назначения ролей обновляет поток B (текущий матричный экран read-only и не подменяет `role:assign`) |
| Биллинг | `GET /api/v1/self/billing`, `GET /api/v1/billing`, `/billing/payments/{id}`, `/billing/audit`; `self:billing:pay/snooze`, `billing:review/adjust/configure` | `contracts/e06-v7`, поток Billing | Реализовано и смержено; UI Web Admin/Web ЛК обновлён |
| Membership и доверие | `membership:write`, read `/membership` (расширенная форма) | `contracts/e06-v8`, поток Admin | Реализовано: доменный store/история, authority-signed `avari-membership-record-v1`, версии; отзыв блокирует ожидающие admin-операции и новые session-команды |
| Trust checkpoint | `trust:checkpoint` | `contracts/e06-v8`, поток Admin | Реализовано: challenge → offline authority подпись `avari-trust-checkpoint-v1` → проверка подписи/кластера/узла/challenge/TTL/монотонности через `trust.Freshness`; приватный ключ в Node не хранится |
| Grants | `grant:issue`, `grant:revoke` | `contracts/e06-v8`, поток Admin | Реализовано: authority-signed grant v3 + `avari-grant-event-v1`, валидация action/role/owner/profile/TTL, запрет self-admin эскалации, pending-операции при отзыве блокируются |
| Узлы | `node:write`, read `/nodes` (метаданные/статус/версия) | `contracts/e06-v8`, поток Admin | Реализовано: authority-signed `avari-node-record-v1` (Entry/Exit/Owner, адрес без userinfo/zone/URI-мусора, protocols), версии; identity enrollment/rotate/revoke и discovery-публикация остаются существующими authority-контурами |
| Каскады | `cascade:write`, read `/cascades` | `contracts/e06-v8`, поток Admin | Реализовано: доменный store каскадов/политик/Exit-пула, валидация `domain`/`domain-suffix`/CIDR/port/TCP-UDP и default `Cascade`, durable intent, `RuntimePort.ApplyCascade`/`ObserveCascade`, подтверждение только observation, reconciliation |
| Лимиты | `limit:write`, read `/limits`, `/self/limits` | `contracts/e06-v8`, поток Admin | Реализовано: версионированные лимиты role/user, реальное применение лимитов `profiles`/`keys` при создании профиля (персональный сужает ролевой), `409 limit_exceeded`, аудит; Web ЛК читает свои лимиты |

## Authority-подпись и безопасный handoff

Node не хранит offline authority private key и не принимает неподписанное
изменение membership/grant/node/checkpoint. Для каждого такого действия:

1. Web Admin отправляет критическую session-команду (`cookie + X-Avari-CSRF +
   доверенный Origin`, критический grant, свежий trust checkpoint).
2. Если authority-подписанное событие не приложено к payload, Node валидирует
   намерение, сохраняет идемпотентную операцию (`AcceptedLocally`) и возвращает
   в `GET /api/v1/operations/{id}` поле `result.pending_authority` с точным
   подписываемым payload/challenge (без секретов и приватных ключей).
3. Офлайн-оператор authority подписывает payload (JWS EdDSA, `typ` из handoff)
   через `avari-membership` (grant/checkpoint) или `avari-membership sign-json`
   (membership/node record JSON) и доставляет токен через
   `POST /admin/v1/admin/events` (`application/jose`), а для checkpoint/grant
   также через существующие `POST /admin/v1/trust/checkpoint` и
   `POST /admin/v1/grants`.
4. Node проверяет подпись корневым публичным ключом, кластер, `operation_id`,
   привязку к сохранённому намерению, версию, сроки и (для checkpoint)
   challenge/TTL/монотонность истории. Только после этого операция становится
   `Applied`; факт и актор пишутся в аудит без секретов.

## UI Web Admin / Web ЛК

- Заявки v6: approve/reject (роль `user`, reason обязателен для reject).
- Роли: backend v6 `role:assign` и `accounts[]` доступны; UI назначения ролей
  обновляется потоком B, текущий матричный экран остаётся read-only.
- Биллинг v7: Web Admin (заявки, review, ручная запись, настройки, аудит) и
  Web ЛК «Оплата» (статус, реквизиты, snooze, подтверждение оплаты, история).
- Trust v8: membership/checkpoint/grants с подтверждением, pending authority
  handoff в карточке операции; узлы — add/edit metadata; каскады —
  create/edit/switch; лимиты — CRUD с optimistic version; Web ЛК читает
  `GET /api/v1/self/limits`.

## Вне scope первого релиза

`expires_at` профиля и предельный срок длительной изоляции (post-RC);
реальные 30-дневные измерения POC-006 (post-RC); Desktop Admin и Mobile Client;
v0.8 M19–M23; импорт/экспорт Avari Keys отменён (регистрация в v2 заново);
реальный Telegram QA TMA — release-time QA (не RC-блокер). В этой ветке также
не переписываются runtime/lock/journal/systemd-слои (зона потока `Nodes`).

## Публикация контракта v8

`contracts/e06-v6` и `contracts/e06-v7` опубликованы и смержены в ветку;
`contracts/e06-v8` опубликован поверх полного v7 после проверки отсутствия
регрессий (см. [notice v8](e06-contract-v8-notice.md) и
[свидетельства](evidence/admin-mutations-v8.md)).

Реализовано в v5 и сохраняется: `block`/`unblock` профиля, grant-проверки
read-маршрутов, read-формы membership/trust/grants/roles/nodes, Collector proxy
для мониторинга, прямой Owner export на origin владельца, CORS для доверенных
origin.
