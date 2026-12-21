# E08-S07/S08 · Пакет go/no-go для первого публичного релиза

Дата подготовки: 2026-12-21. Ветка потока A: `work/platform-release`.
Контракт для клиентов: `contracts/e06-v3` (OpenAPI-совместимый enum статусов
v1; терминальный отказ — `Rejected` 422). PR потока A:
[#145](https://github.com/OstKost/avari-cluster/pull/145).

## Зафиксированные версии и артефакты

| Компонент | Версия/SHA | Свидетельство |
|---|---|---|
| Backend/Node/runtime/Collector/Probe | `work/platform-release` @ `0b201fb` (после VM-прогонов; финальный SHA PR — в PR #145) | CI PR #145, `go test -race ./...`, VM-отчёт |
| Контракт API/auth | `contracts/e06-v3` (`261d624` + совместимость OpenAPI `2e587ee`) | `_docs/development/release/e06-contract-freeze.md` |
| Linux VM образ | Debian 13 ARM64 `lab-awg-verified.qcow2`, SHA-512 `4322dbe8…` | [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md) |
| Клиенты потока B | `packages/client-sdk`, `apps/web-admin`, `apps/web-lk`, `apps/tma` (ветка `feat/client-release`, коммит после merge контракта v3) | Пакет B: unit 24+5, fixtures E2E 17/17, A11Y; реальный `e2e:real` — ожидается после merge v3 |

## Статус обязательных свидетельств go/no-go

| Область | Что требуется на RC | Фактический статус | Вердикт |
|---|---|---|---|
| Сквозной сценарий | Чистое развёртывание, выдача, экспорт с Owner, реальное подключение, обновление и отзыв | Clean VM deploy Node/runtime/Collector/Probe + smoke/diagnose PASS (`Release deploy OK`); AWG/Hy2/Mieru/VLESS Direct и Owner/cluster/reboot сценарии на VM PASS; реальные Web/TMA E2E и выдача конфигурации через браузер ожидают поток B | **PASS (VM/server)** / **BLOCKER RC** — реальные E2E клиентов B |
| Доступность и целостность | Партиция Owner, повтор/конфликт, рестарт, сходимость; отказ активного/всех Exit, split, отсутствие failback, потеря Collector | Pending/Conflict/Rejected/повтор/сходимость и Collector-down проверены синтетикой; на VM подтверждены restart/reboot/backup/owner replacement/revocation. Каскадный Entry→Exit datapath (POC-001–005) в runtime отсутствует; split/failover/fail-closed/Collector-down на реальном VM не выполнены | **BLOCKER RC** — E05 runtime datapath + VM POC-001–005 |
| Доверие и UX | Матрица прав и Hybrid Policy, аудит без секретов, критические сценарии клиентов и смены API, доступность интерфейса | Grant v2/v3, freshness, отзыв, аудит без секретов, auth/session/CSRF/TMA/passkey — PASS локально/CI; `expires_at` и численный предел длительной изоляции не реализованы/не утверждены; реальный E2E Web/TMA и Telegram-клиенты — поток B | **BLOCKER RC** — `expires_at`/POC-009 и E2E/TMA потока B |
| Эксплуатация | Утверждённые SLO, пакет/версии Cluster/Gate, матрица OS/архитектур/протоколов, runbooks, upgrade, backup/restore, runbook импорта и журнал репетиции | VM deploy/smoke/diagnose PASS; backup/restore/reboot/owner-loss PASS на VM; E08-S09 синтетическая репетиция PASS; runbooks и `compat.json` есть. Нет реальных внешних измерений POC-006 и утверждённых SLO; нет кросс-версионной пары upgrade/rollback/mixed versions | **BLOCKER RC** — E08-S02 внешние измерения/SLO, E08-S04 кросс-версия |
| Выпуск | Утверждённые риски/блокеры, план контрольной выкладки и критерии остановки, ответственный за go/no-go | Риски и блокеры перечислены в `evidence.md`; критерии остановки/отката — в `e08-deployment-runbook.md`; ответственный за go/no-go не назначен владельцем | **ОЖИДАЕТ РЕШЕНИЯ ВЛАДЕЛЬЦА** |

## Текущая рекомендация

**NO-GO до закрытия блокеров RC.** По правилу `release-operations.md`
пропущенная обязательная проверка блокирует RC. Нельзя выставлять `go`, пока
не закрыты:

1. **E05/POC-001–005:** реализация каскадного `ApplyCascade`/`ObserveCascade` в
   `avari-runtime`/Gate и реальные VM-прогоны Entry + 2 Exit для AWG/Hy2/Mieru
   (split TCP/UDP/DNS, sticky failover без failback, fail closed, Collector
   down). Сейчас есть только backend-движок и синтетические тесты.
2. **E08-S02/POC-006:** реальные измерения доступности из согласованных сетей
   и утверждение измеримых SLO владельцем.
3. **E08-S04:** кросс-версионная пара upgrade → миграция БД → rollback/recovery
   и mixed versions на VM; нужна предыдущая версия/артефакты и запись в
   `compat.json`.
4. **E02:** `expires_at` профиля и эксплуатационный предел длительной изоляции
   по POC-009.
5. **Поток B:** реальный `e2e:real` Web Admin/Web ЛК/TMA против API и проверка
   TMA на целевых Telegram-клиентах (Ed25519/fallback); после merge
   `contracts/e06-v3` приложить обновлённый `real-api-report.json`.

## План контрольной выкладки и критерии остановки (черновик для владельца)

- **Контрольная группа:** чистые VM по `e08-deployment-runbook.md`, версия из
  bundle с SHA256SUMS; сначала Collector/Probe и Node/runtime, затем клиентские
  сборки B; импорт пользователей — только после dry-run и утверждения
  конфликтов.
- **Smoke после выкладки:** `smoke.sh` (Node `/live`, `/ready`,
  `/ready/runtime`, `/api/v1/node`; Collector `/healthz`, `/readyz`, status),
  `diagnose.sh`, проверка Probe→Collector, вход Web Admin/ЛК/TMA, выдача и
  экспорт с Owner, реальное подключение.
- **Стоп-условия:** недоступность Node/Gate/Collector сверх SLO; потеря или
  недоставка отзыва; несовместимая миграция/невозможность rollback; утечка
  секретов в логи/артефакты; отказ критического сценария клиента; расхождение
  контракта OpenAPI с фактическими ответами.
- **Откат:** `rollback.sh` только для принятой пары из `compat.json`; при
  несовместимой миграции — восстановление из `avari-backup` по
  `cmd/avari-backup/README.md` и `e08-deployment-runbook.md`.
- **Ответственный за go/no-go:** назначается владельцем релиза; решение
  фиксируется в этом файле/issue с итоговым SHA и ссылками на evidence.

## Вопросы владельцу

1. Разрешить merge PR #145 в `main` после зелёного CI (или требуется ревью
   конкретного ответственного)?
2. Подтвердить, что E05/POC-001–005 и E08-S02/S04 остаются обязательными
   блокерами RC (по OQ-14/OQ-09) и релиз не может быть объявлен до их
   выполнения; либо принять решение об изменении scope первого релиза.
3. Утвердить `expires_at`/численный предел длительной изоляции по POC-009 или
   назначить срок/владельца решения.
4. Утвердить пороги SLO и окно измерений POC-006 (предложение — в
   `poc-006-measurements.md`).
5. Назначить предыдущую версию/артефакт для проверки E08-S04 и ответственного
   за итоговое решение go/no-go.
