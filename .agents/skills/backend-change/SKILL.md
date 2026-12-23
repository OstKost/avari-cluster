---
name: backend-change
description: >-
  Реализует и проверяет изменения Go backend Avari Cluster: Node, trust, accounts,
  storage, runtime, cascade, monitoring, updater, CLI и release-скрипты.
  Использовать при задачах в backend/ и backend-тестах.
---

# Изменения backend

## Перед работой

1. Прочитай [`AGENTS.md`](../../../AGENTS.md), [`backend/AGENTS.md`](../../../backend/AGENTS.md), релевантный раздел [`backend/README.md`](../../../backend/README.md) и карточку модуля в [`_docs/modules/`](../../../_docs/modules/).
2. Для API/Proto/grants/session-контрактов перейди на skill [`contract-change`](../contract-change/SKILL.md).
3. Сверь статус возможности в [`post-rc-decisions.md`](../../../_docs/development/release/post-rc-decisions.md) и решение в [`decisions.md`](../../../_docs/v0.7/decisions.md). Учитывай отключённый VLESS ([`vless-disabled.md`](../../../_docs/development/release/vless-disabled.md)).
4. Проверь `git status --short`; не перезаписывай чужие правки.

## Где что лежит

- Node и домен: `backend/internal/node/{trust,auth,profiles,commands,storage,coordination,ownerresult,catalog,admin,protocols,runtime,transport}`.
- Runtime: `backend/internal/runtimeport`, `internal/{awg,hy2,mieru,vless}runtime`, `internal/cascaderuntime`, `internal/cascade`, `internal/managed`, `cmd/avari-runtime`.
- Monitoring: `internal/monitoring`, `cmd/avari-collector`, `cmd/avari-probe`.
- Release/ops: `internal/updater`, `cmd/avari-cluster-updater`, `cmd/avari-backup`, `scripts/release/`, `packaging/release/`, `packaging/systemd/`.
- VM-стенд: `backend/scripts/lab/README.md`, `scripts/lab/awg.md`, `scripts/lab/run.py`.

## Инварианты

- Не нарушай направление зависимостей: доменные пакеты Node не импортируют storage/transport, application-код не импортирует `os/exec` и `internal/lab`; проверка — `sh scripts/check-boundaries.sh`.
- Runtime — единственный писатель VPN-ресурсов. Durable intent сохраняется до вызова runtime; `Applied` подтверждается только `Observe`; потеря ответа/рестарт не создаёт вторую мутацию.
- Секреты (Vault, credentials, приватные ключи, токены, пароли) не попадают в БД Node, репликацию, логи, аудит, снапшоты и тестовые артефакты. Используй синтетические данные.
- SQLite-изменения делай версионируемыми и обратно совместимыми; при изменении схемы обнови `packaging/release/compat.json` (`node_storage_schema`) и проверь upgrade/rollback.
- Не редактируй `backend/gen/` вручную; для контрактов используй pinned-инструменты (`check-proto.sh`) и проверку совместимости против базового `api/`.
- Для доменных инвариантов, идемпотентности, регрессий, состояний и полномочий сначала воспроизведи Red, затем Green и Refactor. Только FakeGate/unit не доказывает реальный datapath — для этого нужна одноразовая Linux VM.

## Проверки

Из `backend`; начинай с узких тестов затронутых пакетов, затем расширяй:

```sh
sh scripts/check-boundaries.sh
go test -race ./...
go vet ./...
go run ./cmd/avari-lab
```

По необходимости:

```sh
sh scripts/check-proto.sh
sh scripts/check-compatibility.sh "$BASE_API"
gitleaks dir --verbose --redact --no-banner ..
python3 -B scripts/release/test_release.py
python3 -B scripts/lab/test_lab.py
```

`$BASE_API` — каталог `api` из базового коммита (`git archive <base> api | tar -x -C <tmp>`). Linux-only тесты (`GOOS=linux GOARCH=... go test -c`) на macOS только компилируй и явно отмечай, что они не запускались. Для `avari-lab`/VM фиксируй маркер и код выхода, а не только отсутствие ошибок.

## Документация и отчёт

При изменении поведения обновляй module card, `backend/README.md` или тематический документ; контрактные изменения — через `contract-change`. Фактические результаты — в evidence по [`docs-evidence`](../docs-evidence/SKILL.md). В отчёте перечисли команды, результаты, пропущенные проверки/причины и блокеры; без секретов и реальных адресов инфраструктуры.
