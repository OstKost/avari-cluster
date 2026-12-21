# Свидетельства admin-мутаций первого релиза (поток Admin, contracts/e06-v8)

Дата: 2026-12-22. Ветка: `feat/admin-mutations` (worktree Admin), база
`main` `74cf155` + merge E05 `origin/main` `460b205` (`9732b0a`) + merge
полного `contracts/e06-v6` (`1613995`, `origin/main` `5546c64`) + merge
полного `contracts/e06-v7` (`c1353e8`, обновлённый тег `50b684f`, исправлены OpenAPI-схемы 400/404/409/415 session/commands). Тег
`contracts/e06-v8` опубликован поверх v7 после проверки регрессий;
`git merge-base --is-ancestor contracts/e06-v7 HEAD` = 0; v6/v7-код на месте
(`billing.go`, `roles.go`, `registration.go`). После фикса Billing `50b684f`
(OpenAPI session/commands 400/404/409/415 снова `Invalid/NotFound/Conflict/
UnsupportedMedia`) ветка синхронизирована merge-коммитом с `50b684f`;
`oasdiff breaking` против `origin/main` — `No breaking changes`; тег
`contracts/e06-v8` указывает на финальный merge-коммит ветки. Обозначения вердикта: **PASS (synthetic/local)** —
воспроизводимая локальная проверка на синтетике; **PASS (v6/v7 merge)** —
регрессии смежных контрактов проверены после merge; **NOT RUN** — проверка
не выполнялась в этом окружении.

Окружение: macOS arm64, Go 1.27.5, Node v26.8.2, npm 11.19.1, SQLite
(modernc) / временные тестовые БД, синтетические Ed25519-ключи и сертификаты,
сгенерированные внутри тестов; реальные профили, credentials, Bot Token и
инфраструктурные данные не использовались.

## Реализованный срез

| Область | Что проверено | Свидетельство/тест | Вердикт |
|---|---|---|---|
| `membership:write` и read `/membership` | Store/история/версии; handoff при отсутствии подписи; authority `avari-membership-record-v1`; идемпотентность и `409` при другом payload; отзыв блокирует ожидающие admin-операции и новые session-команды; read расширен `subject/actor_id/node_id/role/status/key_fingerprint/note/version/updated_at/expires_at` | `TestMembershipSignedHandoffVersionAndRevocation`, `TestAdminSessionMutationsEndToEnd`; `GET /membership` в HTTP-тесте | PASS (synthetic/local) |
| `trust:checkpoint` | Challenge handoff → authority-подпись `avari-trust-checkpoint-v1` → `Freshness.Accept` (подпись/кластер/узел/challenge/TTL/история); `fresh:true`/`checkpoint_version` в `/trust`; неподписанный/чужой/просроченный/replay отклоняются; приватный ключ не в Node/БД/логах | `TestCheckpointHandoffStalenessAndAudit`, `TestAdminSessionMutationsEndToEnd`; audit без токена/ключей | PASS (synthetic/local) |
| `grant:issue` / `grant:revoke` | `grant v3` + `avari-grant-event-v1`; валидация action/role/owner/profile/TTL ≤30д; запрет self-admin эскалации; pending handoff; отзыв блокирует новые команды verifier и ожидающие admin-операции с grant_id; duplicate/unknown → `409`/`404`; неверная подпись отклоняется | `TestGrantIssueRevokeHandoffAndPolicies`, `TestAdminSessionMutationsEndToEnd`; `reg.GrantActive` real `trust.SignedRegistry` | PASS (synthetic/local) |
| `node:write` и read `/nodes` | Authority `avari-node-record-v1`; версии/metadata; строгая валидация адреса (отказ URI/userinfo/zone/bad port/мусор), ролей Entry/Exit/Owner, protocols без дублей; read объединяет метаданные и trust-реестр (`status/version/error`) | `TestNodeMetadataSignedHandoffAndValidation`, `TestAdminSessionMutationsEndToEnd` | PASS (synthetic/local) |
| `cascade:write` и read `/cascades` | Доменный store/CRUD/switch; валидация ID/приоритетов/дублей/protocol/mode и правил `domain`/`domain-suffix`/`ip-cidr`/port/transport; default `Cascade`; durable intent; `ApplyCascade`/`ObserveCascade`; `Applied` только по наблюдению; `Applying` + reconciliation при недоступности; `ErrUnhealthyExit`/конфликт версии → `Conflict`; `force` только break-glass; read реальных данных | `TestCascadeDomainRuntimeFencingAndRecovery`, `TestAdminSessionMutationsEndToEnd`, `internal/cascade` policy tests | PASS (synthetic/local, fake runtime gate) |
| `limit:write` / `/limits` / `/self/limits` | Версионированное хранилище role/user; optimistic concurrency; валидация ключей/значений/субъектов; read admin и self; реальное применение `profiles`/`keys` при `create/critical:create/self:profile:create` (минимум из personal/role), `409 limit_exceeded` + аудит; Web ЛК читает `self/limits` | `TestLimitWriteNormalizationAndEnforcementView`, `TestAdminSessionMutationsEndToEnd` | PASS (synthetic/local) |
| Безопасность/аудит/контракт | Session cookie + CSRF + доверенный Origin, `401/403/409/400/503`, `stale_trust`, строгий JSON (DisallowUnknownFields), idempotency `operation_id`/payload digest/expected_version, аудит без секретов, OpenAPI validation | `TestAdminSessionMutationsEndToEnd`, `TestOpenAPIContract`, `TestAuthOpenAPIContract` | PASS (synthetic/local) |
| Web Admin / SDK | Trust (membership/checkpoint/grants), Nodes add/edit, Cascades create/edit/switch, Limits page; OperationCard показывает `pending_authority` handoff; fixtures/SDK обновлены; Web ЛК self-limits | `npm run e2e:fixtures` 20/20 PASS; `npm test` 26 SDK + 5 UI PASS; `npm run typecheck/lint/build:apps` PASS | PASS (fixtures/synthetic) |

## Выполненные команды и результаты

| Команда | Результат |
|---|---|
| `cd backend && go test ./...` | PASS (все пакеты, включая `internal/node/admin`, `transport/httpapi`, `trust`, `cascade`, `cascaderuntime`, `runtimeport`, `cmd/avari-node`, `cmd/avari-membership`) |
| `cd backend && go test -race ./...` | PASS (все пакеты после merge E05 и v6; admin `TestMembership*`/`TestNodeMetadata*`/`TestGrant*`/`TestCheckpoint*`/`TestLimit*`/`TestCascade*`, `TestAdminSessionMutationsEndToEnd` и существующие auth/registration/trust/cascade/runtime тесты) |
| `cd backend && go vet ./...` | PASS (без замечаний) |
| `cd backend && sh scripts/check-boundaries.sh` | PASS |
| `cd backend && sh scripts/check-proto.sh` | NOT RUN: `protoc: command not found` в окружении; proto-файлы не изменялись |
| `npm run typecheck` | PASS |
| `npm run lint` | PASS (0 errors; 7 pre-existing warnings) |
| `npm test` | PASS: SDK 26/26, UI 5/5 |
| `npm run build:apps` | PASS (web-admin, web-lk, tma-user) |
| `npm run e2e:fixtures` | PASS: 20/20 сценариев (включая membership/trust, Nodes, Cascades, Limits, Billing v7, A11Y; synthetic fixtures) |
| `gitleaks dir --verbose --redact --no-banner .` (после очистки build `dist`) | PASS, `no leaks found` |
| `python3 -B scripts/release/test_release.py` | PASS, 5 тестов |

## Ограничения и что не проверено

- **Тег `contracts/e06-v8` опубликован поверх полного `contracts/e06-v7`:**
  v6/v7 сохранены и проверены после merge (`0cd8d05`). UI назначения ролей
  (`role:assign`) остаётся read-only до обновления потоком B; backend v6
  `role:assign` сохранён и проверен тестами v6.
- **Реальный E2E на `avari-node` и live runtime/VM для каскадов не
  перепрогонялся** в этом раунде: проверки выполнены на HTTP-слое с реальным
  `trust.SignedRegistry`/`trust.Freshness` и fake gate; VM-прогон E05 и
  реальные профили/credentials остаются отдельными свидетельствами.
- `request:decide`, регистрация/одобрение заявок и `role:assign` приходят из
  полного `contracts/e06-v6`, смерженного в ветку; UI заявок приведён к v6
  (роль `user`, baseline grants, причина отказа обязательна), backend
  `role:assign` проверен тестами v6. UI назначения ролей в реальном API
  остаётся read-only до обновления потоком B (старый матричный редактор не
  отправляет `role:assign`).
- Биллинг v7 смержен и сохранён (`/billing`, `/self/billing`, session-команды
  billing, schema 10, UI Web Admin/Web ЛК «Оплата»); v8-изменения применяются
  поверх v7 без изменения billing-контракта.
- `expires_at`/предел длительной изоляции, Desktop Admin/Mobile Client, v0.8
  M19–M23, импорт Avari Keys, реальный TMA QA/POC-006 остаются вне scope.
- Node identity enrollment/rotate/revoke ключей и discovery-публикация не
  подменяются `node:write`: используются существующие authority-signed
  `avari-node-event-v1`/`Directory` контуры; metadata узла версионируется и
  отдаётся в `/nodes`.


## Обновление клиентского среза v8 (поток B, 22.12.2026)

| Проверка | Результат |
|---|---|
| `npm run test:sdk` / `npm run test:ui` | PASS: SDK **30/30**, UI **6/6** (добавлен тест `OperationCard` `pending_authority` handoff) |
| `npm run e2e:fixtures` | PASS: **21/21** (membership/trust + `pending_authority` handoff UI, Nodes, Cascades, Limits, Billing v7, v6 Requests/Roles, A11Y) |
| `npm run e2e:real:single` | PASS: **19/19** (`P10-REAL-16`: UI формы membership/trust checkpoint signed JWS/grant issue+revoke/node/cascade/limit, authority CLI `sign-json`/`checkpoint` + `/admin/v1/admin/events`, stale_trust 403 → refresh → retry, conflict 409, invalid 400, cascade `ApplyCascade`/`ObserveCascade` + аудит) |
| `npm run e2e:real:multinode` | PASS: **7/7** (`P10-MULTI-REAL-07`: v8 admin-мутации на node-b после failover, включая authority handoff/signing и stale/refresh) |
| `npm run lint` / `npm run typecheck` / `npm run build:apps` | PASS (0 errors; 10 warnings) |
| Release tooling | `test_release.py` 7 tests OK; `release_preflight.py --version 0.1.0-rc.1 --channel rc` `PREFLIGHT OK matching_pairs=2`; `bash -n` 0 ошибок; `go test -race ./internal/updater ./cmd/avari-cluster-updater` ok |

Подробные свидетельства: [client-release-evidence.md](../client-release-evidence.md), `real-api-report.json`, `real-multinode-report.json`.
