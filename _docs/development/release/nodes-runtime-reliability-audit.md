# Аудит надёжности `avari-node` и `avari-runtime` относительно `avari-server-gate`

> **Актуальный статус на 2026-12-23.** Аудит зафиксирован на ветке `Nodes` до
> интеграции v8. В текущем коде Node уже хранит несколько каскадов и вызывает
> `ApplyCascade`/`ObserveCascade`; ограничение осталось в runtime: один
> процесс обслуживает один `-cascade-config`. Утверждения ниже об отсутствии
> Node-интеграции каскадов и о «post-RC» статусе `cascade:write` считать
> историческими. См. [post-rc-decisions.md](post-rc-decisions.md).

Дата: 2026-12-22 (локально; UTC 2026-12-21/22). Поток: `Nodes`, ветка
`feat/nodes-reliability`. База: `origin/main` = `460b205` (merge PR #147:
E05 Hy2/Mieru double-hop, DNS-aware domain-suffix split, атомарные/защищённые
изменения E05). В ветку смержен `origin/main` (merge `5127830`), сохранены
E05-изменения A и исправления потока `Nodes`.

Коммиты с исправлениями:
- `7adb6a2` — `fix(runtime): harden recovery and fail-closed behavior`
- `8887203` — `fix(cascade): make nft replacement atomic and verify datapath`
- `d7f9b46` — `fix(cascade): enforce direct allowlists and fail on DNS bind error`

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

После синхронизации с E05 (`460b205` / merge `5127830`) оценка включает весь
E05-код (`cascaderuntime/{gate,driver,dns,tunnels,noop}`, `hy2runtime`,
`mieruruntime`, `cmd/avari-runtime`). E05-реализация хорошая по функциональности
и подтверждена VM (AWG/Hy2/Mieru double-hop, domain-suffix split, failover,
fail-closed, restart), но при аудите E05-кода найдены и **исправлены в
`8887203`/`d7f9b46` реальные пробелы надёжности**:

1. **Атомарность nft и наблюдение datapath.** `driver.go` удалял таблицу
   отдельным `nft delete table` и затем загружал новую отдельным `nft -f` —
   SIGKILL/ошибка между ними оставляла каскадный трафик без mark (fail-open в
   WAN); `ip rule` удалялся перед добавлением; `ObserveCascade`/health-loop не
   проверяли фактическое состояние ядра. Теперь замена таблицы — одна
   nft-транзакция (`table … {}` + `delete table` + новая таблица в одном
   `nft -f`, проверено на Linux VM: при ошибке старая таблица сохраняется),
   fwmark/probe правила только добавляются при отсутствии (без предварительного
   удаления), `LinuxDriver.Verify` сверяет таблицу/правило/маршрут (active или
   blackhole), drift переводит datapath в fail-closed и помечает состояние
   `unavailable`, health-loop восстанавливает.
2. **Секреты tunnel credentials в `cascade.json`.** В E05 в cascade JSON
   появились `auth`/`password`/`user`; `avari-runtime` читал `-cascade-config`
   как `secret=false` (допускал `0644`). Теперь читается как секрет (`0600`,
   root, без group/other), вне каталога state; ошибка при небезопасном файле.
3. **Ошибка bind DNS не роняла запуск.** `cascadeGate.Start` молча логировал
   ошибку `listen` DNS и продолжал работать без domain-split. Теперь `Start`
   возвращает ошибку, и `avari-runtime` завершается fail-closed.
4. **Direct-путь Hy2/Mieru в cascade-режиме обходил allowlist маршрутов.**
   При `router != nil` Hy2 TCP/UDP и Mieru UDP отправляли Direct-трафик без
   проверки настроенных `-hy2-allow`/`-mieru-allow` префиксов (Mieru TCP
   проверял). Теперь Direct-назначение проверяется по allowlist и отклоняет
   unspecified/multicast/link-local/loopback; default политики остаётся
   `Cascade`.

Ранее в `7adb6a2` также исправлены: повторное включение `Blocked`-профилей
Mieru/VLESS после рестарта; nil-pointer panic VLESS при повторе после
остановленного core; отсутствие reconciliation `Pending` intent каскада
(откат/ложный `active`/флап datapath при периодическом `Recover`, stale
downgrade, неатомарный `Apply`/`SaveState`); `cascade.db` в backup;
`ObserveCascade` теперь возвращает `OperationID`.

**Полного паритета с Gate по-прежнему нет — и это честно:**

- **Node control plane каскадов не подключён:** `avari-node` не вызывает
  `ApplyCascade`/`ObserveCascade` и не ведёт политику/аудит каскадов; E05
  применяет локальный `cascade.json` через RuntimePort напрямую. По
  `admin-scope-first-release.md` session-мутация `cascade:write` вынесена
  post-RC; если операторский режим local-config принят для первого релиза —
  это scope-решение, а не дефект runtime. Если Node должен владеть политикой
  и аудитом каскадов в RC — это отдельная интеграционная задача.
- **Upgrade/rollback:** пакетный deploy/upgrade/rollback с SHA256SUMS,
  compat-матрицей, atomic symlink-switch и VM-проверкой backup/rollback есть,
  но нет автоматического rollback при неудачном старте новой версии (в Gate
  self-update это делает). Компенсируется runbook/оператором и verified
  rollback-парой.
- **Observability:** Node имеет `/live`, `/ready`, `/ready/runtime`,
  `/ready/trust`, `/metrics` (пока один счётчик), smoke/diagnose; runtime —
  Unix RuntimePort (`capabilities`, `observe`, `profile-count`) и лог
  `runtime reconciliation unavailable`. Нет метрик/структурированных причин
  отказов и алертов по drift/ошибкам datapath. DNS-запросы обслуживаются
  goroutine на запрос без ограничения параллелизма (низкий риск локального
  DoS, отметить post-RC).
- **Проверка на финальном SHA:** Hy2/Mieru/VLESS Direct/combined/upgrade/reboot
  VM-сценарии не перепрогонялись после последнего merge (на ветке перепрогнаны
  три cascade-сценария и release deploy; остальные опираются на отчёты
  `main`/2026-12-21); для финального merged SHA нужен полный VM-прогон.

## 2. Матрица свойств надёжности

Обозначения: **PASS** — реализовано и подтверждено тестом/VM; **PARTIAL** —
реализовано частично или подтверждено не на всех путях; **UNVERIFIED** — нет
прогона на требуемом окружении/ветке; **FAIL** — реальный дефект/пробел.
«Gate» — механизмы standalone `avari-server-gate` (read-only аудит).

| Свойство | Gate | avari-node | avari-runtime | Свидетельство/тест | Статус | Владелец/рекомендация |
|---|---|---|---|---|---|---|
| Single-writer / flock / fencing | flock на state/operation lock каскада, writer-lock/fence миграции VLESS, отказ при symlink/unsafe path | `flock(LOCK_EX\|LOCK_NB)` на `node.id` + persisted ID + quarantine; `-verify-runtime` держит тот же lock; symlink отклоняется | глобальный `flock` каталог state, `flock` `.lock` сокета и `.read`, DB-locks адаптеров, abstract-socket fence AWG, O_NOFOLLOW/trusted dir/root UID, UID peer check | `cmd/avari-node/lock_test.go`; `internal/*runtime/*_test.go` (second writer); `cmd/avari-runtime/fence_linux_test.go` (Linux-only); VM `direct.sh` fence и `adapter.sh`/`cascade.sh` | **PASS** (Node/adapters; runtime cmd fence tests Linux-only, VM проверяет startup/второй writer) | Runtime/Node; кооперативные блокировки не защищают от root/сторонних писателей — документировано |
| Durable state, fsync/atomic | SQLite/файловые state + atomic journal tmp+fsync+rename+dir fsync+checksum | SQLite `WAL`, `synchronous=FULL`, `BEGIN IMMEDIATE` для accept/decide/confirm; `node.id` sync | SQLite адаптеров `synchronous=FULL`, транзакции profile+operation; `cascade.db` `synchronous(FULL)`, durable intent/state; Vault-шифрование секретов | `internal/node/storage/*_test.go`, `internal/node/trust`, `internal/node/catalog`; `internal/*runtime/*_test.go`; `internal/cascade` SQLite recovery | **PASS** | Node/Runtime; у Node `auth.db`/`sessions.db` без WAL, но `synchronous=FULL` |
| Durable intent до мутации + reconciliation | cascade controller сохраняет pending/block intent, Recover сверяет actuator/journal; migration journal с checksum/fsync | runtime job пишется в той же транзакции, что decision/profile; повторный Observe/Reconcile после ответа/рестарта | `ApplyCascade` пишет `Pending` intent до datapath, подтверждает после `Apply`/state; после рестарта и периодически reconciles `Pending`, не откатывает и не перекрашивает в `active` | `internal/cascade TestApplyIdempotentConflictAndRecovery`, `TestSQLiteStoreRecovery`; `internal/cascaderuntime`: `TestPendingIntentReconciledAfterRestart`, `TestCrashAfterStateSavedDoesNotRollBackOrMisreport`, `TestPeriodicRecoverDoesNotFlapConfirmedDatapath`, `TestApplyFailureFailsClosedAndObservationDoesNotReportActive`; `internal/node/runtime` tests | **PASS** | Runtime; Gate-подобный journal для файловых миграций Node/runtime не нужен: состояние в SQLite-транзакциях |
| Crash / SIGKILL / restart / reboot recovery | actuator Recover подтверждает/восстанавливает/unknown; selfupdate rollback при неудачном restart; VM тесты миграций | `TestDistributedReplay` (SIGKILL Owner при create/rotate, Pending→Applied, recovery audit), VM reboot/backup (`SAVED`/`RESTORED`), maintenance pause/resume | адаптеры восстанавливают состояние/сессии из зашифрованной БД после SIGKILL; VM Hy2/Mieru/VLESS/SIGKILL и E05 Hy2/Mieru cascade; пересоздание AWG интерфейса и runtime; `LinuxDriver.Verify` восстанавливает/детектит drift | `cmd/avari-node/process_test.go`, `internal/*runtime/gate_test.go`, `internal/node/runtime/*_test.go`; VM 2026-12-22: `AWG Cascade VM OK`, `Hy2 Cascade VM OK`, `Mieru Cascade VM OK`, `Release deploy OK`; ранее на ветке `AWG Direct SAVED/RESTORED`, `Mieru Direct OK` | **PASS** (локально+VM cascade/deploy; полный набор Direct/combined/upgrade/reboot на финальном SHA — UNVERIFIED) | Runtime/QA; прогнать полный VM-набор на финальном merge SHA |
| Идемпотентность `operation_id`, конфликты, version fencing | versioned operations, replay hash, expected version, pending/blocked states | `Accept`/`AcceptVerified` конфликт содержимого → `409 mutation_id_reuse`, повтор идентичного безопасен; `Decide`/`Import` проверяют binding/версии; reconciliation не повторяет мутацию | адаптеры хранят `operations`/`mutations`, конфликт другого payload → `ErrOperationIDReuse`; cascade digest conflict/stale/version conflict; `Pending` replay fences против нового state | `internal/runtimeport`, `internal/node/{commands,storage,ownerresult}`, `internal/node/{profiles,runtime}`, `internal/*runtime`; `internal/cascaderuntime TestPendingReplayCannotDowngradeNewerVersion`, `TestApplyObserveIdempotencyAndVersioning` | **PASS** | Node/Runtime; контракт RuntimePort/API не менялся |
| Гонки и параллельные писатели | mutex + flock operation lock; serialized actuator | single SQLite conn/`MaxOpenConns(1)` + `BEGIN IMMEDIATE`; координатор сериализует | mutex на адаптер/группу/cascade, один writer на state/socket/DB, `runtimeport` сериализует вызовы | `go test -race -count=1 ./...` на ветке — PASS; `internal/managed TestConcurrentExportSerializesAdapterAccess`, runtime locks | **PASS** | Node/Runtime |
| Partial apply / fail-closed | nft base table + mark-0 catch-all drop + map swap; actuator unknown/fail-closed state; Recover различает restored/confirmed/unknown | runtime job остаётся Pending/Applying, `Confirm` только по точному Observe; ошибки не переводят в Applied; при недоступности runtime `/ready/runtime` 503 | при ошибке `Apply`/`SaveState`/`FailClosed` datapath переводится в fail-closed, state `unavailable`; `needsReapply`; nft-таблица заменяется одной транзакцией (ошибка сохраняет старую), `ip rule` не удаляется перед add; `LinuxDriver.Verify`/health-loop ловят drift; Hy2/Mieru Direct проверяет allowlist | `internal/cascaderuntime`: новые тесты `TestDriverPolicyScriptReplacesTableAtomically`, `TestRulePresentParsesIPRuleOutput`, `TestDatapathDriftFailsClosedAndRecovers`, `TestUnconfirmedSaveFailsClosed`; Linux VM проверка атомарности nft; VM AWG/Hy2/Mieru cascade fail-closed | **PASS** (E05 gaps закрыты в `8887203`/`d7f9b46`) | Runtime; `SetDomainIP` обновляет два set двумя командами, но промежуточное состояние — default `Cascade` (fail-closed), не утечка |
| Каскады: health/sticky/failover/fail-closed, DNS split | hysteresis/cooldown/sticky/no failback, manual force audit, local failover | Node владеет desired state/аудитом (для каскадов control-plane интеграция не подключена; `cascade:write` post-RC по решению admin-scope) | локальный health-loop, sticky без failback, cooldown, manual/force validation, `unavailable` → fail-closed; DNS-aware domain split (AWG sets/Hy2/Mieru app-level) + tunnelProbe; Collector не участвует | `internal/cascade` tests, `internal/cascaderuntime` tests, E05 VM: AWG/Hy2/Mieru double-hop, TCP/UDP/DNS, failover, sticky, fail-closed, restart; `TestLocalFailoverWorksWithCollectorDown`; повтор ветки 2026-12-22 PASS | **PASS** (runtime+VM) / **PARTIAL** (Node control-plane каскадов отсутствует; scope-решение post-RC) | Runtime/QA; подтвердить, что local-config режим достаточен для RC или запланировать Node integration |
| Rollback / upgrade / self-update | self-update: HTTPS manifest, SHA-256, self-check `version`, backup, atomic rename, restart, auto-restore при ошибке | bundle `deploy.sh`/`upgrade.sh`/`rollback.sh`: SHA256SUMS, path traversal, `compat.json`, atomic `ln -sfn`, VM schema 7→9, mixed-version reject, rollback + pre-upgrade DB restore | обновляется тем же пакетом/bundle, runtime state DB миграций не ломает (проверено совместимостью); отдельного self-update нет | `scripts/release/test_release.py` PASS; VM `vm-upgrade-2026-12-21.md` (rc.0→rc.1→rc.0); VM `Release deploy OK` на ветке/merged SHA | **PARTIAL**: нет автоматического rollback при неудачном старте новой версии (Gate имеет); rollback вручную + backup проверен | Ops/QA; post-RC или RC-gate: post-upgrade health-check с auto-rollback; сохранять backup-требование |
| Backup / restore | нет встроенного backup в Gate (операторские файлы/конфиги) | `avari-backup`: offline locks node.id+state, age-шифрование, SHA-256, восстановление только в quarantine, `compare-current`, запрет активации, отзыв/устаревший архив | backup включает DB адаптеров + WAL; в `7adb6a2` добавлен `cascade.db`; restore не активирует сервисы; ключ Vault намеренно не входит | `go test -race ./cmd/avari-backup`; VM `--reboot` `SAVED/RESTORED` (ветка до merge; E05 не менял backup); roundtrip `cascade.db` unit | **PASS** (Node/Direct VM); отдельного VM restore-теста каскада нет | Ops/QA; добавить cascade к VM backup-сценарию (post-RC/при E05) |
| systemd lifecycle / maintenance | service unit, restart; self-update через systemctl | `avari-node.service` (User avari-node, hardening, Restart=on-failure, guards node-paused/maintenance), `-verify-runtime`, `maintenance pause/resume-node` | `avari-runtime.service` (mask `avari-server-gate.service` через `check-legacy`, отдельный UID, capabilities, state/runtime dirs, Restart=on-failure), maintenance блокирует writer | VM `Release deploy OK` (merged SHA), VM `--reboot` pause/start refusal/resume, `scripts/release/test_release.py`; `packaging/systemd/README.md` | **PASS** (VM deploy/maintenance); systemd restart после SIGKILL на unit-уровне отдельно не измерялся | Ops/QA; проверить auto-restart unit после SIGKILL (можно в VM) |
| Изоляция секретов | файлы `0600`, скрытие ключей AWG в выводе | SQLite/auth не хранит пароли/токены в открытом виде; аудит хеширует ID/actor; секретов в логах/БД нет (тесты + gitleaks) | Vault AES-GCM, ключ вне state, AAD binding owner/config/profile; экспорт только подтверждённого активного; credentials не в SQLite plaintext; observer не получает export; `cascade.json` теперь читается как secret `0600` вне state (tunnel auth/password) | `internal/*runtime` plaintext/wrong-key/route tests; `internal/node/...` audit tests; `gitleaks` no leaks; `TestDistributedReplay` secret scan; `internal/vlessruntime TestVaultIsolation`; `main_linux.go` secret read (Linux build/test) | **PASS** (Node/runtime/E05) | Runtime/Node; секреты DNS/tunnel не логируются; добавить отдельный Linux-тест unsafe mode для cascade config при случае |
| Observability / health / ready / smoke / diagnose | SMOKE.md, `/v1`, TUI, systemd status | `/live`, `/ready` (storage+identity), `/ready/runtime`, `/ready/trust`, `/metrics` (1 счётчик), `smoke.sh`, `diagnose.sh`, `/admin/v1/audit` | `capabilities`, `observe`, `profile-count`, observer read-only socket, `/ready/runtime`; ошибка DNS bind теперь роняет запуск; drift виден в `ObserveCascade` как `unavailable`; ошибки reconcile только generic log | `httpapi` tests, `cmd/avari-node` tests, VM `smoke.sh`/`diagnose.sh`, `scripts/release/test_release.py` | **PARTIAL**: нет метрик/структурированных ошибок runtime/cascade и алертов; `/metrics` Node минимален; DNS goroutine-per-query без лимита | Runtime/Node; post-RC (или RC-gate при требовании наблюдаемости): метрики runtime/cascade, причина последнего fail/switch, алерты |
| Архитектурные отличия (не дефекты) | standalone data plane + TUI/`/v1`; не знает кластерных аккаунтов/ролей/grants/аудита | control plane кластера: trust/membership/grants/роли/аудит/каталог/репликация/session-auth; VPN-процессов не ведёт | отдельный привилегированный процесс, единоличный писатель VPN/маршрутов; общается с Node по Unix RuntimePort v1 | `internal/node/*` tests, `cmd/avari-node/process_test.go`, `runtimeport` tests | **PASS** (по назначению) | Не требовать паритета Gate в Node и доменного кода Gate в runtime |

## 3. Исправленные пробелы

### `7adb6a2` — recovery/fail-closed Node/runtime
1. **Mieru:** `Blocked`-профиль снова публиковался после рестарта
   (`Recover` учитывал только `Revoked`). Исправлено; тест
   `TestBlockedProfileStaysBlockedAfterRestart`.
2. **VLESS:** та же ошибка `Blocked` после рестарта + nil deref при повторе
   `Ensure` после остановленного core. Исправлено; тесты
   `TestBlockedProfileStaysBlockedAfterRestart`,
   `TestReplayAfterStoppedCoreFailsClosed`.
3. **Cascade durable intent/recovery/version fencing** (`internal/cascade/cascade.go`,
   `internal/cascaderuntime/gate.go`): `Recover` реконсилит `Pending` intent,
   не откатывает state, не флапает datapath на периодическом `Recover`;
   повтор `Pending` fences по версии/дайджесту; при ошибке apply/save/failcloses
   state становится `unavailable`, datapath fail-closed, `needsReapply`;
   валидация/проба до записи intent; `Evaluate`/`ObserveCascade` заполняют
   `OperationID`. Тесты в `gate_test.go`.
4. **Backup:** `cmd/avari-backup` включает `runtime/cascade.db` и WAL.

### `8887203` — атомарный nft, наблюдение datapath, секреты cascade config
1. `internal/cascaderuntime/driver.go`: замена таблицы одной nft-транзакцией
   (проверено на VM: ошибка сохраняет старую таблицу); `ensureRule` без
   удаления существующего правила; `LinuxDriver.Verify` проверяет nft-таблицу,
   fwmark-правило и маршрут active/blackhole; при drift сбрасывает кэш политики.
2. `internal/cascaderuntime/gate.go`: `DatapathVerifier`; `ObserveCascade` и
   `tick` при drift вызывают fail-closed, помечают state `unavailable` и
   восстанавливаются через health-loop; тесты `TestDatapathDriftFailsClosedAndRecovers`,
   `TestDriverPolicyScriptReplacesTableAtomically`, `TestRulePresentParsesIPRuleOutput`.
3. `cmd/avari-runtime/main_linux.go`: `-cascade-config` читается как секрет
   (`0600`, root, вне state).

### `d7f9b46` — allowlist Direct и fail-fast DNS
1. `cascaderuntime.Gate.Start` возвращает ошибку при bind DNS; `avari-runtime`
   завершается fail-closed вместо тихой работы без domain-split.
2. `hy2runtime` (TCP/UDP) и `mieruruntime` (UDP) в cascade-режиме проверяют
   Direct-назначения по `-hy2-allow`/`-mieru-allow` и отклоняют небезопасные
   адреса; default политики остаётся `Cascade`.

Контракты RuntimePort/API не изменялись.

## 4. Фактические проверки (команды и результаты)

Все локальные команды выполнялись из `backend/` на ветке
`feat/nodes-reliability` после merge `origin/main` и коммитов `8887203`/`d7f9b46`,
синтетические данные:

| Проверка | Команда | Результат |
|---|---|---|
| Тесты всех пакетов с race | `go test -race -count=1 ./...` | **PASS** (включая `cmd/avari-node`, `internal/{cascade,cascaderuntime,mieruruntime,vlessruntime,hy2runtime,awgruntime,runtimeport,node/...}` и E05-пакеты) |
| Vet | `go vet ./...` | **PASS** |
| Границы импортов | `sh scripts/check-boundaries.sh` | **PASS** |
| Секреты | `gitleaks dir --verbose --redact --no-banner ..` | **PASS**, `no leaks found` |
| Release-скрипты | `python3 -B scripts/release/test_release.py` | **PASS**, 5 тестов |
| Lab harness | `python3 -B scripts/lab/test_lab.py` / `build_test.py` / `awg_test.py`, `bash -n scripts/lab/*.sh` | **PASS** (15 / 3 / 2) |
| Локальный сценарий Node/FakeGate | `go run ./cmd/avari-lab` | **PASS** |
| Кросс-компиляция Linux | `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c ./cmd/avari-runtime` | **PASS** (сборка Linux-only тестов; запуск fence-тестов на macOS невозможен) |

VM-прогоны на ветке после merge E05 и исправлений (Debian 13 ARM64, QEMU
11.2.0/HVF, образ `lab-awg-verified.qcow2`, SHA-512 `4322dbe8…`), код
`d7f9b46` (runtime SHA-256 для cascade-прогонов
`21a3a07461b25f9509bb112e7912d8d2a49ef77759a8898b7600f09775df849f`,
cascade-probe `3e1e80506880b5401ade13f78f696490c6ac3386c29fd0c7512e81fb5eddaf95`;
для release-deploy bundle runtime SHA-256
`0c841cfeff78486587f7b529aa5413b314a63e6f3653f51d16b74b06829dd01a`):

| Сценарий | Команда (флаги `run.py`) | Фактический результат |
|---|---|---|
| AWG Cascade POC-001/004/005 + DNS split | `--runtime <runtime> --cascade --timeout 360` | **PASS**, `AWG Cascade VM OK` |
| Hy2 Double Hop POC-002 + DNS split | `--runtime <runtime> --cascade-proto hy2 --cascade-probe <probe> --timeout 360` | **PASS**, `Hy2 Cascade VM OK` |
| Mieru Double Hop POC-003 + DNS split | `--runtime <runtime> --cascade-proto mieru --cascade-probe <probe> --timeout 360` | **PASS**, `Mieru Cascade VM OK` |
| Release deploy/smoke/diagnose | `--release-bundle <current bundle> --timeout 360` | **PASS**, `Release deploy OK` |

Дополнительно на ветке до merge E05 (код `7adb6a2`) выполнены и прошли:
`Mieru Direct OK`, `AWG Direct SAVED/RESTORED` (backup/restore/reboot/
maintenance). На финальном SHA эти сценарии не перепрогонялись — **UNVERIFIED
для финального merged SHA** (E05 не менял backup/reboot, но полный VM-набор
нужен для RC-пакета). Hy2/VLESS/combined/upgrade VM также не перепрогонялись
на финальном SHA и опираются на отчёты `main`/2026-12-21.

### Что именно доказывают существующие VM-отчёты и чего не доказывают

- `vm-runs-2026-12-21.md`: Direct AWG/Hy2/Mieru/VLESS, Owner + cluster
  replay, reboot backup/restore, release deploy/smoke/diagnose, maintenance
  guards. Не доказывает каскадный datapath, SIGKILL между шагами
  `ApplyCascade`, upgrade/rollback (отдельные отчёты), полную изоляцию
  секретов вне синтетических маркеров.
- `vm-cascade-2026-12-21.md`: E05 VM — AWG/Hy2/Mieru двойной туннель,
  DNS-aware domain-suffix split, failover/sticky/fail-closed/restart.
  Не доказывает атомарность nft/маршрутов при SIGKILL (проверено отдельным
  Linux VM nft-тестом и unit-тестами в `8887203`), drift-детект, backup/restore
  `cascade.db`, Node control-plane каскадов.
- `vm-upgrade-2026-12-21.md`: schema 7→9, mixed-version reject, rollback с
  pre-upgrade backup, smoke/diagnose. Не доказывает автоматический rollback
  при неудачном старте новой версии и миграцию/rollback `cascade.db`.

## 5. Аудит E05-кода (после merge `460b205`)

Проверены `cascaderuntime/{gate,driver,dns,tunnels,noop}.go`,
`hy2runtime/{access,cascade_udp,gate}.go`, `mieruruntime/{transport,udp,cascade_udp,gate}.go`,
`cmd/avari-runtime/main_linux.go`, `scripts/lab/cascade*.sh`, VM-свидетельства.

**Плюсы E05:** реальные tunnel clients для Hy2/Mieru, DNS-aware split с
привязкой к policy/TTL и fail-closed default, noop-driver для app-level
маршрутизации, health/failover/sticky уже интегрированы с нашими
intent/recovery исправлениями, VM-стенд для всех трёх протоколов и domain
split; `-hy2-service-token-file`/`-mieru-service-auth-file` читаются как
секреты (`readIdentity(..., true)` вне state).

**Найдено и исправлено:** неатомарный `nft delete` + `nft -f` и удаление
`ip rule` перед add; отсутствие проверки фактического datapath; `cascade.json`
читался как несекретный; ошибка DNS bind не завершала startup; Direct-путь
Hy2/Mieru при router обходил allowlist маршрутов (см. §3).

**Остаточные замечания (не блокеры текущей реализации, рекомендации):**
- `dns.go`: goroutine на каждый DNS-запрос без ограничения; парсер `dnsAnswersA`
  уверенно обрабатывает сжатые `0xC0`-имена (VM-формат), нестандартные
  несжатые ответы могут не классифицироваться (это даёт fail-closed
  `Cascade`, а не Direct-утечку); `SetDomainIP` обновляет два set раздельно,
  промежуточное состояние также fail-closed. Рекомендуемые post-RC меры:
  bounded worker pool/rate limit, полноценный DNS parser, юнит-тесты на
  uncompressed/truncated ответы.
- `hy2runtime`/`mieruruntime` tunnel errors не содержат секретов, но логи
  runtime остаются минимальными (см. observability).
- Node control-plane `ApplyCascade`/политика/аудит каскадов не подключён;
  `cascade:write` вынесен post-RC по `admin-scope-first-release.md`. Для
  первого релиза принят операторский local-config режим; если требуется
  управление каскадами через Node API/аудит — отдельная задача после RC.

## 6. Остаточные риски и непроверенное

- **UNVERIFIED на финальном SHA:** Hy2/Mieru/VLESS Direct, `combined`,
  `mieru-cluster`, `vless-cluster`, `upgrade.sh`/rollback VM, `--reboot`
  backup/restore, probe capabilities; Linux-only `cmd/avari-runtime`
  fence-тесты (только кросс-компиляция + косвенно VM); systemd auto-restart
  после SIGKILL именно unit; 30-дневные измерения SLO POC-006 и реальный
  Telegram QA — внешние блокеры из `evidence.md`.
- **PARTIAL:** отсутствие автоматического rollback при failed-start
  upgrade; отсутствие structured metrics/alerts runtime/cascade; DNS
  goroutine-per-query/parser; Node control-plane каскадов (post-RC scope);
  тестовая матрица секретов ограничена синтетическими известными маркерами.
- **Риск внешних/некооперативных писателей:** flock/socket fences
  кооперативны; root или сторонний процесс с CAP_NET_ADMIN может обойти.
  Компенсируется systemd-маской Gate, `check-legacy`, отдельными UID,
  `verify-runtime` и maintenance runbook; документированное ограничение.

## 7. RC-гейты и рекомендация

**Блокеры RC (внешние/процессные, не дефекты Node/runtime после этой ветки):**

1. **E08-S02/POC-006:** реальные 30-дневные внешние измерения при SLO 99.5%
   (внешний/временной блокер).
2. **TMA:** реальный Telegram QA на целевых клиентах/боте (внешний QA).
3. **Release gate:** назначить ответственного go/no-go и дату контрольной
   выкладки; смержить PR после зелёного CI.

**RC-гейт процесса эксплуатации:** повторить полный VM-набор
(`AWG/Hy2/Mieru/VLESS Direct`, `cluster/combined`, `cascade`,
`cascade-proto hy2|mieru`, `reboot`, `upgrade`) и `smoke/diagnose` на
финальном merged SHA; приложить SHA бинарников и логи. На текущем SHA
подтверждены локальные тесты/`vet`/`gitleaks`/harness и VM
AWG/Hy2/Mieru cascade + release deploy.

**Post-RC:** Node control-plane `ApplyCascade`/политика/аудит каскадов (если
нужно); структурированные метрики/алерты runtime/cascade и Node `/metrics`;
автоматический rollback failed-start upgrade; DNS bounded workers/parser и
VM backup/restore `cascade.db`; drift-мониторинг app-level tunnel и
расширение тестов изоляции секретов.

**Внешние:** POC-006 30-дневные измерения, реальный Telegram-клиенты/TMA QA,
физическая изоляция/offsite backup VM.

**Прямой ответ владельцу:** после merge E05 и исправлений `7adb6a2`,
`8887203`, `d7f9b46` `avari-node`/`avari-runtime` имеют сопоставимый с Gate
уровень инженерной надёжности для своих ролей (single-writer, durable
state, idempotency/fencing, intent/reconciliation, fail-closed Direct и
каскада с атомарным nft и проверкой datapath, backup/restore, systemd
maintenance, изоляция секретов), а Node дополнительно закрывает кластерный
control-plane, которого у Gate нет. По коду Node/runtime после этой ветки
критических дефектов надёжности не осталось; оставшиеся RC-блокеры —
внешние/временные (POC-006, TMA) и обязательный полный VM-прогон на финальном
merged SHA. Архитектурные/пост-RC разрывы с Gate — автоматический rollback
upgrade, расширенная observability, Node control-plane каскадов.
