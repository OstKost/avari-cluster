# Client contract freeze — E06-S05/S02/S04

[Карта документации](../README.md) · [Client Connection ADR](client-connection-adr.md) · [Security ADR](security-adr.md) · [POC-010](poc-010.md)

**Статус:** зафиксировано потоком B (клиенты) 21.12.2026 для начала Этапа 0–3; отправлено потоку A (Release) в Orca как запрос на подтверждение версии контрактов. Владелец OpenAPI/Proto/auth-схем — поток A. Backend-контракты в этой ветке не изменялись; расхождения ниже требуют PR потока A и уведомления потока B.

## Зафиксированные baseline и версии

| Артефакт | Версия / SHA | Комментарий |
|---|---|---|
| Рабочая ветка потока B | `feat/client-release` от `origin/main` `1b1a71c` | актуальные E02–E04, E03-S02, E08-S03 |
| OpenAPI в `origin/main` | `backend/api/openapi.yaml` `0.1.0-draft` | не содержит auth/session/self/admin маршрутов |
| OpenAPI в `origin/wip/v08-local` | commit `43464a4` | добавлены `auth/password/login`, `auth/tma`, `auth/logout`, `SessionCookie`, `CSRFHeader`, `GrantV3`, `SessionCommand`, статусы `Failed/Rejected`; остаётся draft |
| Security ADR | `43464a4:_docs/development/security-adr.md` | Argon2id, opaque-сессия `__Host-avari_session`, CSRF, grant v3, `avari-session-command-v1`, TMA initData/fallback |
| Фактическая реализация потока A | `work/platform-release` commit `34fcce4` + локальные правки `auth.go`/`main.go` в `/Volumes/KingstonM2/Projects/avari-cluster-platform` | реализованы `POST /api/v1/auth/password/login`, `POST /api/v1/auth/tma`, `POST /api/v1/auth/logout`, passkey challenge/login/register, `POST /api/v1/session/commands` с `{grant, command, payload}` и grant v3; SDK выровнен по этому контракту |
| Client Connection ADR | ADR-037 (утверждён 21.12.2026) | OQ-08 вариант B; Web Admin — основной контур; вход логин/пароль + passkey дополнительно; TMA initData/fallback |
| POC-010 fixtures | `_docs/development/poc-010/fixtures/*.json` | registry valid/expired/rollback/revoked, errors 401/403/stale-trust/owner-unavailable/no-trusted-nodes, tma initData cases |
| SDK | `@avari/client-sdk 0.1.0` | `packages/client-sdk` |

## Контракт, который потребляют приложения

### Discovery и доверенный реестр

- `GET /api/v1/node` → `{node_id}`. Используется для проверки identity до учёта RTT.
- `GET /api/v1/discovery` → `{payload, signature}` (base64). Подпись Ed25519 по ASCII `avari.discovery.v1\0` + decoded payload. Payload JSON: `{cluster, version, expires, nodes:[{id,url}], revoked?:[id]}`. Опционально делегированный ключ: `delegated_key` (base64url raw 32-byte Ed25519) и `delegated_signature` по `avari.registry-key-v1\0` + raw key + `\0` + cluster.
- Требования SDK: HTTPS-origin без пути (исключение только для явно разрешённого loopback в dev/test), запрет чужого cluster, expiry, rollback и same-version fork, исключение `revoked` до RTT, кэш последнего валидного реестра.

### Сессия, вход и CSRF

| Маршрут | Тело / ответ | Требования |
|---|---|---|
| `POST /api/v1/auth/password/login` | `{login, password}` → `{actor_id, role, csrf_token, node_id?, cluster?}`; `Set-Cookie: __Host-avari_session=...; Secure; HttpOnly; SameSite=Lax; Path=/` | 400/401/415/429; пароль и initData не логируются |
| `POST /api/v1/auth/tma` | `{init_data}` → тот же `SessionIssued` | Ed25519 на Node; fallback auth-сервис только без `signature`, неверная подпись — отказ без downgrade; 400/401/403/429 |
| `GET /api/v1/session` | `{actor_id, role, csrf_token?, node_id, cluster, grants[]}` | **требуется потоком A:** в `34fcce4` отсутствует; список grant/JWS для UI-гейтинга и `session/commands` клиент взять неоткуда; при 404 SDK сохраняет роль без grants и показывает ограниченный доступ |
| `POST /api/v1/auth/logout` | пустое тело, cookie + `X-Avari-CSRF` → 204 | отзывает Node-локальную сессию |
| `POST /api/v1/auth/passkey/login/challenge` | `{login}` → `{challenge_id, challenge, rp_id}` | **дополнительный** способ; реализовано в потоке A `34fcce4`; SDK вызывает challenge → WebAuthn `get()` → `/login` |
| `POST /api/v1/auth/passkey/login` | `{challenge_id, credential_id, client_data_json, authenticator_data, signature, user_handle?}` → `SessionIssued` | base64url без паддинга; UI показывает кнопку только при поддержке браузером/сервером, в fixtures отключена с причиной |

Сессия Node-локальна: cookie `__Host-`, не принимается на другом Node; после смены Node SDK проверяет `GET /api/v1/operations/session-probe` (достаточно 404/200 для принятой сессии): 401 → повторная аутентификация, 403 → отказ без автоматического повтора.

### Команды `avari-session-command-v1`

Клиент отправляет мутации `POST /api/v1/session/commands` с cookie сессии, `Origin` (выставляет браузер) и заголовком `X-Avari-CSRF`. Формат — как в OpenAPI потока A (`SessionCommandRequest`, commit `34fcce4`):

```json
{
  "grant": "<compact JWS avari-grant-v3 от authority>",
  "command": {
    "v": "avari-session-command-v1",
    "cluster": "cluster-id",
    "operation_id": "uuid",
    "actor_id": "admin-main",
    "grant_id": "grant-...",
    "action": "create",
    "owner_id": "node-a",
    "profile_id": "profile-...",
    "expected_version": 0,
    "payload_sha256": "<hex sha256 точных байт payload>"
  },
  "payload": { "protocol": "AmneziaWG" }
}
```

- `payload_sha256` — SHA-256 по точным JSON-байтам поля `payload`, без секретов. Сервер A (`session_commands.go`) проверяет digest по `json.RawMessage`; SDK вычисляет его по `JSON.stringify(payload)` и отправляет те же байты.
- `grant` — компактный JWS `avari-grant-v3`; в fixtures токен синтетический, в реальном API должен выдаваться сервером/authority (см. открытый вопрос 1 ниже).
- **Текущее ограничение реализации A (`34fcce4`):** `RegisterSessionCommands` принимает только `create`/`critical:create` (payload строго `{protocol}`), `revoke`, `rotate`/`critical:rotate`; списки профилей, административные/self-действия и чтение grants ещё не подключены. SDK отправляет расширенный payload (`name`, `route`, `user_id`, `owner_id`, `profile_id`) для UI-контракта; поток A должен либо принять эти поля, либо прислать финальный набор. UI-поля имени/маршрута не входят в текущую backend-модель профиля.
- Для не-профильных ресурсов `profile_id` содержит ID целевого ресурса (узел, каскад, пользователь, заявка) или `-` для создания/глобальных действий; `owner_id` — Owner/cluster scope.
- Ответ мутации: `202 {operation_id, status?, audit_id?}` + `Location: /api/v1/operations/{id}[?kind=catalog]`, либо `409` при конфликте OperationID/версии, `403` (включая `fresh trust required` для критических действий), `401`, `422`, `503`.
- Критические действия (`critical:create`, `critical:rotate`, `critical:export`, `node:write`, `cascade:write`, `request:decide`, `membership:write`, `trust:checkpoint`, `grant:issue`, `grant:revoke`, `role:assign`, `billing:adjust`, `limit:write`) требуют свежего trust checkpoint (пилотно 300 с), явного подтверждения в UI и аудита; UI-подтверждение не заменяет серверную проверку.
- `GET /api/v1/operations/{id}` (`?kind=catalog` для каталога): статусы `AcceptedLocally`, `Applying`, `Applied`, `Failed`, `Conflict`, `Rejected`; `422` для `Rejected`; `user_result` для каталога. Клиент хранит стабильный `OperationID` и повторяет запрос с тем же ID после смены Node.

### Профили, пользователи, административные и self-маршруты

| Область | Маршруты, которые вызывает SDK (`packages/client-sdk/src/api.ts`) | Статус в `origin/main` |
|---|---|---|
| Профили | `GET /api/v1/profiles` (список), `POST /api/v1/profiles`, `PATCH/DELETE /api/v1/profiles/{id}`, `POST /api/v1/profiles/{id}/rotate` | есть только POST/DELETE/rotate с подписанным конвертом и operator mTLS; списка/PATCH/сессионного формата нет |
| Каталог пользователей | `GET /api/v1/users?after&limit`, `POST/PATCH/DELETE /api/v1/users[/{id}]` | GET — signed catalog read; POST/PATCH/DELETE — signed catalog envelope + operator mTLS; session-формат не подключён |
| Membership/trust/grants | `GET/POST /api/v1/membership`, `GET/POST /api/v1/trust`, `POST /api/v1/trust/checkpoint`, `GET/POST /api/v1/grants`, `POST /api/v1/grants/{id}/revoke` | нет |
| Заявки/роли/узлы/каскады/биллинг | `GET /api/v1/requests`, `POST /api/v1/requests/{id}/decide`, `GET /api/v1/roles`, `PUT /api/v1/roles/matrix`, `GET/POST /api/v1/nodes`, `GET /api/v1/cascades`, `POST /api/v1/cascades/{id}/switch`, `GET /api/v1/billing`, `POST /api/v1/billing/topups/{id}/decide` | нет (backend E05/E07 в отдельных ветках) |
| Мониторинг E07-S05 | `GET /api/v1/monitoring/overview` | нет; ожидается после готовности E07-S03 API потока A |
| Аудит | `GET /api/v1/audit?operation_id=` | есть `/admin/v1/audit/{id}` за operator mTLS; session-маршрут нет |
| Прямой Owner export | `POST /api/v1/profiles/{id}/config/challenge` + `GET /api/v1/profiles/{id}/config` с `X-Avari-Owner`, `X-Avari-Challenge`; Owner origin определяется по подписанному реестру | есть за operator mTLS/ExportProof; session/Owner-proof для Web/TMA не подключён |
| Self (Web ЛК/TMA) | `GET/POST /api/v1/self/profiles`, `GET /api/v1/self/profiles/{id}`, `GET /api/v1/self/availability` | нет |

**Изоляция:** все расхождения сосредоточены в `packages/client-sdk/src/api.ts` и `packages/client-sdk/src/fixtures/`. UI-компоненты не знают transport-деталей. После подтверждения потоком A и merge его PR ожидается только замена путей/формата в адаптере и прогон `tests/e2e/run-real.mjs` (без изменений экранов).

### Матрица ошибок (fixtures POC-010)

| Ситуация | HTTP/условие | `AvariError.kind` | Поведение клиента |
|---|---|---|---|
| Сессия недействительна / истекла | 401 | `unauthorized` | повторный вход; черновик и OperationID сохраняются; после входа `resumePendingOperations` повторяет с тем же ID; автоматического повтора без входа нет |
| Нет прав / запрещённый объект | 403 | `forbidden` | отказ без автоматического повтора; UI показывает причину |
| Устаревшее доверие (критическое действие) | 403 `fresh trust required` | `stale-trust` | критическое действие отклонено; нужен trust checkpoint; UI показывает предупреждение |
| Конфликт OperationID/версии | 409 | `conflict` | предложить обновить объект; не повторять автоматически |
| Операция отклонена Owner | 422 | `rejected` | терминально, опрос остановлен |
| Owner недоступен при экспорте | 503 | `owner-unavailable` | явное временное состояние; секреты не кэшируются; не проксировать через другой Node |
| Нет доверенного Node | registry/startup | `no-trusted-nodes` | offline/recovery-состояние, сохранённые данные помечаются устаревшими |
| Ошибка сети/таймаут | network | `network` | счётчик последовательных отказов (порог 2); после подтверждения — предложение смены Node, без скрытой смены |

## Открытые вопросы к потоку A (до снятия блокеров E2E)

1. **Список grant/JWS:** добавить `GET /api/v1/session` (или иной контракт выдачи `avari-grant-v3` для актора/роли) — без этого Web/TMA после входа не могут собрать `POST /api/v1/session/commands` и скрыть/показать действия по grants.
2. **Discovery/node:** смонтировать `GET /api/v1/node` и `GET /api/v1/discovery` в `avari-node` (в `main.go` есть `publicPath`, но `PublicDirectory.Register` не вызывается — реальные ответы 404).
3. **Session commands:** расширить `payload` профиля (минимум `protocol`, требуется `name`/`route`/`user_id` или отдельный metadata-контракт), подключить списки `/api/v1/profiles`, `/api/v1/self/profiles`, каталог `/api/v1/users` через сессию, административные/self-действия и `GET /api/v1/audit`/monitoring.
4. **Owner export:** определить, как Web/TMA получает прямой доступ к Owner `config/challenge`/`config` при активном другом API Node (Owner-сессия/step-up proof) без проксирования секретов; текущие маршруты требуют operator mTLS/ExportProof.
5. **Passkey:** маршруты уже есть в `34fcce4`; подтвердить, что UI-кнопка доступна только при наличии passkey-credential у аккаунта, и добавить регистрацию passkey в настройках (сейчас клиент поддерживает вход по существующему passkey).
6. **Совместимость:** после merge ветки потока A в общий baseline поток B повторяет `tests/e2e/run-real.mjs` и обновляет свидетельства.

## Связанные артефакты

- [POC-010 отчёт](poc-010-report.md) и [клиентские свидетельства](release/client-release-evidence.md)
- `packages/client-sdk/README.md`, `apps/web-admin/README.md`, `apps/web-lk/README.md`, `apps/tma/README.md`
