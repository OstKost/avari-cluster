# Документация Avari Cluster

Агент начинает с Task Contract задачи и читает документы по своему модулю. Идентификаторы FR, OQ, ADR, M и POC сохранены из v0.7.

- [Направление новой архитектуры](development/architecture-direction.md) — решение пользователя о самостоятельном проектировании и влияние на v0.7.
- [Предложение по AI PDLC](development/workflow.md) — SDD, тестирование, роли, задачи, ветки и релизы.
- [Шаблон Task Contract](development/task-template.md) — контекст на одну задачу и форма передачи результата.
- [План первого публичного релиза](development/implementation-plan.md) — обязательный состав, вехи, зависимости и критерии приёмки.
- [Backlog полноценного релиза](development/release/README.md) — Epic, User Story по FAST и SPIDR, критерии выпуска и правила SMART/TOTE.
- [Backlog Server Gate](../../avari-server-gate/docs/cluster-release/README.md) — задачи, требующие изменений в соседнем репозитории.
- [Предлагаемый стартовый backlog](development/bootstrap-backlog.md) — последовательность подготовки и первый сценарий.
- [Дизайн Client](development/client-design.md) — строгий fantasy tech на основе Avari Keys.
- [Client Connection ADR (ADR-037, утверждён)](development/client-connection-adr.md) — bootstrap Web/TMA, доверенный registry, выбор API Node, вход первого релиза и POC-010; Desktop Admin и Mobile Client вынесены за первый публичный релиз.
- [POC-010: Web/TMA](development/poc-010.md) — матрица сценариев, синтетические fixtures и шаблон свидетельств; [Security ADR](development/security-adr.md) — сессия, passkey, формат команд и TMA initData/fallback.
- [Дизайн-система v0.1](avari-v2-design-system-v0.1.md) — подробные сценарии, сетка, компоненты и приёмка. В §4 описана отдельная светлая палитра для обсуждения.

## Расширение PRD v0.8

[PRD v0.8](v0.8/prd.md) — аддитивное расширение: биллинг, самообслуживание профилей и AI-поддержка. [Снимок v0.7](avari-v2-prd-architecture-v0.7.md) остаётся неизменным, тематические файлы `v0.7/` — каноническими рабочими файлами с прежними § и ID. Новые сущности продолжают нумерацию FR, OQ, ADR, M и POC. Состав первого публичного релиза E01–E08 и существующие контракты не меняются автоматически.

| Документ | Содержание |
|---|---|
| [PRD v0.8](v0.8/prd.md) | Дельта продукта, роли, FR-18–25, NFR, модули M19–M23, критерии приёмки и последовательность |
| [Usage Accounting и Billing](v0.8/usage-billing.md) | Расходы серверов, бюджет с резервом 50%, распределение, прогноз, финансовый журнал, отрицательный баланс |
| [Self Service](v0.8/self-service.md) | Персональные лимиты, автоматическое создание в пределах лимита, заявки сверх лимита, распределённое резервирование |
| [Support и AI Assistant](v0.8/assistant.md) | Telegram/Web Chat, база знаний, обращения, внутренний MCP, LLMProvider, границы данных и безопасности |
| [Контракты M19–M21](v0.8/m19-m21-contracts.md) | Точные REST/gRPC endpoints, схемы хранения и правила идемпотентности |
| [Task Contracts v0.8](development/release/v08-tasks.md) | Задачи реализации M19 Usage Accounting, M20 Billing, M21 Self Service |

Статусы v0.8: продуктовые правила утверждены; OQ-15–19 закрыты и ADR-031–035 утверждены 2026-12-21 в [реестре решений](v0.7/decisions.md#21-решения-и-вопросы-prd-v08).

## Базовая спецификация v0.7

Разделы извлечены из [снимка PRD v0.7](avari-v2-prd-architecture-v0.7.md), который сохранён как историческая ссылка. Номера § относятся к снимку и совпадают с заголовками в тематических файлах. Текущие уточнения вносите в тематический документ и реестр решений, когда меняется статус решения.

OQ-01–07 утверждены. OQ-10A и OQ-11B [утверждены](development/runtime-options.md). OQ-09 утверждён по всем пяти пунктам. OQ-08 закрыт вариантом B и [ADR-037](development/client-connection-adr.md). OQ-12 закрыт вариантом A1 и [ADR-036](development/data-plane-adr.md). OQ-13 и OQ-14 утверждены; OQ-15–19 закрыты [ADR-031–035](v0.7/decisions.md#21-решения-и-вопросы-prd-v08) 21.12.2026. Состав клиентов первого публичного релиза уточнён 21.12.2026: Web Admin (основной полный админ-контур), Web ЛК и TMA User; Desktop Admin и Mobile Client вынесены за первый релиз (пост-релиз/бэклог). Статусы ADR и PoC указаны в их реестрах. Документы в `development/` содержат предложения по организации работ.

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

## Маршруты чтения

| Зона | Начать с | Открыть по задаче |
|---|---|---|
| Архитектура и интеграция | [Топология](v0.7/system-overview.md), [модули](v0.7/module-architecture.md) | [Решения](v0.7/decisions.md), [API](v0.7/api.md), [репозитории](v0.7/repository-layout.md) |
| Node | [Модули](v0.7/module-architecture.md), [репликация](v0.7/replication.md) | [API](v0.7/api.md), [security](v0.7/security.md) |
| Gate | [Data Plane](v0.7/data-plane.md), [аудит](v0.7/existing-assets.md) | [Runtime boundary и контракт §16.1–16.4](v0.7/module-architecture.md), [PoC](v0.7/poc.md) |
| Monitoring | [Monitoring](v0.7/monitoring.md), [API §6.3–6.4](v0.7/api.md) | [Топология](v0.7/system-overview.md), [OQ-09](v0.7/decisions.md) |
| Client | [Client](v0.7/clients.md), [дизайн](development/client-design.md) | [API §6.1](v0.7/api.md), [security](v0.7/security.md), [OQ-08](v0.7/decisions.md) |
| Релиз и миграция | [Roadmap](v0.7/roadmap.md), [PoC](v0.7/poc.md) | [Продукт](v0.7/product.md), [аудит](v0.7/existing-assets.md) |
