# Отчёты PoC (POC-001–006, POC-010 серверная часть, POC-011)

[Реестр PoC](../../v0.7/poc.md) · [Пакет свидетельств](evidence.md) · [Backend](../../../backend/README.md)

Формат записи: Story/PoC, окружение, версии, ссылка на лог/отчёт, фактическое
измерение/наблюдение, вердикт, ответственный/блокер. Реальные профили,
credentials и инфраструктурные адреса не использовались.

| PoC | Story | Что проверено | Фактический результат | Вердикт | Ответственный/блокер |
|---|---|---|---|---|---|
| POC-001 | E05-S03 | AWG Double Hop + split routing | Реальный VM: AWG Entry + 2 Exit через реальные AWG-туннели, Direct/Cascade split TCP/UDP/53 + DNS-aware domain-suffix (`direct.example.test` Direct / `cascade.example.test` Cascade), профиль клиента не изменён ([vm-cascade-2026-12-21.md](evidence/vm-cascade-2026-12-21.md)) | **PASS (VM)** | Runtime+QA |
| POC-002 | E05-S06 | Hy2 Double Hop | Реальный VM: Entry Hy2 server + 2 Exit Hy2 server с реальными Hy2 exit-туннелями, TCP/UDP + domain split, sticky failover без failback, recovery **2138 мс**, fail closed/Direct, профиль неизменен | **PASS (VM)** | Runtime+QA |
| POC-003 | E05-S07 | Mieru Double Hop | Реальный VM: Entry Mieru server + 2 Exit Mieru server с реальными Mieru exit-туннелями (TCP/UDP associate), domain split, sticky failover без failback, recovery **1031 мс**, fail closed/Direct, профиль неизменен | **PASS (VM)** | Runtime+QA |
| POC-004 | E05-S04 | Cascade Auto Failover, sticky без failback, время восстановления | Реальный VM: AWG recovery **156 мс**, Hy2 **2138 мс**, Mieru **1031 мс**; sticky без failback, восстановление active Exit после рестарта runtime | **PASS (VM, AWG/Hy2/Mieru)** | Runtime+QA |
| POC-005 | E05-S05 | Fail Closed + разрешённый Direct + Collector down | Реальный VM: при отказе обоих Exit Cascade недоступен (включая cascade-домен), Direct IP/domain HTTP/UDP работает, Collector не участвует; синтетический Collector-down PASS | **PASS (VM, AWG/Hy2/Mieru)** | Runtime+QA |
| POC-006 | E08-S02 | DPI Resistance/доступность из разных сетей | **SLO утверждён владельцем 2026-12-21: доступность ≥ 99.5% за 30-дневное окно.** `measure.sh` harness проверен локально (`availability_percent=100.0` на локальном HTTP, синтетика); реальные 30-дневные внешние измерения отсутствуют. **Решение владельца 22.12.2026:** 30-дневные измерения вынесены post-RC (после релиза), не RC-блокер; методика/порог сохранены | **Вне scope RC (post-RC)** — отложенные измерения после релиза | Ops+QA |
| POC-007 | E03-S03 | Distributed State Sync | `go test -race ./cmd/avari-node` (`TestDistributedReplay`) и coordination: Pending, потеря ответа, повтор через другой Node — PASS | PASS (synthetic) | Node |
| POC-008 | E03-S04 | Distributed Conflict Resolution | `internal/node/{profiles,storage,commands}`: Conflict, повторы, tombstone/revoke не воскресают — PASS | PASS (synthetic) | Node |
| POC-009 | E02-S04 | Hybrid Policy/trust | `cmd/avari-node`, trust/coordination: freshness, отзыв, partition, applied profile — PASS локально; реальные клиенты/runtime проверены; `expires_at`/предел длительной изоляции отложены post-RC решением владельца 21.12.2026 | PASS (реализованный срез) / post-RC ограничение | Security+QA |
| POC-010 | E06-S02/S04/S05 | Серверная часть: discovery, auth/session, CSRF, TMA, passkey, grant v3/v6, Owner export, регистрация/одобрение, fixtures | `internal/node/auth/...`, `httpapi` (`TestPassword*`, `TestTMA*`, `TestSessionCommands*`, `TestAuthOpenAPIContract`, `TestClientRoutesSessionProfilesAndSelf`, `TestRegistration*`, `TestRoleAssign*`), `poc-010` fixtures (`registration-cases.json`, `role-assign-cases.json`) — PASS; реальные Web Admin/Web ЛК/TMA E2E потока B на `contracts/e06-v5` PASS (**14/14** + **5/5**, TMA synthetic Ed25519/отказ); backend v6 регистрации/одобрения PASS (synthetic/local), B UI/E2E v6 ожидается; реальный Telegram QA — release-time QA после выкладки (решение владельца 22.12.2026, не RC-блокер) | PASS (server + client B v5 + backend v6) / B UI v6 ожидается / Telegram QA — release-time | Platform A (server) + Client B (UI/E2E) + QA |
| POC-011 | E04-S02–S06 | Gate Runtime Contract Direct: AWG/Hy2/Mieru/VLESS lifecycle, credentials, restart, fencing, secret isolation | **Реальные Linux VM прогоны** (Debian 13 ARM64, QEMU 11.2.0, образ SHA-512 `4322dbe8…`): AWG Direct OK, Hy2 Direct OK, Mieru Direct OK, VLESS RuntimePort OK; AWG/Hy2/Mieru/VLESS cluster/combined — PASS; см. [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md) | **PASS (VM)** | Runtime + QA |
| POC-012 | E08-S05/S06 | Историческая совместимость профилей | Вне первого публичного релиза по OQ-13; E08-S09 (импорт пользователей Avari Keys) отменён решением владельца 22.12.2026 — пользователи регистрируются в v2 заново, профили/ключи/пароли не переносятся | Вне scope релиза (E08-S09 отменён) | Product/Security |

## Примечание по POC-010

Серверная часть и fixtures готовы: `_docs/development/poc-010.md`,
`_docs/development/poc-010/fixtures/`, OpenAPI auth/session endpoints,
`cmd/avari-auth` fallback. Поток B прошёл реальные Web Admin/Web ЛК/TMA E2E на
`contracts/e06-v5` (14/14 + 5/5); неверная `signature` TMA не вызывает fallback
(проверено серверным тестом). В `contracts/e06-v6` добавлены самостоятельная
регистрация Web ЛК и одобрение заявок в Web Admin (backend PASS; fixtures
`registration-cases.json`, notice [e06-contract-v6-notice.md](e06-contract-v6-notice.md)).
Реальный Telegram QA перенесён на этап выпуска/эксплуатации (release-time QA
после выкладки, не RC-блокер) — см. [tma-real-telegram-qa.md](tma-real-telegram-qa.md).
