# Отчёт о baseline потока A (платформа и релиз)

Дата: 2026-12-21. Ветка потока A: `work/platform-release`.

## Зафиксированный baseline

- Принятый baseline: `1b1a71c` (`origin/main`, `origin/work/platform-release`, `work/platform-release`).
- `origin/develop` (`8102cbe`) расходится с baseline: 83 коммита есть только в `origin/main`, 34 — только в `develop` (дизайн-система, прототипы, документы Client Connection/Data Plane, v0.8-документы). Это не релизный baseline.
- Локальные v0.8-изменения из рабочего дерева `develop` уже изолированы в ветке `wip/v08-local` (`43464a4`) и в поток A не переносятся. Из неё взяты только релизно-необходимые примитивы и контракт аутентификации E06 (отдельным коммитом/веткой), без M19–M23 (billing/usage/self-service/assistant).
- Baseline чистый: `go test -race ./...`, `go vet ./...`, `sh scripts/check-boundaries.sh` проходят.

## Что уже есть в baseline (подтверждено кодом/тестами)

| Область | Что подтверждено в `1b1a71c` | Свидетельство |
|---|---|---|
| E01 | RuntimePort v1 Ensure/Observe, подписанная доставка gRPC/mTLS, два процесса `avari-node`, проверки контрактов OpenAPI/Proto, CI, check-boundaries, gitleaks | `backend/internal/node/runtime`, `transport/trustgrpc`, `cmd/avari-node`, `.github/workflows/backend.yml`, `backend/scripts` |
| E02 | Регистрация/ротация/отзыв Node, grants v2, подтверждение истории/свежесть, матрица ролей, аудит операций без секретов, POC-009 на двух процессах с FakeGate | `internal/node/trust`, `internal/node/commands`, `internal/node/storage`, `cmd/avari-node` |
| E03 | Durable outbox/повторы, anti-entropy/snapshots, конфликты/POC-007/008, Owner export с challenge/proof, каталог пользователей E03-S02 (подписанные команды, эпохи, receipts, репликация страниц, tombstones, mTLS/grpc) | `internal/node/catalog`, `storage`, `coordination`, `ownerresult`, `transport/httpapi`, `trustgrpc` |
| E04 | Direct AWG, Hysteria2, Mieru, VLESS+REALITY: адаптеры, RuntimePort, managed writer fencing, recovery после SIGKILL/потери ответа, экспорт, отзыв/ротация; VM-сценарии POC-011 в `scripts/lab` | `internal/{awgruntime,hy2runtime,mieruruntime,vlessruntime}`, `cmd/avari-runtime`, `cmd/avari-node/*_vm_test.go`, `scripts/lab` |
| E08-S03 | Шифрованный backup/restore остановленного Owner, карантин, `compare-current`, сценарий безвозвратной потери Owner и контролируемой перевыдачи Mieru | `cmd/avari-backup`, `cmd/avari-node/service_test.go`, `scripts/lab/awg.md`, `packaging/systemd` |
| Контракты | OpenAPI `0.1.0-draft`, Protobuf `trust.proto`, fixtures/контрактные тесты | `backend/api`, `backend/gen`, `internal/node/transport/httpapi/*_test.go` |

## Что документы описывали неверно/неполно (исправлено в этом baseline-коммите)

1. В baseline отсутствовали утверждённые ADR-036 (Data Plane каскадов, OQ-12 A1) и ADR-037 (Client Connection, OQ-08 B), план POC-010 и fixtures. Добавлены из `develop`/`wip/v08-local` в релизном объёме; v0.8-разделы не переносились.
2. `_docs/v0.7/decisions.md` не содержал статусов OQ-08 (закрыт B), OQ-12 (закрыт A1), уточнения OQ-02/OQ-14 (Web Admin/Web ЛК/TMA в первом релизе; Desktop/Mobile — после релиза) и ADR-036/037. Актуализировано.
3. `_docs/v0.7/poc.md` утверждал, что VLESS-коммит disabled, хотя E04-S06 VLESS+REALITY реализован и принят в baseline (тесты/VM-сценарий). Формулировка исправлена; POC-012 остаётся исторической проверкой совместимости профилей вне первого релиза (OQ-13).
4. Документы release/ ссылались на `local-reports.md` с «неопубликованными изменениями поверх fffc2cc», тогда как код и тесты уже в baseline. Ссылки переведены на `backend/README.md`; evidence-раздел ведётся в `_docs/development/release/evidence.md`.
5. `_docs/development/security-adr.md` не содержал утверждённого протокола сессии/паролей/CSRF/grant v3/TMA initData. Добавлен релизный раздел (без v0.8-биллинга).
6. `backend/README.md` в baseline не содержал разделов с воспроизводимыми сценариями E02–E04/E08-S03, на которые ссылаются backlog и PoC. Разделы восстановлены и дополнены фактическими командами/результатами.

## Подтверждённый остаток задач на baseline

| Эпик/Story | Статус на baseline | Остаток в потоке A |
|---|---|---|
| E01 | Реализация и контрактные проверки есть; PR/CI evidence частично локальные | Ревью Task Contract/PR, module cards/CODEOWNERS, scoped PR-процесс, актуализация evidence |
| E02 | Реализация/тесты есть; численные параметры изоляции и `expires_at` не зафиксированы как эксплуатационные | Сверить численные параметры (300 с freshness, 5 мин POC), матрицу прав, аудит без секретов; подтвердить на baseline; `expires_at` и предел длительной изоляции — открытая зависимость/блокер RC до утверждения |
| E03 | E03-S02/S05/S06 реализованы и покрыты тестами; часть evidence ссылалась на неопубликованные отчёты | Подтвердить Pending/Conflict/повтор/сходимость/каталог на baseline; evidence в backend README/evidence.md |
| E04 | Все четыре Direct реализованы; VM-сценарии POC-011 требуют Linux VM/QEMU | Подтвердить приёмку на Linux VM (в текущем окружении macOS без подготовленного образа VM — блокер RC, если не приложен лог VM) |
| E05 | Отсутствует: нет доменной модели каскада, ApplyCascade/ObserveCascade, split policy, sticky failover, POC-001–005 | Реализовать контракт/логику и синтетические тесты; Linux VM datapath и POC-001–005 (AWG/Hy2/Mieru) — обязательный блокер RC до выполнения на VM |
| E06 (backend) | Отсутствуют HTTP-маршруты auth, сессия/CSRF, grant v3/avari-session-command-v1, TMA initData/fallback, подключение в `avari-node` | Реализовать и покрыть HTTP-контрактными тестами; клиентские приложения — поток B |
| E07 | Отсутствует Probe/Collector/heartbeat/дедупликация/retention/status/connectivity/history/alerts/Stale/Unknown | Реализовать backend/API и синтетические тесты; потеря Collector и восстановление; UI-диагностика E07-S05 — контракт для потока B |
| E08-S01 | Есть systemd units/упаковка runtime/Node, но нет версионированного развёртывания Node+Gate+Probe+Collector на чистых VM | Подготовить пакет/скрипты/runbook/smoke/диагностику; чистые Linux VM — обязательный блокер RC до прогона |
| E08-S02 | Измерения и SLO не зафиксированы | Методика/порог POC-006 подготовлены, SLO 99.5%/30 дней утверждён; фактические 30-дневные измерения вынесены post-RC решением владельца 22.12.2026 (не RC-блокер) |
| E08-S03 | Реализовано и покрыто тестами/VM-сценарием | Подтвердить на baseline (локальные тесты) и приложить VM-лог |
| E08-S04 | Отсутствует матрица версий/upgrade/rollback/mixed versions | Реализовать проверяемую матрицу/скрипты/тесты; VM-прогон — блокер RC |
| E08-S09 | Каталог поддерживает `Import`, но нет dry-run/конфликтов/повтора/привязки/выдачи профиля как процедуры | **Отменено решением владельца 22.12.2026:** E08-S09 и импорт/экспорт Avari Keys вне scope первого релиза; production CLI/экспортёр/runbook не нужны, `internal/importusers` не подключается к production; пользователи регистрируются в v2 заново |
| E08-S07/S08 | Не начато | Подготовить шаблон отчёта RC/go-no-go и пакет свидетельств; зависит от потока B и устранения блокеров |

## Правила работы дальше

- Каждый эпик/срез — отдельная ветка от `work/platform-release` с Task Contract, тестами и обновлением контракта/документа в том же коммите.
- Контракты (OpenAPI/Proto/auth/fixtures) меняет только поток A; поток B их потребляет.
- Пропущенная обязательная проверка (особенно Linux VM datapath POC-001–005/011 и клиентские E2E потока B) явно отмечается как блокер RC, а не как «сделано». POC-006 (30-дневные измерения) вынесен post-RC, TMA — release-time QA, E08-S09 отменён (решения владельца 22.12.2026).
