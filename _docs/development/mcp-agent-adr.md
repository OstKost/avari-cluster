# ADR-038 · MCP-доступ для агентов пользователей и администраторов

Статус: **Принято владельцем 23.12.2026** для отдельного post-RC релиза **1.3.0** (после 1.2.0). W1 — read-only ядро, выдача/отзыв токенов и контракт v14 — реализованы 24.12.2026; W2 — rate limit `429`, durable pending-действия, `prepare_*` (user create; admin approve/reject заявок), operator mTLS-подтверждения и inline-кнопки в Telegram-боте — реализованы 24.12.2026. Экспорт и UI/SDK остаются отдельными задачами релиза.
Дата: 2026-12-23 (уточнено 2026-12-24).
Связанные документы: [Security ADR](security-adr.md), [Client Connection ADR-037](client-connection-adr.md), [M01 trust](../modules/M01-trust.md), [M03 accounts](../modules/M03-accounts.md), [M10 transport](../modules/M10-transport.md), [M14 MCP](../modules/M14-mcp-agent-access.md), `_docs/development/release/post-rc-decisions.md`, `_docs/development/release/e06-contract-v14-notice.md`, [план релиза](release/mcp-agent-release-plan.md).

## 1. Контекст

В приложении уже есть:

- роли аккаунтов **`admin`** и **`user`** (исторические `web-admin`/`desktop-admin` мигрируют в `admin`); права обычных действий определяются серверной политикой `trust.RoleAllows(role, action)`, а не per-action grant;
- Node-локальные сессии Web ЛК/TMA/Admin (cookie `__Host-avari_session`, доверенный `Origin`, `X-Avari-CSRF`), привязка Telegram (`telegram_bound`, `POST /api/v1/self/telegram/link`, уникальный `telegram_user_id` в `auth.db`);
- свежесть trust для критических действий (`TrustMaxAge` 5 минут), аудит без секретов, Operator mTLS;
- Telegram-бот `cmd/avari-bot` с исходящим polling, operator mTLS и admin-командами `/trust`, `/trust_refresh`, `/requests`, `/approve`, `/reject`;
- контракт **v13** (OpenAPI + уведомления v4–v13, тег контракта не создавался) и публичный релиз **1.2.0**.

Текущая роль `user` имеет действия `self:profile:read`, `self:profile:create`, `self:profile:export`, а также billing/limits/requests-чтение; действий `rotate`/`revoke`/`block`/`unblock` для самостоятельного пользователя в политике ролей нет. Роль `admin` имеет административные действия, включая `request:read`, `request:decide`, `node:read`, `trust:read`, `operation:read`, `audit:read`, а self-действий `self:*` у неё нет.

Требуется дать привязанным к Telegram пользователям и администраторам подключать своих MCP-агентов для чтения своих ключей и проверки серверов. MCP-клиент является недоверенным внешним клиентом и не должен получать обход существующих проверок прав, trust и аудита, а также видеть секреты в текстовом результате инструмента.

## 2. Решение

### 2.1. Релиз, топология и feature flag

- MCP-доступ выносится в **отдельный post-RC релиз 1.3.0** и не расширяет scope 1.2.0.
- MCP-сервер **встраивается в `avari-node`** как feature-flagged транспортный адаптер: пакет `internal/node/transport/mcp`, endpoint `POST /mcp/v1` на HTTPS API Node. Обработчик вызывает application-фасады (интерфейсы собраны в `cmd/avari-node/main.go`) и не обращается к SQL/Gate напрямую (`check-boundaries.sh` сохраняется).
- Конфигурация `avari-node` содержит блок `MCP` (`*mcpConfig`): `{"enabled":bool,"token_ttl_days":int}`. По умолчанию **выключен** (`enabled=false`), срок токена по умолчанию **90 дней**, допустимое значение `token_ttl_days` — 1..365 (0/отсутствие = 90). Неизвестные поля конфигурации по-прежнему отклоняются.
- При выключенном флаге `/mcp/v1` не имеет обработчика и отвечает `404 not_found` (`Cache-Control: no-store`); сессия/operator mTLS его не открывают. При включении путь проходит через HTTPS-обёртку Node без session/CSRF/operator-проверки и аутентифицируется только Bearer-токеном.
- Транспорт — **MCP Streamable HTTP** с JSON-RPC 2.0 (`POST /mcp/v1`, один JSON-RPC объект на запрос): `initialize`, `notifications/initialized` (и любые notifications без `id` → `202` без тела), `ping`, `tools/list`, `tools/call`. Ответы `application/json` с `Cache-Control: no-store`; SSE-стрим, `resources/*` и отдельный stdio-мост/`avari-mcp` процесс в v1 не реализуются. Лимит тела запроса — 256 KiB; неизвестные поля JSON-RPC-конверта и аргументов инструментов отклоняются; тело больше лимита → `413`.
- Ограничения эксплуатации: feature flag, лимит тела, таймауты HTTP-сервера Node, аудит и немедленный отзыв токена. **Реализовано в W2:** in-memory rate limit на bearer token (keyed by `token_id`, fallback `actor_id`; fixed window 60 запросов/минуту, настраивается только в тестах через `Options.RateLimitPerMinute`) с HTTP `429 {"error":{"code":"rate_limited","message":"too many requests"}}`, `Retry-After: 60`, `Cache-Control: no-store` и аудитом `mcp_tool_call` `Denied` `reason=rate_limited` без токена. Отдельные эксплуатационные метрики и стрим-лимиты остаются до включения на реальном узле.

**Отклонённая альтернатива:** отдельный `avari-mcp` gateway. Для одного Control Node он добавляет новый контракт делегирования прав, хранение/кэширование токенов, отдельные unit/конфиг/секреты/backup и риск расхождения проверок ролей/trust. Вынос допускается позже за тем же версионированным контрактом инструментов.

### 2.2. Аутентификация и токены

- Токен — **scoped bearer** (`Authorization: Bearer <token>`), привязан к аккаунту, набору MCP-scopes, сроку действия и статусу отзыва. Сырой токен — 32 случайных байта в base64url (43 символа, ≥256 бит), возвращается **один раз** при создании. В `auth.db` хранится только SHA-256 hex хеш (`token_hash UNIQUE`), метаданные `token_id`, `actor_id`, `name`, `scopes` (канонический JSON-массив), `created_at`, `expires_at`, `revoked_at`, `last_used_at`.
- Хранение — аддитивная таблица `auth_mcp_tokens` в `auth.db` (`CREATE TABLE IF NOT EXISTS`, FK `actor_id → auth_accounts ON DELETE CASCADE`, индекс по `actor_id`). Это не `node.db`, поэтому **`node_storage_schema`/`backend/packaging/release/compat.json` в W1 не меняются**.
- Токен выдаётся только **активному** аккаунту с **привязанным Telegram** (`status=active`, `telegram_user_id>0`). При смене роли, блокировке/отзыве/инактивации аккаунта или отвязке Telegram токен перестаёт действовать немедленно; отзыв токена также немедленный. Проверка выполняется при каждом запросе: revoked/expiry/аккаунт active/Telegram bound/совместимость scopes с текущей ролью, с обновлением `last_used_at`. Хелпер `CheckMCPTokenActive(ctx, actorID, tokenID, now)` добавлен для повторной проверки токена в будущих подтверждениях.
- Управление токенами доступно через существующую аутентифицированную сессию (cookie + доверенный `Origin` + `X-Avari-CSRF` на мутациях) для обеих ролей:
  - `GET /api/v1/self/mcp/tokens` — метаданные только своих токенов (`id`, `name`, `scopes`, `created_at`, `expires_at`, опциональные `revoked_at`/`last_used_at`, `active`), без сырого значения и хеша;
  - `POST /api/v1/self/mcp/tokens` `{"name":"...","scopes":[...]}` — `201 {"id","token","name","scopes","expires_at"}`; `name` 1..64 символов без управляющих; `scopes` непустой набор допустимых для текущей роли; без привязки Telegram — `403 telegram_required`; сырой токен только в этом ответе;
  - `DELETE /api/v1/self/mcp/tokens/{id}` — `204`; чужой/неизвестный токен — `404`; повтор идемпотентен.
  Эти маршруты являются self-account управлением credentials и не требуют `trust.RoleAllows` на `self:*` (у `admin` таких действий нет); допустимость scopes проверяется по роли. `Cache-Control: no-store` на всех ответах.
- **Scopes v1** (канонические константы в `internal/node/mcp`):
  - `user`: `profiles:read`, `profiles:write`, `profiles:export`;
  - `admin`: `servers:read`, `requests:read`, `requests:decide`, `operations:read`.
  Неизвестные, дублирующиеся и несовместимые с ролью scopes отклоняются при выдаче (`400 invalid_request`); набор нормализуется сортировкой. Токен не является ролью: на каждом `tools/call` сервер дополнительно проверяет `trust.RoleAllows(role, action)` и владение объектом.
- Аудит: `mcp_token_issue` и `mcp_token_revoke` (actor/outcome/detail `token_id=...` или причина отказа), `mcp_tool_call` на каждый `tools/call` с actor, именем инструмента, outcome `Allowed|Denied|Error` и безопасным detail (`profile_id`/`operation_id`/`request_id`/`node_id` или код ошибки). Сырые токены, хеши, пароли, конфигурация, Collector-токен и payload’ы секретов не попадают в аудит, логи, ошибки и ответы.
- Полноценный OAuth 2.1/DCR в v1 не реализуется; при необходимости поддержки внешних коннекторов, требующих OAuth, добавляется отдельным решением поверх той же модели токенов/scopes. Значения по умолчанию: TTL 90 дней, ручной отзыв/ротация через перевыпуск; список токенов с `last_used`.

### 2.3. Двухфазные операции и подтверждение в Telegram-боте (реализовано в W2)

- Любая мутация выполняется в две фазы:
  1. `prepare_*` проверяет токен, scope, роль, владельца, предусловия и создаёт durable pending-действие с `operation_id`, digest канонических параметров, человекочитаемым описанием и TTL (10 минут; константа `MCPPendingActionTTL`). Состояние профиля/системы не меняется. Идемпотентность по `(actor_id, operation_id)`: тот же digest возвращает существующее действие (pending или терминальный результат), другой digest — конфликт `409`/`conflict`.
  2. Пользователь или администратор подтверждает действие inline-кнопкой в Telegram-боте. Node проверяет, что Telegram ID привязан к аккаунту-инициатору (`telegram_user_id`), действие не истекло и не отменено, digest совпадает, токен (`CheckMCPTokenActive`)/роль/аккаунт/scope всё ещё действительны, для критического действия есть свежий trust checkpoint (`Freshness.RequireFresh`). Только после этого действие исполняется существующим доменным/session pipeline со стабильным `OperationID`.
- Хранилище W2: аддитивная таблица `auth.db` `auth_mcp_pending` (`action_id`, `actor_id` FK cascade, `token_id`, `operation_id`, `tool`, `target_id`, `params_json` — только несекретные валидированные параметры, `params_digest` SHA-256 hex, `summary`, `status CHECK IN ('pending','executing','applied','accepted','rejected','failed','expired')`, `created_at`, `expires_at`, `notified_at`, `decided_at`, `decided_by`, `result_json`; индексы `(status, expires_at)` и уникальный `(actor_id, operation_id)`). `node_storage_schema`/`compat.json` не меняются.
- Атомарность: `DecideMCPPendingAction` в одной транзакции проверяет TTL и `telegram_user_id` аккаунта, затем reject сразу закрывает действие (`rejected`), approve переводит `pending → executing` с `decided_by=telegram:<id>`; `FinishMCPPendingAction` фиксирует `applied|accepted|failed`. Повтор того же решения по терминальному действию идемпотентен, противоположное решение/повтор во время `executing` — `409 conflict`; чужой Telegram ID (`<=0` или не совпадает) не меняет состояние (`403 forbidden`); истёкшее действие — `410 expired`. Аудит `mcp_action_prepare`, `mcp_action_confirm`, `mcp_action_result` без секретов/параметров.
- Исполнение подтверждений (operator mTLS, сессии не принимаются): `GET /admin/v1/mcp/confirmations/pending` (только `pending`, `notified_at=0`, не истёкшие, активные привязанные аккаунты; лимит 50; `no-store`), `POST /admin/v1/mcp/confirmations/{id}/notified` (`204`, идемпотентно; `404/409/410`), `POST /admin/v1/mcp/confirmations/{id}/decision` body `{"decision":"approve"|"reject","telegram_user_id":<positive int>}`. Approve `prepare_create_profile` перепроверяет токен/роль/scope, enforce profile limit и отправляет `self:profile:create` через `commands.BuildProfileCommand` и `Submitter.Submit` с envelope `["role:<role>", SessionCommandJSON, payloadJSON]` (та же семантика, что `/api/v1/session/commands`), результат `accepted` с `AcceptedLocally`. Approve `prepare_approve_request`/`prepare_reject_request` требует свежий trust и вызывает `AuthService.decideAnyRequest` (та же логика, что Admin/бот; `reason` обязателен для reject), результат `applied`. Ошибки: `400 invalid_request`, `403 forbidden/stale_trust`, `404 not_found`, `409 conflict`, `410 expired`, `503 unavailable`.
- Бот получает уведомления о pending-действиях через внутренний mTLS-контур (исходящий polling бота к Node, блок `mcp` в конфиге: `node_url`, `server_name?`, `ca_file`, `operator_cert_file`, `operator_key_file`, `request_timeout_seconds?`, `poll_interval_seconds?`), отправляет привязанному пользователю сообщение с inline-кнопками (`callback_query` `mcp:<action_id>:a|r`) и возвращает решение в Node; уведомление отмечается только после успешной отправки, in-memory guard предотвращает дубли. Бот не получает MCP-токены, не пишет их в логи и не является владельцем authority-ключа для Node; принимает callback только из личного чата с `from.id>0`, а ошибки Node показывает санитизированно.
- Для `request:decide` используется существующий admin-контур бота и требование свежего trust; authority-ключ остаётся у бота/офлайн-оператора, не у Node и не у MCP-агента. Отказ/истечение/повтор/чужой Telegram ID возвращают явную ошибку и не меняют состояние.
- Действия, требующие offline authority-подписи (`membership`, `grant`, `node`, `trust:checkpoint`), в v1 через MCP не исполняются: агент может только подготовить намерение/вернуть `pending_authority` и инструкцию, подпись остаётся у офлайн-оператора.
- В W1 `prepare_*`, pending store, `/admin/v1/mcp/confirmations*` и изменения бота не реализовывались; они реализованы в W2 (24.12.2026).

### 2.4. Экспорт конфигурации (следующая задача)

- Экспорт через MCP разрешён, но **только как файл конфигурации и/или PNG QR**.
- Запрещено возвращать профиль, ключи, credentials, конфигурацию текстом в `tools/call` и генерировать публичные/подключаемые ссылки (включая subscription-ссылки). В текстовом результате инструмента — только статус, `operation_id` и метаданные артефакта.
- `prepare_export_profile` → подтверждение в боте → одноразовый артефакт с коротким TTL. Доставка: MCP resource (`resources/read` с тем же bearer/scopes) и/или документ/фото в Telegram-боте. Аудит хранит только хеш/размер/TTL артефакта, не содержимое.
- Если MCP-хост передаёт бинарный результат в контекст LLM, секрет окажется у провайдера модели; поэтому доставка через бота/TMA является предпочтительной, а UI содержит явное предупреждение.
- В W2 экспортный инструмент/артефакт `prepare_export_profile` **не реализуется** (W3); scope `profiles:export` может быть выдан токену, но соответствующего инструмента в манифесте v2 пока нет.

### 2.5. Состав инструментов v1

**Реализовано в W1 (read-only) и W2 (prepare), актуальный манифест `backend/api/mcp/tools-v2.json` (`avari-mcp-tools-v2`, protocol `2025-03-26`); `backend/api/mcp/tools-v1.json` сохранён как исторический read-only манифест:**

Роль `user` (только свои объекты; для профильных read-инструментов нужен scope `profiles:read` и `trust.RoleAllows("user","self:profile:read")`):
- `get_me` — любой валидный токен: `{actor_id, role, telegram_bound:true, scopes}`;
- `list_profiles` — свои профили, включая pending self-service представления (`owner_id`, `stale`, `profiles`, `synced_at`, без секретов);
- `get_profile` (`profile_id`) — только свой профиль; чужой/отсутствующий — безопасный `not_found`;
- `get_availability` — та же безопасная проекция, что `GET /api/v1/self/availability`;
- `get_limits` — та же безопасная проекция, что `GET /api/v1/self/limits`;
- `get_operation` (`operation_id`) — статус/safe summary только своей операции (по `Command.UserID` или владельцу профиля).

Роль `admin` (административные read-only):
- `list_requests` / `get_request` (`requests:read`, `request:read`) — безопасная проекция заявок регистрации и сброса пароля (без паролей/хешей/секретов), опциональные фильтры `kind`/`status`;
- `list_nodes` / `get_node` (`servers:read`, `node:read`) — существующая безопасная проекция метаданных узлов (без секретов/Collector-токена);
- `check_servers` (`servers:read`, `node:read`) — read-only агрегат `{nodes, monitoring:{collector_available, partial, stale, collector_error?, sources, zones}, trust:{fresh}, checked_at}`; недоступность Collector → `collector_available:false`, ошибка не роняет инструмент; ошибка Collector санитизируется без URL/токена; stale trust → `trust.fresh:false`;
- `get_operation` (`operations:read`, `operation:read`) — статус/safe summary любой операции (Admin store или storage fallback).

`get_me` доступен обеим ролям с любым валидным токеном. `tools/list` фильтрует инструменты по роли и scopes токена; вызов недоступного инструмента — tool-level `isError:true` с `code:"forbidden"` и аудитом `Denied`; неизвестный инструмент — `code:"unknown_tool"`; неверные аргументы — `code:"invalid_request"`; доменные ошибки (`not_found`, `conflict`, `unavailable`) — `isError:true` с безопасным `{code,message}` и аудитом `Error`/`Denied`.

**Реализовано в W2 (`prepare_*`, без изменения доменного состояния до подтверждения):**
- `user` (`profiles:write`, `self:profile:create`): `prepare_create_profile` args `{operation_id? (1..128 valid id), name (1..128, без управляющих), protocol (канонический включённый: awg/hy2/mieru; VLESS+REALITY и алиасы отклоняются), route ("Direct"|"Double Hop"), server_id? (valid id), profile_id? (valid id)}`. Валидация через `commands.BuildProfileCommand`; `profile_id` при отсутствии детерминирован от `operation_id`; payload соответствует существующему `self:profile:create`. Возвращает `{action_id, operation_id, status:"pending", tool, summary, expires_at}`; лимит профилей проверяется на этапе подтверждения.
- `admin` (`requests:decide`, `request:decide`): `prepare_approve_request` args `{request_id, operation_id?}` и `prepare_reject_request` args `{request_id, reason (trimmed 1..512, обязателен), operation_id?}`. Заявка должна существовать (`ListRequests`) и быть в статусе `New`; иначе `not_found`/`conflict`. Возвращает тот же pending-view; `decideAnyRequest` при prepare не вызывается.
- Write-инструменты не видны в `tools/list` без соответствующего scope/роли; `additionalProperties:false` и строгий JSON; неизвестный tool/scope/role — по общим правилам.

**Запланировано на следующие задачи (не реализовано в W2):**
- `user` `prepare_export_profile` (W3) и доставка артефакта файлом/QR через `resources/read`/бота;
- `user` `prepare_rotate_profile`, `prepare_revoke_profile`, `prepare_block_profile`, `prepare_unblock_profile` **не реализуются и не экспонируются в этом релизе** (существующая политика не даёт пользователю этих действий; молча ослаблять её нельзя);
- UI/SDK управления токенами и подтверждениями (W4).
- `prepare_approve_request`/`prepare_reject_request` реализованы в W2 (см. выше); новые write-инструменты требуют следующей версии манифеста.

**Вне v1:** `role:assign`, лимиты, каскады, membership, grants, trust checkpoint, billing/admin-мутации и любые иные действия вне перечисленного. Манифест содержит только реализованные инструменты; при добавлении write/export инструментов создаётся следующая версия манифеста.

### 2.6. Контракты, данные и документация

- Версионируемый манифест инструментов и JSON Schema: `backend/api/mcp/tools-v2.json` (`avari-mcp-tools-v2`, 14 инструментов W1+W2; `tools-v1.json` — исторический read-only) + контрактный тест `TestToolsManifestContract`; изменение состава/scopes — новая версия манифеста.
- Новые HTTP-маршруты управления токенами и документация `/mcp/v1` добавлены в `backend/api/openapi.yaml` аддитивно, с уведомлением контракта [`e06-contract-v14-notice.md`](release/e06-contract-v14-notice.md) и обновлением [`client-contract-freeze.md`](client-contract-freeze.md). Тег контракта не создавался (текущий baseline — v13 поверх v4–v12). W2 добавляет внутренние operator mTLS-маршруты `/admin/v1/mcp/confirmations*` (в публичный OpenAPI не входят, как и существующие `/admin/v1/registrations`/`/admin/v1/telegram/link/claim`); изменение аддитивное, уведомление v14 дополнено.
- Аддитивные SQLite-таблицы в `auth.db` (`auth_mcp_tokens`, `auth_mcp_pending`) не требуют изменения `node_storage_schema`/`compat.json`; `CREATE TABLE IF NOT EXISTS` выполняется при открытии `auth.db` и совместим с существующими базами/rollback. Если на следующем этапе pending-действия или артефакты будут добавлены в `node.db`/`admin.db`, потребуется версионируемая миграция и обновление `compat.json`.
- Модульная карточка [M14-mcp-agent-access.md](../modules/M14-mcp-agent-access.md); обновлены [M03 accounts](../modules/M03-accounts.md), [M10 transport](../modules/M10-transport.md), карта `_docs/README.md`, реестр `_docs/v0.7/decisions.md` и матрица `post-rc-decisions.md`.
- Аудит и логи не содержат токены, хеши, параметры с секретами, содержимое конфигурации, приватные ключи, authority-ключи и Bot Token. Тесты и свидетельства — только синтетические данные.

### 2.7. Ошибки и security-инварианты

- `/mcp/v1`: отсутствующий/неверный/просроченный/отозванный/неактивный/непривязанный/несовместимый с ролью токен → `401 {"error":{"code":"unauthenticated"}}`; session cookie/CSRF и operator mTLS не принимаются; выключенный MCP → `404 not_found`.
- JSON-RPC protocol errors: parse error `-32700`, invalid request `-32600` (включая неизвестные поля конверта/неверный `jsonrpc`/trailing data), unknown method `-32601`, invalid params `-32602`; HTTP 400 для parse/invalid request, 415 для не-JSON `Content-Type`, 413 для превышения тела, 200 для JSON-RPC ошибок методов.
- Tool-level ошибки возвращают `isError:true` и безопасный JSON `{"error":{"code","message"}}` (коды `unknown_tool`, `forbidden`, `invalid_request`, `not_found`, `conflict`, `unavailable`), без внутренних деталей/секретов. Чужие профили/операции неотличимы от отсутствующих (`not_found`).
- Rate limit (W2): после bearer-аутентификации и до разбора тела; ключ — `token_id` (fallback `actor_id`), fixed window 60 запросов/минуту. Превышение → HTTP `429 {"error":{"code":"rate_limited","message":"too many requests"}}`, `Retry-After: 60`, `Cache-Control: no-store`, аудит `mcp_tool_call` `Denied` `reason=rate_limited`; разные токены не блокируют друг друга, следующее минутное окно сбрасывает счётчик.
- Operator-подтверждения (`/admin/v1/mcp/confirmations*`, W2): требуют operator mTLS (`operatorAllowed`), session-only отклоняется `403`; ошибки `400 invalid_request`, `403 forbidden`/`stale_trust`, `404 not_found`, `409 conflict`, `410 expired`, `503 unavailable`; повторы решений не исполняют действие дважды, истёкшие/чужие/отозванные не меняют доменное состояние.
- Один инструмент/один вызов не расширяет права роли: `trust.RoleAllows` проверяется на сервере при каждом вызове, владение объектом проверяется в backend-адаптере, `tools/list` лишь фильтрует отображение.

## 3. Последствия

- Публичная поверхность Node расширяется новым протоколом и долгоживущими токенами; компенсируется feature flag (по умолчанию off), scopes, аудитом, немедленным отзывом и `no-store`/лимитом тела. Rate limit и эксплуатационные лимиты должны быть добавлены до реального включения.
- MCP-изменения и протокольные обновления выходят вместе с релизом 1.3.0; смягчается версионируемым манифестом инструментов и возможностью выноса gateway позже.
- Появляется дополнительная интеграция Node↔бот для подтверждений; требуется отдельный mTLS-контур и тесты безопасности actor binding (этап 2).
- Экспорт файлом/QR не отменяет существующий Owner-origin export в Web/TMA; это дополнительный канал с теми же ограничениями «только Owner, без проксирования через другой Node».
- Требуется отдельная release-time проверка с реальным MCP-клиентом (Claude/ChatGPT/Cursor и т.п.) и evidence; зелёные unit/fixtures не доказывают совместимость живого клиента.

## 4. Открытые детали и статус (значения по умолчанию приняты)

1. Показ токена в боте: по умолчанию бот не печатает долгоживущий токен, а выдаёт одноразовую кнопку/код на создание в TMA/Web, где токен показывается один раз. Создание/показ токена прямо в боте — отдельное решение.
2. Срок жизни токена: 90 дней (настраивается `MCP.token_ttl_days`, 1..365), ротация через перевыпуск и ручной отзыв.
3. Доставка экспорта: MCP resource (файл + QR) и/или дублирование документом/фото в Telegram-боте; без публичных ссылок.
4. Минимальные проекции админских read-инструментов: ID/логин/имя заявителя, статус узлов/мониторинга/trust/операций; без паролей/хешей, payload’ов аудита и секретов.
5. Перенос ADR в `_docs/development/`, регистрация в реестрах и модульная карточка выполнены 24.12.2026; реализация этапов фиксируется в [плане релиза](release/mcp-agent-release-plan.md) и свидетельствах `_docs/development/release/evidence/`.

## 5. Совместимость и ожидаемые свидетельства

- W1/W2: `sh scripts/check-boundaries.sh`; `go test -race ./...`; `go vet ./...`; контрактные тесты OpenAPI и `TestToolsManifestContract` (`tools-v2.json` + исторический `tools-v1.json`), негативные/позитивные тесты токенов/MCP, pending store, actor binding, TTL/digest, идемпотентности/конфликтов, rate limit, operator endpoints и бота; сравнение `api/` с базовым коммитом (`scripts/check-compatibility.sh`). `node_storage_schema`/`compat.json` не менялись; `python3 -B scripts/release/test_release.py` не требуется, пока release-скрипты/конфиг не затронуты.
- W3/W4/W5: unit/race и E2E на синтетическом Node; redaction логов/аудита/ответов; реальный MCP-клиент с указанием версии/сценария/результата (или явное ограничение при отсутствии клиента); evidence в `_docs/development/release/evidence/` без секретов и реальных адресов.
- Негативные проверки обязательны: 401 (missing/bad/revoked/expired/unbound/inactive/role-mismatch), 403 (scope/role/foreign), 404 (disabled/MCP off, unknown/foreign object), 400/415/413 protocol limits, stale trust/Collector down в `check_servers`, отсутствие токенов/хешей/секретов в ответах/аудите/логах.
