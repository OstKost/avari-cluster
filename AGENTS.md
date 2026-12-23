# Avari Cluster

Монорепозиторий: Go backend (`backend/`: `avari-node`, `avari-runtime`, Probe, Collector, updater, CLI), клиентские TS/React приложения и SDK (`apps/`, `packages/`), дизайн-система (`design-system/`), документация (`_docs/`) и E2E (`tests/e2e/`).

## Как работать с контекстом

1. Начни с `git status --short` и материалов текущей задачи. Сохраняй существующие и чужие правки; не коммить, не push и не деплой без явного запроса.
2. Не читай весь проект заранее. Найди задачу в таблице ниже, прочитай только её входы и локальные правила, затем расширяй контекст по мере появления конкретных вопросов (контракт → notice/OpenAPI, модуль → card, runtime → VM lab, релиз → checklist).
3. Полная схема слоёв, маршрутов и обновления правил: [`_docs/development/agent-context.md`](_docs/development/agent-context.md).
4. Источник истины — код, тесты, CI и свидетельства в `_docs/development/release/evidence/`. Актуальные статусы и ограничения сверяй с [`post-rc-decisions.md`](_docs/development/release/post-rc-decisions.md) (матрица фактического статуса) и [`decisions.md`](_docs/v0.7/decisions.md). Исходный PRD v0.7 и исторические планы не доказывают текущую возможность.

## Маршруты по задачам

| Задача / область | Сначала прочитать | Локальные правила и skill |
|---|---|---|
| Постановка задачи, декомпозиция, handoff | [`workflow.md`](_docs/development/workflow.md), [`task-template.md`](_docs/development/task-template.md) | [`task-contract`](.agents/skills/task-contract/SKILL.md) |
| Backend Node, trust, accounts, storage, monitoring, updater | [`backend/README.md`](backend/README.md), карточка модуля в [`_docs/modules/`](_docs/modules/), при необходимости [`post-rc-decisions.md`](_docs/development/release/post-rc-decisions.md) | [`backend/AGENTS.md`](backend/AGENTS.md), [`backend-change`](.agents/skills/backend-change/SKILL.md) |
| API, OpenAPI, Protobuf, grants/session contracts | [`client-contract-freeze.md`](_docs/development/client-contract-freeze.md), последнее уведомление `e06-contract-v*-notice.md`, [`M10-transport.md`](_docs/modules/M10-transport.md) | [`backend/AGENTS.md`](backend/AGENTS.md), [`contract-change`](.agents/skills/contract-change/SKILL.md) |
| Linux runtime, адаптеры, каскады, VM/PoC | [`M07-runtime.md`](_docs/modules/M07-runtime.md), [`M08-cascade.md`](_docs/modules/M08-cascade.md), [`M10-transport.md`](_docs/modules/M10-transport.md), [`M12-probe-M13-collector.md`](_docs/modules/M12-probe-M13-collector.md), [`scripts/lab/README.md`](backend/scripts/lab/README.md) | [`backend/AGENTS.md`](backend/AGENTS.md), [`backend-change`](.agents/skills/backend-change/SKILL.md), [`vless-disabled.md`](_docs/development/release/vless-disabled.md) |
| Клиенты: SDK, Admin, Web ЛК, TMA, UI | [`apps/README.md`](apps/README.md), README конкретного приложения/пакета, [`client-contract-freeze.md`](_docs/development/client-contract-freeze.md), [`client-design.md`](_docs/development/client-design.md) | [`apps/AGENTS.md`](apps/AGENTS.md) или [`packages/AGENTS.md`](packages/AGENTS.md), [`client-change`](.agents/skills/client-change/SKILL.md) |
| Дизайн-система `@avari/ui` | [`design-system/README.md`](design-system/README.md), [`MASTER.md`](design-system/MASTER.md), [`handoff/README.md`](design-system/handoff/README.md) | [`design-system/AGENTS.md`](design-system/AGENTS.md), [`client-change`](.agents/skills/client-change/SKILL.md) |
| E2E, Playwright, fixtures, реальный/многоузловой регресс | [`web-key-regression.md`](_docs/development/testing/web-key-regression.md), README приложений | [`tests/e2e/AGENTS.md`](tests/e2e/AGENTS.md), [`regression-e2e`](.agents/skills/regression-e2e/SKILL.md) |
| Подготовка релиза, тег `v*`, workflow `Release` | [`release-checklist.md`](_docs/development/release/release-checklist.md), [`compat.json`](backend/packaging/release/compat.json), [`e08-deployment-runbook.md`](_docs/development/release/e08-deployment-runbook.md) | [`release-prep`](.agents/skills/release-prep/SKILL.md) |
| Развёртывание, upgrade/rollback, backup, обслуживание, canary | [`e08-deployment-runbook.md`](_docs/development/release/e08-deployment-runbook.md), [`maintenance-window.md`](_docs/development/release/maintenance-window.md), [`release-operations.md`](_docs/development/release/release-operations.md), [`post-rc-decisions.md`](_docs/development/release/post-rc-decisions.md) | [`server-ops`](.agents/skills/server-ops/SKILL.md) |
| Документы, решения, статусы, свидетельства | [`_docs/README.md`](_docs/README.md), [`decisions.md`](_docs/v0.7/decisions.md), [`post-rc-decisions.md`](_docs/development/release/post-rc-decisions.md) | [`_docs/AGENTS.md`](_docs/AGENTS.md), [`docs-evidence`](.agents/skills/docs-evidence/SKILL.md) |

## Общие правила

- Соблюдай границы записи из задачи. Смежные контракты и другие репозитории меняй только в рамках явно поставленной задачи; контрактные изменения сначала согласуй и проверь на совместимость.
- Не меняй принятые решения (OQ/ADR), trust boundary, grant policy и scope релиза молча. Если задача зависит от открытого решения, зафиксируй зависимость и продолжи независимую часть.
- Для локальных проверок используй синтетические данные и изолированные окружения. Исключай реальные профили, credentials, токены, приватные ключи, адреса серверов и инфраструктурные данные из коммитов, логов и артефактов. Секреты не передавай в argv и не печатай.
- Не редактируй generated-файлы (`backend/gen/`, `dist/`, etc.) вручную: перегенерируй из версионируемых схем закреплённым tooling. Не ослабляй тесты и assertions ради зелёного прогона.
- Для доменных инвариантов, регрессий, идемпотентности, переходов состояний и проверок полномочий используй Red → Green → Refactor. Для runtime/Gate разделяй FakeGate/unit и реальную Linux VM приёмку; зелёный FakeGate не доказывает готовность datapath.
- Проверяй затронутую область узкими командами, затем расширяй при риске. В отчёте укажи выполненные команды, их фактический результат, пропущенные проверки с причинами и оставшиеся блокеры; не заявляй о непроведённых проверках.
- Перед релизом, тегом `v*` или запуском workflow `Release` обязательно сверься с [`release-checklist.md`](_docs/development/release/release-checklist.md): проверь `compat.json`, запусти preflight и обязательный регресс, напомни владельцу оставшиеся ручные шаги. Публикацию, tag/push, деплой и изменение инфраструктуры выполняй только по явному запросу.
