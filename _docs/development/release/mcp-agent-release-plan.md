# План работ: MCP-агенты пользователей и администраторов (релиз 1.3.0)

Основание: [ADR-038](../mcp-agent-adr.md) (принято владельцем 23.12.2026; W1/W2/W3 — 24.12.2026, W4/W5 — 24.12.2026).
Релиз: отдельный post-RC **1.3.0** после публичного 1.2.0; не расширяет scope 1.2.0. `compat.json`/`node_storage_schema` не меняются (токены/pending хранятся в аддитивной `auth.db`; экспортные артефакты W3 — только в памяти процесса); `compat.json` обновлён до `release=1.3.0` с парами `1.2.1 -> 1.3.0` (`verified-synthetic`) и `1.3.0 -> 1.2.1` (`rollback: verified-synthetic`) при неизменной схеме 10.
Формат задач: Task Contract (результат, границы записи, AC, проверки, handoff).
Текущий baseline контракта: v13 (поверх v4–v12); W1 добавляет аддитивное уведомление [e06-contract-v14-notice.md](e06-contract-v14-notice.md) (дополнено W2/W3), тег контракта не создаётся.

## Итоговая последовательность

| Этап | Результат | Зависит от | Статус | Основные пути записи |
|---|---|---|---|---|
| 0 | ADR/решения/карточки/план в репозитории | — | Выполнено 24.12.2026 (W1) | `_docs/development/mcp-agent-adr.md`, `_docs/modules/M14-mcp-agent-access.md`, `_docs/v0.7/decisions.md`, `post-rc-decisions.md` |
| 1 (W1) | Ядро MCP: scoped bearer-токены в `auth.db`, session API управления токенами, Streamable HTTP `/mcp/v1`, read-only инструменты, аудит, манифест v1 | 0 | **Реализовано 24.12.2026** (read-only; см. AC-1) | `backend/internal/node/mcp/`, `backend/internal/node/auth/accounts/`, `backend/internal/node/transport/httpapi/`, `backend/internal/node/transport/mcp/`, `backend/cmd/avari-node/`, `backend/api/openapi.yaml`, `backend/api/mcp/tools-v1.json` |
| 2 (W2) | Rate limit/эксплуатационные лимиты и двухфазные мутации: `prepare_*` (user create; admin approve/reject requests), durable pending, подтверждение в Telegram-боте, исполнение через существующий pipeline | 1 | **Реализовано 24.12.2026** (см. AC-2) | `backend/internal/node/transport/mcp/`, `backend/internal/node/transport/httpapi/`, `backend/internal/node/auth/accounts/mcp_pending.go`, `backend/internal/telegrambot/`, `backend/cmd/avari-bot/`, `backend/api/mcp/tools-v2.json` |
| 3 (W3) | Экспорт файлом/QR: `prepare_export_profile` → подтверждение → одноразовый артефакт; без текста/ссылок; `resources/list`/`resources/read`; доставка документом/фото в боте; манифест v3 | 2 | **Реализовано 24.12.2026** (см. AC-3) | `backend/internal/node/mcp/export_artifact.go`, `backend/internal/node/transport/{httpapi,mcp}`, `backend/internal/telegrambot/`, `backend/api/mcp/tools-v3.json` |
| 4 (W4) | UI/SDK управления токенами: Web ЛК/TMA (`user`), Web Admin (`admin`), presets, показ токена один раз, список/отзыв, `/mcp` в боте, SDK и fixtures | 1–3 | **Реализовано 24.12.2026** (см. AC-4) | `packages/client-sdk/`, `packages/ui-react/`, `apps/web-lk/`, `apps/admin/`, `apps/tma/`, `backend/internal/telegrambot/`, fixtures/E2E |
| 5 (W5) | Приёмка, совместимость, release-time проверка реальным MCP-клиентом, evidence, релиз 1.3.0 | 1–4 | **Выполнено 24.12.2026** (W5a real E2E 20/20 + W5b release-prep/preflight/rehearsal; релиз `v1.3.0` опубликован 24.12.2026, workflow `Release` `51455115099`, assets/подпись проверены; ручной живой MCP-клиент и выкладка на серверы — release-time/владелец) | `tests/e2e/`, `_docs/development/release/evidence/`, `compat.json` (release 1.3.0; миграции `node.db`/`admin.db` не потребовались), документация |

Общие правила: не менять принятые OQ/ADR, trust boundary, grant/role policy и scope релиза молча; новые общие схемы/миграции/generated-файлы имеют одного владельца записи; секреты не попадают в логи, аудит, fixtures и evidence. Для доменных инвариантов, проверок полномочий, идемпотентности и переходов состояний — Red → Green → Refactor. MCP по умолчанию выключен (`MCP.Enabled=false`); включение на реальном узле допускается только после rate limit/эксплуатационных проверок и отдельного решения.

---

## Этап 0. ADR, решения и план в репозитории

**Результат:** ADR-038 перенесён в `_docs/development/mcp-agent-adr.md`; зарегистрирован в `_docs/v0.7/decisions.md` и `_docs/development/release/post-rc-decisions.md`; создана карточка `M14-mcp-agent-access.md`; обновлены `M03`, `M10`, `_docs/README.md`, `client-contract-freeze.md`; план соответствует фактическому коду, ролям `admin`/`user`, контракту v13 → v14 и релизу 1.3.0.

**Входы и границы:** `mcp-agent-adr.md`, `workflow.md`, `task-template.md`, `_docs/AGENTS.md`; код не меняется на этапе 0.

**Приёмка:**
- [x] AC-0.1. ADR и решение о post-RC scope отражены в реестре решений и матрице статусов без противоречий существующим документам.
- [x] AC-0.2. Описаны trust boundary токенов, actor binding Telegram ID, подтверждения, запрет секретов/ссылок и границы authority-операций; роли — `admin`/`user`; пользовательские write-инструменты ограничены `create`/`export` по действующей политике.
- [x] AC-0.3. Для каждого этапа 1–5 зафиксированы результат, границы, AC, проверки и handoff; W1 отмечен выполненным.

**Проверки:** `git diff --check`; проверка ссылок и карты `_docs/README.md`; ручное ревью владельцем архитектуры/безопасности.

---

## Этап 1 (W1). Ядро MCP в backend: токены и read-only инструменты

**Результат (реализовано 24.12.2026):**
- Конфигурация `avari-node`: `MCP *mcpConfig` (`{"enabled":bool,"token_ttl_days":int}`), по умолчанию disabled, TTL 90 дней, допустимо 1..365, неизвестные поля отклоняются; при disabled `/mcp/v1` → `404 not_found`.
- `auth.db`: аддитивная таблица `auth_mcp_tokens` (`token_id`, `actor_id` FK cascade, `token_hash UNIQUE`, `name`, `scopes`, `created_at`, `expires_at`, `revoked_at`, `last_used_at`); хранится только SHA-256 hex; сырой токен 32 случайных байта base64url выдаётся один раз. `node_storage_schema`/`compat.json` не меняются.
- Token service в `accounts`: issue только активному аккаунту с `TelegramUserID>0`, валидация scopes по роли (`user`: `profiles:read/write/export`; `admin`: `servers:read`, `requests:read`, `requests:decide`, `operations:read`), list/revoke own-only, authenticate с проверкой revoked/expiry/account active/Telegram bound/role scopes и обновлением `last_used_at`, helper `CheckMCPTokenActive` для будущих подтверждений; аудит `mcp_token_issue`/`mcp_token_revoke` без токена/хеша.
- Session API (cookie + `Origin` + `X-Avari-CSRF` на мутациях; доступно обеим ролям без `self:*` policy): `GET/POST /api/v1/self/mcp/tokens`, `DELETE /api/v1/self/mcp/tokens/{id}`; `403 telegram_required` без привязки; сырой токен только в `201`; `Cache-Control: no-store`; OpenAPI additive + `e06-contract-v14-notice.md`.
- Streamable HTTP JSON-RPC 2.0 `POST /mcp/v1` (`internal/node/transport/mcp`, интерфейсы wires в `cmd/avari-node/main.go`, без SQL/Gate): bearer-only аутентификация, `initialize` (`protocolVersion` `2025-03-26`, negotiation, `capabilities.tools`, `serverInfo avari-node/1`), notifications → `202`, `tools/list` фильтрация по роли/scopes, `tools/call`, JSON-ошибки, лимит тела 256 KiB, `Cache-Control: no-store`, аудит каждого `tools/call`.
- Read-only инструменты: user — `get_me`, `list_profiles`, `get_profile`, `get_availability`, `get_limits`, `get_operation` (свои); admin — `list_requests`, `get_request`, `list_nodes`, `get_node`, `check_servers`, `get_operation` (любая); `get_me` — любой валидный токен. `list_requests`/`get_request` используют безопасную проекцию `GET /api/v1/requests`; `list_nodes`/`get_node` — существующую проекцию узлов; `check_servers` переиспользует `ClientAPI.monitoringOverview`, санитизирует `collector_error` и отражает stale trust; секреты/Collector-токен не возвращаются.
- Манифест `backend/api/mcp/tools-v1.json` (`avari-mcp-tools-v1`, protocol `2025-03-26`) содержит только реализованные read-only инструменты; контрактный тест сверяет его с реестром.
- Не реализовано в W1 (следующие задачи): `prepare_*`/write, pending store, `/admin/v1/mcp/confirmations*`, изменения бота, экспорт файлом/QR/`resources/read`, rate limit (`429`) и эксплуатационные метрики, UI/SDK.

**Приёмка W1:**
- [x] AC-1.1. При `MCP.Enabled=false` endpoint недоступен (`404`); при включении валидный токен активного `telegram_bound` аккаунта получает только разрешённые его роли/scopes инструменты.
- [x] AC-1.2. Отсутствующий/неверный/просроченный/отозванный/непривязанный/неактивный/несовместимый с ролью токен → `401`; неверный scope/роль/чужой объект → `forbidden`/`not_found`; отзыв токена, смена роли и отвязка Telegram действуют немедленно. Rate limit `429` — вынесен в этап 2 (до включения на реальном узле).
- [x] AC-1.3. `list_profiles`/`get_profile` отдают только свои профили `user` (включая pending self-view); админские read-инструменты недоступны роли `user`; `check_servers` явно отражает недоступность Collector и stale trust без секретов.
- [x] AC-1.4. Аудит содержит actor/tool/operation/outcome/detail без значения токена, ключей и payload’ов секретов; миграция `auth.db` аддитивна (`CREATE TABLE IF NOT EXISTS`), upgrade/restart совместимы, `compat.json`/`node_storage_schema` не менялись.
- [x] AC-1.5. Manifest/JSON Schema и контрактные тесты покрывают каждый реализованный инструмент и коды ошибок; `tools/list` совпадает с манифестом.
- [x] AC-1.6. Новые маршруты OpenAPI и `/mcp/v1` задокументированы аддитивно, уведомление v14 и `client-contract-freeze.md` обновлены; существующие контрактные тесты проходят.

**Проверки W1 (фактические результаты — в `evidence/`):**
```sh
cd backend
sh scripts/check-boundaries.sh
go test -race ./...
go vet ./...
go test -race ./internal/node/transport/httpapi -run Contract
go test -race ./internal/node/transport/httpapi -run 'TestMCPToken|TestOpenAPIContract'
go test -race ./internal/node/transport/mcp ./internal/node/auth/accounts ./internal/node/mcp
sh scripts/check-compatibility.sh "$BASE_API"   # $BASE_API — api/ из базового коммита a74e8a5
```
Негативные тесты W1: `401` (missing/bad/revoked/expired/unbound/inactive/role mismatch), `403` tool/scope/role, `not_found` для чужих профилей/операций, `400/415/413` protocol/JSON/body limit, `404` disabled MCP, `check_servers` при недоступном Collector и stale trust, redaction аудита/ответов. Реальный MCP-клиент и rate limit в W1 не проверялись (этапы 2/5).

---

## Этап 2 (W2). Rate limit, двухфазные мутации и подтверждения в боте

**Результат (реализовано 24.12.2026):**
- Rate limit `429` в `internal/node/transport/mcp/handler.go`: in-memory fixed window 60 запросов/минуту на `token_id` (fallback `actor_id`), проверка после bearer-аутентификации до тела, `Retry-After: 60`, `Cache-Control: no-store`, JSON `{"error":{"code":"rate_limited","message":"too many requests"}}`, аудит `mcp_tool_call` `Denied` `reason=rate_limited` без токена; разные токены независимы; `Options.RateLimitPerMinute` для тестов.
- `auth.db` (аддитивно, `CREATE TABLE IF NOT EXISTS`, `node_storage_schema`/`compat.json` не меняются): `auth_mcp_pending` с `action_id`, `actor_id` FK cascade, `token_id`, `operation_id`, `tool`, `target_id`, `params_json` (несекретные параметры), `params_digest` SHA-256 hex, `summary`, `status` (`pending|executing|applied|accepted|rejected|failed|expired`), `created_at/expires_at` (TTL 10 минут), `notified_at`, `decided_at/decided_by`, `result_json`; индексы `(status, expires_at)` и уникальный `(actor_id, operation_id)`.
- Store-методы `accounts`: `CreateMCPPendingAction` (идемпотентность по actor+operation+digest, конфликт на другой digest, аудит `mcp_action_prepare` без параметров/секретов), `ListMCPPendingConfirmations` (только pending/unnotified/unexpired активных привязанных аккаунтов, ленивое истечение, unbound skip), `MarkMCPPendingNotified` (идемпотентно), `GetMCPPendingAction`, `DecideMCPPendingAction` (атомарный claim: чужой Telegram ID → `forbidden` без мутации; reject → `rejected`; approve → `executing` с `decided_by=telegram:<id>`; повтор/конфликт/TTL), `FinishMCPPendingAction` (`applied|accepted|failed`), аудит `mcp_action_confirm`/`mcp_action_result`.
- MCP манифест v2 `backend/api/mcp/tools-v2.json` (`avari-mcp-tools-v2`, 14 инструментов; `tools-v1.json` сохранён историческим): `prepare_create_profile` (`user`, `profiles:write`, `self:profile:create`; строгая валидация canonical-протокола/route/name/ids, `commands.BuildProfileCommand`, детерминированный `profile_id` при отсутствии, `operation_id`), `prepare_approve_request` и `prepare_reject_request` (`admin`, `requests:decide`, `request:decide`; заявка существует и `New`, reason 1..512 обязателен для reject); `decideAnyRequest` при prepare не вызывается; `tools/list` фильтрует по роли/scopes.
- Operator mTLS endpoints `httpapi.RegisterOperatorMCPConfirmations` (сессии не принимаются): `GET /admin/v1/mcp/confirmations/pending` (до 50, проекция `{id, telegram_user_id, tool, summary, expires_at, created_at}`), `POST /admin/v1/mcp/confirmations/{id}/notified` (`204`), `POST /admin/v1/mcp/confirmations/{id}/decision` `{"decision":"approve"|"reject","telegram_user_id":...}` (`200 {action_id, operation_id, status, result?}`). Исполнение перепроверяет `CheckMCPTokenActive`, активность/привязку/роль/scope, для `request:decide` — свежий trust (`stale_trust`), для профиля — лимит (`limit_exceeded`, `409`) и существующий `Submitter.Submit` с `BuildProfileCommand`/role-scoped envelope и стабильным `OperationID`; заявки — через `decideAnyRequest`. Ошибки `400/403/404/409/410/503`; аудит без секретов.
- Telegram-бот: опциональный блок `mcp` (`node_url`, `server_name?`, `ca_file`, `operator_cert_file`, `operator_key_file`, `request_timeout_seconds?` 1..60, `poll_interval_seconds?` 1..60 default 2) с валидацией как `link`; клиент operator mTLS (`ListPendingMCPConfirmations`, `MarkMCPConfirmationNotified`, `DecideMCPConfirmation`); исходящий polling в `Run` (останов по ctx), сообщение с inline-кнопками `✅ Подтвердить`/`❌ Отклонить` (`callback_data mcp:<action_id>:a|r`), отметка `notified` только после успешной отправки, in-memory guard от дублей; обработка `callback_query` только из личного чата с `from.id>0`: answerCallbackQuery, decision с `telegram_user_id`, безопасное редактирование/ответ и санитизированные ошибки; Bot Token/MCP tokens не логируются. Без блока `mcp` поведение прежнее. Обновлены пример admin-конфига и `cmd/avari-bot/README.md`.

**Входы и границы:** этап 1; `internal/telegrambot`, `cmd/avari-bot` admin-режим, `telegram_bound`, `CheckMCPTokenActive`; authority-ключ остаётся у бота/офлайн-оператора, в Node не появляется. Pending-действия хранятся в `auth.db`, не в `node.db`/`admin.db`, поэтому `compat.json` не менялся. `role:assign`/лимиты/каскады/membership/grants/checkpoint и политика ролей не ослаблены.

**Приёмка W2:**
- [x] AC-2.1. Rate limit на токен/аккаунт возвращает `429` без утечки токена; лимиты/метрики не ломают read-инструменты (отдельные метрики — W5/до реального включения).
- [x] AC-2.2. `prepare_*` не меняет доменное состояние; создаёт pending-действие с TTL и возвращает `operation_id`/краткое описание; write-инструменты расширяют манифест v2 и доступны только при наличии соответствующего scope/роли.
- [x] AC-2.3. Подтверждение принимается только от Telegram ID, привязанного к аккаунту-инициатору; чужой Telegram ID, истёкший TTL, изменённый digest, повтор/конфликт и отозванный/несовместимый между фазами токен (`CheckMCPTokenActive`) отклоняются без изменения состояния.
- [x] AC-2.4. Критическое действие без свежего trust → `403 stale_trust`; для approve/reject заявок действуют существующие проверки; self-escalation и чужие объекты запрещены.
- [x] AC-2.5. Успешное подтверждение создаёт/применяет операцию с тем же `OperationID`; повтор того же запроса идемпотентен, другой payload/противоположное решение — `409`; аудит фиксирует цепочку prepare → Telegram confirm → result → admission без секретов.
- [x] AC-2.6. Бот не хранит и не логирует MCP-токены, не получает authority-ключ Node; при недоступности бота/Node pending истекает или остаётся отменяемым, состояние не меняется частично (отмеченные ограничения: executing-действие после сбоя процесса Node не восстанавливается автоматически; pending истекает по TTL).

**Проверки W2 (фактические результаты — в `evidence/`):**
```sh
cd backend
sh scripts/check-boundaries.sh
go test -race -timeout 600s ./...
go vet ./...
go test -race -timeout 300s ./internal/node/auth/accounts ./internal/node/transport/httpapi ./internal/node/transport/mcp ./internal/telegrambot ./cmd/avari-node ./cmd/avari-bot -run 'TestMCP|TestToolsManifest|TestOperatorMCP'
```
Негативные тесты W2: pending store TTL/digest/идемпотентность/конфликт решений/чужой Telegram/повтор; `prepare_*` валидация (VLESS/неканонический протокол/route/name/reason/неизвестные поля), отсутствие мутации до confirm; operator endpoints operator-only, `400/403/404/409/410/503`, отозванный токен, stale trust, `limit_exceeded`, replay без повторного исполнения; rate limit `429` + reset окна + отдельный токен; бот: config validation, polling/keyboard/mark-notified, send failure без отметки, callback approve/reject/malformed/group/foreign error sanitization, фоновый polling Run; отсутствие токенов/паролей/хешей в аудите/логах.

---

## Этап 3 (W3). Экспорт конфигурации файлом/QR

**Результат (реализовано 24.12.2026):**
- `prepare_export_profile` (`user`, `profiles:export`, `self:profile:export`; args `{profile_id, operation_id?}`, `additionalProperties:false`): проверяет владение и активность/подтверждённость профиля (та же логика Owner export: `Profile == Confirmed`, `OwnerID == NodeID`, не `Revoked`/`Blocked`, `ProfileUserID == actor`), создаёт pending-действие с несекретными params `{profile_id}` и безопасным описанием; возвращает `{action_id, operation_id, status:"pending", tool, summary, expires_at}` без конфигурации/QR/ссылок. Ошибки: `invalid_request`, `forbidden`, `not_found` (чужой/отсутствующий), `conflict` (revoked/blocked/не подтверждён), `unavailable`. Новый манифест `backend/api/mcp/tools-v3.json` (`avari-mcp-tools-v3`, 15 инструментов; `tools-v1.json`/`tools-v2.json` сохранены историческими).
- Исполнение на operator mTLS `POST /admin/v1/mcp/confirmations/{id}/decision` (`approve` для `prepare_export_profile`): перепроверяет pending/TTL/claim, `CheckMCPTokenActive`, активность/привязку аккаунта, роль `user`, scope `profiles:export`, `trust.RoleAllows(user,"self:profile:export")`, активность/владение профиля, экспортирует через runtime gate (лимит 12000), повторно проверяет профиль после чтения; ошибка/изменение профиля завершают действие `failed` (403/404/503) без артефакта и без доменного состояния. `reject` артефакт не создаёт. Конкурентные approve исполняют экспорт один раз (атомарный claim), повтор решения идемпотентен и не переотдаёт артефакт.
- Процесс-локальный `ExportArtifactStore` (`internal/node/mcp/export_artifact.go`): TTL 5 минут, максимум 64 записи, случайный id ≥128 бит, привязка `actor_id` + `profile_id`, байты конфигурации и PNG QR; при истечении/потреблении/вытеснении байты обнуляются; в SQLite/на диск/логи/аудит не пишутся. QR — `github.com/skip2/go-qrcode` (PNG 256 px, уровень L); при конфигурации >2953 байт или ошибке кодирования `qr_available:false` без QR, файл экспортируется.
- Ответ оператору/боту для approved export: `artifact: {filename: "avari-<profile_id>.conf", config_base64, qr_png_base64?, qr_available, size, sha256?, expires_at}`. В `result_json` pending хранятся только безопасные метаданные (`artifact_id`, `filename`, `size`, `sha256`, `qr_available`, `expires_at`), не байты/QR. Аудит `mcp_action_confirm`/`mcp_action_result`/`mcp_export_artifact` (Allowed/Denied/Error) содержит `profile_id`/`artifact_id`/`size`/`qr_available`/outcome и SHA-256 хеш конфигурации; содержимое/ссылки/ключи отсутствуют. Лимит ответа бота увеличен до 128 KiB, base64-поля проверяются строго (≤64 KiB каждое, размер/хеш/PNG).
- MCP resources: `initialize` advertises `capabilities: {"tools":{},"resources":{}}`; `resources/list` (без параметров или `{"cursor":""}`, иначе `-32602`) для активного привязанного `user` со scope `profiles:export` возвращает только свои готовые артефакты `{uri:"avari://exports/<id>", name:"export-<profile_id>", description:"Profile configuration file and QR code", mimeType:"application/octet-stream"}`; `resources/read` `{"uri":"avari://exports/<id>"}` одноразово потребляет артефакт и возвращает `contents` только с base64 `blob` (файл `application/octet-stream`, опционально `uri+"#qr"` `image/png`). Чужой/неизвестный/истёкший/потреблённый → `-32002 resource not found` (не потребляет чужой), нехватка роли/scope → `-32003 forbidden`, неверные params/URI → `-32602`; аудит `mcp_resource_call` без содержимого; rate limit применяется. Одноразовое MCP-чтение независимо от доставки ботом.
- Telegram-бот: при успешном `approve` с `artifact` строго декодирует base64, проверяет filename/размер/SHA-256/PNG и отправляет в личный чат `sendDocument` multipart (`document`, `avari-<id>.conf`, `application/octet-stream`, безопасная подпись) и `sendPhoto` (`photo`, `avari-<id>-qr.png`, `image/png`, подпись `QR-код конфигурации`); при недоступном QR — документ и короткое уведомление; при ошибке `sendPhoto` — fallback документом/безопасным сообщением. Некорректный/oversized артефакт отклоняется без отправки файлов. Содержимое/QR/base64/токены не попадают в тексты сообщений, ответы и логи; reject/не-export решения и прежнее поведение без блока `mcp` сохранены. Обновлены `cmd/avari-bot/README.md`.
- Проверки W3: unit/race-тесты artifact store (Put/List/Consume/Discard/expiry/zeroing/capacity/validation), `prepare_export_profile` (manifest v3, idempotency/conflict, ownership/revoked/blocked/pending, redaction), operator export execution (success + artifact decode/PNG, wrong Telegram, replay, reject, revoked/blocked/changed profile, revoked token, export failure, >12000, QR unavailable 4000 bytes, concurrent approve once, audit/RESULT redaction), MCP resources (capability, own-only list, one-time read, foreign/scope/expired/consumed/invalid params, no-QR fallback, shared store integration), бот multipart tests (document/photo/fallback/no-QR/invalid/oversized, logs/messages redaction, operator client artifact parse/oversize). Фактические результаты — в `evidence/mcp-agents-2026-12-24.md`.

**Входы и границы:** этап 2; Owner-origin export остаётся без изменений; MCP-адаптер не проксирует секреты через другой Node. Формат файла/QR — по протоколам, VLESS+REALITY остаётся отключён. Экспортные артефакты не хранятся в БД; `compat.json`/`node_storage_schema` не меняются.

**Приёмка:**
- [x] AC-3.1. Артефакт создаётся только после подтверждения владельцем; одноразовый, TTL истекает, повторное чтение после использования отклоняется; конкурентные approve исполняют экспорт один раз.
- [x] AC-3.2. Текстовый результат инструмента/лог/аудит не содержат конфигурацию, ключи, credentials, `vless://`/subscription-ссылки и публичные URL; аудит только хеш/размер/TTL/outcome.
- [x] AC-3.3. Файл и PNG QR корректно декодируются и соответствуют профилю владельца; QR/файл не выдаются для чужого профиля и при отозванном токене/аккаунте/изменённом профиле.
- [x] AC-3.4. Доставка через бота работает документом/фото (без текста секрета), QR unavailable и photo fallback безопасны; при отказе доставки артефакт не логируется и истекает по TTL/потреблению; MCP `resources/read` расходует артефакт один раз.

**Проверки (фактические результаты — в `evidence/`):** unit/redaction-тесты, проверка содержимого логов/аудита/`tools/call` на отсутствие секретов, `resources/read` одноразовость/TTL/изоляция, `sh scripts/check-boundaries.sh`, `go test -race ./...`, `go vet ./...`. E2E-сценарий confirmed export/reuse/expiry и реальный MCP-клиент остаются в W5; `gitleaks` не запускался (синтетические данные без секретов).

---

## Этап 4 (W4). UI/SDK управления MCP-подключением

**Результат (реализовано 24.12.2026):**
- SDK (`@avari/client-sdk`): типы `MCPTokenView`/`MCPTokenListResponse`/`MCPTokenCreateRequest`/`MCPTokenCreated`; `AuthSession.listMcpTokens`/`createMcpToken`/`revokeMcpToken` (GET/POST/DELETE `/api/v1/self/mcp/tokens*`, session/CSRF, без сохранения сырого токена в состоянии/storage/логах), обёртки `AvariClient`; `classifyHttpError` для `403 telegram_required` → `forbidden` с сообщением «Привяжите Telegram-аккаунт, чтобы создавать MCP-токены» и без автоповтора.
- Fixtures: метаданные MCP-токенов по акторам в fixture-состоянии (сырой `fx-mcp-...` только в ответе `201`, в persist/аудите только id/name/scopes/времена), `403 telegram_required` для непривязанного активного аккаунта, scopes по роли, `DELETE` own-only `204`/`404` (идемпотентно), `Cache-Control: no-store`, аудит `mcp_token_issue`/`mcp_token_revoke` без секретов; после reload список показывает метаданные, сырой токен отсутствует.
- `@avari/ui-react` `McpTokensCard`: loading/empty/error/revoked/expired, `mcp-telegram-required` без формы при `telegram_bound!==true`, presets («Управление ключами» для `user`; «Проверка серверов»/«Заявки» и отдельные admin-scopes для `admin`), поле «Название токена» 1..64, валидация, одноразовая панель `mcp-token-created` с readonly-полем, копированием и инструкцией `/mcp/v1` + `Authorization: Bearer <token>`, список с отзывом `mcp-token-revoke-<id>`, предупреждение о Telegram-доставке экспорта/QR и отсутствии секретов в MCP; a11y/3 темы/375–390 px.
- Интеграции: Web ЛК «Профиль и настройки» (`user`), Web Admin «Настройки» (`admin`, full-width), TMA шторка профиля (`user`, 390 px); исправлен overflow таблицы self-лимитов Web ЛК на 375 px.
- Telegram-бот: `/mcp` в `setMyCommands`/admin scope; безопасный ответ (токены создаются в Web ЛК/Web Admin, подтверждения — inline-кнопками), кнопка «Open MCP settings» на `<web_lk_url>#settings` или стартовый URL; токен не печатается/не создаётся.
- E2E fixtures: `P10-LK-MCP`, `P10-S02-MCP`, `P10-TMA-MCP`, проверка `mcp-telegram-required` в `P10-LK-TELEGRAM`; README приложений/пакета, ADR/M14/уведомление v14/evidence обновлены. Публичный OpenAPI не менялся (маршруты v14 уже были добавлены W1).

**Входы и границы:** этапы 1–3; используют существующие сессию/CSRF/Origin и дизайн-систему; секреты не пишутся в localStorage/черновики/логи. Контракт принадлежит потоку A; уведомление контракта и `client-contract-freeze.md` синхронизированы.

**Приёмка:**
- [x] AC-4.1. Пользователь с `telegram_bound=true` создаёт/отзывает токен; аккаунту без привязки создание недоступно с явным сообщением; токен показывается один раз и не сохраняется в браузере/черновике.
- [x] AC-4.2. Admin-scope недоступен роли `user`; Web Admin показывает presets и список токенов; бот `/mcp` не печатает долгоживущий токен по умолчанию.
- [x] AC-4.3. UI покрывает состояния loading/empty/error/revoked/expired, темы, фокус/Escape/возврат фокуса и ширины 375/390 px без горизонтальной прокрутки.
- [x] AC-4.4. OpenAPI additive-изменения проходят compatibility-check и контрактные тесты; SDK/fixtures поддерживают новые методы; уведомление контракта опубликовано.

**Проверки (фактические результаты — в `evidence/mcp-agents-2026-12-24.md`):**
```sh
npm run verify
npm run test:sdk
npm run test:ui
npm run e2e:fixtures
cd backend && go test -race ./internal/telegrambot ./cmd/avari-bot
```
OpenAPI в W4 не менялся (маршруты/уведомление v14 добавлены W1); `check-compatibility.sh` остаётся ограничением окружения (oasdiff/buf не установлены), контрактные тесты Go не затронуты.

---

## Этап 5 (W5). Приёмка, совместимость и release-time проверка

**Результат (W5a + W5b выполнены 24.12.2026):**
- W5a (`cfe0b79`): merge `origin/main` 1.2.1 (`be712ec`) с нормализацией legacy-ролей в `actions`/`trust`/сессиях/аккаунтах и в MCP scopes/principal; реальный E2E `run-real.mjs` включает MCP, сценарий `P10-REAL-17` (токен из UI Web ЛК, `/mcp/v1`, prepare/confirm create+export, QR/файл, `resources/read` один раз, отзыв `401`, raw token не в storage). Реальный одноузловой E2E: **20/20** (0 fail, 0 blocked); fixtures **28/28**; Playwright Web ЛК **4 passed / 1 skipped** (`@live`); `npm run verify` PASS (lint 0 errors/11 warnings, SDK 46/46, UI 19/19, production-сборки Admin/Web ЛК/TMA); `go test -race` и `go vet` зелёные.
- W5b: `compat.json` `release=1.3.0`, `node_storage_schema=10`, добавлены пары `1.2.1 -> 1.3.0` (`upgrade`/`rollback`: `verified-synthetic`) и `1.3.0 -> 1.2.1` (`upgrade`: `not-verified`, `rollback`: `verified-synthetic`), сохранены все пары 1.2.1. Synthetic rehearsal на изолированном `--root` с fake `systemctl`: baseline bundle 1.2.1 из тега `v1.2.1` (SHA-256 `fa539580...35fb6`, совпадает с опубликованным), bundle 1.3.0 (SHA-256 `4a6c03ba...1ea61`); deploy 1.2.1 → dry-run/upgrade 1.3.0 → current `releases/1.3.0` (все 9 компонентов) → rollback 1.2.1 → обратный upgrade 1.3.0→1.2.1 отклонён → повторный upgrade 1.3.0 PASS. `release_preflight.py --version 1.3.0 --channel stable` → `PREFLIGHT OK version=1.3.0 channel=stable matching_pairs=1`; `test_release.py` 12/12 OK; `check-boundaries.sh`/`go vet`/`git diff --check` PASS; свежий `go test -race -count=1 ./...` — 38 `ok`, 8 без тестов, 0 `FAIL`.
- **Пропуски/ограничения:** реальный внешний MCP-клиент (Claude/ChatGPT/Cursor), реальный Telegram-бот/токен и реальный runtime gate export не запускались (release-time ручная проверка; в E2E — fake runtime/fake Telegram); admin MCP-токен в real E2E пропущен (у синтетического ADMIN нет TelegramID; admin-инструменты покрыты backend unit/HTTP); `e2e:real:multinode` не прошёл из-за macOS-лимита длины пути Unix-сокета (`listen EINVAL` в длинном worktree), нужен прогон на Linux/коротком пути; `check-compatibility.sh`/`check-proto.sh` SKIPPED (`oasdiff`/`protoc` отсутствуют; OpenAPI contract-тесты Go проходят, proto не менялся); `gitleaks` — находки только в игнорируемых артефактах и существующем false-positive (`ownerresult/results.go`), секретов в изменениях нет. Релиз `v1.3.0` опубликован 24.12.2026 (workflow `Release` `51455115099`, assets и подпись проверены, SHA-256 `amd64` совпал с rehearsal); выкладка на серверы не выполнялась и остаётся владельцу (evidence `1.3.0-release-2026-12-24.md`).

**Приёмка:**
- [x] AC-5.1. Fixtures E2E (28/28) и реальный E2E на синтетическом одноузловом Node (20/20, `P10-REAL-17`) покрывают выдачу/отзыв токена, read-инструменты, prepare→bot confirm→operation, экспорт файлом/QR, `resources/read` один раз и redaction; отказы `401/403/409/429`/stale trust проверены backend unit/HTTP-тестами (в single E2E не все негативные ветки). Многоузловой real E2E на 1.3.0 в этом окружении не прошёл по инфраструктурной причине macOS.
- [x] AC-5.2. В изменениях/evidence нет токенов, секретов, реальных адресов и профилей (синтетические данные; `gitleaks` проверен, находки только в игнорируемых артефактах/существующем false-positive).
- [ ] AC-5.3. Ручная проверка с реальным MCP-клиентом и синтетическим/изолированным Node — **не выполнена** (release-time ограничение; в evidence явно указано, версия клиента/сценарий/результат подлежат фиксации при релизе).
- [x] AC-5.4. `compat.json`/schema upgrade-rollback, `check-boundaries.sh`, `go test -race ./...`, `go vet ./...`, клиентские `verify`/E2E имеют фактические результаты; пропуски (`oasdiff`/`protoc`/multinode) перечислены.
- [x] AC-5.5. Обновлены ADR-038, module card M14, README backend/evidence, `post-rc-decisions.md`, `_docs/v0.7/decisions.md`, `_docs/README.md`, `client-contract-freeze.md`, evidence `mcp-agents-2026-12-24.md` и `1.3.0-release-2026-12-24.md`; release-checklist сверен (ручные шаги владельца перечислены).

**Проверки:** фактические команды/результаты — в [`1.3.0-release-2026-12-24.md`](../release/evidence/1.3.0-release-2026-12-24.md) и [`mcp-agents-2026-12-24.md`](../release/evidence/mcp-agents-2026-12-24.md).

## Риски и условия остановки

- Утечка токена/конфигурации в LLM-контекст или логи — блокер этапа, до исправления MCP не включается на реальном узле.
- Невозможность подтвердить actor binding Telegram ID или отсутствие fresh trust для критического действия — операция отклоняется; ослаблять проверки нельзя.
- Расхождение tool-манифеста и реализации, несовместимая миграция или изменения существующего Owner export — остановка и отдельное решение владельца.
- Живой MCP-клиент может требовать OAuth/SSE/`resources`-особенностей, не покрытых bearer/JSON-режимом; это фиксируется как ограничение/следующее решение, а не обходится ослаблением аутентификации.
- Rate limit и эксплуатационные лимиты обязательны до включения MCP на реальном узле; W1-ядро без них считается только синтетически/изолированно проверенным.
