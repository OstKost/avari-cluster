# Backend Avari Cluster

Go-модуль `github.com/OstKost/avari-cluster/backend` (Go из `backend/go.mod`). Процессы: `avari-node`, `avari-runtime`, `avari-collector`, `avari-probe`, `avari-auth`, `avari-bot`, `avari-backup`, `avari-membership`, `avari-cluster-updater`; библиотеки — `internal/node/*`, `internal/runtimeport`, `internal/{awg,hy2,mieru,vless}runtime`, `internal/{cascade,cascaderuntime}`, `internal/monitoring`, `internal/updater`, `internal/telegrambot`.

## Перед изменением

- Прочитай [`backend/README.md`](README.md) и карточку затронутого модуля в [`_docs/modules/`](../_docs/modules/) (M01 trust, M03 accounts, M04 profiles/storage, M07 runtime, M08 cascade, M10 transport, M12/M13 monitoring).
- Для API/Proto/grants/session-контрактов используй skill [`contract-change`](../.agents/skills/contract-change/SKILL.md); для остальных задач — [`backend-change`](../.agents/skills/backend-change/SKILL.md).
- Сверяй актуальные статусы в [`post-rc-decisions.md`](../_docs/development/release/post-rc-decisions.md); исторические планы в `release/` могут быть устаревшими.

## Инварианты и границы

- Доменные пакеты `internal/node/{profiles,commands,ownerresult,runtime,coordination,trust}` не импортируют `storage`/`transport`; application-код Node не импортирует `os/exec` и `internal/lab` (проверка — `sh scripts/check-boundaries.sh`). Порты определяются на границе потребителя.
- `avari-runtime` — единственный писатель VPN-ресурсов. Node сохраняет durable intent до вызова runtime, а `Applied` подтверждает только через `Observe`; неизвестный исход/потеря ответа — Pending/Applying и повторное наблюдение, не повторная мутация. Секреты (Vault, credentials, приватные ключи) не попадают в Node SQLite, репликацию, логи, аудит, снапшоты и тестовые артефакты.
- SQLite-миграции только версионируемые и обратно совместимые; при изменении схемы обнови `backend/packaging/release/compat.json` (`node_storage_schema`) и проверь upgrade/rollback. Не обходи проверки maintenance/единственного писателя.
- OpenAPI/Protobuf — источник сетевых контрактов. Не редактируй `backend/gen/` вручную; проверяй `scripts/check-proto.sh` закреплёнными версиями (`protoc 29.3`, `protoc-gen-go v1.36.5`, `protoc-gen-go-grpc 1.5.1`). Изменения контракта проверяй против базового `api/` через `scripts/check-compatibility.sh`.
- VLESS + REALITY временно отключён на всех поверхностях; пакет `internal/vlessruntime` и unit-тесты сохранены для будущего возвращения. Повторное включение — только по отдельному решению владельца и с приёмкой ([`vless-disabled.md`](../_docs/development/release/vless-disabled.md)).
- Для runtime/Gate используй FakeGate в unit/контрактных тестах; реальные VPN/datapath проверяй только в одноразовой Linux VM по [`scripts/lab/README.md`](scripts/lab/README.md). Сборка под Linux на macOS не означает, что Linux-тест запущен.

## Проверки

Запускай из `backend`; начинай с узких тестов затронутых пакетов.

```sh
sh scripts/check-boundaries.sh
go test -race ./...
go vet ./...
go run ./cmd/avari-lab
```

По необходимости:

```sh
sh scripts/check-proto.sh
sh scripts/check-compatibility.sh "$BASE_API"   # $BASE_API — каталог api из базового коммита
gitleaks dir --verbose --redact --no-banner ..
python3 -B scripts/release/test_release.py
python3 -B scripts/lab/test_lab.py
```

Для Linux-only runtime тестов достаточно скомпилировать и явно указать, что они не запускались на macOS/ином хосте. Не заявляй VM-PASS по unit-тестам и не ослабляй assertions.

## Документация

При изменении поведения обновляй module card, `backend/README.md` или тематический документ; для контракта — уведомление `_docs/development/release/e06-contract-vN-notice.md` и `client-contract-freeze.md`; фактические проверки — в evidence по [`_docs/AGENTS.md`](../_docs/AGENTS.md). Передавай команды, результаты, пропуски и блокеры без секретов и реальных адресов инфраструктуры.
