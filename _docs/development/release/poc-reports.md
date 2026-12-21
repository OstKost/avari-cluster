# Отчёты PoC (POC-001–006, POC-010 серверная часть, POC-011)

[Реестр PoC](../../v0.7/poc.md) · [Пакет свидетельств](evidence.md) · [Backend](../../../backend/README.md)

Формат записи: Story/PoC, окружение, версии, ссылка на лог/отчёт, фактическое
измерение/наблюдение, вердикт, ответственный/блокер. Реальные профили,
credentials и инфраструктурные адреса не использовались.

| PoC | Story | Что проверено | Фактический результат | Вердикт | Ответственный/блокер |
|---|---|---|---|---|---|
| POC-001 | E05-S03 | AWG Double Hop + split routing | Реальный VM: AWG Entry + 2 Exit через реальные AWG-туннели, Direct/Cascade split TCP/UDP/53, профиль клиента не изменён ([vm-cascade-2026-12-21.md](evidence/vm-cascade-2026-12-21.md)); domain-suffix на L3 fail-closed, проверен unit-тестом policy | **PASS (VM, AWG)** / domain-suffix split не реализован на L3 | Runtime+QA: DNS-aware split при необходимости |
| POC-002 | E05-S06 | Hy2 Double Hop | `cascaderuntime` health/failover/policy-routing протокол-независим, но протокольный Hy2 Entry→Exit tunnel client и VM-стенд отсутствуют | **BLOCKER RC** | Runtime+QA: Hy2 exit client + VM POC-002 |
| POC-003 | E05-S07 | Mieru Double Hop | `cascaderuntime` health/failover/policy-routing протокол-независим, но протокольный Mieru Entry→Exit tunnel client и VM-стенд отсутствуют | **BLOCKER RC** | Runtime+QA: Mieru exit client + VM POC-003 |
| POC-004 | E05-S04 | Cascade Auto Failover, sticky без failback, время восстановления | Реальный VM AWG: failover Exit-1→Exit-2 за **287 мс**, sticky без failback, рестарт runtime восстановил active Exit ([vm-cascade-2026-12-21.md](evidence/vm-cascade-2026-12-21.md)) | **PASS (VM, AWG)** | Runtime+QA; Hy2/Mieru в POC-002/003 |
| POC-005 | E05-S05 | Fail Closed + разрешённый Direct + Collector down | Реальный VM AWG: при отказе обоих Exit Cascade недоступен, Direct HTTP/UDP работает, Collector не участвует; синтетический Collector-down PASS | **PASS (VM, AWG)** | Runtime+QA; Hy2/Mieru в POC-002/003 |
| POC-006 | E08-S02 | DPI Resistance/доступность из разных сетей | **SLO утверждён владельцем 2026-12-21: доступность ≥ 99.5% за 30-дневное окно.** `measure.sh` harness проверен локально (`availability_percent=100.0` на локальном HTTP, синтетика); реальные 30-дневные внешние измерения отсутствуют | **BLOCKER RC (внешний/временной)** — 30-дневные измерения | Ops+QA |
| POC-007 | E03-S03 | Distributed State Sync | `go test -race ./cmd/avari-node` (`TestDistributedReplay`) и coordination: Pending, потеря ответа, повтор через другой Node — PASS | PASS (synthetic) | Node |
| POC-008 | E03-S04 | Distributed Conflict Resolution | `internal/node/{profiles,storage,commands}`: Conflict, повторы, tombstone/revoke не воскресают — PASS | PASS (synthetic) | Node |
| POC-009 | E02-S04 | Hybrid Policy/trust | `cmd/avari-node`, trust/coordination: freshness, отзыв, partition, applied profile — PASS локально; реальные клиенты/runtime и `expires_at`/предел изоляции не закрыты | PASS (synthetic) / **BLOCKER RC** | Security+QA |
| POC-010 | E06-S02/S04/S05 | Серверная часть: discovery, auth/session, CSRF, TMA, passkey, grant v3, Owner export, fixtures | `internal/node/auth/...`, `httpapi` (`TestPassword*`, `TestTMA*`, `TestSessionCommands*`, `TestAuthOpenAPIContract`, `TestClientRoutesSessionProfilesAndSelf`), `poc-010` fixtures — PASS; реальные Web/TMA E2E и смена API Node — поток B (после merge `contracts/e06-v3`) | PASS (server/local) / **BLOCKER RC** (client B E2E) | Platform A (server) + Client B (UI/E2E) |
| POC-011 | E04-S02–S06 | Gate Runtime Contract Direct: AWG/Hy2/Mieru/VLESS lifecycle, credentials, restart, fencing, secret isolation | **Реальные Linux VM прогоны** (Debian 13 ARM64, QEMU 11.2.0, образ SHA-512 `4322dbe8…`): AWG Direct OK, Hy2 Direct OK, Mieru Direct OK, VLESS RuntimePort OK; AWG/Hy2/Mieru/VLESS cluster/combined — PASS; см. [vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md) | **PASS (VM)** | Runtime + QA |
| POC-012 | E08-S05/S06 | Историческая совместимость профилей | Вне первого публичного релиза по OQ-13; импорт пользователей проверяется отдельно в E08-S09 | Вне scope релиза | Product/Security |

## Примечание по POC-010

Серверная часть и fixtures готовы: `_docs/development/poc-010.md`,
`_docs/development/poc-010/fixtures/`, OpenAPI auth/session endpoints,
`cmd/avari-auth` fallback. Для приёмки POC-010 потоку B нужно пройти P10-01…
P10-16 на реальных Web Admin/Web ЛК/TMA против API и приложить версии клиентов,
логи/скриншоты и измерения; неверная `signature` TMA не должна вызывать
fallback (проверено серверным тестом).
