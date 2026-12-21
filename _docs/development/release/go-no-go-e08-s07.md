# E08-S07/S08 · Пакет go/no-go для первого публичного релиза

Дата подготовки: 2026-12-21. Ветка потока A: `work/platform-release`.
Контракт для клиентов: `contracts/e06-v6` (v5 + самостоятельная регистрация
Web ЛК, заявки и approve/reject в Web Admin, baseline grants `user`, назначение
ролей `role:assign` user↔web-admin; Proto не менялся; billing не добавлялся).
**Координация 22.12.2026:** все три слоя в scope первого релиза — v6 (наш
поток: регистрация/одобрение/роли), v7 Billing (billing/оплата в ЛК +
минимальный billing review), v8 Admin (`feat/admin-mutations`:
`membership:write`, `trust:checkpoint`, `grant:issue/revoke`, `node:write`,
`cascade:write`, `limit:write`); теги v7/v8 не заняты нами, в v6 backend
остальные admin-мутации пока возвращают `400 unsupported_action` до v8. Уведомление B: [e06-contract-v6-notice.md](e06-contract-v6-notice.md)
(предыдущее v5 — [e06-contract-v5-notice.md](e06-contract-v5-notice.md)).
PR потока A: [#148](https://github.com/OstKost/avari-cluster/pull/148) (PR #145
смержен `3a62fbc`, PR #147 смержен `460b205`, клиентский PR #146 смержен
`74cf155`).

## Зафиксированные версии и артефакты

| Компонент | Версия/SHA | Свидетельство |
|---|---|---|
| Backend/Node/runtime/Collector/Probe | `work/platform-release` @ `6d1d0f2` (PR #148; tag `contracts/e06-v6`: регистрация/одобрение + `role:assign`; v5 + E05 Hy2/Mieru double hop + DNS domain-suffix split + E08-S04 VM) | PR CI #148 PASS (run [50902961040](https://github.com/OstKost/avari-cluster/actions/runs/50902961040)) и GitGuardian PASS, `go test -race ./...`, `go vet ./...`, `check-proto.sh`, VM-отчёты cascade/upgrade |
| Контракт API/auth | `contracts/e06-v6` (v5 + `POST /api/v1/auth/register`, `GET /api/v1/requests` заявки, `request:decide` approval/reject, baseline grants) | `_docs/development/release/e06-contract-freeze.md`, [e06-contract-v6-notice.md](e06-contract-v6-notice.md), fixtures `registration-cases.json` |
| Linux VM образ | Debian 13 ARM64 `lab-awg-verified.qcow2`, SHA-512 `4322dbe8…` | [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md) |
| Клиенты потока B | `feat/client-release`, `contracts/e06-v5` merge `6d70f36`; для v6 — ожидается merge `contracts/e06-v6` | Пакет B: unit 24+5, fixtures E2E 17/17, A11Y, production builds; реальный `e2e:real` на v5 **14/14** + **5/5** (CORS без proxy, grant-проверки read и read-формы, Collector proxy, block/unblock, passkey CDP, rotate metadata, failover). По v6 B добавляет форму регистрации Web ЛК, pending/rejected сообщения, раздел «Заявки» (список + approve/reject с `request:decide`, роль всегда `user`), назначение ролей в разделе «Роли» (`role:assign` user↔web-admin, `expected_version`, запрет desktop-admin/self/last-admin), `Auth.Registration.AuthorityKeyFile` в стенде и E2E registration/role flow; `request:read`/`request:decide`/`role:assign` — v6; billing/оплата в ЛК + минимальный billing review — v7 (Billing); остальные admin-мутации (`membership:write`, `trust:checkpoint`, `grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write`) — v8 (Admin); **все три слоя в scope первого релиза**, не post-RC. Реальный Telegram QA — release-time QA (не RC-блокер); `expires_at`/длительная изоляция — post-RC |

## Статус обязательных свидетельств go/no-go

| Область | Что требуется на RC | Фактический статус | Вердикт |
|---|---|---|---|
| Сквозной сценарий | Чистое развёртывание, выдача, экспорт с Owner, реальное подключение, обновление и отзыв | Clean VM deploy Node/runtime/Collector/Probe + smoke/diagnose PASS (`Release deploy OK`); AWG/Hy2/Mieru/VLESS Direct и Owner/cluster/reboot сценарии на VM PASS; реальные Web Admin/Web ЛК/TMA E2E потока B на `contracts/e06-v5` PASS (**14/14** + **5/5**), включая CORS без proxy, grant-проверки/read-формы, Collector proxy, block/unblock, автодоставку `create` через Peers, выдачу/экспорт с Owner и passkey; TMA использует синтетический Ed25519/fallback-путь, реальные Telegram-клиенты — release-time QA (не RC-блокер) | **PASS (VM + client B v5)** |
| Доступность и целостность | Партиция Owner, повтор/конфликт, рестарт, сходимость; отказ активного/всех Exit, split, отсутствие failback, потеря Collector | Pending/Conflict/Rejected/повтор/сходимость и Collector-down проверены синтетикой; на VM подтверждены restart/reboot/backup/owner replacement/revocation. Реальные VM Entry+2 Exit для AWG/Hy2/Mieru: двойные туннели, split TCP/UDP/53 + DNS-aware domain-suffix, failover 156/2138/1031 мс, sticky без failback, fail closed, Direct работает, Collector не участвует, профиль клиента неизменен, рестарт восстановил Exit | **PASS (VM, POC-001–005 + domain split)** |
| Доверие и UX | Матрица прав и Hybrid Policy, аудит без секретов, критические сценарии клиентов и смены API, доступность интерфейса; самостоятельная регистрация и одобрение | Grant v2/v3/v5/v6, freshness, отзыв, аудит без секретов, auth/session/CSRF/TMA/passkey — PASS локально/CI; реальный E2E B на `contracts/e06-v5` PASS (**14/14** + **5/5**). **v6 backend PASS (synthetic/local):** `POST /api/v1/auth/register` → Pending (Argon2id, policy, rate limit, anti-enumeration generic 202, audit no secrets); Pending/Rejected login → `403 registration_pending`/`registration_rejected` без cookie/grants; `GET /api/v1/requests` (`request:read`); `request:decide` (критический grant + fresh trust) approve → Active/role `user` + baseline grants `self:profile:read/create/export` + `self:limit:read`, reject с причиной; self availability/create/export; роль admin в approve отклоняется; `role:assign` (критический grant + свежий trust, optimistic concurrency `expected_version`) user↔web-admin, `desktop-admin` → `400 invalid_role`, self-change/last-admin/stale-version/неактивный аккаунт отклоняются, сессии цели отзываются, старые grants другого role не возвращаются/не проходят role-aware проверки, новые admin grants автоматически не выдаются. Реальный Telegram QA TMA — release-time QA (не RC-блокер); `expires_at`/длительная изоляция — post-RC; **остальные admin-мутации не post-RC:** billing/оплата в ЛК + минимальный billing review — v7 (Billing), `membership:write`, `trust:checkpoint`, `grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write` — v8 (Admin), все три слоя в scope первого релиза; в v6 backend эти действия пока `400 unsupported_action` до v8. B UI/E2E v6 ожидается по [e06-contract-v6-notice.md](e06-contract-v6-notice.md) | **PASS (backend v6)**; B UI/E2E v6 — поток B; v7/v8 — отдельные потоки в scope; реальный Telegram — release-time QA; `expires_at` — post-RC |
| Эксплуатация | Утверждённые SLO, пакет/версии Cluster/Gate, матрица OS/архитектур/протоколов, runbooks, upgrade, backup/restore | VM deploy/smoke/diagnose PASS; backup/restore/reboot/owner-loss PASS на VM; E08-S04 VM PASS: baseline rc.0 → rc.1, миграция Node DB 7→9, mixed-version отказ старого Node, rollback rc1→rc0 с восстановлением БД, smoke PASS; исправлен symlink-дефект deploy/rollback; runbooks и `compat.json` есть. **SLO утверждён владельцем 2026-12-21: доступность ≥ 99.5% за 30-дневное окно.** **Решение владельца 22.12.2026:** реальные 30-дневные внешние измерения POC-006/E08-S02 вынесены post-RC (не RC-блокер), SLO/методика сохранены. **E08-S09 отменён полностью:** импорт/экспорт Avari Keys не выполняется, production CLI/экспортёр/runbook не нужны, `internal/importusers` не подключён к production; старые пользователи регистрируются в v2 заново, профили/ключи/пароли не переносятся | **PASS (VM/synthetic)**; POC-006 — post-RC; E08-S09 — вне scope (отменено) |
| Выпуск | Утверждённые риски/блокеры, план контрольной выкладки и критерии остановки, ответственный за go/no-go | Инженерных RC-блокеров нет; риски/решения по scope перечислены в `evidence.md`; план контрольной выкладки и release notes — ниже; критерии остановки/отката — в `e08-deployment-runbook.md`; ответственный за go/no-go и дата выкладки не назначены владельцем | **ОЖИДАЕТ РЕШЕНИЯ ВЛАДЕЛЬЦА** |

## Текущая рекомендация

**Инженерных RC-блокеров нет; рекомендуется `go` после решения владельца по
ответственному/дате контрольной выкладки и merge PR #147.** Решения владельца
от 2026-12-21 и 2026-12-22 зафиксированы: E05/POC-001–005 (AWG/Hy2/Mieru
Double Hop) и DNS-aware domain-suffix split закрыты реальными VM-прогонами;
E08-S04 закрыт VM-прогоном; B на `contracts/e06-v5` перепроверен
(`e2e:real` **14/14** + **5/5** без CORS proxy, отчёты в
`_docs/development/release/evidence/real-*.json`). Открыты только
организационные шаги:

1. **Выпуск:** назначить ответственного за итоговое go/no-go и дату
   контрольной выкладки; merge PR #148 после зелёного CI и подтверждения
   оркестратора (PR #145/#147 и клиентский PR #146 смержены). Потоку B
   передать тег `contracts/e06-v6` и [notice](e06-contract-v6-notice.md) для
   UI/E2E регистрации/одобрения.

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
- **Все три слоя в scope первого релиза (координация 22.12.2026):**
  v6 — регистрация/одобрение/`role:assign` (наш поток, backend PASS);
  v7 Billing — billing/оплата в ЛК + минимальный billing review
  (`contracts/e06-v7`, отдельный поток Billing; в v6 `/api/v1/billing`
  совместим); v8 Admin — `membership:write`, `trust:checkpoint`,
  `grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write`
  (`contracts/e06-v8`, `feat/admin-mutations`; в v6 backend пока
  `400 unsupported_action` до v8). Это не post-RC
  ([admin-scope-first-release.md](admin-scope-first-release.md)).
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
   выкладки; подтвердить готовность к merge PR #147 (инженерные RC-блокеры
   закрыты: E05/POC-001–005 + domain-suffix split, E08-S04, B v5; POC-006
   post-RC, TMA release-time QA, E08-S09 отменён — вне scope RC).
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
