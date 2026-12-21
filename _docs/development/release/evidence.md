# Пакет свидетельств для go/no-go

Дата сборки отчёта: 2026-12-21. Ветка потока A: `work/platform-release`.
Окружение локальных проверок: macOS arm64 (Darwin 27.3.0), Go 1.27.5, Python
3.14.7, curl 8.14.1; синтетические данные, без реальных профилей и credentials.
Базовый SHA: `1b1a71c` (`origin/main`); интеграционный SHA потока A фиксируется
после merge всех веток потока A (см. `git log work/platform-release`).

Обозначения вердикта: **PASS (synthetic/local)** — воспроизводимая локальная
проверка на синтетике; **BLOCKER RC** — обязательная проверка не выполнена или
не подтверждена на требуемом окружении; **PASS (client B)** — вне потока A;
**вне scope RC** — вынесено/отменено решением владельца и не блокирует RC.

**Решения владельца о scope первого релиза (22.12.2026):**
1. **E08-S02/POC-006** (30-дневные измерения доступности) вынесены за первый
   релиз (post-RC), не RC-блокер; SLO/методика сохранены как отложенные
   измерения после релиза ([poc-006-measurements.md](poc-006-measurements.md)).
2. **Реальный Telegram QA для TMA** перенесён на этап выпуска/эксплуатации
   (release-time QA: проверка после выкладки и хотфиксы по необходимости), не
   RC-блокер; чек-лист и фикстуры сохранены
   ([tma-real-telegram-qa.md](tma-real-telegram-qa.md)).
3. **E08-S09** (импорт/экспорт пользователей Avari Keys) отменён полностью:
   экспорт/миграция не выполняются, production CLI/экспортёр/runbook не нужны,
   `internal/importusers` не подключается к production; старые пользователи
   Avari Keys регистрируются в v2 заново, старые профили/ключи/пароли не
   переносятся. E08-S09 и импорт пользователей — вне scope первого релиза.
4. **Самостоятельная регистрация Web ЛК, одобрение заявки в Web Admin и
   назначение ролей существующим аккаунтам (`role:assign`) возвращены в scope
   первого релиза (решение владельца 22.12.2026):**
   `POST /api/v1/auth/register` → Pending; вход до одобрения запрещён
   (`403 registration_pending`/`registration_rejected`); `GET /api/v1/requests`
   (`request:read`) и `request:decide` (критический grant + свежий trust)
   возвращены в backend; approve даёт роль `user` и автоматические baseline
   grants `self:profile:read/create/export`, `self:limit:read`.
   `role:assign` (критический grant + свежий trust) меняет роль
   `user ↔ web-admin` с optimistic concurrency (`expected_version`),
   отзывает сессии цели, запрещает self-change и снятие последнего
   `web-admin`, не допускает эскалации/использования старых grants другого
   role; `desktop-admin` отклоняется. Billing в v6 не добавлялся
   (`/api/v1/billing` совместим; v7 — поток Billing). Остальные
   admin-мутации (`membership:write`, `trust:checkpoint`, `grant:issue/revoke`,
   `node:write`, `cascade:write`, `limit:write`) **не post-RC, а в scope
   первого релиза отдельным потоком Admin (`contracts/e06-v8`,
   `feat/admin-mutations`)**; `billing:adjust`/billing review — поток Billing
   (`contracts/e06-v7`). В v6 backend эти действия пока возвращают
   `400 unsupported_action` до v8. Контракт **`contracts/e06-v6`**
   ([notice](e06-contract-v6-notice.md)).

## Свидетельства по областям go/no-go

| Область | Story/PoC | Окружение и версии | Ссылка на отчёт/команду | Фактическое измерение/результат | Вердикт | Ответственный / блокер |
|---|---|---|---|---|---|---|
| Сквозной сценарий | E01–E04, E08-S03 | macOS arm64, Go 1.27.5, FakeGate/SQLite; baseline `1b1a71c` + поток A | `go run ./cmd/avari-lab`; `go test -race ./cmd/avari-node ./internal/node/...` | Сценарий создания/отзыва, Pending/Applied, повтор безопасен; `TestDistributedReplay`/`TestOfflineRoundTrip` проходят | PASS (synthetic/local) для Node/FakeGate | Integration/Node |
| Сквозной сценарий | E04-S02–S06, POC-011 | Linux VM Debian 13 ARM64, QEMU 11.2.0/HVF, образ SHA-512 `4322dbe8…` | [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md), `scripts/lab/run.py` | AWG Direct OK, Hy2 Direct OK, Mieru Direct OK, VLESS RuntimePort OK; AWG/Hy2/Mieru/VLESS cluster/combined/reboot сценарии — exit 0 | **PASS (VM)** | Runtime + QA |
| Сквозной сценарий | E05-S01–S07, POC-001–005 | Linux VM Debian 13 ARM64 (QEMU 11.2.0), реальные AWG/Hy2/Mieru Entry→2 Exit; локально Go 1.27.5 | [vm-cascade-2026-12-21.md](evidence/vm-cascade-2026-12-21.md), `scripts/lab/run.py --runtime <cascade> --cascade` и `--cascade-proto hy2|mieru --cascade-probe`; `go test -race ./internal/cascade ./internal/cascaderuntime ./internal/runtimeport ./internal/hy2runtime ./internal/mieruruntime` | Реализованы `internal/cascaderuntime` (`ApplyCascade`/`ObserveCascade`, health loop, sticky failover, fail closed, policy routing nft/ip rule для AWG и app-level exit tunnel clients для Hy2/Mieru, DNS-aware domain-suffix proxy), `avari-runtime -cascade-config`, service-auth exit mode. VM: AWG double-hop + split TCP/UDP/53 + DNS domain split, recovery **156 мс**; **Hy2 Double Hop** с реальными Hy2 Exit-серверами/туннелями, TCP/UDP + domain split, recovery **2138 мс**; **Mieru Double Hop** с реальными Mieru Exit-серверами/туннелями (TCP/UDP associate) + domain split, recovery **1031 мс**. Во всех: sticky без failback, fail closed, Direct IP/domain продолжает работать, Collector не участвует, профиль клиента не изменён, восстановление после рестарта. Manual switch/force — unit-тесты (отдельный VM-сценарий не добавлялся) | **PASS (VM, POC-001–005 + domain-suffix split)** | Node+Runtime+QA |
| Доступность и целостность | E03-S02–S06, POC-007/008 | macOS, Go 1.27.5, SQLite/FakeGate | `go test -race ./internal/node/{catalog,commands,storage,coordination,ownerresult,transport/...}` | Pending/Conflict/Rejected, повтор/сходимость, каталог users, export с Owner — PASS | PASS (synthetic/local) | Node |
| Доступность и целостность | E07-S01–S04 | macOS, Go 1.27.5, SQLite | `go test -race -v ./internal/monitoring`; `scripts/release/test_release.py` | Дедупликация, retention, Stale/Unknown vs Down, алерты open/close, bounded queue, gap после Collector down, auth токенов — PASS | PASS (synthetic/local) | Monitoring |
| Доступность и целостность | E07-S04 + E05-S05 (Collector down + VM failover) | Linux VM AWG/Hy2/Mieru Entry+2 Exit; Collector не запущен/недоступен | [vm-cascade-2026-12-21.md](evidence/vm-cascade-2026-12-21.md); `internal/cascade TestLocalFailoverWorksWithCollectorDown` | На VM всех трёх протоколов failover/fail-closed работают локально без Collector; Direct продолжает работать при отказе всех Exit; синтетический тест Collector-down PASS | **PASS (VM, AWG/Hy2/Mieru)** | QA + Monitoring + Runtime |
| Доверие и UX | E02-S01–S05, POC-009 | macOS, Go 1.27.5, SQLite/mTLS/FakeGate | `go test -race ./internal/node/trust ./internal/node/commands ./internal/node/storage ./cmd/avari-node ./internal/node/transport/trustgrpc` | Grant v2/v3, freshness 300 с, отзыв, аудит без секретов, POC-009 на двух процессах — PASS. **Решение владельца 2026-12-21:** `expires_at` профиля и предельный срок длительной изоляции отложены в post-RC; в первом релизе не реализуются, известное ограничение/вне scope, не RC-блокер | **PASS (реализованный срез)** / post-RC ограничение | Security + QA |
| Доверие и UX | E06 backend (auth/session/CSRF/grant v3/TMA/passkey/export) | macOS, Go 1.27.5, SQLite | `go test -race ./internal/node/auth/... ./internal/node/transport/httpapi ./internal/node/trust`; `TestAuthOpenAPIContract` | Login/logout cookie+CSRF+Origin, TMA Ed25519/fallback/replay, passkey, grant v3/session command, отказ без изменения состояния, аудит без секретов — PASS | PASS (synthetic/local) | Platform stream A |
| Доверие и UX | E06-S02/S04/S05, POC-010 клиенты | macOS, Node 26, Chrome headless + real `avari-node` (1 и 2 узла, `contracts/e06-v5`) | `npm run lint/typecheck/test/build:apps`; `npm run e2e:fixtures`; `npm run e2e:real`; [client-release-evidence.md](client-release-evidence.md) | Fixtures 17/17; реальный E2E на v5: 1 узел **14/14** (CORS trusted/untrusted без proxy, grant-проверки read, read-формы, block/unblock, Collector proxy, passkey CDP, rotate metadata/self-export, UI-скрытие admin-мутаций вне релиза) и 2 узла **5/5** (реальные origin + Node CORS, автодоставка `create` через Peers → Owner Applied, failover, 401 reauth, OperationID/статус/черновик, Owner export/VPN). Реальные Telegram-клиенты/тестовый бот не проверены — [release-time QA TMA](tma-real-telegram-qa.md) после выкладки (решение владельца 22.12.2026, не RC-блокер). **Координация 22.12.2026:** v6 (регистрация/одобрение/роли) — наш поток; v7 Billing (billing/оплата в ЛК + минимальный billing review) и v8 Admin (`membership:write`, `trust:checkpoint`, `grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write`) — отдельные потоки, **все три слоя в scope первого релиза**, не post-RC; `expires_at`/длительная изоляция — post-RC; B обновляет UI/E2E по v6, затем v7/v8 | **PASS (client B v6/v7/v8 real Node, #155)**; fixtures 21/21, real single 18/18 + multinode 6/6 на полном v8; реальный Telegram — release-time QA (не RC-блокер); `expires_at` — post-RC; SLO 99.5%/30д утверждены (измерения post-RC) | Client (поток B) + QA + поток A + Billing/Admin |
| Доверие и UX | E06-S02 registration/approval + role:assign (v6) | macOS, Go 1.27.5, SQLite/FakeGate, синтетические аккаунты | `go test -race ./internal/node/transport/httpapi -run 'TestRegistration|TestRoleAssign'`; `go test ./internal/node/auth/... ./internal/node/trust`; `sh scripts/check-proto.sh` | **Реализовано в `contracts/e06-v6`:** публичная регистрация (`login/password/name?`) → Pending без сессии; Argon2id + политика пароля, rate limit, generic `202` для дубликата (анти-перечисление), аудит без секретов; password/TMA/passkey login Pending/Rejected → `403 registration_pending`/`registration_rejected` без cookie/grants; `GET /api/v1/requests` (`request:read`) отдаёт заявки `New/Approved/Rejected`; `request:decide` (критический grant + свежий trust) approve → Active/role `user` + baseline grants `self:profile:read/create/export` + `self:limit:read`, reject с причиной → вход запрещён; далее login → session grants → self availability → self profile create → Owner export; роль `user` обязательна (admin-роль в approve отклоняется); `role:assign` (критический grant + свежий trust, optimistic concurrency `expected_version`) `user ↔ web-admin`, `desktop-admin` → `400 invalid_role`, self-change → `403 self_role_change_forbidden`, last web-admin → `409 last_web_admin`, stale version → `409 conflict`, неактивный → `409 account_not_active`; сессии цели отзываются, старые grants другого role не возвращаются/не проходят role-aware проверки, новые admin grants автоматически не выдаются (без эскалации); `GET /api/v1/roles` отдаёт `accounts[]`/`assignable`; конфигурация `Auth.Registration.AuthorityKeyFile`/`GrantTTL`; Proto не менялся; billing не добавлялся (`/api/v1/billing` совместим) | **PASS (backend, synthetic/local, v6); client B UI/E2E v6 — #155 (real single 18/18, multinode 6/6)** | Platform A (backend) + Client B (UI/E2E) |
| Доверие и UX | E06-S02/S04/S05, backend v3–v5 | macOS, Go 1.27.5, SQLite/gRPC; `work/platform-release` @ `contracts/e06-v5` | `go test ./...`; `go test -race` изменённых пакетов; `sh scripts/check-proto.sh` | Реализованы: `block/unblock` профиля (critical grant + fresh trust, status Blocked, export 403, runtime снятие/восстановление доступа, owner result replication), metadata после rotate, `PendingCommand` metadata, CORS/Origin, `validGrantActions`/критические действия, grant-проверки read-маршрутов, read-формы membership/trust/grants/roles/nodes, Collector proxy для `monitoring/overview`, подтверждён Owner export на origin владельца. **Координация 22.12.2026:** v6 (регистрация/одобрение/роли) реализован; остальные admin-мутации в scope первого релиза отдельными потоками: v7 Billing (`billing:adjust`/billing review) и v8 Admin (`membership:write`, `trust:checkpoint`, `grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write`); в v6 backend они пока `400 unsupported_action` до v8 ([admin-scope-first-release.md](admin-scope-first-release.md)); это не post-RC | **PASS (реализованный срез v5/v6)**; v7/v8 — отдельные потоки в scope | Platform A (backend) + Billing/Admin |
| Доверие и UX | E06-S02/S04/S05, admin-мутации v8 | macOS arm64, Go 1.27.5, SQLite; ветка `feat/admin-mutations` (merge E05 `460b205`, полного v6 `5546c64`, обновлённого полного v7 `50b684f`) | `go test -race ./...`; `go vet ./...`; `sh scripts/check-boundaries.sh`; `go test ./internal/node/admin ./internal/node/transport/httpapi`; `npm run lint/typecheck/test/build:apps`; `npm run e2e:fixtures` | Реализованы `membership:write` (store/история/версии, authority `avari-membership-record-v1`, отзыв блокирует pending и session-команды), `trust:checkpoint` (challenge → authority-подпись → проверка `Freshness`/TTL/монотонности), `grant:issue/revoke` (v3+event, TTL/scope/self-admin guard, pending-блокировка), `node:write` (authority metadata + строгая валидация адресов/протоколов), `cascade:write` (CRUD/switch, политика domain/domain-suffix/CIDR/port/TCP-UDP, default Cascade, Apply/Observe+reconciliation) и `limit:write`/`/limits`/`/self/limits` (enforcement `profiles`/`keys` при создании профиля). Тесты: admin 6/6 сценариев, HTTP E2E-срез, общий `go test -race ./...` PASS; fixtures E2E 20/20 PASS; SDK 26 + UI 5 PASS. **Тег `contracts/e06-v8` опубликован поверх полного `contracts/e06-v7` (`50b684f`, v6 внутри);** реальный E2E с live runtime/VM и authority-подписью не перепрогонялся | **PASS (synthetic/local)** / v8 выпущен поверх v7 | Platform Admin |
| Доверие и UX | E07-S05 UI-диагностика | Web Admin потока B (fixtures E2E `P10-S02-06`), backend Node | `client-release-evidence.md`, `TestMonitoringOverviewProxiesCollector`, запрос B v3 §4 | UI-экран и баннер Collector down проверены на fixtures; Node `GET /api/v1/monitoring/overview` проксирует Collector server-side при `Monitoring: {CollectorURL, CollectorToken}` (sources/zones, Collector down → `200 collector_available:false`, токен не отдаётся); реальный Collector proxy проверен B в E2E v5 | **PASS (backend proxy + B real E2E)** | Client (поток B) + Monitoring + Platform A |
| Доверие и UX | Биллинг/оплата первого релиза (v7) | macOS, Go 1.27.5, Node 26.8.2, SQLite schema 10, Chrome headless + real `avari-node`; v6 `6d1d0f2` смержен | `go test -race -count=1 ./...`; `go vet ./...`; `sh scripts/check-boundaries.sh`; `npm run typecheck/lint/test:sdk/test:ui/build:apps`; `npm run e2e:fixtures`; `npm run e2e:real:single`; `npm run e2e:real:multinode`; [billing-release-evidence.md](billing-release-evidence.md), [v7 notice](e06-contract-v7-notice.md), [ADR](billing-ownership-adr.md) | Реализован Node-локальный биллинг (schema 10): деньги int64 копейки, идемпотентность `operation_id`, транзакционные `pending→confirmed/rejected`, одна pending-заявка, rate limit 5/5м, аудит без секретов, grants `billing:review/adjust/configure` (fresh trust) и `self:balance:read/self:billing:pay/snooze`; Web ЛК «Оплата», Web Admin «Биллинг» (реквизиты/заявки/ручная запись/аудит); v6 baseline grants расширены billing-действиями. Local checks PASS: backend race/vet/boundaries, OpenAPI contract, SDK 25/25, UI 5/5, builds, fixtures **19/19**, real single **16/16** (`P10-REAL-12` billing, `P10-REAL-13` register→approve→login→billing), multinode **5/5**, release scripts 5/5, gitleaks clean. **Остаётся:** клиентские UI v6/v7/v8 в потоке B; VM upgrade schema 10 — **PASS** ([vm-upgrade-schema10-2026-12-22.md](evidence/vm-upgrade-schema10-2026-12-22.md)); `check-proto.sh` не запускался в ветке Billing (proto не менялся); Node-локальная репликация billing post-v7 | **PASS (billing slice, synthetic/local + real Node, tag `contracts/e06-v7` поверх v6)** | Billing stream + B (v6 UI) + QA/Ops |
| Эксплуатация | E08-S01 | Linux VM Debian 13 ARM64 (QEMU 11.2.0), release bundle `0.1.0-rc.1`, синтетические конфиги | [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md), `scripts/lab/release.sh --release-bundle`; `scripts/release/test_release.py` | `Release deploy OK`: deploy.sh → systemd Node/runtime/Collector/Probe, check-config, smoke, diagnose, Probe→Collector observation; локальные тесты скриптов PASS | **PASS (VM)** | Ops + Integration |
| Эксплуатация | E08-S02, POC-006 | macOS, локальный HTTP harness; внешние сети/VM — нет | `poc-006-measurements.md`, `scripts/release/measure.sh`, `test_release.py` | **SLO утверждён владельцем 2026-12-21:** доступность ≥ **99.5% за 30-дневное окно наблюдения**; методика/порог сохранены. Harness вернул `availability_percent=100.0` на локальном HTTP (синтетика). **Решение владельца 22.12.2026:** 30-дневные измерения вынесены за первый релиз (post-RC), не RC-блокер; выполняются после релиза | **Вне scope RC (post-RC)** — отложенные измерения после релиза | Ops + QA |
| Эксплуатация | E08-S03 | Linux VM Debian 13 ARM64, QEMU 11.2.0, синтетические ключи/БД | [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md), `scripts/lab/run.py --reboot --service-bin`; `go test -v ./cmd/avari-backup` | `AWG Direct SAVED` / `AWG Direct RESTORED` (backup/stage/compare-current, reboot, revoke, quarantine stale archive, Owner replacement, fresh/retired); `TestOfflineRoundTrip` PASS | **PASS (VM)** | Ops + Security |
| Эксплуатация | E08-S04 | Linux VM Debian 13 ARM64; baseline `main` `1b1a71c` → финальный merged main `c4fcb04` (v6+v7+v8+Nodes reliability+release-tooling; merge `8d1116c`); Node storage schema **7→10** | [vm-upgrade-schema10-2026-12-22.md](evidence/vm-upgrade-schema10-2026-12-22.md) (исторический [vm-upgrade-2026-12-21.md](evidence/vm-upgrade-2026-12-21.md) для schema 9), `scripts/lab/run.py --release-bundle <rc1> --previous-bundle <rc0>`; `scripts/release/test_release.py` | **Финальный VM-прогон 2026-12-22:** `0.1.0-rc.0 → 0.1.0-rc.1`: deploy baseline, реальная операция `op`, upgrade+активация, миграция БД **7→10** (`profile_metadata` + `billing_payments`, операция сохранена), smoke/diagnose PASS; mixed-version старый Node отвергает v10 (`unsupported database version 10`); rollback `rc1→rc0` + восстановление согласованной pre-upgrade БД (schema 7), операция доступна, baseline smoke PASS. В `compat.json`: `node_storage_schema: 10`, пара `rc0→rc1` upgrade/rollback verified, `rc1→rc0` rollback verified, same-artifact synthetic; preflight `0.1.0-rc.1/rc` OK, `test_release.py` 7/7 PASS | **PASS (VM, schema 7→10)** | Ops + QA |
| Эксплуатация | E08-S09 (отменён) | macOS, Go 1.27.5, SQLite/FakeGate, синтетическая выгрузка | `go test -race -v ./internal/importusers` | **Решение владельца 22.12.2026: E08-S09 отменён полностью** — экспорт/миграция пользователей Avari Keys не выполняются, production CLI/экспортёр/runbook не нужны, `internal/importusers` не подключается к production. Старые пользователи Avari Keys регистрируются в v2 заново; старые профили/ключи/пароли не переносятся. Синтетический тест пакета сохранён только как исторический артефакт | **Вне scope RC (отменено)** | Product + Security |
| Эксплуатация | E08-S07/S08 | `origin/main` `cc187d6` (merge PR #155 client v6/v7/v8 поверх `c4fcb04`: v6 `5546c64`, v7 `34c23c2`, v8 `c4fcb04`, Nodes reliability #149, release-tooling #153, VM/compat/docs #154; теги `contracts/e06-v6/v7/v8` — предки main) | этот файл, `go-no-go-e08-s07.md`, `release-checklist.md`, `e08-deployment-runbook.md`, `release_preflight.py` | В main: v6 (регистрация/одобрение/роли), v7 (Billing/оплата в ЛК + billing review), v8 (остальные admin-мутации), Nodes reliability, release-tooling (`.github/workflows/release.yml`, `release_preflight.py`, `release-checklist.md`, updater/bundle). Финальный VM upgrade/rollback schema 10 — PASS; preflight `0.1.0-rc.1/rc` OK; `test_release.py` 7/7 PASS; CI main зелёный. Инженерные RC-свидетельства закрыты, клиенты B #155 в main (fixtures 21/21, real single 18/18 + multinode 6/6); остаются ручные шаги владельца Release (signing key/Environment/серверы) и go/no-go; POC-006 post-RC, TMA release-time, E08-S09 отменён | **ГОТОВ К GO/NO-GO (решение владельца)** | QA + Ops + владелец релиза + B |
| Выпуск | E08-S07 | — | шаблон go/no-go ниже | Инженерных RC-блокеров нет; риски/решения по scope зафиксированы в `go-no-go-e08-s07.md`; ответственный за go/no-go и дата контрольной выкладки назначаются владельцем | Ожидает решения владельца | Владелец релиза |

## Проверки кода и контрактов (фактические результаты)

Выполнено в `backend` на macOS arm64, Go 1.27.5, синтетические данные:

| Проверка | Команда | Результат |
|---|---|---|
| Тесты с race | `go test -race ./...` | PASS (все пакеты, включая auth/passkey/session/tma, cascade, monitoring, catalog, runtime, httpapi, trustgrpc; `importusers` — исторический пакет, к production не подключён) |
| Vet | `go vet ./...` | PASS |
| Границы импортов | `sh scripts/check-boundaries.sh` | PASS |
| Секреты | `gitleaks dir --verbose --redact --no-banner ..` | PASS, `no leaks found` |
| Release-скрипты | `python3 -B scripts/release/test_release.py` | PASS, 5 тестов (deploy/rollback, SHA256/path traversal, config, smoke, measure) |
| Lab VM harness | `bash -n scripts/lab/*.sh`, `python3 -B scripts/lab/test_lab.py`, `build_test.py`, `awg_test.py`, `go run ./cmd/avari-lab` | PASS (15+3+2 Python тестов, синтетический сценарий Node/FakeGate) |
| E08-S03 backup | `go test -v ./cmd/avari-backup` | PASS `TestOfflineRoundTrip` |
| E08-S09 импорт (отменён) | `go test -race -v ./internal/importusers` | PASS `TestSyntheticImportRehearsal` (исторический пакет; E08-S09 отменён решением владельца 22.12.2026, к production не подключён) |
| VM POC-011/E08-S01/S03 | `python3 -B scripts/lab/run.py <image> --sha512 …` с `--runtime/--hy2-test/--mieru-test/--xray/--cluster/--combined/--mieru-cluster/--vless-cluster/--reboot/--release-bundle` | PASS: `AWG Direct OK`, `Hy2 Direct OK`, `Mieru Direct OK`, `VLESS RuntimePort OK`, `AWG Direct CLUSTER`, `AWG Direct COMBINED`, `AWG Direct MIERU_CLUSTER`, `VLESS cluster OK`, `AWG Direct SAVED/RESTORED`, `Release deploy OK` (см. [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md)) |
| POC-011/Proto | `sh scripts/check-proto.sh` (pinned `protoc 29.3`, `protoc-gen-go v1.36.5`, `protoc-gen-go-grpc 1.5.1`) | PASS после добавления metadata-полей в `PendingCommand`; `trust.pb.go` перегенерирован, proto-изменение аддитивно |
| CI/PR ревью | Финальный PR [#154](https://github.com/OstKost/avari-cluster/pull/154) → `main` (`78a231f`; VM schema 10/compat/docs); в main: PR #147 (`460b205`), #148 (`5546c64`, v6), #151 (`48b5a73`), #152 (`34c23c2`, v7), #150 (`c4fcb04`, v8), #149 Nodes reliability, #153 release-tooling; CI run [50910707896](https://github.com/OstKost/avari-cluster/actions/runs/50910707896) / [50910672365](https://github.com/OstKost/avari-cluster/actions/runs/50910672365) | Backend CI PASS (pinned tools, gitleaks, check-proto, compare contracts/oasdiff+buf, lab/release harness, Node imports, `go test -race ./...`, vet, integration scenario) и GitGuardian PASS на `78a231f`; локально `go test ./...`, `go vet ./...`, `check-proto.sh`, boundaries, `test_release.py` 7/7 PASS, preflight `0.1.0-rc.1/rc` OK | **PASS (CI) / ожидает merge владельцем** |

## Локальные свидетельства по разделам

### Два процесса avari-node на локальном стенде

E02-S02-T03. Подтверждено тестами `go test -race ./cmd/avari-node`
(включая `TestDistributedReplay` с тремя процессами Node/FakeGate и
перезапуском) и `go run ./cmd/avari-lab`: конфигурация, SQLite, воркеры,
HTTPS/gRPC/mTLS, graceful stop, `/live`, `/ready`, `/ready/runtime`, `/metrics`.
Синтетические ключи/сертификаты; реальные credentials не использовались.

### Управление участниками локального стенда

E02-S02-T01. Подтверждено `go test -race ./internal/node/transport/trustgrpc`
(`TestMembershipRevocationBlocksExistingTLSConnection`, `TestLiveMembershipChange`)
и `./cmd/avari-membership`: enroll/rotate/revoke/export, проверка открытых
соединений, запрет повторного включения отозванной identity, история ключей
SQLite v4.

### Подтверждение истории доверия

E02-S02-T02. Подтверждено `go test -race ./internal/node/trust`
(`TestCheckpoint*`, freshness/challenge/accept/require) и
`./cmd/avari-node`: `TrustMaxAge`, одноразовый challenge, 403/409, `/ready/trust`.
Пилотный численный предел — 300 с (5 минут), см. Security ADR.

### Полномочия на изменение профиля

E02-S03-T01. Подтверждено `go test -race ./internal/node/trust
./internal/node/commands ./internal/node/storage ./internal/node/transport/httpapi`:
grant v2/v3, роли, просрочка/отзыв, чужой профиль/операция, повтор отклонённой
команды не меняет состояние, критическое действие требует свежести; аудит
отказов без секретов.

### Аудит операций профилей

E02-S05-T01. `go test -race ./internal/node/storage` (`TestAudit*`,
`TestUpgradeAuditV6PreservesCursor`) и `./internal/node/transport/httpapi`:
атомарный аудит, миграция, хеши ID/actor, отсутствие credentials в журнале и
ответах; auth-аудит в `internal/node/transport/httpapi/auth_test.go` проверяет
отсутствие пароля/session/CSRF/grant.

### POC-009 на двух работающих узлах

E02-S04-T01. Подтверждено `go test -race ./cmd/avari-node
./internal/node/coordination ./internal/node/trust
./internal/node/transport/trustgrpc` (`TestHybridPartition`/trust backlog/
membership change): истечение подтверждения блокирует критическое действие,
обычная команда в пределах локального grant проходит, отзыв даёт Denied/Rejected,
ранее применённый профиль остаётся активным. Реальные клиенты/runtime
проверены в VM/клиентских E2E; `expires_at`/предел длительной изоляции
вынесены post-RC решением владельца 21.12.2026 (не RC-блокер).

### Окончательный отказ Owner

E03-S03-T01. `go test -race ./internal/node/storage ./internal/node/ownerresult
./internal/node/coordination`: терминальный `Rejected` при подтверждённом отзыве,
запрет перехода из Applying/Applied/Conflict в Rejected, повторный запрос 403 без
новой операции, подписанный rejection digest.

### POC-007 на трёх процессах

E03-S03-T01. `go test -race ./cmd/avari-node` (`TestDistributedReplay`) и
`./internal/node/coordination`: недоступность Owner, потеря ответа после записи,
SIGKILL/рестарт, повтор через другой Node даёт одну мутацию; синтетический
FakeGate.

### Восстановление подтверждённых профилей

E03-S03-T02. `go test -race ./internal/node/storage ./internal/node/catalog
./internal/node/transport/trustgrpc`: snapshot/replica/confirmed state,
tombstones, повторные страницы и репликация каталога; отсутствие воскрешения
отозванных записей.

### POC-008. Конкурирующие отзывы

E03-S04-T01. `go test -race ./internal/node/profiles ./internal/node/storage
./internal/node/commands`: сериализация на Owner, явный Conflict при несовпадении
ожидаемой версии, повтор/конкурирующие отзывы, блокировка/разблокировка в
пределах доменных правил, отозванный профиль не возвращается старой командой.

### Удаление и конкурирующее изменение доступа

E03-S04-T01. Подтверждено тестами `internal/node/catalog` (tombstones,
idempotent native create, versioned delete/rename) и `internal/node/storage`
(конфликт версий, стабильный Conflict при повторе).

### Ротация профиля и восстановление после потери ответа

E03-S04-T01 / E03-S06-T01. `go test -race ./internal/node/runtime
./internal/node/storage ./cmd/avari-node`: `Rotate` версии, потеря ответа →
`Applying`, повторный Observe/Reconcile без второй мутации, подтверждение
`Applied` только по наблюдению runtime.

### Прямой экспорт конфигурации с Owner

E03-S05-T01. `go test -race ./internal/node/transport/httpapi
./internal/ownerclient`: challenge/proof с mTLS, одноразовость, `no-store`,
отказ не-Owner/чужого профиля/отозванного профиля, отсутствие проксирования
секретов другими Node.

### Сквозная выдача конфигурации и HTTP через AWG

E04-S02-T01. В baseline есть код, адаптеры и VM-сценарий `scripts/lab/awg.md`
+ `cmd/avari-node/process_test.go`; локальные unit/integration-тесты на
FakeGate/адаптерах проходят. **VM-прогон выполнен:** `AWG Direct OK` (импорт
awg-quick, HTTP через AWG, ротация/отзыв, reboot) —
[vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md).

### Автозапуск AWG и восстановление Node

E04-S01-T01. `packaging/systemd` и `cmd/avari-runtime` fence/maintenance
проверены тестами `go test -race ./cmd/avari-runtime` (Linux-специфичные тесты
пропускаются на macOS) и описаны в `packaging/systemd/README.md`.
**systemd-прогон на Debian 13 ARM64 выполнен:** `Release deploy OK`,
`AWG Direct SAVED/RESTORED` — [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md).

### Конфликт ID операции

E04-S03-T01. `go test -race ./internal/runtimeport ./internal/node/runtime
./internal/node/storage ./cmd/avari-node`: повтор mutation ID с другим
содержимым → 409 `mutation_id_reuse`, только эта комбинация терминальна;
потеря ответа/недоступность runtime оставляет Applying/Pending.

### Проверка в одноразовой VM

E04-S03-T01. Локально проверены адаптеры/скрипты и `scripts/lab/test_lab.py`
(15 тестов) / `build_test.py` (3) / `awg_test.py` (2). **QEMU VM-прогон
выполнен:** AWG/Hy2/Mieru/VLESS Direct, cluster/combined/reboot — PASS,
[vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md).

### Проверка systemd на Debian 13 ARM64

E04-S03-T01 / E08-S01. Юниты и release-скрипты проверены синтаксически и в
изолированном root (`test_release.py`). **Чистый Linux VM прогон systemd
(avari-node/runtime/collector/probe) выполнен:** `Release deploy OK` и
E08-S04 upgrade/rollback VM PASS — [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md),
[vm-upgrade-2026-12-21.md](evidence/vm-upgrade-2026-12-21.md).

### Hy2 Direct на Linux

E04-S04-T01. `go test -race ./internal/hy2runtime ./internal/node/transport/httpapi`
проходят (auth, QUIC/TCP/UDP, TLS, ротация, отзыв, SIGKILL-сценарии в адаптере).
**VM-прогон выполнен:** `Hy2 Direct OK`, `--combined` PASS —
[vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md).

### Mieru Direct на Linux

E04-S05-T01. `go test -race ./internal/mieruruntime` проходит (TCP/UDP/DNS,
ротация/отзыв, SIGKILL). **VM-прогон выполнен:** `Mieru Direct OK`,
`--mieru-cluster` PASS — [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md).

### VLESS+REALITY Direct

E04-S06-T01. `go test -race ./internal/vlessruntime` проходит (Xray config,
UUID/REALITY, ротация/отзыв, закрытие активных сессий, runtime port). **VM-прогон
выполнен:** `VLESS RuntimePort OK`, `--vless-cluster` PASS —
[vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md).

## Шаблон решения go/no-go (E08-S07/S08)

```json
{
  "release": "0.1.0-rc.1",
  "build_sha": "<SHA>",
  "decision": "pending | go | no-go",
  "decided_by": "<роль/имя>",
  "decided_at": "2026-12-21T00:00:00Z",
  "blockers": ["<список открытых блокеров RC>"],
  "evidence_links": ["_docs/development/release/evidence.md"],
  "rollback_plan": "rollback.sh + avari-backup restore по e08-deployment-runbook.md",
  "stop_conditions": ["рост ошибок/недоступность > SLO", "потеря доверия/отзыв не доставляется", "несовместимая миграция"]
}
```

**Текущий вывод:** инженерных **BLOCKER RC** не осталось. В `origin/main`
`c4fcb04` вошли E05 (#147, `460b205`), v6 (#148, `5546c64`), v7 Billing
(#152, `34c23c2`), v8 Admin (#150, `c4fcb04`), Nodes reliability (#149) и
release-tooling (#153); теги `contracts/e06-v6/v7/v8` — предки main.
Финальный VM-прогон E08-S04 на `c4fcb04`/merge `8d1116c` подтвердил
upgrade/rollback **schema 7→10** (billing ledger), mixed-version reject и
rollback с восстановлением pre-upgrade БД. `release_preflight.py --version
0.1.0-rc.1 --channel rc` — `PREFLIGHT OK matching_pairs=2`;
`test_release.py` — 7/7 PASS; CI main зелёный; клиентский PR #155
(v6/v7/v8 UI/E2E, `cc187d6`) смержен (fixtures 21/21, real single 18/18 +
multinode 6/6). Остаются: ручные шаги владельца Release (signing key, GitHub
Environment `release`, серверы/ключ/таймер/backup hook) и решение go/no-go с
датой контрольной выкладки; POC-006/30 дней — post-RC, реальный TMA QA —
release-time, импорт/экспорт Avari Keys отменён, `expires_at`/длительная
изоляция — post-RC. Полный VM-набор Direct/combined/reboot на финальном
merged SHA в этом раунде не перепрогонялся (ранее PASS на ветках; upgrade/
rollback на финальном SHA — PASS).


## Дополнительные артефакты VM (2026-12-21)

Детальные команды, SHA-512 образа, SHA-256 бинарников, выводы и причины
невыполненных VM-сценариев: [evidence/vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md).


## Admin-мутации первого релиза (поток Admin, contracts/e06-v8)

Актуализация решения владельца: ранее вынесенные admin-мутации включены в
первый релиз и распределены по потокам: `contracts/e06-v6` (A: request/role),
`contracts/e06-v7` (Billing: billing), `contracts/e06-v8` (Admin: membership,
trust checkpoint, grants, nodes, cascades, limits). Детали контракта и
authority handoff: [e06-contract-v8-notice.md](e06-contract-v8-notice.md),
[admin-scope-first-release.md](admin-scope-first-release.md), отдельный пакет
свидетельств: [evidence/admin-mutations-v8.md](evidence/admin-mutations-v8.md).

Фактические проверки ветки `feat/admin-mutations` (синтетические ключи/данные,
без реальных профилей и credentials): `go test ./...` PASS; `go test -race
./...` PASS; `go vet ./...` PASS; `sh scripts/check-boundaries.sh` PASS;
OpenAPI validation/contract tests PASS; `npm run lint` (0 errors, только
pre-existing warnings), `npm run typecheck` PASS, `npm test` (26 SDK + 5 UI
тестов) PASS, `npm run build:apps` PASS, `npm run e2e:fixtures` 20/20 PASS.
`sh scripts/check-proto.sh` не выполнен из-за отсутствия `protoc` в окружении
(изменений proto нет). Полный `contracts/e06-v6` (включая `role:assign`) и
полный `contracts/e06-v7` (биллинг) опубликованы, смержены и перепроверены
(`50b684f`); тег `contracts/e06-v8` опубликован поверх v7, notice обновлён. Реальный E2E на
`avari-node` с живым runtime/VM для каскадов и внешний authority-контур в этом
окружении не перепрогонялись (unit/integration с реальным trust-реестром,
Freshness и HTTP-слоем + fake runtime gate).

## Аудит надёжности Node/runtime (2026-12-22, включая E05)

Независимый аудит `avari-node`/`avari-runtime` относительно standalone
`avari-server-gate` выполнен в ветке `feat/nodes-reliability` поверх
`origin/main` = `460b205` (E05 #147 смержен; ветка синхронизирована merge
`5127830`). Полная матрица свойств, аудит E05-кода и RC-гейты:
[nodes-runtime-reliability-audit.md](nodes-runtime-reliability-audit.md).

Исправления ветки: `7adb6a2` (recovery/fail-closed Mieru/VLESS/cascade intent,
`cascade.db` в backup), `8887203` (атомарная замена nft-таблицы, проверка
фактического datapath/`LinuxDriver.Verify`, `cascade.json` как secret 0600 вне
state), `d7f9b46` (allowlist Direct для Hy2/Mieru router, fail-fast при ошибке
DNS bind). Контракты RuntimePort/API не менялись.

Проверки на ветке после merge (синтетика, macOS arm64 Go 1.27.5 + Debian 13
ARM64 QEMU 11.2.0): `go test -race -count=1 ./...`, `go vet ./...`,
`sh scripts/check-boundaries.sh`, `gitleaks` — PASS; release/lab harness
5/15/3/2 PASS; `go run ./cmd/avari-lab` PASS. VM на SHA ветки: `AWG Cascade VM
OK`, `Hy2 Cascade VM OK`, `Mieru Cascade VM OK`, `Release deploy OK` (runtime
SHA-256 `21a3a074…` для cascade и `0c841cfe…` в release bundle). Ранее на
ветке до merge E05 прошли `Mieru Direct OK`, `AWG Direct SAVED/RESTORED`;
Hy2/VLESS Direct/combined/upgrade/reboot на финальном SHA — **UNVERIFIED для
финальной ветки** (опираемся на отчёты main/2026-12-21).

Остаточные условия/рекомендации (не дефекты Node/runtime после исправлений):
Node control-plane `ApplyCascade`/политика/аудит каскадов реализованы в v8
(`feat/admin-mutations`, `contracts/e06-v8`); для RC также сохранён
операторский local-config режим; автоматический rollback failed-start upgrade и
расширенная observability — post-RC/по решению владельца; обязательный
полный VM-прогон на финальном merged SHA; внешние блокеры POC-006 30 дней и
реальный Telegram QA TMA остаются.
