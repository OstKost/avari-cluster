# M08 · cascade

- **Назначение:** версионируемая split-routing политика, пул Exit, локальный health/failover, sticky без failback, fail closed и движок ApplyCascade/ObserveCascade. Не хранит служебные credentials.
- **Контракты и инварианты:** ADR-036; правила `domain-suffix/ip-cidr/port/transport`, default Cascade; неизвестный профиль/версия/невалидная политика → Cascade; cooldown/пороги; ручной выбор только enabled+healthy, `force` с аудитом; durable intent до Gate и подтверждение наблюдением.
- **Данные и зависимости:** `internal/cascade` (memory/SQLite store), зависимость от `runtimeport` только через Gate-интерфейс; не зависит от Collector/Probe.
- **Security и ошибки:** `ErrStaleVersion`, `ErrVersionConflict`, `ErrOperationConflict`, `ErrUnconfirmed`, `ErrUnhealthyExit`; секреты Exit в конфиг не входят.
- **Исходники:** `backend/internal/cascade`, `backend/internal/runtimeport/cascade.go`.
- **Приёмка:** `go test -race ./internal/cascade ./internal/runtimeport`; ADR-036, POC-001/004/005.
- **Открытые зависимости:** Linux VM datapath AWG/Hy2/Mieru Double Hop, реальный egress, split TCP/UDP/DNS и Collector-down на VM — блокер RC.
