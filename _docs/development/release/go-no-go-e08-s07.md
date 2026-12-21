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
| Backend/Node/runtime/Collector/Probe | `work/platform-release` @ финальный SHA PR #145 (v5; VM-прогоны на `9887d69`/`0b201fb`, изменения v5 проверены локально/CI) | PR CI #145 PASS (v4 run [50846872989](https://github.com/OstKost/avari-cluster/actions/runs/50846872989), финальный v5 run — в PR), `go test ./...` + race изменённых пакетов, VM-отчёт |
| Контракт API/auth | `contracts/e06-v5` (v4 + block/unblock, trust/read-срезы, Collector proxy) | `_docs/development/release/e06-contract-freeze.md`, [e06-contract-v5-notice.md](e06-contract-v5-notice.md) |
| Linux VM образ | Debian 13 ARM64 `lab-awg-verified.qcow2`, SHA-512 `4322dbe8…` | [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md) |
| Клиенты потока B | `feat/client-release`, `contracts/e06-v5` merge `6d70f36` (recheck v5 выполнен) | Пакет B: unit 24+5, fixtures E2E 17/17, A11Y, production builds; реальный `e2e:real` на v5 **14/14** одноузловой (CORS без proxy, grant-проверки read и read-формы, Collector proxy available/down, block/unblock, passkey CDP, rotate metadata, UI read-only/скрытие admin-мутаций вне релиза) + **5/5** двухузловой (реальные origin + CORS, автодоставка `create` через Peers, failover); реальный Telegram QA **blocked**; admin-мутации вне первого релиза скрыты/помечены в UI |

## Статус обязательных свидетельств go/no-go

| Область | Что требуется на RC | Фактический статус | Вердикт |
|---|---|---|---|
| Сквозной сценарий | Чистое развёртывание, выдача, экспорт с Owner, реальное подключение, обновление и отзыв | Clean VM deploy Node/runtime/Collector/Probe + smoke/diagnose PASS (`Release deploy OK`); AWG/Hy2/Mieru/VLESS Direct и Owner/cluster/reboot сценарии на VM PASS; реальные Web Admin/Web ЛК/TMA E2E потока B на `contracts/e06-v5` PASS (**14/14** + **5/5**), включая CORS без proxy, grant-проверки/read-формы, Collector proxy, block/unblock, автодоставку `create` через Peers, выдачу/экспорт с Owner и passkey | **PASS (VM + client B v5)** |
| Доступность и целостность | Партиция Owner, повтор/конфликт, рестарт, сходимость; отказ активного/всех Exit, split, отсутствие failback, потеря Collector | Pending/Conflict/Rejected/повтор/сходимость и Collector-down проверены синтетикой; на VM подтверждены restart/reboot/backup/owner replacement/revocation. Каскадный Entry→Exit datapath (POC-001–005) в runtime отсутствует; split/failover/fail-closed/Collector-down на реальном VM не выполнены | **BLOCKER RC** — E05 runtime datapath + VM POC-001–005 |
| Доверие и UX | Матрица прав и Hybrid Policy, аудит без секретов, критические сценарии клиентов и смены API, доступность интерфейса | Grant v2/v3/v5, freshness, отзыв, аудит без секретов, auth/session/CSRF/TMA/passkey — PASS локально/CI; реальный E2E B на `contracts/e06-v5` PASS (**14/14** + **5/5**: CORS без proxy, grant-проверки read-маршрутов, read-формы, `block/unblock`, Collector proxy, passkey, metadata после rotate, автодоставка `PendingCommand`, смена API Node, UI-скрытие admin-мутаций вне релиза, доступность). Реальный Telegram QA TMA — **blocked** (внешний стенд/бот/клиенты); решением владельца 21.12.2026 admin-мутации membership/trust:checkpoint/grants/roles/nodes/cascades/requests/billing/limits и `expires_at`/предел длительной изоляции вынесены за первый релиз (post-RC); UI read-only/скрывает их как недоступные, read cascades/requests/billing — пустые формы с grant-проверкой | **BLOCKER RC** — только реальный Telegram QA (внешний); admin-мутации и `expires_at` — post-RC |
| Эксплуатация | Утверждённые SLO, пакет/версии Cluster/Gate, матрица OS/архитектур/протоколов, runbooks, upgrade, backup/restore, runbook импорта и журнал репетиции | VM deploy/smoke/diagnose PASS; backup/restore/reboot/owner-loss PASS на VM; E08-S09 синтетическая репетиция PASS; runbooks и `compat.json` есть. SLO 99.5% за 30 дней утверждены владельцем (для справки); фактические внешние измерения POC-006 не приложены; нет кросс-версионной пары upgrade/rollback/mixed versions | **BLOCKER RC** — E08-S04 кросс-версия; внешние измерения POC-006 не выдаются за выполненные |
| Выпуск | Утверждённые риски/блокеры, план контрольной выкладки и критерии остановки, ответственный за go/no-go | Риски и блокеры перечислены в `evidence.md`; критерии остановки/отката — в `e08-deployment-runbook.md`; ответственный за go/no-go не назначен владельцем | **ОЖИДАЕТ РЕШЕНИЯ ВЛАДЕЛЬЦА** |

## Текущая рекомендация

**NO-GO до закрытия блокеров RC.** По правилу `release-operations.md`
пропущенная обязательная проверка блокирует RC. Нельзя выставлять `go`, пока
не закрыты:

1. **E05/POC-001–005:** реализация каскадного `ApplyCascade`/`ObserveCascade` в
   `avari-runtime`/Gate и реальные VM-прогоны Entry + 2 Exit для AWG/Hy2/Mieru
   (split TCP/UDP/DNS, sticky failover без failback, fail closed, Collector
   down). Сейчас есть только backend-движок и синтетические тесты.
2. **E08-S02/POC-006:** SLO 99.5% за 30 дней утверждены владельцем (для справки); реальные внешние измерения POC-006 из согласованных сетей не приложены и не выдаются за выполненные.
3. **E08-S04:** кросс-версионная пара upgrade → миграция БД → rollback/recovery
   и mixed versions на VM; нужна предыдущая версия/артефакты и запись в
   `compat.json`.
4. **E02:** `expires_at` профиля и эксплуатационный предел длительной изоляции
   по POC-009 — решением владельца 21.12.2026 вынесены за первый релиз
   (post-RC), не блокируют RC.
5. **Поток B / TMA:** реальный Telegram QA TMA на целевых клиентах
   (iOS/Android/Desktop/WebView, `signature`/fallback, тестовый бот) —
   внешний QA-блокер (чеклист/фикстуры готовы). Перепроверка B на
   `contracts/e06-v5` выполнена: `e2e:real` **14/14** + **5/5** без CORS proxy,
   обновлённые отчёты в `_docs/development/release/evidence/real-*.json`.
6. **Scope первого релиза (решение владельца 21.12.2026):** session-мутации
   membership/trust:checkpoint/grants/roles/nodes/cascades/requests/billing/
   limits и `expires_at`/предел длительной изоляции вынесены за первый релиз
   (post-RC). Backend возвращает `400 unsupported_action`; UI скрывает/помечает
   их как недоступные в первом релизе, read cascades/requests/billing — пустые
   формы. Owner export подтверждён на origin владельца (без delegation).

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
   конкретного ответственного), затем merge `contracts/e06-v5` в `main`? B уже
   смержил v5 и перепроверил E2E (14/14 + 5/5).
2. Подтвердить, что E05/POC-001–005 и E08-S02/S04 остаются обязательными
   блокерами RC (по OQ-14/OQ-09) и релиз не может быть объявлен до их
   выполнения; либо принять решение об изменении scope первого релиза.
3. ~~Утвердить `expires_at`/численный предел длительной изоляции по POC-009~~ —
   решением владельца вынесено за первый релиз (post-RC).
4. ~~Утвердить пороги SLO и окно измерений POC-006~~ — SLO 99.5% за 30 дней
   утверждены владельцем (для справки); внешние измерения POC-006 не приложены.
5. Назначить предыдущую версию/артефакт для проверки E08-S04 и ответственного
   за итоговое решение go/no-go.
