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
| Клиенты потока B | `feat/client-release`, `contracts/e06-v5` merge `6d70f36` (recheck v5 выполнен) | Пакет B: unit 24+5, fixtures E2E 17/17, A11Y, production builds; реальный `e2e:real` на v5 **14/14** одноузловой (CORS без proxy, grant-проверки read и read-формы, Collector proxy available/down, block/unblock, passkey CDP, rotate metadata, UI read-only/скрытие admin-мутаций вне релиза) + **5/5** двухузловой (реальные origin + CORS, автодоставка `create` через Peers, failover); реальный Telegram QA **blocked**; admin-мутации и `expires_at`/длительная изоляция — post-RC (решение владельца 21.12.2026), UI скрывает/помечает их как недоступные в первом релизе |

## Статус обязательных свидетельств go/no-go

| Область | Что требуется на RC | Фактический статус | Вердикт |
|---|---|---|---|
| Сквозной сценарий | Чистое развёртывание, выдача, экспорт с Owner, реальное подключение, обновление и отзыв | Clean VM deploy Node/runtime/Collector/Probe + smoke/diagnose PASS (`Release deploy OK`); AWG/Hy2/Mieru/VLESS Direct и Owner/cluster/reboot сценарии на VM PASS; реальные Web Admin/Web ЛК/TMA E2E потока B на `contracts/e06-v5` PASS (**14/14** + **5/5**), включая CORS без proxy, grant-проверки/read-формы, Collector proxy, block/unblock, автодоставку `create` через Peers, выдачу/экспорт с Owner и passkey | **PASS (VM + client B v5)** |
| Доступность и целостность | Партиция Owner, повтор/конфликт, рестарт, сходимость; отказ активного/всех Exit, split, отсутствие failback, потеря Collector | Pending/Conflict/Rejected/повтор/сходимость и Collector-down проверены синтетикой; на VM подтверждены restart/reboot/backup/owner replacement/revocation. Реальный VM AWG Entry+2 Exit: двойной AWG-туннель, split TCP/UDP/53, failover 287 мс, sticky без failback, fail closed, Direct работает, рестарт runtime восстановил Exit. Hy2/Mieru Double Hop и domain-suffix split на L3 не выполнены | **PASS (VM, AWG POC-001/004/005)** / **BLOCKER RC** — Hy2/Mieru Double Hop + domain split |
| Доверие и UX | Матрица прав и Hybrid Policy, аудит без секретов, критические сценарии клиентов и смены API, доступность интерфейса | Grant v2/v3/v5, freshness, отзыв, аудит без секретов, auth/session/CSRF/TMA/passkey — PASS локально/CI; реальный E2E B на `contracts/e06-v5` PASS (**14/14** + **5/5**: CORS без proxy, grant-проверки read-маршрутов, read-формы, `block/unblock`, Collector proxy, passkey, metadata после rotate, автодоставка `PendingCommand`, смена API Node, UI-скрытие admin-мутаций вне релиза, доступность). Реальный Telegram QA TMA — **blocked** (внешний стенд/бот/клиенты). **Решения владельца 2026-12-21:** admin-мутации вынесены post-RC (400 `unsupported_action`, UI скрывает разделы, [admin-scope-first-release.md](admin-scope-first-release.md)), `expires_at`/предел длительной изоляции отложены post-RC — не RC-блокеры | **BLOCKER RC** — только реальный Telegram QA (внешний); admin-мутации и `expires_at` — post-RC |
| Эксплуатация | Утверждённые SLO, пакет/версии Cluster/Gate, матрица OS/архитектур/протоколов, runbooks, upgrade, backup/restore, runbook импорта и журнал репетиции | VM deploy/smoke/diagnose PASS; backup/restore/reboot/owner-loss PASS на VM; E08-S04 VM PASS: baseline rc.0 → rc.1, миграция Node DB 7→9, mixed-version отказ старого Node, rollback rc1→rc0 с восстановлением БД, smoke PASS; исправлен symlink-дефект deploy/rollback; E08-S09 синтетическая репетиция PASS; runbooks и `compat.json` есть. **SLO утверждён владельцем 2026-12-21: доступность ≥ 99.5% за 30-дневное окно.** Реальные 30-дневные внешние измерения ещё не накоплены и не выдаются за выполненные | **BLOCKER RC (внешний/временной)** — 30-дневные измерения POC-006 |
| Выпуск | Утверждённые риски/блокеры, план контрольной выкладки и критерии остановки, ответственный за go/no-go | Риски и блокеры перечислены в `evidence.md`; критерии остановки/отката — в `e08-deployment-runbook.md`; ответственный за go/no-go не назначен владельцем | **ОЖИДАЕТ РЕШЕНИЯ ВЛАДЕЛЬЦА** |

## Текущая рекомендация

**NO-GO до закрытия оставшихся блокеров RC.** Решения владельца от
2026-12-21 зафиксированы: session-мутации админ-доменов и
`expires_at`/предел длительной изоляции вынесены post-RC (не RC-блокеры),
SLO доступности 99.5% за 30-дневное окно утверждён. Нельзя выставлять `go`,
пока не закрыты:

1. **E05/POC-002–003 (и domain split):** `ApplyCascade`/`ObserveCascade`,
   health/sticky failover/fail-closed и VM AWG Entry+2 Exit (POC-001/004/005)
   реализованы и подтверждены; остаются протокольные Hy2/Mieru Entry→Exit
   tunnel client + VM POC-002/003 и DNS-aware domain-suffix split (на L3
   fail-closed).
2. **E08-S02/POC-006:** SLO 99.5% за 30-дневное окно утверждён, но реальные
   30-дневные внешние измерения ещё не накоплены — внешний/временной блокер
   до накопления данных (не pass).
3. **TMA:** реальный Telegram QA на целевых клиентах
   (iOS/Android/Desktop/WebView, `signature`/fallback, тестовый бот) —
   внешний QA-блокер. Перепроверка B на `contracts/e06-v5` выполнена:
   `e2e:real` **14/14** + **5/5** без CORS proxy, отчёты в
   `_docs/development/release/evidence/real-*.json`.
4. **Выпуск:** назначить ответственного за итоговое go/no-go и дату
   контрольной выкладки/старта 30-дневного окна измерений; merge PR #145
   выполнен (`3a62fbc`).

**Вне scope первого релиза (решения владельца 2026-12-21, не RC-блокеры):**
session-мутации `membership:write`, `trust:checkpoint`, `grant:issue/revoke`,
`role:assign`, `node:write`, `cascade:write`, `request:decide`,
`billing:adjust`, `limit:write` возвращают `400 unsupported_action`, UI
скрывает/помечает разделы ([admin-scope-first-release.md](admin-scope-first-release.md));
`expires_at` профиля и предельный срок длительной изоляции (E02/POC-009)
отложены post-RC как известное ограничение.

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

1. Подтвердить, что оставшиеся блокеры RC — E05 Hy2/Mieru Double Hop +
   domain-suffix split, 30-дневные измерения POC-006 и реальный Telegram QA
   TMA — обязательны для первого релиза; или принять решение об изменении
   scope (E05/E08-S02/TMA).
2. Назначить ответственного за итоговое решение go/no-go и дату контрольной
   выкладки / старта 30-дневного окна измерений.
3. Подтвердить план действий при незакрытых к дате RC блокерах: перенос RC
   или явное сужение scope с фиксацией в evidence/go-no-go.

## Дополнение по аудиту надёжности Node/runtime (2026-12-22)

Независимый аудит и матрица свойств относительно `avari-server-gate`:
[nodes-runtime-reliability-audit.md](nodes-runtime-reliability-audit.md)
(ветка `feat/nodes-reliability` @ `7adb6a2`). В ветке исправлены
fail-closed/recovery-дефекты Mieru/VLESS и cascade intent, добавлен
`cascade.db` в backup; локальные тесты/VM-прогоны (`AWG Cascade VM OK`,
`Mieru Direct OK`, `Release deploy OK`, `AWG Direct SAVED/RESTORED`) — PASS.

Дополнительные условия к go/no-go (не снимают ранее перечисленные блокеры):
1) поток A: атомарная замена nft/маршрутов и наблюдение фактического
datapath в `cascaderuntime` (сейчас есть fail-open окно при SIGKILL/ошибке
между `nft delete` и `nft -f`) + `0600`/secret-read для tunnel credentials;
2) решение владельца/A: входит ли Node control-plane `ApplyCascade`/политика/
аудит каскадов в первый релиз (сейчас VM применяет RuntimePort напрямую);
3) повторить полный VM-набор на финальном merged SHA; автоматический
rollback failed-start upgrade и расширенная observability — post-RC/по
решению владельца.
