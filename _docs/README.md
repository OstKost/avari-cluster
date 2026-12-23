# Документация Avari Cluster

Агент начинает с Task Contract задачи и читает документы по своему модулю. Идентификаторы FR, OQ, ADR, M и POC сохранены из v0.7.

- [Направление новой архитектуры](development/architecture-direction.md) — решение пользователя о самостоятельном проектировании и влияние на v0.7.
- [Предложение по AI PDLC](development/workflow.md) — SDD, тестирование, роли, задачи, ветки и релизы.
- [Client contract freeze (E06-S05/S02/S04)](development/client-contract-freeze.md) — зафиксированная версия контрактов, ожидаемые маршруты и вопросы потоку A.
- [POC-010 отчёт по Web/TMA](development/poc-010-report.md) — сценарии переключения API Node, OperationID, ошибки, блокеры.
- [Пакет клиентских свидетельств E08-S07/S08](development/release/client-release-evidence.md) — сборки, окружение, E2E на `contracts/e06-v5` (14/14 1 узел + 5/5 2 узла, block/unblock, grant-проверки, Collector proxy, passkey, CORS без proxy), доступность и блокеры.
- [Уведомление о контракте v5](development/release/e06-contract-v5-notice.md) — что исправлено потоком A и что осталось вне первого релиза.
- [Уведомление о контракте v7 (биллинг)](development/release/e06-contract-v7-notice.md) — биллинг/оплата первого релиза поверх v6: endpoints, grants, идемпотентность, baseline grants.
- [Billing ownership ADR](development/release/billing-ownership-adr.md) — Node-локальный журнал, schema 10, деньги в копейках, границы репликации/смены API Node.
- [Billing evidence](development/release/billing-release-evidence.md) — проверки backend/SDK/UI/fixtures/реальный E2E биллинга.
- [Уведомление о контракте v8 (Admin)](development/release/e06-contract-v8-notice.md) — membership, trust checkpoint, grants, узлы, каскады, лимиты поверх v7.
- [Admin evidence](development/release/evidence/admin-mutations-v8.md) — проверки admin-мутаций v8 и authority handoff.
- [Чеклист релиза и pull-обновления](development/release/release-checklist.md) — автоматические проверки CI, действия владельца перед релизом и на серверах, обязанности агента при подготовке тега.
- [Послерелизные решения](development/release/post-rc-decisions.md) — один Control Node, Mithlond без standby, Direct-only закрытые Exit, бэкапы, делегированный registration key, check-only updater и статусы документации.
- [VLESS + REALITY временно отключён](development/release/vless-disabled.md) — решение владельца 23.12.2026, затронутые слои, эксплуатационные ограничения и проверки.
- [Квалификация Ubuntu 24.04/26](development/release/ubuntu-qualification.md) — чек-лист, критерии PASS/FAIL и обновление `compat.json` до заявления поддержки.
- [Окно обслуживания 03:00–06:00 МСК](development/release/maintenance-window.md) — расписание backup/restore-kit/обновлений, критерии остановки и возврат узла в работу.
- [Запрос контракта v3 потоку A](development/release/e06-contract-v3-request.md) — exact method/path/body/status/permissions по backend-пробелам и найденным дефектам.
- [Manual QA TMA на реальных Telegram-клиентах](development/release/tma-real-telegram-qa.md) — воспроизводимый чеклист и фикстуры (внешний QA-блокер).
- [Шаблон Task Contract](development/task-template.md) — контекст на одну задачу и форма передачи результата.
- [План первого публичного релиза](development/implementation-plan.md) — обязательный состав, вехи, зависимости и критерии приёмки.
- [Backlog полноценного релиза](development/release/README.md) — Epic, User Story по FAST и SPIDR, критерии выпуска и правила SMART/TOTE.
- [Backlog Server Gate](../../avari-server-gate/docs/cluster-release/README.md) — задачи, требующие изменений в соседнем репозитории.
- [Предлагаемый стартовый backlog](development/bootstrap-backlog.md) — последовательность подготовки и первый сценарий.
- [Дизайн Client](development/client-design.md) — строгий fantasy tech на основе Avari Keys.
- [Client Connection ADR (ADR-037, утверждён)](development/client-connection-adr.md) — bootstrap Web/TMA, доверенный registry, выбор API Node, вход первого релиза и POC-010; Desktop Admin и Mobile Client вынесены за первый публичный релиз.
- [Module cards](modules/) — инварианты, границы и проверки ключевых модулей (M01/M03/M04/M07/M08/M10/M12–M13).
- [Пакет свидетельств RC](development/release/evidence.md) и [отчёты PoC](development/release/poc-reports.md).
- [Исправления после эксплуатационной выкладки rc.1](development/release/evidence/rc1-post-deploy-fixes-2026-12-23.md) — P0/P1 фиксы, тесты, ограничения и отклонение Ubuntu 24.04.
- [Патч-релиз 0.1.0-rc.2](development/release/evidence/rc2-patch-release-2026-12-23.md) — состав патча, compat-пары, проверки и synthetic upgrade/rollback.
- [Патч-релиз 0.1.0-rc.3](development/release/evidence/rc3-patch-release-2026-12-23.md) — исправление updater allowlist для `avari-bot`, admin-команды бота/approve-заявки, TMA-роли и slider UX.
- [Патч-релиз 0.1.0-rc.4](development/release/evidence/rc4-patch-release-2026-12-23.md) — исправление `maintenance resume-node` на Exit-узлах без локальных профилей.
- [Стабильный релиз 1.1.0](development/release/evidence/1.1.0-release-2026-12-23.md) — VLESS отключён, Telegram Web login, AWG Direct/списки Double Hop, окно обслуживания и synthetic upgrade/rollback.
- [Открытый SSH на всех узлах](development/release/evidence/ssh-access-open-2026-12-23.md) — причина блокировки порта 22 allowlist-правилом, решение владельца и шаги применения.
- [Ubuntu 26.04 на Entmoot: квалификация 2026-12-23](development/release/evidence/ubuntu-entmoot-2026-12-23.md) — фактическая проверка хоста и синтетического Direct-only стенда 1.1.0: результаты по чек-листу, upgrade/rollback, reboot, короткий soak, ограничения и 24h soak PENDING.
- [Дизайн-система v0.1](avari-v2-design-system-v0.1.md) — подробные сценарии, сетка, компоненты и приёмка. В §4 описана отдельная светлая палитра для обсуждения.

## Базовая спецификация v0.7

Разделы извлечены из [снимка PRD v0.7](avari-v2-prd-architecture-v0.7.md), который сохранён как историческая ссылка. Номера § относятся к снимку и совпадают с заголовками в тематических файлах. Текущие уточнения вносите в тематический документ и реестр решений, когда меняется статус решения.

OQ-01–07 утверждены. OQ-10A и OQ-11B [утверждены](development/runtime-options.md). OQ-09 утверждён по всем пяти пунктам. OQ-08 закрыт вариантом B и [ADR-037](development/client-connection-adr.md). OQ-12 закрыт вариантом A1 и [ADR-036](development/data-plane-adr.md). OQ-13 и OQ-14 утверждены; состав клиентов первого публичного релиза уточнён 21.12.2026: Web Admin (основной полный админ-контур), Web ЛК и TMA User; Desktop Admin и Mobile Client вынесены за первый релиз (пост-релиз/бэклог). Статусы ADR и PoC указаны в их реестрах. Документы в `development/` содержат предложения по организации работ.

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
