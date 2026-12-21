# M12 · probe/checks и M13 · collector

- **Назначение:** независимые наблюдения с точкой/типом/временем/статусом, heartbeat, ограниченная очередь Probe, дедупликация, retention, Stale/Unknown, алерты, status/connectivity/history и видимые пробелы истории. Не влияет на VPN/failover.
- **Контракты и инварианты:** `Observation{id,probe_id,point,type,target,status,observed_at}`, `Heartbeat`; Probe token только POST observations/heartbeat, read API отдельный bearer; повтор `id` идемпотентен; очередь ограничена, при переполнении старые записи отбрасываются с маркером `type=gap`.
- **Данные и зависимости:** `internal/monitoring` SQLite (observations, probe_heartbeats, alerts); HTTP API `/api/v1/monitoring/{status,connectivity,history,alerts}`; не импортирует Node/runtime.
- **Security и ошибки:** токены только в 0600-файлах/заголовке, не логируются; 403 при чужом probe_id/неверном токене; `Stale` хранит `last_known_status`, `Unknown` — нет подтверждения.
- **Исходники:** `backend/internal/monitoring`, `backend/cmd/avari-collector/`, `backend/cmd/avari-probe/`.
- **Приёмка:** `go test -race ./internal/monitoring`; E07-S01–S04; ADR-006, OQ-09.
- **Открытые зависимости:** E07-S05 UI-диагностика (поток B); потеря Collector во время реального VM failover (E05-S05); внешние Probe/сети POC-006.
