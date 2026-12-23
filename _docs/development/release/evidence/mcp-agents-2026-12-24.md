# MCP W1/W2 (ADR-038): токены, read-only и двухфазные подтверждения — 2026-12-24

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

---

# MCP W2 (ADR-038): rate limit, pending-действия, `prepare_*`, подтверждения в боте — 2026-12-24

- **Дата:** 2026-12-24.
- **Ветка / базовый коммит:** `OstKost/mcp-agent-access` поверх `38056fa` (W1); W2 — в рабочем коммите ветки.
- **Окружение:** macOS (локальное рабочее дерево), Go из `backend/go.mod`, синтетические аккаунты/токены/профили/заявки/сертификаты и локальные httptest-серверы; реальные Telegram/Node/Collector не использовались.
- **Область:** W2 ADR-038 — rate limit `429`; аддитивная `auth.db` таблица `auth_mcp_pending` и store-методы (TTL 10 минут, digest, actor binding Telegram, атомарный claim/финализация, аудит); MCP манифест v2 `backend/api/mcp/tools-v2.json` (`avari-mcp-tools-v2`, 14 инструментов; `tools-v1.json` сохранён историческим) и `prepare_create_profile`/`prepare_approve_request`/`prepare_reject_request`; operator mTLS endpoints `GET /admin/v1/mcp/confirmations/pending`, `POST /admin/v1/mcp/confirmations/{id}/notified`, `POST /admin/v1/mcp/confirmations/{id}/decision` с исполнением через существующий `commands.BuildProfileCommand`/`Submitter.Submit` (лимит профилей, role-scoped envelope, `OperationID`) и `AuthService.decideAnyRequest` (свежий trust, reason для reject); Telegram-бот: опциональный блок `mcp`, operator mTLS клиент, polling pending, inline-кнопки `✅ Подтвердить`/`❌ Отклонить` (`callback_query` `mcp:<action_id>:a|r`), отметка notified только после отправки, sanitized ошибки; обновлены admin-пример конфига и `cmd/avari-bot/README.md`. `node_storage_schema`/`compat.json` не менялись; `MCP.Enabled=false` по умолчанию.

## Выполненные проверки W2

| Команда (из `backend`) | Результат |
|---|---|
| `sh scripts/check-boundaries.sh` | PASS (вывод пуст, ограничения импортов соблюдены) |
| `go vet ./...` | PASS |
| `go test -race -timeout 600s ./...` | PASS: все пакеты `ok`/без тестов, `FAIL` нет |
| `go test -race -timeout 300s -count=1 ./internal/node/auth/accounts ./internal/node/transport/httpapi ./internal/node/transport/mcp ./internal/telegrambot ./cmd/avari-node ./cmd/avari-bot` | PASS (свежий прогон без кеша: accounts 1.985s, httpapi 115.222s, mcp 3.816s, telegrambot 1.809s, cmd/avari-node 18.587s; `cmd/avari-bot` без тестовых файлов — поведение бота покрыто `internal/telegrambot`) |
| `git diff --check` | PASS (без пробельных ошибок) |

Покрытые сценарии W2:
- **Rate limit:** ключ `token_id` (fallback actor), fixed window 60/мин (в тесте 2/мин), `429 {"error":{"code":"rate_limited","message":"too many requests"}}`, `Retry-After: 60`, `Cache-Control: no-store`, аудит `mcp_tool_call|Denied|reason=rate_limited` без токена; другой токен не блокируется; следующее минутное окно сбрасывает счётчик; отсутствие bearer остаётся `401`.
- **Pending store:** `CreateMCPPendingAction` идемпотентен по `(actor_id, operation_id)` и digest, конфликт на другой digest, изоляция по actor; `ListMCPPendingConfirmations` только pending/unnotified/unexpired активных привязанных аккаунтов, unbound/pending skip, ленивое истечение; `MarkMCPPendingNotified` идемпотентен и `404/410/409`; `DecideMCPPendingAction` — чужой Telegram ID не меняет pending, reject → `rejected`, approve → `executing`, повтор/противоположное/параллельное → conflict/idempotent, TTL → `expired`; `FinishMCPPendingAction` `accepted|applied|failed`; reopen БД сохраняет pending; аудит `mcp_action_prepare/confirm/result` без параметров/секретов/token id.
- **MCP v2:** `tools/list` фильтрует `prepare_*` по роли/scopes; `prepare_create_profile` (strict args, canonical протокол, отклонение VLESS/алиасов/route/name/id/unknown fields, `operation_id` идемпотентен, детерминированный `profile_id`, состояние не изменено до confirm); `prepare_approve_request`/`prepare_reject_request` (reason обязателен, заявка `New`, несуществующая `not_found`, уже решённая `conflict`, `decideAnyRequest` не вызывается); `tools-v2.json` совпадает с реестром (14 инструментов), исторический `tools-v1.json` (11, без `prepare_*`).
- **Operator endpoints:** только при `operatorAllowed`; `GET pending` — безопасная проекция `{id, telegram_user_id, tool, summary, expires_at, created_at}` без token/params; `notified` `204/404/400`; `decision` `400/403/404/409/410`; wrong Telegram ID → `403` без мутации; отозванный между фазами токен → `403` и `failed` без операции; истёкший TTL → `410 expired`; stale trust для `request:decide` → `403 stale_trust` без решения заявки; успешное подтверждение профиля создаёт `AcceptedLocally` операцию с тем же `operation_id`, actor/user metadata и role-scoped envelope; успешные approve/reject заявки вызывают `decided_by=admin-1`, reason сохраняется, повтор не исполняет дважды; `limit_exceeded` → `409` без операции; аудит цепочки prepare → confirm → result → registration_decided/admission без сырых токенов и password-хешей.
- **Бот:** валидация `mcp`-блока и дефолтов (timeout 15, poll 2; неизвестные/некорректные поля и URL отклоняются, блок опционален); polling отправляет сообщение с inline-кнопками `mcp:<id>:a/r`, санитизированным summary и только после успешной отправки вызывает `notified`; повторный poll не дублирует; ошибка отправки не отмечает `notified`; callback approve/reject отвечает `answerCallbackQuery`, вызывает `DecideMCPConfirmation` с `from.id` и правильным decision, редактирует сообщение безопасным итогом; malformed/group/from=0/не-MCP callbacks отклоняются или игнорируются; ошибки Node (stale trust и др.) санитизированы в ответе/логе; `Run` поднимает и останавливает polling; operator mTLS клиент проверен против локального TLS-сервера (pending/notified/decision, stale/expired/validation); Bot Token/MCP-токены/сырые причины ошибок не попадают в логи/ответы.

## Пропущенные проверки и ограничения W2

- `npm`/Playwright E2E: **SKIPPED** — клиенты/SDK/UI не менялись (W4); backend проверен unit/race/HTTP-тестами через реальный mux.
- `sh scripts/check-compatibility.sh "$BASE_API"`: **SKIPPED** — публичный OpenAPI/proto/generated в W2 не менялся (operator endpoints внутренние, вне OpenAPI; манифест инструментов — backend-контракт с контрактным тестом); oasdiff/buf в окружении отсутствуют, проверку следует выполнить в CI.
- `python3 -B scripts/release/test_release.py` / `scripts/check-proto.sh` / `gitleaks`: **SKIPPED** — release-скрипты, proto и `compat.json` не менялись; тестовые данные синтетические, секретов нет.
- Реальный MCP-клиент, реальный Telegram и E2E на синтетическом одно-/многоузловом Node: **SKIPPED** — этап W5 после W3/W4; rate limit/подтверждения проверены на httptest/фейковых сервисах.
- Ограничения реализации: executing-действие после сбоя процесса Node между claim и finish автоматически не восстанавливается (повторный decision → `409 conflict`, pending TTL закрывает только невзятые действия); отдельные метрики rate limit/стрим-лимиты не добавлены; `prepare_export_profile`/`resources/read` (W3), UI/SDK (W4), `user` rotate/revoke/block/unblock не реализованы/не экспонируются по политике ролей.
