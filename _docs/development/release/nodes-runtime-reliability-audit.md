# Аудит надёжности `avari-node` и `avari-runtime` относительно `avari-server-gate`

Дата: 2026-12-22 (локально; UTC 2026-12-21). Поток: `Nodes`, ветка
`feat/nodes-reliability` поверх `origin/main` = `74cf155` (`contracts/e06-v5`).
Проверенный код: `7adb6a2` (`fix(runtime): harden recovery and fail-closed behavior`).
Окружение локальных проверок: macOS arm64 (Darwin 27.3.0), Go 1.27.5,
Python 3.14.7, QEMU 11.2.0/HVF, образ Debian 13 ARM64
`lab-awg-verified.qcow2` (SHA-512 `4322dbe8…`), синтетические ключи/профили,
без реальных credentials. Gate
(`/Volumes/KingstonM2/Projects/avari-server-gate`) читался только read-only.

## 1. Краткий ответ владельцу

`avari-node` и `avari-runtime` — не обёртка над standalone Gate, но по
ключевым свойствам надёжности для своей зоны ответственности они сопоставимы
с Gate и в нескольких местах сильнее:

- **Node (control plane)** ведёт единственный писатель каталога состояния
  (`flock` на `node.id` + карантин), SQLite `WAL + synchronous=FULL`,
  атомарные транзакции решений/аудита/подтверждений, идемпотентность
  `operation_id`, version fencing, reconciliation после SIGKILL/рестарта,
  backup/restore с блокировками и карантином, systemd maintenance guards.
  Аккаунты/роли/grants/trust/аудит/репликация — зона Node, которой у Gate нет
  (архитектурное отличие, не дефект).
- **Runtime** — единоличный писатель VPN-процессов: глобальный `flock` на
  каталог состояния, `flock` на сокет и observer-сокет, отдельные DB-locks
  адаптеров, abstract-socket fence для AWG-интерфейса, проверка UID через
  `SO_PEERCRED`, durable SQLite-транзакции, `operation_id` и version fencing,
  локальный Vault с AES-GCM и отдельным ключом вне state, восстановление из
  БД после SIGKILL, fail-closed каскад и локальный health/failover без
  Collector.

Но **полного паритета с Gate нет**, и до RC остаются реальные разрывы:

1. **Исправлено в этой ветке (4 группы дефектов):** повторное включение
   `Blocked`-профилей Mieru/VLESS после рестарта; nil-pointer panic VLESS при
   повторе после остановленного core; отсутствие reconciliation `Pending`
   intent каскада (откат/ложный `active`/флап datapath при периодическом
   `Recover`, stale downgrade); отсутствие `cascade.db` в backup.
2. **Остаётся у потока A (read-only наблюдение, не редактировалось):**
   `cascaderuntime/driver.go` пересоздаёт nft-таблицу двумя процессами
   (`nft delete table` → `nft -f`), поэтому SIGKILL/ошибка между ними даёт
   окно fail-open (каскадный трафик без mark уходит в WAN) до рестарта или
   `FailClosed`; `ObserveCascade`/health loop не проверяют фактическое
   состояние ядра (drift не обнаруживается). Также в незакоммиченных
   изменениях A в cascade JSON появились tunnel credentials (`auth`,
   `password`), а `avari-runtime` читает `-cascade-config` как
   `secret=false` (допускает `0644`).
3. **Node control plane не подключает `ApplyCascade`/политику/аудит
   каскадов**: VM-сценарий и `runtimeport.Client` работают напрямую с
   RuntimePort; ADR-036 C1/G1 предполагает, что политикой и аудитом владеет
   Node. Это нужно либо явно вынести за RC, либо закрыть в E05/Node.
4. **Upgrade/rollback**: пакетный deploy/upgrade/rollback с проверкой
   SHA256SUMS, compat-матрицей, атомарным symlink-switch и VM-проверкой
   backup/rollback есть, но нет автоматического rollback при неудачном
   старте новой версии (в Gate self-update это делает). Сейчас это
   компенсируется runbook/оператором и verified rollback-парой.
5. **Observability**: Node имеет `/live`, `/ready`, `/ready/runtime`,
   `/ready/trust`, `/metrics` (пока один счётчик), smoke/diagnose; runtime —
   только Unix RuntimePort (`capabilities`, `observe`, `profile-count`) и
   общий лог `runtime reconciliation unavailable`. Нет метрик/структурированных
   причин отказов и алертов по drift/ошибкам datapath.

Итог: после исправлений Node/runtime **надёжны для Direct-профилей и
AWG-каскада на уровне проверенных инвариантов**; для RC критичны оставшиеся
E05-пробелы (атомарность nft/fail-closed и отсутствие наблюдения datapath),
неподключённый Node control plane каскадов и уже зафиксированные в
`go-no-go-e08-s07.md` E05/внешние блокеры. Детальная матрица ниже.

## 2. Матрица свойств надёжности

Обозначения: **PASS** — реализовано и подтверждено тестом/VM; **PARTIAL** —
реализовано частично или подтверждено не на всех путях; **UNVERIFIED** — нет
прогона на требуемом окружении/ветке; **FAIL** — реальный дефект/пробел.
«Gate» — механизмы standalone `avari-server-gate` (read-only аудит).

| Свойство | Gate | avari-node | avari-runtime | Свидетельство/тест | Статус | Владелец/рекомендация |
|---|---|---|---|---|---|---|
| Single-writer / flock / fencing | flock на state/operation lock каскада, writer-lock/fence миграции VLESS, отказ при symlink/unsafe path | `flock(LOCK_EX\|LOCK_NB)` на `node.id` + persisted ID + quarantine; `-verify-runtime` держит тот же lock; symlink отклоняется | глобальный `flock` каталог state, `flock` `.lock` сокета и `.read`, DB-locks адаптеров, abstract-socket fence AWG, O_NOFOLLOW/trusted dir/root UID, UID peer check | `cmd/avari-node/lock_test.go`; `internal/*runtime/*_test.go` (second writer); `cmd/avari-runtime/fence_linux_test.go` (Linux-only); VM `direct.sh` fence и `adapter.sh`/`cascade.sh` | **PASS** (Node/adapters; runtime cmd fence tests Linux-only, VM проверяет startup/второй writer) | Runtime/Node; кооперативные блокировки не защищают от root/сторонних писателей — документировано |
| Durable state, fsync/atomic | SQLite/файловые state + atomic journal tmp+fsync+rename+dir fsync+checksum | SQLite `WAL`, `synchronous=FULL`, `BEGIN IMMEDIATE` для accept/decide/confirm; `node.id` sync | SQLite адаптеров `synchronous=FULL`, транзакции profile+operation; `cascade.db` `synchronous(FULL)`, durable intent/state; Vault-шифрование секретов | `internal/node/storage/*_test.go`, `internal/node/trust`, `internal/node/catalog`; `internal/*runtime/*_test.go`; `internal/cascade` SQLite recovery | **PASS** | Node/Runtime; у Node `auth.db`/`sessions.db` без WAL, но `synchronous=FULL` |
| Durable intent до мутации + reconciliation | cascade controller сохраняет pending/block intent, Recover сверяет actuator/journal; migration journal с checksum/fsync | runtime job пишется в той же транзакции, что decision/profile; повторный Observe/Reconcile после ответа/рестарта | `ApplyCascade` пишет `Pending` intent до datapath, подтверждает после `Apply`/state; после рестарта и периодически reconciles `Pending`, не откатывает и не перекрашивает в `active` | `internal/cascade TestApplyIdempotentConflictAndRecovery`, `TestSQLiteStoreRecovery`; новые `TestPendingIntentReconciledAfterRestart`, `TestCrashAfterStateSavedDoesNotRollBackOrMisreport`, `TestPeriodicRecoverDoesNotFlapConfirmedDatapath`, `TestApplyFailureFailsClosedAndObservationDoesNotReportActive`; `internal/node/runtime` tests | **PASS** (каскадные окна закрыты в `7adb6a2`) | Runtime; Gate-подобный journal для файловых миграций Node/runtime не нужен: состояние в SQLite-транзакциях |
| Crash / SIGKILL / restart / reboot recovery | actuator Recover подтверждает/восстанавливает/unknown; selfupdate rollback при неудачном restart; VM тесты миграций | `TestDistributedReplay` (SIGKILL Owner при create/rotate, Pending→Applied, recovery audit), VM reboot/backup (`SAVED`/`RESTORED`), maintenance pause/resume | адаптеры восстанавливают состояние/сессии из зашифрованной БД после SIGKILL; VM Hy2/Mieru/VLESS/SIGKILL; пересоздание AWG интерфейса и runtime; новый VM прогон cascade после рестарта | `cmd/avari-node/process_test.go`, `internal/*runtime/gate_test.go`, `internal/node/runtime/*_test.go`; VM 2026-12-21/22: `AWG Cascade VM OK`, `Mieru Direct OK`, `AWG Direct SAVED/RESTORED` | **PASS** (локально+VM; полный набор других протоколов на ветке не перепрогонялся — см. §4) | Runtime/QA; прогнать полный VM-набор на финальном merge SHA |
| Идемпотентность `operation_id`, конфликты, version fencing | versioned operations, replay hash, expected version, pending/blocked states | `Accept`/`AcceptVerified` конфликт содержимого → `409 mutation_id_reuse`, повтор идентичного безопасен; `Decide`/`Import` проверяют binding/версии; reconciliation не повторяет мутацию | адаптеры хранят `operations`/`mutations`, конфликт другого payload → `ErrOperationIDReuse`; cascade digest conflict/stale/version conflict; `Pending` replay теперь fences против нового state | `internal/runtimeport`, `internal/node/{commands,storage,ownerresult}`, `internal/node/{profiles,runtime}`, `internal/*runtime`, новые `TestPendingReplayCannotDowngradeNewerVersion`, `TestApplyObserveIdempotencyAndVersioning` | **PASS** | Node/Runtime; контракт RuntimePort/API не менялся |
| Гонки и параллельные писатели | mutex + flock operation lock; serialized actuator | single SQLite conn/`MaxOpenConns(1)` + `BEGIN IMMEDIATE`; координатор сериализует | mutex на адаптер/группу/cascade, один writer на state/socket/DB, `runtimeport` сериализует вызовы | `go test -race -count=1 ./...` на ветке — PASS; `internal/managed TestConcurrentExportSerializesAdapterAccess`, runtime locks | **PASS** | Node/Runtime |
| Partial apply / fail-closed | nft base table + mark-0 catch-all drop + map swap; actuator unknown/fail-closed state; Recover различает restored/confirmed/unknown | runtime job остаётся Pending/Applying, `Confirm` только по точному Observe; ошибки не переводят в Applied; при недоступности runtime `/ready/runtime` 503 | при ошибке `Apply`/`SaveState`/`FailClosed` datapath переводится в fail-closed, state помечается `unavailable`; `needsReapply`; `Pending` после рестарта применяется только из durable intent; адаптеры fail-closed при блокировках/отзывах | новые `internal/cascaderuntime` тесты; `internal/node/runtime` tests; `internal/awgruntime` drift/foreign tests; `internal/hy2runtime` auth reject; VM cascade fail closed/Direct works | **PARTIAL** — runtime state machine исправлен, но `driver.go` A делает `nft delete table` + `nft -f` неатомарно (fail-open окно) и не наблюдает drift ядра | **BLOCKER RC (E05/A)**: атомарная замена nft/базовая drop-таблица + проверка фактического datapath; см. §5 |
| Каскады: health/sticky/failover/fail-closed | hysteresis/cooldown/sticky/no failback, manual force audit, local failover | Node задаёт желаемое состояние/аудит (пока для каскадов не подключено в `avari-node`) | локальный health-loop, sticky без failback, cooldown, manual/force validation, `unavailable` → blackhole; Collector не участвует | `internal/cascade` tests, `internal/cascaderuntime` tests, VM AWG cascade failover/sticky/fail-closed/restart; `TestLocalFailoverWorksWithCollectorDown` | **PASS** (AWG VM) / **PARTIAL** (Node control-plane интеграция отсутствует) | Runtime/QA + A; Hy2/Mieru double hop и domain-split — существующие RC-блокеры в `go-no-go` |
| Rollback / upgrade / self-update | self-update: HTTPS manifest, SHA-256, self-check `version`, backup, atomic rename, restart, auto-restore при ошибке | bundle `deploy.sh`/`upgrade.sh`/`rollback.sh`: SHA256SUMS, path traversal, `compat.json`, atomic `ln -sfn`, VM schema 7→9, mixed-version reject, rollback + pre-upgrade DB restore | обновляется тем же пакетом/bundle, runtime state DB миграций не ломает (проверено совместимостью); отдельного self-update нет | `scripts/release/test_release.py` PASS; VM `vm-upgrade-2026-12-21.md` (rc.0→rc.1→rc.0); повторный VM `Release deploy OK` на ветке | **PARTIAL**: нет автоматического rollback при неудачном старте новой версии (Gate имеет); rollback вручную + backup проверен | Ops/QA; post-RC или RC-gate: post-upgrade health-check с auto-rollback; сохранять backup-требование |
| Backup / restore | нет встроенного backup в Gate (операторские файлы/конфиги) | `avari-backup`: offline locks node.id+state, age-шифрование, SHA-256, восстановление только в quarantine, `compare-current`, запрет активации, отзыв/устаревший архив | backup включает DB адаптеров + WAL; в `7adb6a2` добавлен `cascade.db`; restore не активирует сервисы; ключ Vault намеренно не входит | `go test -race ./cmd/avari-backup`; VM `--reboot` `SAVED/RESTORED` (повторён на ветке) | **PASS** (Node/Direct VM); `cascade.db` roundtrip unit, отдельного VM restore-теста каскада нет | Ops/QA; добавить cascade к VM backup-сценарию (post-RC/при E05) |
| systemd lifecycle / maintenance | service unit, restart; self-update через systemctl | `avari-node.service` (User avari-node, hardening, Restart=on-failure, guards node-paused/maintenance), `-verify-runtime`, `maintenance pause/resume-node` | `avari-runtime.service` (mask `avari-server-gate.service` через `check-legacy`, отдельный UID, capabilities, state/runtime dirs, Restart=on-failure), maintenance блокирует writer | VM `Release deploy OK`, VM `--reboot` pause/start refusal/resume, `scripts/release/test_release.py`; `packaging/systemd/README.md` | **PASS** (VM deploy/maintenance); systemd restart после SIGKILL на unit-уровне отдельно не измерялся | Ops/QA; проверить auto-restart unit после SIGKILL (можно в VM) |
| Изоляция секретов | файлы `0600`, скрытие ключей AWG в выводе | SQLite/auth не хранит пароли/токены в открытом виде; аудит хеширует ID/actor; секретов в логах/БД нет (тесты + gitleaks) | Vault AES-GCM, ключ вне state, AAD binding owner/config/profile; экспорт только подтверждённого активного; credentials не в SQLite plaintext; observer не получает export | `internal/*runtime` plaintext/wrong-key/route tests; `internal/node/...` audit tests; `gitleaks` no leaks; `TestDistributedReplay` secret scan; `internal/vlessruntime TestVaultIsolation` | **PASS** (Node/runtime) | Runtime/Node; **read-only наблюдение A:** tunnel secrets в новом cascade JSON требуют `0600`/`secret=true` |
| Observability / health / ready / smoke / diagnose | SMOKE.md, `/v1`, TUI, systemd status | `/live`, `/ready` (storage+identity), `/ready/runtime`, `/ready/trust`, `/metrics` (1 счётчик), `smoke.sh`, `diagnose.sh`, `/admin/v1/audit` | `capabilities`, `observe`, `profile-count`, observer read-only socket, `/ready/runtime`; ошибки reconcile только generic log | `httpapi` tests, `cmd/avari-node` tests, VM `smoke.sh`/`diagnose.sh`, `scripts/release/test_release.py` | **PARTIAL**: нет метрик/структурированных ошибок runtime и алертов по drift; `/metrics` Node минимален | Runtime/Node; post-RC (или RC-gate при требовании наблюдаемости): метрики runtime/cascade, причина последнего fail/switch, алерты |
| Архитектурные отличия (не дефекты) | standalone data plane + TUI/`/v1`; не знает кластерных аккаунтов/ролей/grants/аудита | control plane кластера: trust/membership/grants/роли/аудит/каталог/репликация/session-auth; VPN-процессов не ведёт | отдельный привилегированный процесс, единоличный писатель VPN/маршрутов; общается с Node по Unix RuntimePort v1 | `internal/node/*` tests, `cmd/avari-node/process_test.go`, `runtimeport` tests | **PASS** (по назначению) | Не требовать паритета Gate в Node и доменного кода Gate в runtime |

## 3. Исправленные пробелы (коммит `7adb6a2`)

1. **Mieru: `Blocked`-профиль снова публиковался после рестарта.**
   `internal/mieruruntime/gate.go` `Recover` собирал active users только по
   `!Revoked`, игнорируя `Blocked`; после рестарта заблокированный токен
   возвращался в транспорт. Исправлено (`!Revoked && !Blocked`), тест
   `TestBlockedProfileStaysBlockedAfterRestart`.
2. **VLESS: та же ошибка `Blocked` после рестарта + nil deref.**
   `internal/vlessruntime/gate.go` `Recover` исключает `Blocked`; `apply`
   отказывает fail-closed при остановленном core вместо паники при повторе
   `Ensure` после `stop()`. Тесты
   `TestBlockedProfileStaysBlockedAfterRestart`,
   `TestReplayAfterStoppedCoreFailsClosed`.
3. **Cascade durable intent/recovery/version fencing.** `internal/cascade/cascade.go`
   (+ `LatestIntent`, `Evaluate` теперь заполняет `State.OperationID`),
   `internal/cascaderuntime/gate.go`:
   - `Recover` реконструирует `Pending` intent, не откатывает state,
     сохранённый до отметки `Applied`, и не делает fail-closed/повторный
     `Apply` на периодическом `Recover` без изменений (устранён флап datapath
     каждые 10 с);
   - повтор `Pending` intent fences по текущей версии/дайджесту (нельзя
     откатиться на stale-версию);
   - при ошибке `Apply`, `SaveState` или `FailClosed` datapath переводится в
     fail-closed, state в БД помечается `unavailable` (наблюдение больше не
     врёт `active`), выставлен `needsReapply`, health-loop повторяет
     применение;
   - `ApplyCascade` валидирует/пробит конфиг до записи intent, чтобы
     детерминированный отказ (например, нездоровый manual Exit) не оставлял
     `Pending` навсегда;
   - `Open`/`Recover` с несовместимым локальным `FileConfig` остаются
     fail-closed и помечают state `unavailable`.
   Тесты: `TestPendingIntentReconciledAfterRestart`,
   `TestCrashAfterStateSavedDoesNotRollBackOrMisreport`,
   `TestPeriodicRecoverDoesNotFlapConfirmedDatapath`,
   `TestPendingReplayCannotDowngradeNewerVersion`,
   `TestUnconfirmedSaveFailsClosed`,
   `TestApplyFailureFailsClosedAndObservationDoesNotReportActive`.
4. **Backup каскадного состояния.** `cmd/avari-backup/archive.go` включает
   `runtime/cascade.db` (и WAL) при наличии; `complete()` не требует его для
   старых узлов без каскада; roundtrip-тест обновлён; README дополнен.

Контракты RuntimePort/API не изменялись (только семантика восстановления и
заполнение уже существующего поля `Observation.OperationID`).

## 4. Фактические проверки (команды и результаты)

Все локальные команды выполнялись из `backend/` на ветке
`feat/nodes-reliability` @ `7adb6a2`, синтетические данные:

| Проверка | Команда | Результат |
|---|---|---|
| Тесты всех пакетов с race | `go test -race -count=1 ./...` | **PASS** (включая `cmd/avari-node`, `internal/{cascade,cascaderuntime,mieruruntime,vlessruntime,hy2runtime,awgruntime,runtimeport,node/...}`) |
| Vet | `go vet ./...` | **PASS** |
| Границы импортов | `sh scripts/check-boundaries.sh` | **PASS** |
| Секреты | `gitleaks dir --verbose --redact --no-banner ..` | **PASS**, `no leaks found` |
| Release-скрипты | `python3 -B scripts/release/test_release.py` | **PASS**, 5 тестов |
| Lab harness | `python3 -B scripts/lab/test_lab.py` / `build_test.py` / `awg_test.py`, `bash -n scripts/lab/*.sh` | **PASS** (15 / 3 / 2) |
| Локальный сценарий Node/FakeGate | `go run ./cmd/avari-lab` | **PASS**, AcceptedLocally→Saved→Applied, повтор безопасен |
| Кросс-компиляция Linux | `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c ./cmd/avari-runtime` | **PASS** (сборка Linux-only тестов; запуск fence-тестов на macOS невозможен) |

VM-прогоны на ветке `7adb6a2` (Debian 13 ARM64, QEMU 11.2.0/HVF, образ
`lab-awg-verified.qcow2`, SHA-512 `4322dbe8…`, runtime SHA-256
`a39bc11a61f90ecf0effa08c5496c63976efbb83cfb55106608a1cb491ae1cf9`):

| Сценарий | Команда (флаги `run.py`) | Фактический результат |
|---|---|---|
| AWG Cascade POC-001/004/005 | `--runtime <runtime> --cascade --timeout 360` | **PASS**, `AWG Cascade VM OK` (реальный AWG Entry→2 Exit, split, sticky failover, fail closed, Direct, рестарт runtime) |
| Mieru Direct | `--runtime <runtime> --mieru-test <mitest> --timeout 340` | **PASS**, `Mieru Direct OK` (после наших изменений Mieru) |
| Release deploy/smoke/diagnose | `--release-bundle <current bundle> --timeout 360` | **PASS**, `Release deploy OK` (Node/runtime/Collector/Probe через systemd, `check-config`, `smoke`, `diagnose`, Probe→Collector) |
| Backup/restore/reboot/maintenance | `--runtime <runtime> --reboot --service-bin <bundle> --timeout 330` | **PASS**, `AWG Direct SAVED` / `AWG Direct RESTORED` (backup/stage/compare-current, reboot, revocation, quarantine, Owner replacement, maintenance guard) |

Не перепрогонялись на этой ветке (остаются **UNVERIFIED для SHA ветки**,
опираемся на отчёты 2026-12-21 для `main`): Hy2 Direct, VLESS Direct/cluster,
AWG Direct cluster/combined/mieru-cluster, cross-version upgrade VM, probe
capabilities. Для RC нужно повторить полный VM-набор на финальном merged SHA.

### Что именно доказывают существующие VM-отчёты и чего не доказывают

- `vm-runs-2026-12-21.md`: доказывает Direct AWG/Hy2/Mieru/VLESS, Owner +
  cluster replay, reboot backup/restore, release deploy/smoke/diagnose и
  maintenance guards. Не доказывает каскадный datapath (для этого отдельный
  `vm-cascade`), не доказывает поведение при SIGKILL между шагами
  `ApplyCascade`, не проверяет все SECRET/утечки вне синтетических известных
  маркеров, не покрывает upgrade/rollback (отдельный `vm-upgrade`).
- `vm-cascade-2026-12-21.md`: доказывает реальный AWG Entry→2 Exit,
  egress/split TCP/UDP/53, failover, sticky без failback, fail closed при
  отказе обоих Exit, Direct при отказе каскада и рестарт runtime. Не
  доказывает Hy2/Mieru Double Hop, domain-suffix split, атомарность
  переустановки nft/маршрутов при SIGKILL, обнаружение внешнего drift,
  Node control-plane `ApplyCascade` и backup/restore `cascade.db`.
- `vm-upgrade-2026-12-21.md`: доказывает schema 7→9, mixed-version reject,
  rollback с pre-upgrade backup, smoke/diagnose. Не доказывает автоматический
  rollback при неудачном старте новой версии и миграцию/rollback `cascade.db`.

## 5. Read-only наблюдения для потока A (не редактировались)

Файлы A в `/Volumes/KingstonM2/Projects/avari-cluster-platform` (uncommitted)
не изменялись; ниже — то, что нужно закрыть в E05/A:

1. **Неатомарная замена nft-таблицы и fail-open окно.**
   `backend/internal/cascaderuntime/driver.go` `applyPolicy` делает отдельный
   `nft delete table inet avari_cascade`, затем отдельный `nft -f -` для новой
   таблицы. При ошибке/SIGKILL между ними таблица отсутствует, каскадный
   трафик не получает mark и уходит по WAN (fail-open) до перезапуска runtime
   (`RestartSec=5`) или следующего `FailClosed`. Рекомендация: одна
   атомарная nft-транзакция (flush/replace в одном `nft -f`, либо базовая
   таблица с catch-all drop/mark-0 и атомарный map-swap, как в Gate) +
   тест сбоя/частичного apply.
2. **Нет наблюдения фактического datapath.** `ObserveCascade` и health-loop
   возвращают/сохраняют состояние из SQLite; удаление/сброс nft-правил или
   маршрутов вне runtime не обнаруживается, и `ObserveCascade` продолжает
   сообщать `active`. Рекомендация: периодическая сверка kernel state
   (`nft list`/`ip rule|route`) и немедленный fail-closed/пометка `unknown`
   при drift/нечитаемости.
3. **Секреты в новом `cascade.json` (tunnel auth/password).** Новые структуры
   A `TunnelConfig` содержат `auth`/`password`/`user` в конфиге, который
   `cmd/avari-runtime/main_linux.go` читает через `readIdentity(path, false)`
   (проверяет только отсутствие group/other write, но не `0600`/other-read).
   Нужно читать как секрет (`secret=true`), требовать `0600`/root и не
   логировать; либо вынести секреты туннелей в отдельный защищённый файл/Vault.
4. **Node не подключает cascade control plane.** `avari-node` не создаёт
   `cascade.Engine`/не вызывает `ApplyCascade`/`ObserveCascade`; в VM каскад
   применяется напрямую через RuntimePort от UID Node. По ADR-036 C1/G1 Node
   должен владеть разрешённым пулом/политикой/версией/аудитом и
   реконсиляцией. Если это входит в первый релиз — нужен интеграционный
   контур Node→RuntimePort и тест; иначе зафиксировать решение владельца о
   переносе.

Мои изменения в `internal/cascaderuntime/gate.go` и
`internal/cascade/cascade.go` сделаны в участках, не пересекающихся с
добавлениями A (A меняет структуры/Open/DNS/tunnel/Start; я меняю
Apply/Recover/applyState/tick и добавляю `LatestIntent` в `cascade.go`),
чтобы merge был максимально простым.

## 6. Остаточные риски и непроверенное

- **UNVERIFIED на ветке:** Hy2/VLESS/combined/upgrade VM-сценарии;
  Linux-only `cmd/avari-runtime` fence-тесты (только кросс-компиляция и
  косвенно VM); systemd auto-restart после SIGKILL именно процесса unit;
  восстановление `cascade.db` из backup на VM; 30-дневные измерения SLO
  POC-006 и реальный Telegram QA — внешние блокеры из `evidence.md`.
- **PARTIAL:** отсутствие автоматического rollback при failed-start
  upgrade; отсутствие structured metrics/alerts runtime/cascade; drift
  detection; Node cascade control-plane integration; тестовая матрица
  секретов ограничена синтетическими известными маркерами.
- **Риск внешних/некооперативных писателей:** flock/socket fences
  кооперативны; root или сторонний процесс с CAP_NET_ADMIN может обойти.
  Компенсируется systemd-маской Gate, `check-legacy`, отдельными UID,
  `verify-runtime` и maintenance runbook; это документированное ограничение,
  не дефект реализации.

## 7. RC-гейты и рекомендация

**Блокеры RC (по надёжности/E05; поверх уже зафиксированных в `go-no-go`):**

1. **E05/A fail-closed datapath:** атомарная замена nft/маршрутов и
   (желательно) наблюдение фактического состояния ядра с периодической
   сверкой; без этого SIGKILL/ошибка в `driver.go` оставляет окно утечки
   каскадного трафика в WAN. Закрыть в ветке A до merge финального E05.
2. **E05/A секреты туннелей:** `0600`/secret-read для `cascade.json` (или
   вынос секретов) + тест отсутствия plaintext в логах/БД/ответах.
3. **Решение по Node control-plane каскадов:** если `ApplyCascade`/политика/
   аудит Node входят в первый релиз — реализовать и проверить интеграцию
   Node→RuntimePort (idempotency/version fencing/reconciliation/аудит);
   иначе явно зафиксировать post-RC в scope-решении.
4. **Существующие RC-блокеры:** Hy2/Mieru Double Hop + domain-suffix split
   (A/QA), 30-дневные POC-006 (внешний/временной), реальный Telegram QA
   (внешний), ответственный go/no-go и финальный merge SHA.

**RC-гейт процесса эксплуатации:** повторить полный VM-набор
(`AWG/Hy2/Mieru/VLESS Direct`, `cluster/combined`, `cascade`, `reboot`,
`upgrade`) и `smoke/diagnose` на финальном merged SHA; приложить SHA
бинарников и логи. Для upgrade желательно добавить post-upgrade health-check
(и, если успеем, auto-rollback) либо подтвердить runbook-процедуру.

**Post-RC:** структурированные метрики/алерты runtime/cascade и Node
`/metrics`; автоматический rollback при неудачном старте upgrade;
drift-мониторинг; отдельный VM backup/restore-сценарий с `cascade.db`;
расширение тестов изоляции секретов; SLO-мониторинг.

**External:** POC-006 30-дневные измерения, реальные Telegram-клиенты/TMA
QA, физическая изоляция/offsite backup VM (вне кода Node/runtime).

**Прямой ответ владельцу:** `avari-node`/`avari-runtime` уже имеют
сопоставимый с Gate уровень инженерной надёжности для своих ролей
(single-writer, durable state, idempotency/fencing, reconciliation/recovery,
fail-closed Direct/каскада, backup/restore, systemd maintenance, изоляция
секретов), а Node дополнительно закрывает кластерный control-plane, которого
у Gate нет. Но ставить `go` на RC нельзя, пока E05/A не закроет атомарность
nft/fail-closed и секреты туннелей, не определено место Node control-plane
каскадов и не перепроверены полный VM-набор и оставшиеся внешние блокеры.
