# Уведомление: упрощение авторизации — права по роли

Статус: **рабочее изменение 23.12.2026**, тег контракта `contracts/e06-v10` не создавался. Изменение меняет семантику авторизации обычных session-действий: источник прав — роль сессии и единая серверная политика, а не отдельный authority-signed grant на каждое действие.

## Что изменилось

- `GET /api/v1/session` возвращает `permissions: string[]` — эффективные действия текущей роли (`admin` — административные действия, `user` — только `self:*`). Поле `grants` остаётся deprecated для диагностики/совместимости и не используется для доступа.
- Read-маршруты и `POST /api/v1/session/commands` проверяют роль сессии через `trust.RoleAllows(role, action)`. Для отказа возвращается `403 {"error":{"code":"permission_denied","message":"permission denied","action":"..."}}`; неизвестная/неподходящая роль и чужой actor/role по-прежнему `403 forbidden`.
- `SessionCommandRequest`: обязательны только `command` и `payload`; `grant` принимается для совместимости старых клиентов и игнорируется. `SessionCommand` содержит `role`; `grant_id` стал необязательным.
- Критические действия (`IsCriticalGrantAction`: `critical:*`, `block/unblock`, `node:write`, `cascade:write`, `request:decide`, `membership:write`, `trust:checkpoint`, `grant:issue/revoke`, `role:assign`, `billing:adjust/review/configure`, `limit:write`) по-прежнему требуют свежий trust checkpoint (`403 stale_trust`) и подтверждение/аудит; authority handoff для membership/grant/node/checkpoint сохранён.
- Одобрение регистрации больше не требует `Auth.Registration` authority key и не выдаёт per-action baseline grants: одобренный аккаунт получает права роли `user` автоматически. Блок `Auth.Registration` (`AuthorityKeyFile`/`GrantTTL`) принимается только для совместимости старых конфигураций и игнорируется; делегированный registration key не требуется. Выдача точечных grants через `/api/v1/grants` и CLI остаётся доступной как legacy/диагностический контур, но не влияет на доступ.
- Owner-проверка session-команды принимает role-конверт `["role:<role>", commandJSON, payload]` и проверяет политику роли + свежий trust для критических действий.

## Совместимость

- Новые поля `permissions`, `role`, `action` аддитивны; новые клиенты не зависят от `grants`.
- Для старых клиентов, присылающих `grant`, сервер принимает тело, но авторизует по роли сессии. Клиенты, ожидающие, что отсутствие/истечение grant даст 403, получат доступ согласно роли — это намеренное изменение поведения.
- SDK: `AuthSession.hasPermission` / `AvariClient.hasPermission` (`hasGrant` оставлен deprecated-алиасом), `AuthSession.permissions`; `buildSessionCommand` включает `role`, тело команды `{command, payload}` без обязательного grant; `403 permission_denied` классифицируется как `forbidden` с сообщением «Недостаточно прав для действия <action>».
- UI: Admin/Web ЛК/TMA используют `permissions` из `/api/v1/session`; тексты «Отказ прав» заменены на «Недостаточно прав» с указанием действия/роли.

## Проверки

- Backend: `go test ./...`; контрактные тесты `internal/node/transport/httpapi`.
- Клиенты: `npm run verify`, `npm run e2e:fixtures`, `npm run e2e:web:keys`.
