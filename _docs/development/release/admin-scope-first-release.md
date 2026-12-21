# Admin-мутации первого релиза: статус, authority-handoff и условия публикации

[Контракт v8 (черновик)](e06-contract-v8-notice.md) · [Контракт v5](e06-contract-v5-notice.md) · [Evidence](evidence.md) · [Go/no-go](go-no-go-e08-s07.md)

Статус: **актуализировано по решению владельца** — ранее вынесенные за
первый релиз admin-мутации теперь входят в первый релиз и распределены по
потокам и контрактам:

| Область | Действия | Контракт / поток | Статус в этом срезе |
|---|---|---|---|
| Membership и доверие | `membership:write`, read `/membership` (расширенная форма) | `contracts/e06-v8`, поток Admin | Реализовано: доменный store/история, authority-signed `avari-membership-record-v1`, версии, отзыв блокирует ожидающие admin-операции и новые session-команды |
| Trust checkpoint | `trust:checkpoint` | `contracts/e06-v8`, поток Admin | Реализовано: challenge → offline authority подпись `avari-trust-checkpoint-v1` → проверка подписи/кластера/узла/challenge/TTL/монотонности через `trust.Freshness`; приватный ключ в Node не хранится |
| Grants | `grant:issue`, `grant:revoke` | `contracts/e06-v8`, поток Admin | Реализовано: authority-signed grant v3 + `avari-grant-event-v1`, валидация action/role/owner/profile/TTL, запрет self-admin эскалации, pending-операции при отзыве блокируются |
| Узлы | `node:write`, read `/nodes` (метаданные/статус/версия) | `contracts/e06-v8`, поток Admin | Реализовано: authority-signed `avari-node-record-v1` (Entry/Exit/Owner, адрес без userinfo/zone/URI-мусора, protocols), версии; identity enrollment/rotate/revoke и discovery-публикация остаются существующими authority-контурами |
| Каскады | `cascade:write`, read `/cascades` | `contracts/e06-v8`, поток Admin | Реализовано: доменный store каскадов/политик/Exit-пула, валидация `domain`/`domain-suffix`/CIDR/port/TCP-UDP и default `Cascade`, durable intent, `RuntimePort.ApplyCascade`/`ObserveCascade`, подтверждение только observation, reconciliation |
| Лимиты | `limit:write`, read `/limits`, `/self/limits` | `contracts/e06-v8`, поток Admin | Реализовано: версионированные лимиты role/user, реальное применение лимитов `profiles`/`keys` при создании профиля (персональный сужает ролевой), `409 limit_exceeded`, аудит; Web ЛК читает свои лимиты |
| Роли | `role:assign` | `contracts/e06-v6`, поток A | Ожидает merge v6; в этом срезе read-only / `400 unsupported_action` |
| Заявки | `request:decide` | `contracts/e06-v6`, поток A | Ожидает merge v6; в этом срезе раздел помечен ожиданием контракта |
| Биллинг | `billing:adjust` | `contracts/e06-v7`, поток Billing | Ожидает merge v7; в этом срезе раздел помечен ожиданием контракта |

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

## Что можно показывать в Web Admin

- Trust: membership/grants/checkpoint доступны для изменения в пределах grant
  критического действия; при ожидании authority-подписи UI показывает
  `AcceptedLocally` и handoff в карточке операции.
- Nodes: добавление/редактирование метаданных узла с подтверждением; статус
  операции `Pending/Applied/ошибка`, version в таблице.
- Cascades: раздел «Каскады» с созданием/редактированием/переключением Exit,
  статусом `Applying` до подтверждения runtime и понятными ошибками
  fail-closed/конфликтов.
- Limits: раздел «Лимиты» (роль/пользователь, ключ, значение, версия,
  использовано), изменение с подтверждением и оптимистичной версией.
- Вне scope этого среза: `request:decide`/`role:assign` (v6), `billing:adjust`
  (v7), `expires_at`/длительная изоляция, Desktop Admin/Mobile Client, v0.8
  M19–M23, импорт Avari Keys, реальный TMA QA/POC-006.

## Зависимость публикации контракта v8

На момент подготовки среза в `origin` есть только `contracts/e06-v1..v5`;
`contracts/e06-v6` (поток A) и `contracts/e06-v7` (поток Billing) ещё не
опубликованы. Поэтому ветка `feat/admin-mutations` сделана merge-friendly
поверх текущего `main`, тег `contracts/e06-v8` **не публикуется** до появления
v7: после `git fetch --tags` и merge/rebase на v7 (поверх v6) нужно
перепроверить отсутствие регрессий, затем выпустить `contracts/e06-v8` и
обновить [уведомление v8](e06-contract-v8-notice.md).

Реализовано в v5 и сохраняется: `block`/`unblock` профиля, grant-проверки
read-маршрутов, read-формы membership/trust/grants/roles/nodes, Collector proxy
для мониторинга, прямой Owner export на origin владельца, CORS для доверенных
origin.
