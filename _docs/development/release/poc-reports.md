# Отчёты PoC (POC-001–006, POC-010 серверная часть, POC-011)

[Реестр PoC](../../v0.7/poc.md) · [Пакет свидетельств](evidence.md) · [Backend](../../../backend/README.md)

Формат записи: Story/PoC, окружение, версии, ссылка на лог/отчёт, фактическое
измерение/наблюдение, вердикт, ответственный/блокер. Реальные профили,
credentials и инфраструктурные адреса не использовались.

| PoC | Story | Что проверено | Фактический результат | Вердикт | Ответственный/блокер |
|---|---|---|---|---|---|
| POC-001 | E05-S03 | AWG Double Hop + split routing; синтетика политики | `internal/cascade`: TCP/UDP/DNS split, default Cascade, fail closed — PASS; реальный AWG Entry→Exit egress не запускался | PASS (synthetic) / **BLOCKER RC** (VM) | Runtime+QA: VM POC-001 |
| POC-002 | E05-S06 | Hy2 Double Hop | Синтетика политики/failover общая — PASS; реальный Hy2 datapath не запускался | **BLOCKER RC** | Runtime+QA: VM POC-002 |
| POC-003 | E05-S07 | Mieru Double Hop | Синтетика политики/failover общая — PASS; реальный Mieru datapath не запускался | **BLOCKER RC** | Runtime+QA: VM POC-003 |
| POC-004 | E05-S04 | Cascade Auto Failover, sticky без failback, время восстановления | `internal/cascade TestStickyFailoverFailClosedAndManualSwitch` PASS; время восстановления на VM не измерено | PASS (synthetic) / **BLOCKER RC** (VM/измерение) | Runtime+QA: `measure.sh` на VM |
| POC-005 | E05-S05 | Fail Closed + разрешённый Direct + Collector down | Синтетика: fail closed/unavailable, Direct остаётся, failover без Collector PASS; VM-сценарий отсутствует | PASS (synthetic) / **BLOCKER RC** (VM) | Runtime+QA: VM POC-005 |
| POC-006 | E08-S02 | DPI Resistance/доступность из разных сетей | `measure.sh` harness проверен локально (`availability_percent=100.0` на локальном HTTP, синтетика); реальные сети/окно/порог не измерены и не утверждены | **BLOCKER RC** | Ops+QA+владелец: внешние измерения и SLO |
| POC-007 | E03-S03 | Distributed State Sync | `go test -race ./cmd/avari-node` (`TestDistributedReplay`) и coordination: Pending, потеря ответа, повтор через другой Node — PASS | PASS (synthetic) | Node |
| POC-008 | E03-S04 | Distributed Conflict Resolution | `internal/node/{profiles,storage,commands}`: Conflict, повторы, tombstone/revoke не воскресают — PASS | PASS (synthetic) | Node |
| POC-009 | E02-S04 | Hybrid Policy/trust | `cmd/avari-node`, trust/coordination: freshness, отзыв, partition, applied profile — PASS локально; реальные клиенты/runtime и `expires_at`/предел изоляции не закрыты | PASS (synthetic) / **BLOCKER RC** | Security+QA |
| POC-010 | E06-S02/S04/S05 | Серверная часть: discovery, auth/session, CSRF, TMA, passkey, grant v3, Owner export, fixtures | `internal/node/auth/...`, `httpapi` (`TestPassword*`, `TestTMA*`, `TestSessionCommands*`, `TestAuthOpenAPIContract`), `poc-010` fixtures — PASS; клиентские Web/TMA E2E и смена API Node — поток B | PASS (server/local) / **BLOCKER RC** (client B) | Platform A (server) + Client B (UI/E2E) |
| POC-011 | E04-S02–S06 | Gate Runtime Contract Direct: AWG/Hy2/Mieru/VLESS lifecycle, credentials, restart, fencing, secret isolation | Адаптеры и синтетические тесты PASS (`go test -race ./internal/{awg,hy2,mieru,vless}runtime ./cmd/avari-node`); VM-логи Debian 13 ARM64 (POC-011) в этом окружении отсутствуют | PASS (local adapters) / **BLOCKER RC** (VM) | Runtime+QA: приложить VM-логи |
| POC-012 | E08-S05/S06 | Историческая совместимость профилей | Вне первого публичного релиза по OQ-13; импорт пользователей проверяется отдельно в E08-S09 | Вне scope релиза | Product/Security |

## Примечание по POC-010

Серверная часть и fixtures готовы: `_docs/development/poc-010.md`,
`_docs/development/poc-010/fixtures/`, OpenAPI auth/session endpoints,
`cmd/avari-auth` fallback. Для приёмки POC-010 потоку B нужно пройти P10-01…
P10-16 на реальных Web Admin/Web ЛК/TMA против API и приложить версии клиентов,
логи/скриншоты и измерения; неверная `signature` TMA не должна вызывать
fallback (проверено серверным тестом).
