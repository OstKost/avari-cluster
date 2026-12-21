# Этапы реализации и миграция

[Карта документации](../README.md) · [Исходный PRD v0.7](../avari-v2-prd-architecture-v0.7.md) · §19

## 19. План реализации и выпусков

### 19.1 Очередность (предложение)

| Этап | Результат | Критерий перехода |
|---|---|---|
| 0 — Architecture Freeze | Утвердить границы репозиториев, M01–M18, Security/Replication/Runtime ADR, contract baseline | Модель authority глобальных сущностей, grant lifecycle, idempotency, trust freshness и managed ownership определены; PoC plans согласованы |
| 1 — Dev Foundation | Новый repo skeleton, OpenAPI + Proto, fake runtime, shared typed client, basic CI | 2–3 тестовых Node запускаются локально без root; fake profile commands работают сквозным сценарием |
| 2 — Gate Readiness | Direct profile lifecycle на реальных протоколах, managed mode, capability/revoke/observe/export; hardening P0 | POC-011 / реальные VM integration tests; независимые профили, проверенный отзыв, безопасный recovery; нельзя выпускать protocol как supported без приемки |
| 3 — Direct Cluster Alpha | Single Owner + replicated metadata, pending, conflict, trust, Owner export | POC-007/008/009, затем API + Web dashboard; тест изоляции и восстановления |
| 4 — Cascade Beta | AWG double hop, per-user split, sticky local failover; Hy2/Mieru только после успешных PoC | POC-001/004/005 обязателен для AWG; POC-002/003 по отдельности для своих протоколов; Collector down не ломает работу |
| 5 — UX / Monitoring | В первом публичном релизе — Web Admin (основной полный админ-контур), Web ЛК и TMA User; Desktop Admin и Mobile Client вынесены за первый релиз (пост-релиз/бэклог); probes, monitoring history | POC-006/010 для Web/TMA; смена API не меняет Owner/VPN профиль; восстановление TMA стартового URL по ADR-037; Desktop/FR-12 — после релиза |
| 6 — Migration / Release | Пилотный импорт пользователей Avari Keys и выдача новых профилей, runbooks, rollback и backups | E08-S09, согласованные SLO и приёмка всех режимов и клиентов на контрольном кластере |

Этапы 1–2 и заготовки SDK/Monitoring могут идти параллельно при стабильных контрактах. Этап 0 — подготовка контрактов и ADR, а не требование закрыть все открытые вопросы навсегда. Security/replication details обязаны быть приняты до real auth/replication. По OQ-14 обязательные протоколы и клиенты первого релиза (Web Admin/ЛК, TMA) проходят приёмку; Desktop Admin и Mobile Client вынесены за первый публичный релиз (уточнено 21.12.2026).

### 19.2 Сценарий первого Vertical Slice

На двух Exit Node, один протокол (AWG для первого релизного среза E04/B1), сначала FakeGate, затем реальный Gate:

1. Admin подписывает команду создания профиля для Owner B; обращается к API A.
2. A подтверждает локальный прием; B недоступен → Pending.
3. B возвращается, проверяет grant и expected version, применяет Desired State через Gate.
4. Другие Node сходятся на Owner result; только B позволяет получить конфигурацию после независимой авторизации.
5. Повтор того же OperationID через A или B не создает второй профиль.
6. Owner B вновь теряет связность; запрос revoke Pending, старый credential не считается отозванным. После доставки и runtime verification состояние становится Revoked.
7. Проверка дважды: на FakeGate для быстрых тестов и реальном VPN в disposable VM для доказательства Datapath.

### 19.3 Переход с Avari Keys

- По OQ-13 импортировать подтверждённые записи пользователей с сопоставлением legacy ID. Профили создаются заново через обычный процесс выдачи на Owner.
- Выполнить dry-run, разобрать конфликты, проверить повторяемость и привязку учётной записи. Права и credentials выдаются по правилам нового кластера.
- Сохранить резервную копию целевых данных, проверить откат импортированной партии и процедуру поддержки пользователей. Принимать по E08-S09 на синтетической выгрузке.
- POC-012, ADR-030 и E08-S05/06 сохраняют исторические идентификаторы проверки переноса профилей.

[План первого публичного релиза](../development/implementation-plan.md) · [Эксплуатация и выпуск](../development/release/release-operations.md)
