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

---

## W4 (UI/SDK/fixtures MCP-токенов, `/mcp` в боте) — 2026-12-24

- **Дата:** 2026-12-24.
- **Ветка / базовый коммит:** `OstKost/mcp-agent-access` поверх `5142d91` (W3); изменения W4 — в коммите `feat(mcp): add token management UI, SDK and fixtures`.
- **Окружение:** macOS (локальное рабочее дерево), Node/npm workspace, Vite production builds; fixtures — синтетические аккаунты/токены (`user@avari` bound, `admin@avari` bound, `sergey@avari` unbound), изолированные preview-серверы и Chrome; Go из `backend/go.mod` для bot-тестов. Реальные Telegram/Node/Collector/MCP-клиенты не использовались.
- **Область:** W4 ADR-038 — SDK-типы `MCPTokenView`/`MCPTokenListResponse`/`MCPTokenCreateRequest`/`MCPTokenCreated` и методы `listMcpTokens`/`createMcpToken`/`revokeMcpToken` (`AuthSession` + обёртки `AvariClient`), классификация `403 telegram_required`; fixtures метаданных MCP-токенов без сырого значения/хеша (`fx-mcp-...` только в `201`, `GET/POST/DELETE /api/v1/self/mcp/tokens*`, `telegram_required`, scopes по роли, `204`/`404`, аудит `mcp_token_issue`/`mcp_token_revoke`, persist без сырого токена); общая карточка `McpTokensCard` (`@avari/ui-react`) с presets/scopes, одноразовым показом, копированием, списком/отзывом, статусами active/revoked/expired, `mcp-telegram-required`, security-note и a11y; интеграции в Web ЛК «Профиль», Web Admin «Настройки», TMA шторку «Профиль и настройки»; исправление overflow таблицы self-лимитов Web ЛК на 375 px; команда `/mcp` в Telegram-боте (без печати/создания токена, кнопка на `<web_lk_url>#settings` или стартовый URL); README/ADR/M14/уведомление v14/`client-contract-freeze.md`/реестры статусов. Публичный OpenAPI и backend-контракт W4 не менялись (маршруты/уведомление v14 добавлены W1).

### Выполненные проверки W4

| Команда (из корня, если не указано иное) | Результат |
|---|---|
| `npm run verify` | PASS: `eslint` 0 errors (11 существующих warnings), `tsc -b`, `npm run test` — SDK **46/46** (3 файла: registry 7, node-selector 6, client 33), UI **19/19** (2 файла: components 13, mcp 6), `build:apps` — admin/web-lk/tma production-сборки собраны |
| `npm run e2e:fixtures` | PASS: **28/28**, 0 fail, 0 blocked (`tests/e2e/artifacts/fixtures-report.json`); новые сценарии `P10-LK-MCP`, `P10-S02-MCP`, `P10-TMA-MCP` и проверка `mcp-telegram-required` в `P10-LK-TELEGRAM` |
| `npm run e2e:web` | PASS: **4 passed, 1 skipped** (`@live` внешний стенд пропущен без `WEB_LK_URL`/`E2E_USER_PASSWORD`) |
| `cd backend && go test -race -count=1 ./internal/telegrambot ./cmd/avari-bot` | PASS: `internal/telegrambot` ok (1.306s, включает новые `TestMCPCommand*`/`TestSetMyCommandsIncludesMCP`), `cmd/avari-bot` без тестовых файлов |
| `cd backend && go vet ./internal/telegrambot ./cmd/avari-bot` | PASS |
| `git diff --check` | PASS (без пробельных ошибок) |

Покрытые сценарии W4:
- **SDK unit:** `classifyHttpError(403 telegram_required)` → `forbidden`/`code=telegram_required`/сообщение «Привяжите Telegram…», существующий `permission_denied` не изменён; user создаёт/листит/отзывает токен (`profiles:read`/`profiles:export`), валидация name/scopes, raw токен только в результате `createMcpToken` и отсутствует в `AuthSession.state`, recording storage/sessionStorage, fixture persist/state и аудите; повторный/чужой `DELETE` идемпотентность/`404`; unbound `sergey@avari` → `403 telegram_required`; admin scopes (`servers:read`/`operations:read`, `requests:read`/`requests:decide`) и отказ user-scope для admin / admin-scope для user; fixtures persist reload сохраняет только метаданные.
- **UI unit (`McpTokensCard`):** unbound notice без формы/кнопки; создание с subset scopes и presets, одноразовая панель/readonly-поле/копирование/инструкция `/mcp/v1` + `Authorization: Bearer <token>`, отсутствие raw токена в storage/DOM списка; revoke очищает one-time панель и показывает «Отозван»; admin presets «Проверка серверов»/«Заявки»; loading/empty/revoked/expired/`last_used`/невалидная дата; ошибка загрузки с retry; ошибка создания `telegram_required` и валидация формы; a11y labels/roles.
- **Fixtures E2E:**
  - `P10-LK-MCP` (Web ЛК, `user@avari`): настройки → `mcp-tokens-card`, user scopes выбраны по умолчанию, preset, создание «E2E MCP Claude», `mcp-token-created`/`mcp-token-value` (`fx-mcp-...`), предупреждение «показывается один раз», инструкция подключения, сырой токен отсутствует в localStorage/sessionStorage/`__avariFixture.state()`, строка списка с именем/scopes/«Активен» без raw; reload → one-time панель/raw отсутствуют в DOM, метаданные в списке сохраняются; отзыв → статус «Отозван», кнопка отзыва исчезает; 375 px overflow 0; скриншот `web-lk-mcp-settings`/`web-lk-mcp-created`; console errors 0.
  - `P10-S02-MCP` (Admin, `admin@avari`): настройки → карточка, presets «Проверка серверов»/«Заявки» (user preset/scopes отсутствуют), создание с серверным preset (`operations:read`,`servers:read`) и запросным (`requests:decide`,`requests:read`), разные raw-токены, raw отсутствует в storage, отзыв серверного токена → «Отозван»; скриншот `admin-mcp-tokens`; console errors 0.
  - `P10-LK-TELEGRAM` (Web ЛК, `sergey@avari`, unbound): `mcp-telegram-required` с текстом «Telegram не привязан», форма/кнопка/поле создания отсутствуют.
  - `P10-TMA-MCP` (TMA, fixtures user, 390×844): шторка профиля → карточка, создание «E2E TMA MCP», показ один раз, raw отсутствует в storage/fixture state, строка списка, page overflow 0 и overflow карточки 0; скриншот `tma-mcp`; console errors 0.
- **Telegram-бот:** `/mcp` (и `/mcp@bot` в group) отвечает безопасным сообщением про Web ЛК/Web Admin и inline-подтверждения, не печатает Bot Token/токен; при `web_lk_url` кнопка «Open MCP settings» с безопасным URL join (`…?tab=profile#settings`), без `web_lk_url` — кнопка стартового URL без `web_app` (group-safe); `setMyCommands` содержит `start`/`url`/`mcp`, admin scope содержит `mcp`; существующие bot-тесты зелёные.

### Пропущенные проверки и ограничения W4

- Реальный E2E на синтетическом одно-/многоузловом `avari-node`, реальный Telegram-бот/клиенты и реальный MCP-клиент (Claude/ChatGPT/Cursor): **SKIPPED** — этап W5; fixtures проверяют только UI/состояния на синтетических данных и не доказывают готовность реального API/MCP-клиента.
- `sh scripts/check-compatibility.sh "$BASE_API"` / `go test -race ./...` / `sh scripts/check-boundaries.sh`: **SKIPPED** в W4 — публичный OpenAPI, backend-контракт и Go-домены не менялись (кроме `internal/telegrambot/bot.go`/тестов, покрытых targeted race-тестом и `go vet`); oasdiff/buf в окружении отсутствуют.
- `npm run e2e:web` live-smoke (`@live`): **SKIPPED** Playwright — внешний стенд не задан; 4 локальных сценария ключей Web ЛК прошли.
- `gitleaks`: не запускался; использованы только синтетические идентификаторы/аккаунты/`fx-mcp-...` токены в fixtures/тестах, реальные адреса и секреты отсутствуют.
- Ограничения W4: реальный сервер может вернуть `403 telegram_required` при расхождении локального `telegram_bound` — карточка показывает ошибку и предупреждение без формы; сырой MCP-токен живёт только в React-состоянии до reload/отзыва; подтверждения W2/W3 по-прежнему отправляет бот, UI не управляет pending-действиями; rate limit/метрики и release 1.3.0 остаются W5.

---

## W5a (merge 1.2.1 + реальный MCP E2E) — 2026-12-24

- **Дата:** 2026-12-24.
- **Ветка / базовый коммит:** `OstKost/mcp-agent-access`; merge-коммит `be712ec` объединяет `origin/main` `a654af5` (hotfix 1.2.1) поверх W4 `dea644d`; изменения W5a — в коммите `feat(mcp): add real-node MCP E2E and legacy role normalization`.
- **Окружение:** macOS, Go из `backend/go.mod`, Node/npm workspace, production-сборки Web ЛК/Admin/TMA, локальный синтетический `avari-node` + fake Unix runtime + synthetic `Auth.Accounts` (`USER` с `telegramId: 424242`); в E2E-конфигурации узла включён `MCP: { enabled: true, token_ttl_days: 90 }`; реальные Telegram/адреса/секреты не использовались.
- **Область:** merge 1.2.1 — конфликт только в `_docs/README.md` (сохранены ссылка на 1.2.1 evidence и ссылка на MCP W1+W2 evidence), автоматически сохранены `actions.NormalizeRole`, `trust.NormalizeRole`/legacy `permits`, миграция legacy-ролей сессий и аккаунтов, `compat.json` с парами 1.2.1; MCP scopes/principal нормализуют legacy `web-admin`/`desktop-admin` к `admin` (`internal/node/mcp/scopes.go`, `internal/node/transport/mcp/auth.go`, тесты `scopes_test.go`/`auth_test.go`). Реальный E2E: `startRealStack` включает MCP; сценарий `P10-REAL-17` — вход `USER` в Web ЛК, `#settings` → `mcp-tokens-card`, проверка Telegram binding, создание токена через UI (preset keys, `profiles:read/write/export`), проверка отсутствия raw token в `localStorage`/`sessionStorage` и в списке; `/mcp/v1` с `Authorization: Bearer` (client cert не нужен) — `initialize` (capabilities `tools`+`resources`), `notifications/initialized` → `202`, `tools/list` (read + `prepare_create_profile`/`prepare_export_profile`, без admin-инструментов), `tools/call` `get_me`/`list_profiles`, `prepare_create_profile` (`e2e-mcp-op-create`, `p-real-mcp-e2e`, `Real MCP Profile`, `awg`, `Direct`), operator mTLS `pending` → `notified` → `decision approve` с Telegram ID, poll операции до `Applied`, MCP `get_operation`/`list_profiles` (профиль `Applied`), `prepare_export_profile` (`e2e-mcp-op-export`) → подтверждение → `artifact` (`config_base64` декодируется, SHA-256/размер совпадают, QR PNG magic bytes), отсутствие config/base64/connection link в prepare/decision result/pending/audit-срезе; `resources/list` содержит `avari://exports/<artifact_id>`, `resources/read` возвращает config и QR, повторный read → `-32002`; отзыв токена через UI, строка `revoked`, повторный bearer → `401 unauthenticated`; audit `create` операции без секретов; обновлено примечание отчёта `run-real.mjs`.

### Выполненные проверки W5a

| Команда (из корня, если не указано иное) | Результат |
|---|---|
| `npm run e2e:real:single` | PASS: **20/20**, 0 fail, 0 blocked (`tests/e2e/artifacts/real-api-report.json`), включая новый `P10-REAL-17` |
| `npm run verify` | PASS: `eslint` 0 errors (11 существующих warnings), `tsc -b`, SDK **46/46**, UI **19/19**, `build:apps` (admin/web-lk/tma) |
| `cd backend && sh scripts/check-boundaries.sh && go vet ./... && go test -race -timeout 600s ./...` | PASS: границы импортов соблюдены, `go vet` без замечаний, все пакеты `ok`/без тестов, `FAIL` нет; новые тесты `TestValidateScopesNormalizesLegacyRoles` (`internal/node/mcp`), `TestTokenAuthenticatorNormalizesLegacyRole` (`internal/node/transport/mcp`) |
| `git diff --check` | PASS (без пробельных ошибок) |

### Пропущенные проверки и ограничения W5a

- `P10-REAL-17` не создаёт admin MCP-токен: у `ADMIN` в синтетической конфигурации нет `TelegramUserID` (чтобы не менять существующие real E2E сценарии); admin-инструменты (`check_servers`, `list_requests`, `prepare_approve_request`/`prepare_reject_request`) покрыты backend unit/HTTP-тестами W1–W3.
- `prepare_export_profile` подтверждается без создания доменной операции, поэтому operation-scoped `GET /api/v1/audit?operation_id=e2e-mcp-op-export` может быть пустым; auth-аудит `mcp_export_artifact` без base64/config/QR проверен backend-тестами W3, в E2E проверены absence секретов в prepare/decision/pending и audit create-операции.
- Реальный Telegram-бот (отправка файла/QR/подтверждений), реальный внешний MCP-клиент (Claude/ChatGPT/Cursor), многоузловой real E2E и release 1.3.0 (`compat.json` bump, preflight, bundle rehearsal, tag/release) — **W5b**, не выполнялись в W5a; `compat.json` остаётся на 1.2.1 из merge.
- `sh scripts/check-compatibility.sh` / `gitleaks`: не запускались в W5a (oasdiff/buf/gitleaks в окружении отсутствуют; OpenAPI/backend-контракт W5a не менялся, тестовые данные синтетические); проверить в CI/release.

---

## W5b (release prep 1.3.0, полный регресс, rehearsal, preflight) — 2026-12-24

- **Дата:** 2026-12-24.
- **Ветка / базовый коммит:** `OstKost/mcp-agent-access` поверх `cfe0b79` (W5a); release-prep изменения (`compat.json` 1.3.0 + документация/evidence), код backend/клиентов не менялся.
- **Окружение:** macOS arm64, Go `1.27.5`, Node `v26.8.2`, Playwright Chromium; синтетические данные/изолированный root/fake `systemctl`, без реальных серверов/адресов/секретов.
- **Область:** `compat.json` (`release=1.3.0`, `node_storage_schema=10`, сохранены пары 1.2.1, добавлены `1.2.1 -> 1.3.0` `verified-synthetic` и `1.3.0 -> 1.2.1` `not-verified`/`verified-synthetic`), evidence [`1.3.0-release-2026-12-24.md`](1.3.0-release-2026-12-24.md), ADR-038/M14/release plan/decisions/post-rc matrix/`_docs/README.md`/`client-contract-freeze.md`/backend README.

### Выполненные проверки W5b

| Команда | Результат |
|---|---|
| `cd backend && sh scripts/check-boundaries.sh` | PASS (вывод пуст) |
| `cd backend && go vet ./...` | PASS |
| `cd backend && go test -race -count=1 -timeout 600s ./...` | PASS: 38 пакетов `ok`, 8 без тестовых файлов, 0 `FAIL` (включая `internal/node/transport/httpapi` 138.806s, `internal/node/mcp` 1.480s, `internal/node/transport/mcp` 5.764s, `internal/telegrambot` 1.827s, `cmd/avari-node` 21.042s) |
| `python3 -B backend/scripts/release/test_release.py` | PASS: 12/12 OK (8.546s) |
| `python3 -B backend/scripts/release/release_preflight.py --version 1.3.0 --channel stable` | PASS: `PREFLIGHT OK version=1.3.0 channel=stable matching_pairs=1` |
| `npm run regression:release` | PASS: lint 0 errors (11 warnings), `tsc -b`, SDK 46/46, UI 19/19, production-сборки Admin/Web ЛК/TMA, fixtures E2E **28/28**, Playwright Web ЛК **4 passed/1 skipped** (`@live`), реальный одноузловой E2E **20/20** (включая `P10-REAL-17`) |
| `npm run e2e:real:multinode` | FAIL 0/7: macOS `listen EINVAL` на Unix-сокете `tests/e2e/.tmp/real-multinode/runtime-node-a.sock` (длина пути >104 байт в worktree), каскадные UI/connection ошибки; не дефект кода, требует запуска на Linux/коротком пути |
| `git diff --check` | PASS |
| `gitleaks dir --redact --no-banner .` | 104 находки в отчёте (94 в логе первого прогона до появления multinode-артефактов): все в игнорируемых `apps/*/dist/`, `tests/e2e/.tmp/**`, `tests/e2e/artifacts/**` и 2 существующих `generic-api-key` false-positive в неизменённом `backend/internal/node/ownerresult/results.go`; реальных секретов в изменениях нет |
| `cd backend && sh scripts/check-compatibility.sh "$BASE_API"` | SKIPPED: `oasdiff: command not found` (OpenAPI contract-тесты Go проходят; сравнение в CI) |
| `cd backend && sh scripts/check-proto.sh` | SKIPPED: `protoc: command not found` (proto/generated не менялись) |

### Synthetic rehearsal W5b

- Baseline bundle `avari-1.2.1-linux-amd64.tar.gz` из тега `v1.2.1` (detached worktree, удалён после сборки): SHA-256 `fa5395803806f1a1ede5b92a5be5038d0b792592867b6c1f2784b9e7aaf35fb6` (совпал с опубликованным ассетом 1.2.1), 89 576 744 байт.
- Bundle `avari-1.3.0-linux-amd64.tar.gz` из текущего worktree (`cfe0b79` + release-prep): SHA-256 `4a6c03ba9bc403852bb849afd5efdd9c215607bb009db0e27b02552b74d1ea61`, 90 157 723 байт.
- Изолированный `--root` + fake `systemctl` (лог в `<tmp>`): deploy 1.2.1 `--activate` → `current -> releases/1.2.1`; dry-run upgrade 1.2.1→1.3.0 (план, systemctl не вызывался); upgrade 1.2.1→1.3.0 `--activate` → `current -> releases/1.3.0`, `VERSION=1.3.0`, все 9 компонентов; rollback 1.3.0→1.2.1 `--activate` → `current -> releases/1.2.1`; обратный upgrade 1.3.0→1.2.1 отклонён (`upgrade pair 1.3.0 -> 1.2.1 is not accepted`, exit 1); повторный upgrade 1.2.1→1.3.0 → `current -> releases/1.3.0`. Fake systemctl: `daemon-reload`, `enable/restart avari-runtime.service avari-node.service`.

### Пропущенные проверки и ограничения W5b

- Реальный внешний MCP-клиент (Claude/ChatGPT/Cursor), реальный Telegram-бот/токен и реальный runtime gate export не запускались — release-time ручная проверка (E2E использует fake runtime/fake Telegram).
- Admin MCP-токен в real E2E пропущен (у синтетического ADMIN нет TelegramID; admin-инструменты покрыты unit/HTTP-тестами W1–W3).
- `e2e:real:multinode` не прошёл из-за ограничения macOS на длину пути Unix-сокета; многоузловой real E2E на 1.3.0 не подтверждён в этом окружении.
- `oasdiff`/`protoc` отсутствуют; проверки совместимости OpenAPI/proto выполнить в CI (OpenAPI contract-тесты Go проходят, proto не менялся).
- Публикация: `v1.3.0` опубликован 24.12.2026 (GitHub Release, workflow `Release` run [51455115099](https://github.com/OstKost/avari-cluster/actions/runs/51455115099) успешно, Environment `release` подтверждён; assets `amd64`/`arm64`/`node-sites`/`release-manifest.json`/`.sig` проверены, `manifest signature OK`, SHA-256 `amd64` совпал с rehearsal). Выкладка на серверы/флот не выполнялась — остаётся ручными шагами владельца; см. `1.3.0-release-2026-12-24.md`.
