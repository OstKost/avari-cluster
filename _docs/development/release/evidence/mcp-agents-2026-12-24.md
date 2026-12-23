# MCP W1/W2/W3 (ADR-038): токены, read-only, двухфазные подтверждения, экспорт файлом/QR — 2026-12-24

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
- Ограничения реализации на момент W2 (W3 реализован 24.12.2026 и закрывает `prepare_export_profile`/`resources/read`/экспорт файлом/QR, см. раздел W3 ниже): executing-действие после сбоя процесса Node между claim и finish автоматически не восстанавливается (повторный decision → `409 conflict`, pending TTL закрывает только невзятые действия); отдельные метрики rate limit/стрим-лимиты не добавлены; UI/SDK (W4), `user` rotate/revoke/block/unblock не реализованы/не экспонируются по политике ролей.

---

## W3 (экспорт файлом/QR, MCP resources, доставка ботом) — 2026-12-24

- **Дата:** 2026-12-24.
- **Ветка / базовый коммит:** `OstKost/mcp-agent-access` поверх `17c4fae` (W2); W3 — в рабочем коммите ветки.
- **Окружение:** macOS (локальное рабочее дерево), Go из `backend/go.mod`; синтетические аккаунты/профили/токены/конфигурации/PNG и локальные httptest-серверы; реальные Telegram/Node/runtime не использовались.
- **Область:** W3 ADR-038 — `prepare_export_profile` (`user`, `profiles:export`, `self:profile:export`) и манифест `backend/api/mcp/tools-v3.json` (`avari-mcp-tools-v3`, 15 инструментов; v1/v2 исторические); исполнение экспорта на operator mTLS approve через runtime gate (лимит 12000 байт, проверка профиля до/после), процесс-локальный `ExportArtifactStore` (TTL 5 минут, max 64, id ≥128 бит, обнуление при expiry/consume/evict), QR PNG `github.com/skip2/go-qrcode` (256 px, L, `qr_available:false` для >2953 байт), ответ operator decision с `artifact` (base64, только в ответе, не в БД/аудите), MCP `resources` capability + `resources/list`/`resources/read` (одноразовое потребление, actor/scope/role isolation), Telegram-бот `sendDocument`/`sendPhoto` multipart с fallback и строгой валидацией base64/PNG/SHA-256; аудит `mcp_export_artifact` и `mcp_resource_call` без содержимого; обновлены ADR/план/M14/README/уведомление v14/OpenAPI-описание.

## Выполненные проверки W3

| Команда (из `backend`) | Результат |
|---|---|
| `sh scripts/check-boundaries.sh` | PASS (вывод пуст) |
| `go vet ./...` | PASS |
| `go test -race -timeout 600s ./...` | PASS: 38 пакетов `ok`, 8 без тестовых файлов, `FAIL` нет (включая `internal/node/transport/httpapi` 115.742s, `cmd/avari-node` 18.888s) |
| `go test -race -timeout 300s -count=1 ./internal/node/mcp ./internal/node/transport/mcp ./internal/node/transport/httpapi ./internal/telegrambot ./cmd/avari-node ./cmd/avari-bot` | PASS: mcp 1.806s, transport/mcp 3.589s, httpapi 108.344s, telegrambot 1.889s, cmd/avari-node 17.079s; `cmd/avari-bot` без тестовых файлов — покрыто `internal/telegrambot` |
| `git diff --check` | PASS (без пробельных ошибок) |

Покрытые сценарии W3:
- **Artifact store:** Put/List/Consume/Discard, id ≥128 бит (32 base64url), actor/profile binding, SHA-256/размер/QR metadata, одноразовое потребление, чужой consume не удаляет артефакт, expiry/evict обнуляют байты, лимит 64/вытеснение, валидация входа.
- **`prepare_export_profile`:** manifest v3 совпадает с реестром (15), v1/v2 исторические; `tools/list` фильтрует по role/scope; strict args, idempotent replay, conflict по operation_id с другими params; owner/foreign (`not_found`), revoked/blocked/unconfirmed (`conflict`), foreign token scope/role (`forbidden`), nil backend (`unavailable`); pending params только `{operation_id,tool,profile_id}`, доменное состояние не меняется; результат/аудит без конфигурации/QR/ссылок/токенов.
- **Operator export execution:** approve создаёт артефакт и возвращает `artifact` с `config_base64`, `qr_png_base64` (PNG декодируется, 256×256), `size`, `sha256`, `expires_at`; wrong Telegram `403` без экспорта; replay идемпотентен и не повторяет артефакт; reject не экспортирует; revoked/blocked между prepare и approve → `403 failed` без артефакта; профиль изменён во время export → post-check `403` без артефакта; runtime error/oversized >12000 → `503 failed` без артефакта; revoked token → `403 failed`; config 4000 байт → `qr_available:false` без QR, файл сохранён/читается; 8 конкурентных approve → один export/один артефакт, один `artifact`-ответ; audit `mcp_export_artifact|Allowed|... profile_id artifact_id size qr_available sha256` и `Denied/Error` без конфигурации/QR/ссылок/токенов, `result_json` без байтов.
- **MCP resources:** `initialize` capabilities `tools`+`resources`; `resources/list` отдаёт только свои готовые артефакты (без чужих/истёкших/содержимого), empty list `[]`; `resources/read` возвращает base64 файла и декодируемый PNG QR (без `text`/плейнтекста/ссылок), потребляет один раз, второй read/чужой актор/истёкший → `-32002`; нет scope/роли → `-32003`; неверные params/URI/лишние поля → `-32602`; QR отсутствует → только файл; `resources/list`/`read` через общий store после operator approve работают с тем же bearer-токеном; аудит `mcp_resource_call` без содержимого.
- **Telegram-бот:** callback approve с artifact отправляет multipart `sendDocument` (`avari-p-exp-1.conf`, `application/octet-stream`, bytes==config, chat_id/caption) и `sendPhoto` (`avari-p-exp-1-qr.png`, `image/png`, bytes==QR); QR unavailable → только документ + безопасное уведомление; ошибка sendPhoto → fallback QR документом + уведомление; невалидный base64/filename/size/sha/PNG/oversized отклоняется без отправки файлов и без утечки; тексты сообщений/ответы/логи без конфигурации, base64, QR, `vless://` и Bot Token; operator mTLS client парсит `artifact` и отклоняет некорректный/oversized ответ (`>128 KiB`).

## Пропущенные проверки и ограничения W3

- `npm`/Playwright E2E: **SKIPPED** — клиенты/SDK/UI не менялись (W4).
- `sh scripts/check-compatibility.sh "$BASE_API"`: **SKIPPED** — публичный OpenAPI-контракт не менялся (только описание `/mcp/v1` и backend-манифест v3; oasdiff/buf в окружении отсутствуют, проверять в CI).
- `gitleaks`: **SKIPPED** — не запускался; тестовые данные только синтетические (идентификаторы/конфигурации/PNG/токены), реальные адреса/секреты отсутствуют.
- Реальный MCP-клиент, реальный Telegram, E2E на синтетическом Node и доставка через реальный `runtimeport` gate: **SKIPPED** — W5; W3 проверен unit/race/HTTP-тестами с fake gate, fake Telegram и локальным operator TLS-сервером.
- Ограничения: экспортные артефакты процесс-локальные (теряются при рестарте Node, TTL 5 минут, max 64, не реплицируются); executing-действие после сбоя процесса между claim и finish не восстанавливается; UI/SDK (W4) и реальный клиент/E2E (W5) остаются следующими этапами.
