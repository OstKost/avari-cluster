# E08-S07/S08 · Пакет go/no-go для первого публичного релиза

Дата подготовки: 2026-12-21. Ветка потока A: `work/platform-release`.
Контракт для клиентов: `contracts/e06-v5` (block/unblock, trust/read-срезы с
grant-проверками, Collector proxy; на базе v4: CORS для доверенных origin,
metadata профиля после rotate, `PendingCommand` metadata, grant/критические
действия; терминальный отказ — `Rejected` 422). Уведомление B:
[e06-contract-v5-notice.md](e06-contract-v5-notice.md). PR потока A:
[#145](https://github.com/OstKost/avari-cluster/pull/145).

## Зафиксированные версии и артефакты

| Компонент | Версия/SHA | Свидетельство |
|---|---|---|
| Backend/Node/runtime/Collector/Probe | `work/platform-release` @ финальный SHA PR #145 (v5 + E05 cascade runtime + E08-S04 VM) | PR CI #145 PASS (v5 run [50848901419](https://github.com/OstKost/avari-cluster/actions/runs/50848901419), финальный run — в PR), `go test ./...` + race изменённых пакетов, VM-отчёты cascade/upgrade |
| Контракт API/auth | `contracts/e06-v5` (v4 + block/unblock, trust/read-срезы, Collector proxy) | `_docs/development/release/e06-contract-freeze.md`, [e06-contract-v5-notice.md](e06-contract-v5-notice.md) |
| Linux VM образ | Debian 13 ARM64 `lab-awg-verified.qcow2`, SHA-512 `4322dbe8…` | [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md) |
| Клиенты потока B | `feat/client-release` @ `c79aaf7` (`contracts/e06-v2`); после merge v4 нужна перепроверка | Пакет B: unit 24+5, fixtures E2E 17/17, A11Y, production builds; реальный `e2e:real` **11/11** одноузловой (passkey CDP, TMA synthetic) + **5/5** двухузловой; реальный Telegram QA **blocked** |

## Статус обязательных свидетельств go/no-go

| Область | Что требуется на RC | Фактический статус | Вердикт |
|---|---|---|---|
| Сквозной сценарий | Чистое развёртывание, выдача, экспорт с Owner, реальное подключение, обновление и отзыв | Clean VM deploy Node/runtime/Collector/Probe + smoke/diagnose PASS (`Release deploy OK`); AWG/Hy2/Mieru/VLESS Direct и Owner/cluster/reboot сценарии на VM PASS; реальные Web Admin/Web ЛК/TMA E2E потока B PASS (11/11 + 5/5), включая выдачу/экспорт с Owner и passkey. Остаётся перепроверка B после merge `contracts/e06-v4` | **PASS (VM + client B v2)** / **перепроверка B v4** |
| Доступность и целостность | Партиция Owner, повтор/конфликт, рестарт, сходимость; отказ активного/всех Exit, split, отсутствие failback, потеря Collector | Pending/Conflict/Rejected/повтор/сходимость и Collector-down проверены синтетикой; на VM подтверждены restart/reboot/backup/owner replacement/revocation. Реальный VM AWG Entry+2 Exit: двойной AWG-туннель, split TCP/UDP/53, failover 287 мс, sticky без failback, fail closed, Direct работает, рестарт runtime восстановил Exit. Hy2/Mieru Double Hop и domain-suffix split на L3 не выполнены | **PASS (VM, AWG POC-001/004/005)** / **BLOCKER RC** — Hy2/Mieru Double Hop + domain split |
| Доверие и UX | Матрица прав и Hybrid Policy, аудит без секретов, критические сценарии клиентов и смены API, доступность интерфейса | Grant v2/v3/v5, freshness, отзыв, аудит без секретов, auth/session/CSRF/TMA/passkey — PASS локально/CI; реальный E2E B 11/11 + 5/5 (passkey, смена API Node, доступность) PASS; в v5 реализованы block/unblock, grant-проверки и формы read-срезов, Collector proxy, metadata после rotate, `PendingCommand`, CORS, grant/критические действия. Реальный Telegram QA TMA — **blocked** (внешний стенд/бот/клиенты); `expires_at` и численный предел длительной изоляции не реализованы/не утверждены; admin-мутации membership/trust:checkpoint/grants/roles/nodes/cascades/requests/billing/limits сознательно вне первого релиза (`400 unsupported_action`), read cascades/requests/billing — пустые формы; нужна перепроверка B на v5 | **BLOCKER RC** — реальный Telegram QA, `expires_at`/POC-009, перепроверка B v5 и решение по scope admin-мутаций |
| Эксплуатация | Утверждённые SLO, пакет/версии Cluster/Gate, матрица OS/архитектур/протоколов, runbooks, upgrade, backup/restore, runbook импорта и журнал репетиции | VM deploy/smoke/diagnose PASS; backup/restore/reboot/owner-loss PASS на VM; E08-S04 VM PASS: baseline rc.0 → rc.1, миграция Node DB 7→9, mixed-version отказ старого Node, rollback rc1→rc0 с восстановлением БД, smoke PASS; исправлен symlink-дефект deploy/rollback; E08-S09 синтетическая репетиция PASS; runbooks и `compat.json` есть. Нет реальных внешних измерений POC-006 и утверждённых SLO | **BLOCKER RC** — E08-S02 внешние измерения/SLO |
| Выпуск | Утверждённые риски/блокеры, план контрольной выкладки и критерии остановки, ответственный за go/no-go | Риски и блокеры перечислены в `evidence.md`; критерии остановки/отката — в `e08-deployment-runbook.md`; ответственный за go/no-go не назначен владельцем | **ОЖИДАЕТ РЕШЕНИЯ ВЛАДЕЛЬЦА** |

## Текущая рекомендация

**NO-GO до закрытия блокеров RC.** По правилу `release-operations.md`
пропущенная обязательная проверка блокирует RC. Нельзя выставлять `go`, пока
не закрыты:

1. **E05/POC-002–003 (и domain split):** `ApplyCascade`/`ObserveCascade`,
   health/sticky failover/fail-closed и VM AWG Entry+2 Exit (POC-001/004/005)
   реализованы и подтверждены; остаются протокольные Hy2/Mieru Entry→Exit
   tunnel client + VM POC-002/003 и DNS-aware domain-suffix split (на L3
   fail-closed).
2. **E08-S02/POC-006:** реальные измерения доступности из согласованных сетей
   и утверждение измеримых SLO владельцем.
3. **E02:** `expires_at` профиля и эксплуатационный предел длительной изоляции
   по POC-009.
5. **Поток B / TMA:** реальный Telegram QA TMA на целевых клиентах
   (iOS/Android/Desktop/WebView, `signature`/fallback, тестовый бот) —
   внешний QA-блокер; после merge `contracts/e06-v4` перепроверить
   `e2e:real` без тестового CORS proxy и приложить обновлённые отчёты.
6. **Scope admin-мутаций:** session-мутации membership/trust:checkpoint/
   grants/roles/nodes/cascades/requests/billing/limits и полные read-формы
   cascades/requests/billing/limits сознательно вне первого релиза
   (`400 unsupported_action`, пустые формы с grant-проверкой); точный список
   скрываемых UI-разделов и условия включения —
   [admin-scope-first-release.md](admin-scope-first-release.md). Требуется
   решение владельца — принять scope с скрытием разделов в UI или планировать
   отдельные backend-модули до RC. Owner export подтверждён на origin
   владельца (без delegation).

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
   конкретного ответственного), затем merge `contracts/e06-v4` в ветку B и
   перепроверка E2E B?
2. Подтвердить, что E05/POC-001–005 и E08-S02/S04 остаются обязательными
   блокерами RC (по OQ-14/OQ-09) и релиз не может быть объявлен до их
   выполнения; либо принять решение об изменении scope первого релиза.
3. Утвердить `expires_at`/численный предел длительной изоляции по POC-009 или
   назначить срок/владельца решения.
4. Утвердить пороги SLO и окно измерений POC-006 (предложение — в
   `poc-006-measurements.md`).
5. Назначить предыдущую версию/артефакт для проверки E08-S04 и ответственного
   за итоговое решение go/no-go.
