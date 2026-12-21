# E08-S01/S04 · Развёртывание, диагностика и обновление

[Карта релиза](README.md) · [Release operations](release-operations.md) · [Backend](../../../backend/README.md)

## Версионированный пакет

`backend/scripts/release/deploy.sh` устанавливает версию из проверенного bundle:
`avari-node`, `avari-runtime` (managed Gate/runtime), `avari-collector`,
`avari-probe` и (при наличии) `avari-auth`, `avari-backup`,
`avari-membership`. Bundle содержит `SHA256SUMS`; скрипт проверяет каждый хеш,
отклоняет неизвестные компоненты и path traversal, копирует бинарники в
`/usr/local/libexec/avari/releases/<version>/`, атомарно переключает
`current` и устанавливает systemd units `avari-{node,runtime,collector,probe}.service`.
Секреты не передаются в argv и не печатаются.

Сопоставление версий и допустимых пар обновления/отката ведётся в
[`backend/packaging/release/compat.json`](../../../backend/packaging/release/compat.json)
(схема, ОС/архитектуры, протоколы, `node_storage_schema`, `accepted_pairs`).
`upgrade.sh`/`rollback.sh` отказываются работать с парой вне матрицы; каждая
запись матрицы должна ссылаться на артефакт/свидетельство в evidence-отчёте.

## Чистая Linux VM: Node, Gate/runtime, Probe, Collector

Выполнять на одноразовой Debian 13 VM без рабочих профилей/credentials.

1. Создать системных пользователей без входа: `avari-node`, `avari-runtime`,
   `avari-collector`, `avari-probe`; подготовить `/etc/avari-node/node.json`
   (0640), `/etc/avari-runtime/runtime.env` (0600), отдельный ключ Vault
   (0600), `/etc/avari-collector/collector.env` и token-файлы (0600),
   `/etc/avari-probe/probe.env` и token (0600). Примеры:
   [`collector.env.example`](../../../backend/packaging/release/collector.env.example),
   [`probe.env.example`](../../../backend/packaging/release/probe.env.example).
   Для Node/`avari-auth`/Vault использовать синтетические ключи стенда; токены
   Bot/Probe/API хранить только в отдельных 0600-файлах.
2. Проверить конфигурацию: `sh backend/scripts/release/check-config.sh
   --node-config /etc/avari-node/node.json --runtime-env ... --collector-env ...
   --probe-env ...` (права, обязательные поля, запрет секретных литералов).
3. Развернуть: `sh backend/scripts/release/deploy.sh --version <V> --bundle
   <dir> --activate`. Для managed runtime заранее выполнить шаги маски
   standalone Gate из [systemd README](../../../backend/packaging/systemd/README.md).
4. Smoke: `sh backend/scripts/release/smoke.sh --node-url https://<node> --ca
   <ca> --cert <operator> --key <key> --collector-url http://<collector>
   --api-token-file <file>`. Проверяются `/live`, `/ready`, `/ready/runtime`,
   `/api/v1/node`, `/healthz`, `/readyz`, `/api/v1/monitoring/status`.
5. Диагностика: `sh backend/scripts/release/diagnose.sh --node-url ... --collector-url ...
   --api-token-file ...` — версия/хеши установленного `current`, состояние
   systemd, права конфигов и health-коды без секретов.
6. Зафиксировать в evidence: версию/хеши bundle, окружение, вывод smoke и
   diagnose, дату и ответственного.

## Обновление, миграция данных и откат

1. Перед обновлением остановить приём изменений, дождаться сверки операций,
   сделать проверяемую резервную копию (`avari-backup`, E08-S03), сохранить
   маску standalone Gate.
2. `upgrade.sh --from <V1> --to <V2> --bundle <dir> --dry-run` проверяет пару в
   `compat.json` и план установки; затем `--activate` устанавливает новую
   версию. После запуска выполнить `avari-node -verify-runtime` и smoke на
   новой сборке; при несовместимой схеме БД — восстановление из backup по
   [avari-backup](../../../backend/cmd/avari-backup/README.md), а не откат
   бинарника поверх мигрированной БД.
3. `rollback.sh --from <V2> --to <V1>` переключает `current` только для
   принятой пары из матрицы и требует последующей проверки состояния/логов.
   Смешанные версии допускаются только в пределах записей `accepted_pairs`.

## Проверки без Linux VM (выполнены локально)

`go test -race ./...`, `go vet ./...`, `sh scripts/check-boundaries.sh`,
`gitleaks`, `python3 -B scripts/release/test_release.py` (проверяет deploy в
изолированный root, проверку SHA256SUMS/path traversal, права конфигов,
smoke/measure против локального HTTP, upgrade/rollback-матрицу).

**Выполнено на VM (2026-12-21):** сценарий
`python3 -B scripts/lab/run.py <image> --sha512 <sha> --release-bundle <bundle>`
на чистой Debian 13 ARM64 VM поднял Node, runtime/Gate, Collector и Probe через
`deploy.sh`, проверил `check-config.sh`, `smoke.sh`, `diagnose.sh` и доставку
наблюдения Probe→Collector (`Release deploy OK`). Детали и SHA бинарников:
[evidence/vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md).

**E08-S04 выполнено на VM (2026-12-21):** baseline-артефакт `0.1.0-rc.0`
(`main` `1b1a71c`: Node/runtime/backup/membership; для отсутствующих в baseline
E06/E07 бинарников collector/probe/auth использована текущая сборка) →
`0.1.0-rc.1`: deploy baseline, реальная операция через API, `upgrade.sh
--activate`, миграция Node DB schema 7→9, smoke/diagnose PASS; mixed-version —
старый Node отвергает v9; `rollback.sh` rc1→rc0 + восстановление согласованной
pre-upgrade БД (schema 7), smoke PASS. В `compat.json` зафиксированы пары
`0.1.0-rc.0→0.1.0-rc.1` (upgrade/rollback verified) и
`0.1.0-rc.1→0.1.0-rc.0` (rollback verified, требует backup БД). Найден и
исправлен дефект `deploy.sh`/`rollback.sh`: `mv current.tmp current` при
`current`-symlink на каталог не переключал версию; заменено на `ln -sfn`.
Детали: [evidence/vm-upgrade-2026-12-21.md](evidence/vm-upgrade-2026-12-21.md).
Сборка версионированных bundle для репетиции:
`backend/scripts/lab/build-bundles.sh [baseline-ref] [out-dir]` (baseline —
`main` `1b1a71c`; бинарники не коммитятся).

## Release notes и контрольная выкладка

- **Пользователям Avari Keys нужно зарегистрироваться в v2 заново:** старые
  профили, ключи и пароли не переносятся. Импорт/экспорт пользователей Avari
  Keys отменён полностью (E08-S09 вне scope первого релиза, решение владельца
  22.12.2026); production CLI/экспортёр/runbook импорта не используются, шаги
  dry-run/разрешения конфликтов в план выкладки не входят.
- **TMA:** после контрольной выкладки выполняется release-time QA по
  [tma-real-telegram-qa.md](tma-real-telegram-qa.md); при выявлении проблем
  выпускаются хотфиксы (не RC-блокер).
- **Доступность POC-006/E08-S02:** SLO 99.5% за 30-дневное окно сохранён;
  реальные 30-дневные измерения выполняются после релиза (post-RC, не
  RC-блокер) по [poc-006-measurements.md](poc-006-measurements.md).
