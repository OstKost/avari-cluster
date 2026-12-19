# Исходная модель работы агентов

[Карта документации](../README.md) · [Исходный PRD v0.7](../avari-v2-prd-architecture-v0.7.md) · §18

## 18. AI-Agent Development Model

### 18.1 Рабочие пакеты и границы записи

Рекомендуемо **5 основных независимых направлений разработки**, с дальнейшим разделением по модульным карточкам. Это организационная декомпозиция, не обязательное число одновременно работающих агентов.

| Stream | Ответственность | Writable scope | Зависит от |
|---|---|---|---|
| A — Architecture / Integration | ADR, API source of truth, scaffold, security boundaries, CI и интеграция PR | docs/adr, api, root CI/build, composition | Утвержденные решения |
| B — Runtime / Gate | Existing Gate hardening, protocol lifecycle, managed mode, local cascade actuation | avari-server-gate, runtime contract fixtures; adapter PR в M07 согласуется отдельно | Gate contract и PoC |
| C — Node Core | Trust, membership, accounts, operations, profiles, replication/storage, reconciler и cascade state machine | backend/internal/node; разбивать по M01–M11 | Contracts, FakeGate; security ADR |
| D — Monitoring | Probe, Collector, telemetry tests | backend/internal/{probe,collector}, monitoring API через A | Observations contract |
| E — Clients | SDK, Web, Desktop, TMA, shared UI/features | apps, packages, client test suites; API через A | Node contract, mocked SDK/Node, security ADR |

На старте A фиксирует контракты и генерирует mock/stub, чтобы B, C, D, E шли независимо. Внутри C отдельные агентские задачи: identity/trust; profiles+operations; event log/storage; runtime adapter/reconcile; cascade; transport. В B задачи по протоколам независимы после установки runtime contract. Shared SQL migration numbering и generated files закрепляются за интеграционным owner, а не случайным агентом. Scope на запись определяется в задаче, не всей папкой при работе над одним модулем.

### 18.2 Module Card (одна на значимый модуль)

Минимальные поля `docs/modules/Mxx-name.md`:

1. Назначение, публичные use cases, что модуль **не** делает.
2. Известные входы/выходы и versioned contracts, domain invariants.
3. Владелец данных, зависимости (allowlist), транзакции/события.
4. Security scopes, классы ошибок, fail/retry/recovery semantics.
5. Путь исходников, разрешенный write scope для задачи, тестовые doubles.
6. Unit/contract/integration acceptance scenarios и ссылка на ADR.
7. Неподтвержденные предположения / PoC blockers.

Модульная карточка объясняет агенту достаточный контекст без необходимости читать весь проект. PRD фиксирует зачем; ADR — почему выбрано решение; OpenAPI/Proto — сетевой контракт; модульная карточка — границы реализации. Изменения одного источника не должны противоречить другим.

### 18.3 Шаблон AGENTS.md (корневой и локальные)

```markdown
# AGENTS.md
- Read relevant PRD, ADR, module card and contract before editing.
- Work only in the task's allowed paths; request coordination for shared files.
- Keep approved OQ decisions and module boundaries unchanged.
- Prefer small vertical changes; do not introduce new microservices or dependencies without ADR.
- Define ports at consumer boundaries. No direct SQL/Gate/shell calls from HTTP handlers.
- Do not persist, log, replicate or send secrets to test artifacts.
- Do not edit generated files; regenerate from versioned schemas with pinned tooling.
- For contract changes: propose schema + compatibility plan + fixtures first.
- Add tests for success, failure, retries and recovery. No claims of passing tests that were not run.
- Use FakeGate and isolated test environment; never execute privileged tests against production.
- In PR: scope, changed invariants/contracts, tests and actual results, known limitations, rollback.
```

Local `AGENTS.md` в backend/node, Gate protocol, clients и monitoring добавляют только специфичные правила (не дублируют корневой). Наличие автоматических агентов не заменяет ручную проверку security-sensitive PR и проверку PoC в disposable VM. Пользователь/архитектор утверждает новые ADR, grant policy и изменения trust boundary.

### 18.4 Task Contract и Definition of Done

Каждая задача получает ID, module ID, исходный commit/branch, цель, разрешенные файлы, входные контракты, non-goals, сценарии acceptance, команды проверки. Агент получает не «реализуй весь VPN», а, например, «M04: сериализация профиля и expected version; не менять OpenAPI и storage schema без согласования».

Предлагаемый размер задачи: один use case/инвариант, 1–2 модуля максимум; cross-module epic разбивается на contract PR → provider PR → consumer PR → integration PR. Для изменения безопасности отдельный reviewer.

**Пример task spec:**

```text
TASK M07-003: восстановить reconciliation после неизвестного ответа Gate
Scope: backend/internal/node/runtime/ + tests/fixtures/runtime/
Input: RuntimePort v1; operation ID + desired generation; FakeGate
Non-goals: менять подписи, REST, Gate installer, схему global User
AC:
  1. Gate уже применил операцию, но ответ потерян.
  2. После рестарта Node не создает вторую credential.
  3. Observe подтверждает actual generation либо сохраняет Pending/Error.
  4. Экспорт невозможен до подтвержденного состояния.
  5. Никаких секретов в журнале и тестовой трассе.
Checks: unit, race, fault-injection contract fixture.
```

**Merge Gate (DoD):**

- Проверены module ownership, направление зависимостей и отсутствие обхода trust/runtime boundary.
- Форматирование, lint, vet, unit/race tests; frontend typecheck и unit tests.
- OpenAPI/Proto validation, regeneration diff, compatibility check, contract tests; на shared contracts требуется approval.
- Versioned database migrations и тест upgrade/restart; rollback или описанный безопасный recovery.
- Для Gate: реализация и тесты неопределенных результатов/rollback; privileged и actual VPN cases — на отдельной VM, независимо от unit.
- Для Control Plane: partition, duplicates, out-of-order, unauthorized commands и secret-free logs; для клиентов — connection loss, Pending и Owner export.
- Security checks: dependency scanning, secrets scanning, supply-chain version pinning, критические findings разрешены или явно блокируют релиз.
- Один PR — одно смысловое изменение. CI проверяет запрет импортов adapters/transport из доменных модулей и прямых os/exec в Node application code. Карточка модуля и ADR синхронизированы.
- Честный отчет: tests actually run / skipped / blocked. Зеленый FakeGate не означает готовность реального datapath.

Для параллельной разработки использовать отдельные ветки/worktrees, PR в защищенную основную ветку, CODEOWNERS для contracts/trust/Gate/provisioning и merge queue при необходимости. Контрактные изменения делаются обратно совместимыми; потребители переходят после обновления provider. Не назначать двум агентам одновременно write scope на один generated файл или migration.
