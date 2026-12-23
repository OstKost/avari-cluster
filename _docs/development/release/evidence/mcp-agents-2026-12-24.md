# MCP W1 (ADR-038): токены и read-only ядро — 2026-12-24

- **Дата:** 2026-12-24.
- **Ветка / базовый коммит:** `OstKost/mcp-agent-access` поверх `a74e8a5` (публичный релиз 1.2.0); изменения W1 — в рабочем коммите ветки (`feat(mcp): add MCP token auth and read-only tools`).
- **Окружение:** macOS (локальное рабочее дерево), Go из `backend/go.mod`, синтетические аккаунты/профили/заявки/токены; внешние сервисы и Collector не использовались (Collector down моделировался локальным HTTP 503 в тесте).
- **Область:** ADR-038 W1 — feature-flagged `MCP` config, аддитивная таблица `auth_mcp_tokens` в `auth.db`, token service и session API `/api/v1/self/mcp/tokens*`, Streamable HTTP `/mcp/v1` с Bearer-аутентификацией, read-only инструменты v1 (`get_me`, `list_profiles`, `get_profile`, `get_availability`, `get_limits`, `get_operation`, `list_requests`, `get_request`, `list_nodes`, `get_node`, `check_servers`), манифест `backend/api/mcp/tools-v1.json`, OpenAPI v14 и документация. `node_storage_schema`/`compat.json` не менялись; `MCP.Enabled=false` по умолчанию.

## Выполненные проверки

| Команда (из `backend`) | Результат |
|---|---|
| `sh scripts/check-boundaries.sh` | PASS (вывод пуст, ограничения импортов соблюдены) |
| `go vet ./...` | PASS |
| `go test -race -timeout 600s ./...` | PASS: 37 пакетов `ok`, 9 без тестов, `FAIL` нет; включает `internal/node/mcp`, `internal/node/auth/accounts`, `internal/node/transport/httpapi`, `internal/node/transport/mcp`, `cmd/avari-node` |
| `go test -race -timeout 300s ./internal/node/mcp ./internal/node/auth/accounts ./internal/node/transport/httpapi ./internal/node/transport/mcp ./cmd/avari-node -run 'TestMCP\|TestToolsManifest\|TestOpenAPI\|TestContract'` | PASS (все выбранные тесты, включая OpenAPI contract, MCP token routes/audit, manifest contract, disabled 404) |
| `git diff --check` | PASS (без пробельных ошибок) |

Покрытые сценарии W1: `MCP` config (default disabled, TTL 90 дней/1..365, unknown fields rejected); disabled `/mcp/v1` → `404`; token issue только active+Telegram bound; SHA-256 hash в БД, raw token один раз; list/revoke own-only; expired/revoked/unbound/inactive/role-mismatch → `401`; scope validation по ролям; `403 telegram_required`; `GET/POST/DELETE /api/v1/self/mcp/tokens*` с cookie/Origin/CSRF; `initialize`/notifications/`tools/list`/`tools/call`; фильтрация tools по роли/scopes; все read-инструменты; чужие профили/операции → `not_found`; `check_servers` при Collector down и stale trust; `owner_user`/collector token/password hashes отсутствуют в ответах/аудите; аудит `mcp_token_issue`/`mcp_token_revoke`/`mcp_tool_call` без секретов.

## Пропущенные проверки и ограничения

- `sh scripts/check-compatibility.sh "$BASE/api"` ($BASE — `api/` из `a74e8a5`, извлечён через `git archive`): **SKIPPED** — в окружении отсутствуют `oasdiff` (и pinned `buf` из `scripts/install-ci-tools.sh`); команда завершилась `oasdiff: command not found`. OpenAPI-файл проверен `openapi3.Loader.Validate` и контрактными тестами `TestOpenAPIContract`/`TestMCPTokenOpenAPIContract`; oasdiff/buf следует выполнить в CI с закреплёнными инструментами.
- `sh scripts/check-proto.sh`: **SKIPPED** — Proto/generated-файлы не менялись.
- `python3 -B scripts/release/test_release.py`: **SKIPPED** — release-скрипты/`compat.json`/версия не менялись.
- Реальный MCP-клиент и включение на реальном узле: **SKIPPED** — W1 не включает rate limit/метрики и UI/SDK; требуется на этапе W5 (версия клиента, сценарий, результат).
- `gitleaks` в этом прогоне не запускался; в тестовых данных использованы только синтетические идентификаторы и сгенерированные токены, без реальных секретов/адресов.
- W2/W3 (prepare/write/Telegram confirm, экспорт файлом/QR, rate limit `429`, `resources/read`) не реализованы и не проверялись; `user` rotate/revoke/block/unblock не экспонируются по действующей политике ролей.
