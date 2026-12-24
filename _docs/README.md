# Документация Avari Cluster

Агент начинает с Task Contract задачи и корневого [`AGENTS.md`](../AGENTS.md), затем читает только нужный маршрут. Слои контекста, правила обновления и таблица соответствия задачам → skills → документам описаны в [`agent-context.md`](development/agent-context.md). Идентификаторы FR, OQ, ADR, M и POC сохранены из v0.7.

Не загружай все документы сразу: выбери строку в маршрутах ниже, возьми минимальный вход и расширяй контекст по мере появления конкретных вопросов.

## Маршруты чтения

| Зона / задача | Начать с | Открыть по задаче |
|---|---|---|
| Правила агентов и процесс | [`AGENTS.md`](../AGENTS.md), [`agent-context.md`](development/agent-context.md), [`workflow.md`](development/workflow.md) | [`task-template.md`](development/task-template.md), [module cards](modules/) |
| Архитектура и интеграция | [Топология](v0.7/system-overview.md), [модули](v0.7/module-architecture.md), [`architecture-direction.md`](development/architecture-direction.md) | [решения](v0.7/decisions.md), [API](v0.7/api.md), [`security-adr.md`](development/security-adr.md), [`replication-adr.md`](development/replication-adr.md) |
| Node | [Модули](v0.7/module-architecture.md), [`M01-trust.md`](modules/M01-trust.md), [`M04-profiles.md`](modules/M04-profiles.md), [`backend/README.md`](../backend/README.md) | [`replication.md`](v0.7/replication.md), [API](v0.7/api.md), [security](v0.7/security.md), [`client-contract-freeze.md`](development/client-contract-freeze.md) |
| Runtime, каскады и VM | [`M07-runtime.md`](modules/M07-runtime.md), [`M08-cascade.md`](modules/M08-cascade.md), [`M10-transport.md`](modules/M10-transport.md), [`scripts/lab/README.md`](../backend/scripts/lab/README.md) | [Data Plane](v0.7/data-plane.md), [`data-plane-adr.md`](development/data-plane-adr.md), [`runtime-options.md`](development/runtime-options.md), [PoC](v0.7/poc.md), [`vless-disabled.md`](development/release/vless-disabled.md) |
| Monitoring | [`M12-probe-M13-collector.md`](modules/M12-probe-M13-collector.md), [Monitoring](v0.7/monitoring.md) | [API §6.3–6.4](v0.7/api.md), [OQ-09](v0.7/decisions.md), [`oq-09-options.md`](development/oq-09-options.md) |
| Client, SDK, UI | [`apps/README.md`](../apps/README.md), [`client-connection-adr.md`](development/client-connection-adr.md), [`client-contract-freeze.md`](development/client-contract-freeze.md) | [`client-design.md`](development/client-design.md), [`web-key-regression.md`](development/testing/web-key-regression.md), [Client](v0.7/clients.md), [`poc-010-report.md`](development/poc-010-report.md) |
| Дизайн-система | [`design-system/README.md`](../design-system/README.md), [`MASTER.md`](../design-system/MASTER.md), [`handoff/README.md`](../design-system/handoff/README.md) | [`avari-v2-design-system-v0.1.md`](avari-v2-design-system-v0.1.md), [макеты и прототипы](../design-system/) |
| Релиз, эксплуатация и обслуживание | [`release-checklist.md`](development/release/release-checklist.md), [`e08-deployment-runbook.md`](development/release/e08-deployment-runbook.md), [`post-rc-decisions.md`](development/release/post-rc-decisions.md) | [`maintenance-window.md`](development/release/maintenance-window.md), [`release-operations.md`](development/release/release-operations.md), [`ubuntu-qualification.md`](development/release/ubuntu-qualification.md), [`compat.json`](../backend/packaging/release/compat.json) |
| Решения, статусы и свидетельства | [`decisions.md`](v0.7/decisions.md), [`post-rc-decisions.md`](development/release/post-rc-decisions.md), [`evidence.md`](development/release/evidence.md) | [`evidence/`](development/release/evidence/), [`workflow.md`](development/workflow.md), [`task-template.md`](development/task-template.md) |

## Карта документов

### Правила агентов, процесс и планирование

- [Контекст агентов и прогрессивное чтение](development/agent-context.md) — слои контекста, маршруты, актуальная картина и правила сопровождения.
- [AI PDLC](development/workflow.md) — SDD, тестирование, роли, задачи, ветки и релизы.
- [Шаблон Task Contract](development/task-template.md) — контекст на одну задачу и форма передачи результата.
- [План первого публичного релиза](development/implementation-plan.md) — обязательный состав, вехи, зависимости и критерии приёмки.
- [Backlog полноценного релиза](development/release/README.md) — Epic, User Story по FAST и SPIDR, критерии выпуска и правила SMART/TOTE; [задачи E01](development/release/e01-tasks.md), [задачи E02–E08](development/release/implementation-tasks.md), [декомпозиция](development/release/task-decomposition.md).
- [Предлагаемый стартовый backlog](development/bootstrap-backlog.md) — последовательность подготовки и первый сценарий.
- [Backlog Server Gate](../../avari-server-gate/docs/cluster-release/README.md) — задачи, требующие изменений в соседнем репозитории.

### Актуальные решения, эксплуатация и релиз

- [Послерелизные решения](development/release/post-rc-decisions.md) — один Control Node, Mithlond без standby, Direct-only закрытые Exit, бэкапы, authority key без delegated registration key, check-only updater и матрица фактического статуса.
- [VLESS + REALITY временно отключён](development/release/vless-disabled.md) — решение владельца 23.12.2026, затронутые слои, эксплуатационные ограничения и проверки.
- [Чеклист релиза и pull-обновления](development/release/release-checklist.md) — автоматические проверки CI, действия владельца перед релизом и на серверах, обязанности агента при подготовке тега.
- [Окно обслуживания 03:00–06:00 МСК](development/release/maintenance-window.md) — расписание backup/restore-kit/обновлений, критерии остановки и возврат узла в работу.
- [E08-S01/S04: развёртывание, диагностика и обновление](development/release/e08-deployment-runbook.md) — версионированный пакет, clean VM, upgrade/rollback, pull-updater, роли узлов.
- [Эксплуатация, миграция и выпуск](development/release/release-operations.md) — история решений и эксплуатационный контур (статусы сверяй с `post-rc-decisions.md`).
- [Квалификация Ubuntu 24.04/26](development/release/ubuntu-qualification.md) — разрешённые Ubuntu-серверы, чек-лист фактических проверок, ограничения и evidence.
- [Manual QA TMA на реальных Telegram-клиентах](development/release/tma-real-telegram-qa.md) — воспроизводимый чеклист и фикстуры (release-time QA).
- [Пакет клиентских свидетельств E08-S07/S08](development/release/client-release-evidence.md) — сборки, окружение, E2E на `contracts/e06-v5/v8`, доступность и блокеры.
- [Billing ownership ADR](development/release/billing-ownership-adr.md) — Node-локальный журнал, schema 10, деньги в копейках, границы репликации/смены API Node.
- [Billing evidence](development/release/billing-release-evidence.md) — проверки backend/SDK/UI/fixtures/реальный E2E биллинга.
- [Admin evidence](development/release/evidence/admin-mutations-v8.md) — проверки admin-мутаций v8 и authority handoff.

### Архитектура, ADR и контракты

- [Направление новой архитектуры](development/architecture-direction.md) — решение пользователя о самостоятельном проектировании и влияние на v0.7.
- [Client Connection ADR (ADR-037)](development/client-connection-adr.md) — bootstrap Web/TMA, доверенный registry, выбор API Node, вход первого релиза и POC-010; Desktop Admin и Mobile Client вынесены за первый публичный релиз.
- [MCP agent access ADR (ADR-038)](development/mcp-agent-adr.md) — отдельный post-RC релиз 1.3.0: встроенный feature-flagged `/mcp/v1` (Streamable HTTP/JSON-RPC 2.0), scoped bearer-токены в `auth.db`, read-only инструменты v1, подтверждения в Telegram-боте и экспорт только файлом/QR; [план релиза](development/release/mcp-agent-release-plan.md), [карточка M14](modules/M14-mcp-agent-access.md).
- [Data Plane ADR (ADR-036)](development/data-plane-adr.md) — Direct/Double Hop, split routing, sticky failover и fail closed.
- [Security ADR](development/security-adr.md) — trust boundary, grants/session, Hybrid Policy, TTL и rate limits.
- [Replication ADR](development/replication-adr.md) — Owner-based event log, anti-entropy и восстановление.
- [Решения по runtime (OQ-10A/OQ-11B)](development/runtime-options.md) — два процесса в monorepo, локальный Vault и журнал мутаций.
- [Варианты OQ-09](development/oq-09-options.md) — эксплуатация, мониторинг и восстановление.
- [Client contract freeze](development/client-contract-freeze.md) — зафиксированная версия контрактов, ожидаемые маршруты и вопросы потоку A; [ревизия контракта](development/release/e06-contract-freeze.md).
- Уведомления о контрактах: [v4](development/release/e06-contract-v4-notice.md), [v5](development/release/e06-contract-v5-notice.md), [v6](development/release/e06-contract-v6-notice.md), [v7 (биллинг)](development/release/e06-contract-v7-notice.md), [v8 (Admin)](development/release/e06-contract-v8-notice.md), [v9 (Telegram-привязка, без тега)](development/release/e06-contract-v9-notice.md), [v10 (права по роли, без тега)](development/release/e06-contract-v10-notice.md), [v11 (имя профиля, без тега)](development/release/e06-contract-v11-notice.md), [v12 (deep-link привязка Telegram и Admin TMA, без тега)](development/release/e06-contract-v12-notice.md), [v13 (сброс пароля и политика пароля, без тега)](development/release/e06-contract-v13-notice.md), [v14 (MCP token management и `/mcp/v1`, без тега)](development/release/e06-contract-v14-notice.md), [v15 (все серверы кластера, без тега)](development/release/e06-contract-v15-notice.md), [v16 (вход через Telegram-бота, без тега)](development/release/e06-contract-v16-notice.md); [запрос v3](development/release/e06-contract-v3-request.md).
- [Admin-scope первого релиза](development/release/admin-scope-first-release.md) — история уточнения объёма admin-мутаций.
- [Дизайн Client](development/client-design.md) — строгий fantasy tech на основе Avari Keys; [дизайн-система v0.1](avari-v2-design-system-v0.1.md).
- [Module cards](modules/) — инварианты, границы и проверки ключевых модулей (M01/M03/M04/M07/M08/M10/M12–M13/M14); [M14 MCP agent access](modules/M14-mcp-agent-access.md).

### Клиенты, тестирование и свидетельства

- [Приложения и SDK](../apps/README.md), [Admin](../apps/admin/README.md), [Web ЛК](../apps/web-lk/README.md), [TMA](../apps/tma/README.md), [SDK](../packages/client-sdk/README.md), [дизайн-система](../design-system/README.md).
- [Web ЛК: сценарии и регресс ключей](development/testing/web-key-regression.md) — Playwright-набор, `test@avari.dev`, обязательный `regression:release` и полный цикл.
- [POC-010 отчёт по Web/TMA](development/poc-010-report.md), [план POC-010](development/poc-010.md) — сценарии переключения API Node, OperationID, ошибки, блокеры.
- [Пакет свидетельств RC](development/release/evidence.md), [go/no-go E08-S07](development/release/go-no-go-e08-s07.md), [отчёты PoC](development/release/poc-reports.md), [локальные отчёты](development/release/local-reports.md), [baseline report](development/release/baseline-report.md).
- [Свидетельства по релизам](development/release/evidence/): [rc.1 post-deploy fixes](development/release/evidence/rc1-post-deploy-fixes-2026-12-23.md), [rc.2](development/release/evidence/rc2-patch-release-2026-12-23.md), [rc.3](development/release/evidence/rc3-patch-release-2026-12-23.md), [rc.4](development/release/evidence/rc4-patch-release-2026-12-23.md), [1.1.0](development/release/evidence/1.1.0-release-2026-12-23.md), [1.2.0](development/release/evidence/1.2.0-release-2026-12-23.md), [1.2.1](development/release/evidence/1.2.1-release-2026-12-23.md), [1.3.0](development/release/evidence/1.3.0-release-2026-12-24.md), [2.4.0](development/release/evidence/2.4.0-release-2026-12-24.md), [2.5.0](development/release/evidence/2.5.0-release-2026-12-24.md), [сброс пароля и политика пароля](development/release/evidence/password-reset-2026-12-23.md), [QR-код конфигурации профиля](development/release/evidence/profile-qr-2026-12-23.md), [MCP W1–W5 (ADR-038)](development/release/evidence/mcp-agents-2026-12-24.md), [вход через Telegram-бота](development/release/evidence/telegram-bot-login-2026-12-24.md), [открытый SSH 22](development/release/evidence/ssh-access-open-2026-12-23.md), [Ubuntu 26.04 на Entmoot](development/release/evidence/ubuntu-entmoot-2026-12-23.md), [VM/PoC и логи](development/release/evidence/).

### Backlog и планы по областям

- [E03–E05: профили, runtime и каскад](development/release/connectivity.md), [E06–E07: клиенты и мониторинг](development/release/clients-and-monitoring.md), [E01: платформа](development/release/platform.md).
- [Измерения POC-006](development/release/poc-006-measurements.md) — отложенные post-RC 30-дневные измерения доступности.

## Базовая спецификация v0.7

Разделы извлечены из [снимка PRD v0.7](avari-v2-prd-architecture-v0.7.md), который сохранён как историческая ссылка. Номера § относятся к снимку и совпадают с заголовками в тематических файлах. Текущие уточнения вносите в тематический документ и реестр решений, когда меняется статус решения.

OQ-01–07 утверждены. OQ-10A и OQ-11B утверждены ([runtime-options](development/runtime-options.md)). OQ-09 утверждён по всем пяти пунктам. OQ-08 закрыт вариантом B и [ADR-037](development/client-connection-adr.md). OQ-12 закрыт вариантом A1 и [ADR-036](development/data-plane-adr.md). OQ-13 и OQ-14 утверждены; состав клиентов первого публичного релиза уточнён 21.12.2026: Admin (основной полный админ-контур), Web ЛК и TMA User; Desktop Admin и Mobile Client вынесены за первый релиз (пост-релиз/бэклог). Статусы ADR и PoC указаны в их реестрах. Документы в `development/` содержат предложения и актуальные уточнения по организации работ.

| Документ | Разделы v0.7 |
|---|---|
| [Продукт и требования](v0.7/product.md) | §1 |
| [Топология, компоненты и стек](v0.7/system-overview.md) | §2, §9 |
| [VPN Data Plane](v0.7/data-plane.md) | §3 |
| [Client, discovery и полномочия](v0.7/clients.md) | §4 |
| [Данные и репликация](v0.7/replication.md) | §5 |
| [API и межсервисные интерфейсы](v0.7/api.md) | §6 |
| [Monitoring Plane](v0.7/monitoring.md) | §7 |
| [Модель безопасности](v0.7/security.md) | §8 |
| [Реестр ADR и открытые вопросы](v0.7/decisions.md) | §10, §12, §13, §20 |
| [Реестр PoC](v0.7/poc.md) | §11 |
| [Справочные документы](v0.7/references.md) | §14 |
| [Аудит и переиспользование Gate и Keys](v0.7/existing-assets.md) | §15 |
| [Модули и границы runtime](v0.7/module-architecture.md) | §16 |
| [Репозитории и дерево кода](v0.7/repository-layout.md) | §17 |
| [Исходная модель работы агентов](v0.7/agent-model.md) | §18 |
| [Этапы реализации и миграция](v0.7/roadmap.md) | §19 |
