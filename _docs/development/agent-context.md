# Контекст агентов и прогрессивное чтение

[Карта документации](../README.md) · [AI PDLC](workflow.md) · [AGENTS.md](../../AGENTS.md)

Правила агентов устроены как слои: агент загружает только то, что нужно для конкретной задачи, и расширяет контекст по мере появления вопросов.

## Слои контекста

| Слой | Где | Когда читать |
|---|---|---|
| 1. Общие правила и маршрутизатор | [`AGENTS.md`](../../AGENTS.md) | Всегда в начале сессии |
| 2. Правила рабочей области | `backend/AGENTS.md`, `apps/AGENTS.md`, `packages/AGENTS.md`, `design-system/AGENTS.md`, `tests/e2e/AGENTS.md`, `_docs/AGENTS.md` | При работе в соответствующем каталоге или по ссылке из маршрута |
| 3. Skills повторяемых процедур | [`.agents/skills/<id>/SKILL.md`](../../.agents/skills/) | Когда задача совпадает с описанием skill или её назвал пользователь |
| 4. Task Contract / issue | [`task-template.md`](task-template.md), GitHub Issue | Для конкретной задачи: результат, границы записи, AC, проверки |
| 5. Тематические документы | `_docs/development/`, `_docs/modules/`, `_docs/v0.7/` | Только по теме задачи: модуль, контракт, ADR, runbook |
| 6. Код, тесты, CI и свидетельства | `backend/`, `apps/`, `packages/`, `tests/`, `_docs/development/release/evidence/` | Для реализации и проверки; это источник истины о фактическом поведении |

## Как наращивать контекст

1. Начни с `git status --short`, текущей задачи и строки маршрута в корневом [`AGENTS.md`](../../AGENTS.md).
2. Прочитай только входы этой строки и нужный локальный `AGENTS.md`. Не открывай весь PRD, все module cards и все свидетельства заранее.
3. Переходи к следующему слою при появлении конкретного вопроса:
   - меняется контракт → `backend/api/openapi.yaml`, последнее `e06-contract-v*-notice.md`, `client-contract-freeze.md`, проверки совместимости;
   - меняется модуль → его card в `_docs/modules/`;
   - меняется runtime/Gate → `M07`, `M10`, `scripts/lab/README.md`, VM-свидетельства;
   - меняется клиент → README приложения, SDK/design handoff, `web-key-regression.md`;
   - готовится релиз или операция на узле → `release-checklist.md`, `e08-deployment-runbook.md`, `maintenance-window.md`, `post-rc-decisions.md`.
4. Статусы возможностей и ограничения сверяй с [`post-rc-decisions.md`](release/post-rc-decisions.md) (матрица фактического статуса) и [`decisions.md`](../v0.7/decisions.md). Если документ расходится с кодом/тестом/свежим свидетельством, код и свидетельство важнее; зафиксируй расхождение в задаче или документе.
5. Не загружай исторические планы и старые evidence как доказательство текущей поддержки: они помечены датой/контекстом. Исходный PRD v0.7 сохранён как снимок требований, а не как актуальный статус.

## Маршруты

| Задача | Skill | Основные документы |
|---|---|---|
| Планирование, Task Contract, handoff | [`task-contract`](../../.agents/skills/task-contract/SKILL.md) | `_docs/development/workflow.md`, `task-template.md` |
| Go backend, Node, runtime, monitoring | [`backend-change`](../../.agents/skills/backend-change/SKILL.md) | `backend/README.md`, `_docs/modules/` |
| OpenAPI/Proto/контракты и grants | [`contract-change`](../../.agents/skills/contract-change/SKILL.md) | `backend/api/`, `client-contract-freeze.md`, contract notices |
| Клиенты, SDK, UI, дизайн-система | [`client-change`](../../.agents/skills/client-change/SKILL.md) | `apps/README.md`, README приложений, `design-system/handoff/README.md` |
| E2E, Playwright, регресс | [`regression-e2e`](../../.agents/skills/regression-e2e/SKILL.md) | `_docs/development/testing/web-key-regression.md` |
| Подготовка релиза | [`release-prep`](../../.agents/skills/release-prep/SKILL.md) | `release-checklist.md`, `compat.json`, `e08-deployment-runbook.md` |
| Эксплуатация узлов и обновления | [`server-ops`](../../.agents/skills/server-ops/SKILL.md) | `e08-deployment-runbook.md`, `maintenance-window.md`, `release-operations.md` |
| Документы, решения, evidence | [`docs-evidence`](../../.agents/skills/docs-evidence/SKILL.md) | `_docs/README.md`, `decisions.md`, `post-rc-decisions.md` |

## Текущая картина проекта

Снимок на 2026-12-23; перед решениями сверяй актуальный статус по ссылкам выше.

- Стабильный релиз `1.1.0`; release-скрипты, updater и `compat.json` — в `backend/`; CI — `.github/workflows/backend.yml` и `release.yml`.
- Backend — один Go-модуль (`backend/go.mod`), отдельные процессы `avari-node`, `avari-runtime`, Probe/Collector, auth/bot/backup/membership/updater.
- Клиенты первого публичного релиза: Admin, Web ЛК, TMA User и общий SDK. Desktop Admin и Mobile Client вынесены за первый релиз.
- VLESS + REALITY временно отключён на всех поверхностях ([`vless-disabled.md`](release/vless-disabled.md)); активные протоколы — AWG, Hysteria 2, Mieru (Direct и Double Hop).
- Один Control Node — Rivendell; Mithlond не standby; импорт пользователей Avari Keys отменён; Ubuntu 24.04/26 не заявлена до PASS ([`post-rc-decisions.md`](release/post-rc-decisions.md)).
- Окно обслуживания — 03:00–06:00 МСК; updater в режиме check-only, применение вручную после canary/backup ([`maintenance-window.md`](release/maintenance-window.md)).
- Проверки клиентов: `npm run verify`, `npm run e2e:fixtures`, `npm run e2e:web`, `npm run e2e:real:*`, `npm run regression:release`, `npm run regression:full`; backend-проверки — в `backend/AGENTS.md` и `backend/README.md`.

## Как поддерживать правила

- Корневой `AGENTS.md` содержит только общие правила и маршруты; не дублируй в нём команды и детали модулей.
- Локальные `AGENTS.md` добавляют только специфичные для каталога границы, команды и ссылки; не копируй корневые правила.
- Skill создавай для повторяемой многошаговой процедуры, а не для разовой справки. Держи `SKILL.md` коротким, подробности выноси в существующие тематические документы или в `references/` рядом со skill (ссылки на один уровень вниз).
- Меняешь команду, границу или маршрут — обнови соответствующий локальный `AGENTS.md`/skill и убедись, что ссылки в `_docs/README.md` и этом файле остаются валидными.
- Новое решение/ограничение фиксируй в тематическом документе и реестре решений/матрице статуса, а фактический результат проверки — в evidence по [`_docs/AGENTS.md`](../AGENTS.md).
