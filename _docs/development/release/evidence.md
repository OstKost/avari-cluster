# Пакет свидетельств для go/no-go

Дата сборки отчёта: 2026-12-21. Ветка потока A: `work/platform-release`.
Окружение локальных проверок: macOS arm64 (Darwin 27.3.0), Go 1.27.5, Python
3.14.7, curl 8.14.1; синтетические данные, без реальных профилей и credentials.
Базовый SHA: `1b1a71c` (`origin/main`); интеграционный SHA потока A фиксируется
после merge всех веток потока A (см. `git log work/platform-release`).

Обозначения вердикта: **PASS (synthetic/local)** — воспроизводимая локальная
проверка на синтетике; **BLOCKER RC** — обязательная проверка не выполнена или
не подтверждена на требуемом окружении; **PASS (client B)** — вне потока A.

## Свидетельства по областям go/no-go

| Область | Story/PoC | Окружение и версии | Ссылка на отчёт/команду | Фактическое измерение/результат | Вердикт | Ответственный / блокер |
|---|---|---|---|---|---|---|
| Сквозной сценарий | E01–E04, E08-S03 | macOS arm64, Go 1.27.5, FakeGate/SQLite; baseline `1b1a71c` + поток A | `go run ./cmd/avari-lab`; `go test -race ./cmd/avari-node ./internal/node/...` | Сценарий создания/отзыва, Pending/Applied, повтор безопасен; `TestDistributedReplay`/`TestOfflineRoundTrip` проходят | PASS (synthetic/local) для Node/FakeGate | Integration/Node |
| Сквозной сценарий | E04-S02–S06, POC-011 | Linux VM Debian 13 ARM64, QEMU 11.2.0/HVF, образ SHA-512 `4322dbe8…` | [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md), `scripts/lab/run.py` | AWG Direct OK, Hy2 Direct OK, Mieru Direct OK, VLESS RuntimePort OK; AWG/Hy2/Mieru/VLESS cluster/combined/reboot сценарии — exit 0 | **PASS (VM)** | Runtime + QA |
| Сквозной сценарий | E05-S01–S07, POC-001–005 | Локально: Go 1.27.5, синтетика; Linux VM Entry+2 Exit — **не запускалось** | `go test -race -v ./internal/cascade ./internal/runtimeport`; `backend/README.md#каскады-e05` | Синтетика: version fencing/idempotent/recovery, split TCP/UDP/DNS, sticky failover без failback, fail closed, manual+audit, Collector-down — PASS. В `avari-runtime`/адаптерах нет `ApplyCascade`/`ObserveCascade` и каскадного Entry→Exit datapath, в `scripts/lab` нет VM-сценария Entry+2 Exit; реальный VM egress/Double Hop AWG/Hy2/Mieru невозможен без отдельной реализации | **BLOCKER RC** | Node+Runtime+QA: реализовать каскадный runtime и Linux VM POC-001/004/005 |
| Доступность и целостность | E03-S02–S06, POC-007/008 | macOS, Go 1.27.5, SQLite/FakeGate | `go test -race ./internal/node/{catalog,commands,storage,coordination,ownerresult,transport/...}` | Pending/Conflict/Rejected, повтор/сходимость, каталог users, export с Owner — PASS | PASS (synthetic/local) | Node |
| Доступность и целостность | E07-S01–S04 | macOS, Go 1.27.5, SQLite | `go test -race -v ./internal/monitoring`; `scripts/release/test_release.py` | Дедупликация, retention, Stale/Unknown vs Down, алерты open/close, bounded queue, gap после Collector down, auth токенов — PASS | PASS (synthetic/local) | Monitoring |
| Доступность и целостность | E07-S04 + E05-S05 (Collector down + VM failover) | Синтетика PASS; VM — нет | `internal/cascade TestLocalFailoverWorksWithCollectorDown`; VM POC-005 отсутствует | Локально failover не зависит от Collector; на VM с реальным каскадным datapath не подтверждено: в runtime нет ApplyCascade/ObserveCascade и Entry/Exit стенда | **BLOCKER RC** | QA + Monitoring + Runtime |
| Доверие и UX | E02-S01–S05, POC-009 | macOS, Go 1.27.5, SQLite/mTLS/FakeGate | `go test -race ./internal/node/trust ./internal/node/commands ./internal/node/storage ./cmd/avari-node ./internal/node/transport/trustgrpc` | Grant v2/v3, freshness 300 с, отзыв, аудит без секретов, POC-009 на двух процессах — PASS. `expires_at`/предел длительной изоляции не реализованы/не утверждены | **BLOCKER RC** (политика длительной изоляции/`expires_at`) | Security + QA: POC-009 реальные клиенты/runtime, утвердить предел |
| Доверие и UX | E06 backend (auth/session/CSRF/grant v3/TMA/passkey/export) | macOS, Go 1.27.5, SQLite | `go test -race ./internal/node/auth/... ./internal/node/transport/httpapi ./internal/node/trust`; `TestAuthOpenAPIContract` | Login/logout cookie+CSRF+Origin, TMA Ed25519/fallback/replay, passkey, grant v3/session command, отказ без изменения состояния, аудит без секретов — PASS | PASS (synthetic/local) | Platform stream A |
| Доверие и UX | E06-S02/S04/S05, POC-010 клиенты | macOS, Node 26, Chrome headless + real `avari-node` (1 и 2 узла, `contracts/e06-v5`) | `npm run lint/typecheck/test/build:apps`; `npm run e2e:fixtures`; `npm run e2e:real`; [client-release-evidence.md](client-release-evidence.md) | Fixtures 17/17; реальный E2E на v5: 1 узел **14/14** (CORS trusted/untrusted без proxy, grant-проверки read, read-формы, block/unblock, Collector proxy, passkey CDP, rotate metadata/self-export, UI-скрытие admin-мутаций вне релиза) и 2 узла **5/5** (реальные origin + Node CORS, автодоставка `create` через Peers → Owner Applied, failover, 401 reauth, OperationID/статус/черновик, Owner export/VPN). **BLOCKER:** реальные Telegram-клиенты/тестовый бот не проверены — [manual QA TMA](tma-real-telegram-qa.md); admin-мутации вне первого релиза отключены/скрыты в UI | **PASS (client B, v5 real Node)**; реальный Telegram — **BLOCKER QA**; admin-мутации и `expires_at`/длительная изоляция — post-RC (решение владельца 21.12.2026), SLO 99.5%/30д утверждены (для справки) | Client (поток B) + QA + поток A |
| Доверие и UX | E06-S02/S04/S05, backend v3–v5 | macOS, Go 1.27.5, SQLite/gRPC; `work/platform-release` @ `contracts/e06-v5` | `go test ./...`; `go test -race` изменённых пакетов; `sh scripts/check-proto.sh` | Реализованы: `block/unblock` профиля (critical grant + fresh trust, status Blocked, export 403, runtime снятие/восстановление доступа, owner result replication), metadata после rotate, `PendingCommand` metadata, CORS/Origin, `validGrantActions`/критические действия, grant-проверки read-маршрутов, read-формы membership/trust/grants/roles/nodes, Collector proxy для `monitoring/overview`, подтверждён Owner export на origin владельца. Явно вне первого релиза (400 `unsupported_action`): session-мутации membership/trust:checkpoint/grants/roles/nodes/cascades/requests/billing/limits; read cascades/requests/billing — пустые формы с grant-проверкой; `/limits` отсутствует; `/roles` read-only | **PASS (реализованный срез)** / **BLOCKER RC** — admin-мутации вне scope первого релиза (решение владельца) | Platform A (backend) |
| Доверие и UX | E07-S05 UI-диагностика | Web Admin потока B (fixtures E2E `P10-S02-06`), backend Node | `client-release-evidence.md`, `TestMonitoringOverviewProxiesCollector`, запрос B v3 §4 | UI-экран и баннер Collector down проверены на fixtures; Node `GET /api/v1/monitoring/overview` проксирует Collector server-side при `Monitoring: {CollectorURL, CollectorToken}` (sources/zones, Collector down → `200 collector_available:false`, токен не отдаётся); реальный Collector-стенд проверен B в E2E | **PASS (backend proxy + B real E2E)** | Client (поток B) + Monitoring + Platform A |
| Эксплуатация | E08-S01 | Linux VM Debian 13 ARM64 (QEMU 11.2.0), release bundle `0.1.0-rc.1`, синтетические конфиги | [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md), `scripts/lab/release.sh --release-bundle`; `scripts/release/test_release.py` | `Release deploy OK`: deploy.sh → systemd Node/runtime/Collector/Probe, check-config, smoke, diagnose, Probe→Collector observation; локальные тесты скриптов PASS | **PASS (VM)** | Ops + Integration |
| Эксплуатация | E08-S02, POC-006 | macOS, локальный HTTP harness; внешние сети/VM — нет | `poc-006-measurements.md`, `scripts/release/measure.sh`, `test_release.py` | Harness вернул `availability_percent=100.0` на локальном HTTP (samples>=1); реальные сети/24ч/SLO не измерены и не утверждены | **BLOCKER RC** | Ops + QA + владелец: внешние измерения и утверждение SLO |
| Эксплуатация | E08-S03 | Linux VM Debian 13 ARM64, QEMU 11.2.0, синтетические ключи/БД | [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md), `scripts/lab/run.py --reboot --service-bin`; `go test -v ./cmd/avari-backup` | `AWG Direct SAVED` / `AWG Direct RESTORED` (backup/stage/compare-current, reboot, revoke, quarantine stale archive, Owner replacement, fresh/retired); `TestOfflineRoundTrip` PASS | **PASS (VM)** | Ops + Security |
| Эксплуатация | E08-S04 | Локально macOS + `compat.json`; предыдущих версий/артефактов нет | `scripts/release/{deploy,upgrade,rollback}.sh`, `compat.json`, `test_release.py`, VM `release.sh` | Same-artifact deploy/rollback PASS локально, deploy на VM PASS; кросс-версионный upgrade → миграция БД → rollback/recovery и mixed versions отсутствуют (нет старой версии/пар в матрице) | **BLOCKER RC** | Ops + QA: выпустить предыдущую версию и проверить пару на VM |
| Эксплуатация | E08-S09 | macOS, Go 1.27.5, SQLite/FakeGate, синтетическая выгрузка | `go test -race -v ./internal/importusers` | Dry-run не мутирует; конфликты/дубликаты/лишние поля отклоняются; повторный импорт без дубля профиля; привязка login/Telegram; новый профиль Applied в FakeGate; аудит без секретов — PASS | PASS (synthetic/local); production-репетиция на изолированном стенде — до RC | Node + Ops + QA |
| Эксплуатация | E08-S07/S08 | — | этот файл, `e08-deployment-runbook.md` | Отчёт RC/go-no-go и контрольная выкладка не могут быть приняты до закрытия блокеров выше и клиентских сборок потока B | **BLOCKER RC** | QA + владелец релиза |
| Выпуск | E08-S07 | — | шаблон go/no-go ниже | Риски/блокеры перечислены; ответственный за go/no-go назначается владельцем | Ожидает решения владельца | Владелец релиза |

## Проверки кода и контрактов (фактические результаты)

Выполнено в `backend` на macOS arm64, Go 1.27.5, синтетические данные:

| Проверка | Команда | Результат |
|---|---|---|
| Тесты с race | `go test -race ./...` | PASS (все пакеты, включая auth/passkey/session/tma, cascade, monitoring, importusers, catalog, runtime, httpapi, trustgrpc) |
| Vet | `go vet ./...` | PASS |
| Границы импортов | `sh scripts/check-boundaries.sh` | PASS |
| Секреты | `gitleaks dir --verbose --redact --no-banner ..` | PASS, `no leaks found` |
| Release-скрипты | `python3 -B scripts/release/test_release.py` | PASS, 5 тестов (deploy/rollback, SHA256/path traversal, config, smoke, measure) |
| Lab VM harness | `bash -n scripts/lab/*.sh`, `python3 -B scripts/lab/test_lab.py`, `build_test.py`, `awg_test.py`, `go run ./cmd/avari-lab` | PASS (15+3+2 Python тестов, синтетический сценарий Node/FakeGate) |
| E08-S03 backup | `go test -v ./cmd/avari-backup` | PASS `TestOfflineRoundTrip` |
| E08-S09 импорт | `go test -race -v ./internal/importusers` | PASS `TestSyntheticImportRehearsal` |
| VM POC-011/E08-S01/S03 | `python3 -B scripts/lab/run.py <image> --sha512 …` с `--runtime/--hy2-test/--mieru-test/--xray/--cluster/--combined/--mieru-cluster/--vless-cluster/--reboot/--release-bundle` | PASS: `AWG Direct OK`, `Hy2 Direct OK`, `Mieru Direct OK`, `VLESS RuntimePort OK`, `AWG Direct CLUSTER`, `AWG Direct COMBINED`, `AWG Direct MIERU_CLUSTER`, `VLESS cluster OK`, `AWG Direct SAVED/RESTORED`, `Release deploy OK` (см. [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md)) |
| POC-011/Proto | `sh scripts/check-proto.sh` (pinned `protoc 29.3`, `protoc-gen-go v1.36.5`, `protoc-gen-go-grpc 1.5.1`) | PASS после добавления metadata-полей в `PendingCommand`; `trust.pb.go` перегенерирован, proto-изменение аддитивно |
| CI/PR ревью | PR [#145](https://github.com/OstKost/avari-cluster/pull/145) → `main`; CI run [50846872989](https://github.com/OstKost/avari-cluster/actions/runs/50846872989) на `656a306` (v4) и финальный run для v5 | PR открыт; Backend CI PASS (pinned tools, gitleaks, check-proto, compare contracts/oasdiff+buf, lab/release harness, Node imports, `go test -race ./...`, vet, integration scenario) и GitGuardian PASS на `656a306`; финальный run v5 фиксируется в PR #145 после push | **PASS (CI) / ожидает ревью владельца** |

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
ранее применённый профиль остаётся активным. Ограничение: реальные клиенты и
runtime, а также `expires_at`/предел длительной изоляции — блокер RC.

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
FakeGate/адаптерах проходят. **Фактический VM-лог AWG (импорт awg-quick, HTTP
через AWG, ротация/отзыв, reboot) в этом окружении не запускался — блокер RC.**

### Автозапуск AWG и восстановление Node

E04-S01-T01. `packaging/systemd` и `cmd/avari-runtime` fence/maintenance
проверены тестами `go test -race ./cmd/avari-runtime` (Linux-специфичные тесты
пропускаются на macOS) и описаны в `packaging/systemd/README.md`.
**systemd-прогон на Debian 13 ARM64 (guest-only) — блокер RC.**

### Конфликт ID операции

E04-S03-T01. `go test -race ./internal/runtimeport ./internal/node/runtime
./internal/node/storage ./cmd/avari-node`: повтор mutation ID с другим
содержимым → 409 `mutation_id_reuse`, только эта комбинация терминальна;
потеря ответа/недоступность runtime оставляет Applying/Pending.

### Проверка в одноразовой VM

E04-S03-T01. Локально проверены адаптеры/скрипты и `scripts/lab/test_lab.py`
(15 тестов) / `build_test.py` (3) / `awg_test.py` (2). **QEMU VM-прогон AWG,
Hy2, Mieru, VLESS (POC-011) не выполнялся в этом окружении — блокер RC.**

### Проверка systemd на Debian 13 ARM64

E04-S03-T01 / E08-S01. Юниты и release-скрипты проверены синтаксически и в
изолированном root (`test_release.py`). **Чистый Linux VM прогон systemd
(avari-node/runtime/collector/probe) — блокер RC.**

### Hy2 Direct на Linux

E04-S04-T01. `go test -race ./internal/hy2runtime ./internal/node/transport/httpapi`
проходят (auth, QUIC/TCP/UDP, TLS, ротация, отзыв, SIGKILL-сценарии в адаптере).
**VM-прогон `--hy2-test`/`--combined` с логом — блокер RC.**

### Mieru Direct на Linux

E04-S05-T01. `go test -race ./internal/mieruruntime` проходит (TCP/UDP/DNS,
ротация/отзыв, SIGKILL). **VM-прогон `--mieru-test`/`--mieru-cluster` — блокер RC.**

### VLESS+REALITY Direct

E04-S06-T01. `go test -race ./internal/vlessruntime` проходит (Xray config,
UUID/REALITY, ротация/отзыв, закрытие активных сессий, runtime port). **VM-прогон
`--xray-test`/`--vless-cluster` — блокер RC.**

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

**Текущий вывод:** go/no-go не может быть `go` до закрытия перечисленных
**BLOCKER RC** (E05/POC-001–005 runtime datapath и VM, E08-S02/POC-006 внешние
измерения и SLO, E08-S04 кросс-версия, `expires_at`/предел длительной изоляции,
реальный Telegram QA TMA; admin-мутации и `expires_at`/длительная изоляция вынесены за первый релиз (post-RC, решение владельца)
membership/trust/grants/roles/nodes/cascades/requests/billing/limits вне
первого релиза; CI/PR-ревью и merge #145).


## Дополнительные артефакты VM (2026-12-21)

Детальные команды, SHA-512 образа, SHA-256 бинарников, выводы и причины
невыполненных VM-сценариев: [evidence/vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md).
