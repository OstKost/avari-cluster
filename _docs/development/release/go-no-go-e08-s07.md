# E08-S07/S08 · Пакет go/no-go для первого публичного релиза

Дата подготовки: 2026-12-21. Ветка потока A: `work/platform-release`.
Контракты для клиентов в main: **`contracts/e06-v6`** (регистрация/одобрение/
`role:assign`), **`contracts/e06-v7`** (Billing: оплата в ЛК + billing
review), **`contracts/e06-v8`** (Admin: `membership:write`,
`trust:checkpoint`, `grant:issue/revoke`, `node:write`, `cascade:write`,
`limit:write`) — все три слоя в scope первого релиза, теги-предки `origin/main`
`c4fcb04`. Уведомления: [v6](e06-contract-v6-notice.md),
[v7](e06-contract-v7-notice.md), [v8](e06-contract-v8-notice.md); историческое
v5 — [v5](e06-contract-v5-notice.md). PR потока A: #147 (E05, `460b205`),
#148 (v6, `5546c64`), #152 (v7, `34c23c2`), #150 (v8, `c4fcb04`), #151 (docs,
`48b5a73`), #149 (Nodes reliability), #153 (release-tooling), #154 (VM/compat/docs),
#155 (клиентский PR B, `cc187d6` — Web ЛК/Web Admin/SDK/fixtures/E2E v6+v7+v8).

## Зафиксированные версии и артефакты

| Компонент | Версия/SHA | Свидетельство |
|---|---|---|
| Backend/Node/runtime/Collector/Probe | `origin/main` @ `c4fcb04` (v6 `5546c64`, v7 `34c23c2`, v8 `c4fcb04`, Nodes reliability #149, release-tooling #153); теги `contracts/e06-v6/v7/v8` — предки main; финальный VM-прогон на merge `8d1116c` | CI main PASS; `go test ./...`/`go vet`/boundaries/`check-proto.sh` PASS; `release_preflight.py --version 0.1.0-rc.1 --channel rc` → `PREFLIGHT OK matching_pairs=2`; `test_release.py` 7/7 PASS; [vm-upgrade-schema10-2026-12-22.md](evidence/vm-upgrade-schema10-2026-12-22.md) |
| Контракт API/auth | `contracts/e06-v6` + `contracts/e06-v7` + `contracts/e06-v8` (все три слоя в main; tags предки `c4fcb04`) | [v6 notice](e06-contract-v6-notice.md), [v7 notice](e06-contract-v7-notice.md), [v8 notice](e06-contract-v8-notice.md), fixtures v6/v7/v8 |
| Linux VM образ | Debian 13 ARM64 `lab-awg-verified.qcow2`, SHA-512 `4322dbe8…` | [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md), [vm-upgrade-schema10-2026-12-22.md](evidence/vm-upgrade-schema10-2026-12-22.md) |
| Клиенты потока B | `feat/client-release` merged в main (#155, `cc187d6`): Web ЛК (регистрация/pending/ошибки, профили, billing v7), Web Admin (заявки/approve-reject v6, роли `role:assign` v6, billing v7, Trust/Nodes/Cascades/Limits v8), SDK/fixtures/E2E v6+v7+v8; diff только `apps/`, `packages/`, `tests/e2e/`, `_docs/` | SDK 29/29, UI 5/5; fixtures **21/21**; реальный `e2e:real:single` **18/18** (`P10-REAL-01..15`, включая `P10-REAL-14` регистрация/approve/reject, `P10-REAL-15` role:assign guards, `P10-REAL-12/13` billing, `P10-REAL-09` v8 UI); `e2e:real:multinode` **6/6** (включая register→approve→role:assign на node-b); реальный Telegram QA — release-time QA (не RC-блокер); `expires_at`/длительная изоляция — post-RC |

## Статус обязательных свидетельств go/no-go

| Область | Что требуется на RC | Фактический статус | Вердикт |
|---|---|---|---|
| Сквозной сценарий | Чистое развёртывание, выдача, экспорт с Owner, реальное подключение, обновление и отзыв | Clean VM deploy Node/runtime/Collector/Probe + smoke/diagnose PASS (`Release deploy OK`); AWG/Hy2/Mieru/VLESS Direct и Owner/cluster/reboot сценарии на VM PASS; реальные Web Admin/Web ЛК/TMA E2E потока B на `contracts/e06-v5` PASS (**14/14** + **5/5**), включая CORS без proxy, grant-проверки/read-формы, Collector proxy, block/unblock, автодоставку `create` через Peers, выдачу/экспорт с Owner и passkey; TMA использует синтетический Ed25519/fallback-путь, реальные Telegram-клиенты — release-time QA (не RC-блокер) | **PASS (VM + client B v5)** |
| Доступность и целостность | Партиция Owner, повтор/конфликт, рестарт, сходимость; отказ активного/всех Exit, split, отсутствие failback, потеря Collector | Pending/Conflict/Rejected/повтор/сходимость и Collector-down проверены синтетикой; на VM подтверждены restart/reboot/backup/owner replacement/revocation. Реальные VM Entry+2 Exit для AWG/Hy2/Mieru: двойные туннели, split TCP/UDP/53 + DNS-aware domain-suffix, failover 156/2138/1031 мс, sticky без failback, fail closed, Direct работает, Collector не участвует, профиль клиента неизменен, рестарт восстановил Exit | **PASS (VM, POC-001–005 + domain split)** |
| Доверие и UX | Матрица прав и Hybrid Policy, аудит без секретов, критические сценарии клиентов и смены API, доступность интерфейса; регистрация/одобрение/роли (v6), Billing (v7), Admin-мутации (v8) | Grant v2/v3/v5/v6/v7/v8, freshness, отзыв, аудит без секретов, auth/session/CSRF/TMA/passkey — PASS локально/CI; реальный E2E B v5 **14/14** + **5/5**; v6 backend PASS (synthetic/local: register→pending denied→approve→baseline grants→login→self create/export; reject/weak/duplicate/rate limit/audit; role:assign optimistic concurrency/self/last-admin/no-escalation); v7 Billing PASS (schema 10, real single **16/16**, multinode **5/5**, fixtures 19/19); v8 Admin PASS (synthetic/local: membership/trust checkpoint/grants/nodes/cascades/limits, fixtures 20/20). Клиенты B в main (#155, `cc187d6`): fixtures **21/21**, реальный single **18/18** и multinode **6/6** на полном v8 (v6 регистрация/approve/reject/роли, v7 billing, v8 admin UI/формы, passkey, a11y). Реальный Telegram QA TMA — release-time QA (не RC-блокер); `expires_at`/длительная изоляция — post-RC | **PASS (backend v6/v7/v8 + client B v6/v7/v8 real E2E)**; реальный Telegram — release-time QA; `expires_at` — post-RC |
| Эксплуатация | Утверждённые SLO, пакет/версии Cluster/Gate, матрица OS/архитектур/протоколов, runbooks, upgrade, backup/restore, release-tooling | VM deploy/smoke/diagnose PASS; backup/restore/reboot/owner-loss PASS на VM; **финальный E08-S04 VM PASS 2026-12-22 на main `c4fcb04`/merge `8d1116c`: schema 7→10 (`profile_metadata`+`billing_payments`), операция сохранена, smoke/diagnose PASS, mixed-version старый Node отвергает v10, rollback rc1→rc0 с восстановлением pre-upgrade БД (schema 7), baseline smoke PASS** ([vm-upgrade-schema10-2026-12-22.md](evidence/vm-upgrade-schema10-2026-12-22.md)); `compat.json` schema 10, пары verified; release-tooling (`release.yml`, `release_preflight.py`, `release-checklist.md`, updater/bundle) в main; preflight `0.1.0-rc.1/rc` OK, `test_release.py` 7/7. **SLO утверждён 2026-12-21: доступность ≥ 99.5% за 30-дневное окно.** POC-006/E08-S02 измерения — post-RC (не RC-блокер); E08-S09 отменён полностью (импорт/экспорт Avari Keys не выполняется, `internal/importusers` не подключён; пользователи регистрируются в v2 заново) | **PASS (VM, schema 7→10; release-tooling/preflight)**; POC-006 — post-RC; E08-S09 — вне scope (отменено) |
| Выпуск | Утверждённые риски/блокеры, план контрольной выкладки и критерии остановки, ответственный за go/no-go | Инженерных RC-блокеров нет; release-tooling в main, preflight `0.1.0-rc.1/rc` OK, `test_release.py` 7/7; все слои v6/v7/v8/backend и клиенты B (#155) в main `cc187d6`, CI main зелёный; остаются ручные шаги владельца Release (`AVARI_RELEASE_SIGNING_KEY`, Environment `release` required reviewers, публичный ключ/скрипты/таймер/backup hook на серверах, canary) и решение go/no-go/дата; ответственный и дата не назначены | **ОЖИДАЕТ РЕШЕНИЯ ВЛАДЕЛЬЦА** |

## Текущая рекомендация

**Инженерных RC-блокеров нет; рекомендуется `go` после решения владельца по
ответственному/дате контрольной выкладки и выполнения ручных шагов Release.**
В `origin/main` `cc187d6` вошли E05 (#147), v6 (#148), v7 Billing (#152), v8
Admin (#150), Nodes reliability (#149), release-tooling (#153), финальные
VM/compat/docs (#154) и клиентская интеграция B (#155, `80161a5`; diff только
`apps/`, `packages/`, `tests/e2e/`, `_docs/`); теги `contracts/e06-v6/v7/v8` —
предки main. Финальный VM upgrade/rollback schema 7→10 на коде main
`c4fcb04`/merge `8d1116c` — PASS (серверный код в `cc187d6` не менялся);
preflight `0.1.0-rc.1/rc` — OK; `test_release.py` — 7/7 PASS. Остаются
организационные/ручные шаги:

1. **Выпуск:** назначить ответственного и дату go/no-go; выполнить ручные шаги
   владельца Release (signing key/Environment `release`/серверы/таймер/backup
   hook/canary); создать тег `v0.1.0-rc.1` или запустить Release workflow.

**Вне scope первого релиза (решения владельца 2026-12-21 и 2026-12-22, не
RC-блокеры):**
- **E08-S02/POC-006:** реальные 30-дневные внешние измерения доступности
  вынесены post-RC; SLO 99.5% за 30-дневное окно и методика сохранены
  ([poc-006-measurements.md](poc-006-measurements.md)).
- **TMA:** реальный Telegram QA (iOS/Android/Desktop/WebView, тестовый бот,
  `signature`/fallback) перенесён на этап выпуска/эксплуатации — release-time
  QA после выкладки и хотфиксы по необходимости; чек-лист/фикстуры сохранены
  ([tma-real-telegram-qa.md](tma-real-telegram-qa.md)).
- **E08-S09:** импорт/экспорт пользователей Avari Keys отменён полностью;
  production CLI/экспортёр/runbook не нужны, `internal/importusers` не
  подключается к production; пользователи Avari Keys регистрируются в v2
  заново, старые профили/ключи/пароли не переносятся.
- **`expires_at`/длительная изоляция:** профиля и предельный срок (E02/POC-009)
  отложены post-RC как известное ограничение.

## План контрольной выкладки и критерии остановки (черновик для владельца)

- **Контрольная группа:** чистые VM по `e08-deployment-runbook.md`, версия из
  bundle с SHA256SUMS; сначала Collector/Probe и Node/runtime, затем клиентские
  сборки B. **Импорт/экспорт пользователей Avari Keys не выполняется**
  (E08-S09 отменён): старые пользователи регистрируются в v2 заново; старые
  профили, ключи и пароли не переносятся.
- **Release notes:** обязательно указать, что пользователям Avari Keys нужно
  зарегистрироваться в v2 заново; старые профили/ключи/пароли не переносятся,
  экспорт/миграция не выполняются. TMA-клиенты проверяются после выкладки в
  рамках release-time QA, 30-дневные измерения доступности ведутся после
  релиза (post-RC).
- **Smoke после выкладки:** `smoke.sh` (Node `/live`, `/ready`,
  `/ready/runtime`, `/api/v1/node`; Collector `/healthz`, `/readyz`, status),
  `diagnose.sh`, проверка Probe→Collector, регистрация Web ЛК → Pending →
  одобрение Web Admin → вход → создание/экспорт своего профиля, вход Web
  Admin/ЛК/TMA, выдача и экспорт с Owner, реальное подключение.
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

1. Назначить ответственного за итоговое решение go/no-go и дату контрольной
   выкладки; выполнить ручные шаги владельца Release (signing key/Environment
   `release`/серверы/таймер/backup hook/canary; POC-006 post-RC, TMA
   release-time QA, E08-S09 отменён — вне scope RC).
2. Подтвердить план действий при незакрытых к дате RC блокерах: перенос RC
   или явное сужение scope с фиксацией в evidence/go-no-go.


## Актуализация решения владельца по admin-мутациям (22.12.2026)

Ранее зафиксированное вынесение admin-мутаций за первый релиз (post-RC)
изменено решением владельца: `membership:write`, `trust:checkpoint`,
`grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write` и read
`/limits`/`/self/limits` входят в первый релиз через `contracts/e06-v8`
(поток Admin, поверх v6/v7); `request:decide`/`role:assign` — через v6 (A),
`billing:adjust` — через v7 (Billing, обновлённый тег `50b684f`). Реализация v8
опубликована тегом `contracts/e06-v8` поверх полного v7; `expires_at`/предел
длительной изоляции остаются post-RC (не входят в v8). Детали:
[admin-scope-first-release.md](admin-scope-first-release.md),
[e06-contract-v8-notice.md](e06-contract-v8-notice.md). Исторические строки
выше сохранены как снимок предыдущего решения.

## Дополнение по аудиту надёжности Node/runtime (2026-12-22, включая E05)

Независимый аудит и матрица свойств относительно `avari-server-gate`, включая
смерженный E05 (#147, `460b205`):
[nodes-runtime-reliability-audit.md](nodes-runtime-reliability-audit.md).
В ветке `feat/nodes-reliability` исправлены recovery/fail-closed дефекты
Mieru/VLESS и cascade intent (`7adb6a2`), атомарность nft/наблюдение datapath/
секреты cascade config (`8887203`), allowlist Direct и fail-fast DNS bind
(`d7f9b46`). Локальные проверки (`go test -race ./...`, vet, boundaries,
gitleaks, harness) и VM (`AWG Cascade VM OK`, `Hy2 Cascade VM OK`,
`Mieru Cascade VM OK`, `Release deploy OK`) — PASS.

Дополнительные условия к go/no-go: повторить полный VM-набор
(Direct/combined/upgrade/reboot) на финальном merged SHA; Node control-plane
каскадов (`cascade:write`) реализован в v8 (`contracts/e06-v8`), при этом
операторский local-config режим для RC сохранён; автоматический rollback
failed-start upgrade и расширенная observability — post-RC/по решению
владельца. Внешние блокеры (POC-006 30 дней, реальный Telegram QA TMA)
не сняты.
