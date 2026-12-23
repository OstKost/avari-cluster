# Эксплуатация, миграция и выпуск

> **Актуальный статус на 2026-12-23.** Разделы ниже сохраняют историю решений.
> При расхождении приоритет имеют поздние обновления в этом файле, релизные
> свидетельства и [post-rc-decisions.md](post-rc-decisions.md): admin-мутации
> v8 входят в релиз, а целевые три каскада в одном runtime-процессе ещё не
> реализованы.

[Карта релиза](README.md) · [Roadmap и миграция](../../v0.7/roadmap.md) · [Реестр PoC](../../v0.7/poc.md)

## E08. Эксплуатация, миграция и выпуск

Новый оператор может развернуть кластер, обновить его и восстановить работу по runbook. Владелец релиза принимает транслируемый набор доказательств, включая контрольную выкладку. Вехи B3–B4.

| Story / SPIDR | Ценность | Приёмка и входы |
|---|---|---|
| E08-S01 · P | Оператор воспроизводимо разворачивает кластер | Версионированное развёртывание поднимает Node, Gate, Probe и Collector на чистых Linux VM по runbook. Есть smoke, проверка конфигурации и диагностика. Вход E01-S03, E04-S02, E07-S01 |
| E08-S02 · S · измерения post-RC | Владелец знает фактические границы доступности и может принять SLO | SLO и методика зафиксированы (доступность ≥99.5% за 30-дневное окно утверждена 21.12.2026). **Решение владельца 22.12.2026:** реальные 30-дневные измерения POC-006 вынесены за первый релиз (post-RC), не RC-блокер; измерения выполняются после релиза. Вход измерений E03/05/07 и OQ-09 |
| E08-S03 · P | Оператор восстанавливает кластер из резервной копии и после потери Owner | В изолированной среде подтверждены backup/restore и документированный сценарий безвозвратной потери Owner. Проверены контрольные подключения, роли и отсутствие второго писателя. Вход E03-S01, E04-S03, OQ-09 |
| E08-S04 · P | Оператор обновляет Cluster и Gate с контролируемым восстановлением | На принятых парах версий проверены upgrade, миграция данных и rollback или recovery. Матрица совместимости связана с артефактами. **Фактически (2026-12-22):** финальный VM-прогон на main `c4fcb04`/merge `8d1116c` — schema **7→10** (billing ledger), операция сохранена, mixed-version reject, rollback с pre-upgrade backup, smoke/diagnose PASS ([vm-upgrade-schema10-2026-12-22.md](evidence/vm-upgrade-schema10-2026-12-22.md)); `compat.json` schema 10, пары verified. Вход E08-S01/03 |
| E08-S05 · S · вне первого релиза | Владелец миграции знает, какие legacy профили можно сохранить | Историческая Story проверки совместимости профилей, связанная с ADR-030 и POC-012. Решение OQ-13 исключает её из приёмки выпуска |
| E08-S06 · P · вне первого релиза | Оператор переносит профиль с Avari Keys | Историческая Story переноса профилей. Решение OQ-13 исключает её из приёмки выпуска |
| E08-S07 · R | Владелец выпуска принимает конкретный RC | Собраны отчёты для зафиксированных версий. В main `cc187d6` вошли E05/POC-001–005 + domain-suffix split, E08-S04, v6 (регистрация/одобрение/роли), v7 Billing, v8 Admin, Nodes reliability, release-tooling, финальные VM/compat/docs (#154) и клиентская интеграция B #155 (UI/E2E v6/v7/v8); финальный VM schema 7→10 PASS, preflight `0.1.0-rc.1/rc` OK, `test_release.py` 7/7 PASS. Остаются ручные шаги владельца Release и решение go/no-go. Вход E01–E07 и E08-S01–S04 |
| E08-S08 · P | Оператор и пользователи получают поддерживаемый релиз | Опубликованы артефакты и release notes (включая требование пользователям Avari Keys зарегистрироваться в v2 заново; профили/ключи/пароли не переносятся). Release-tooling (`release.yml`, `release_preflight.py`, `release-checklist.md`, updater/bundle) в main; preflight `0.1.0-rc.1/rc` OK; клиентский PR B #155 в main; ожидаются ручные шаги владельца (signing key/Environment `release`/серверы/canary) и тег/Release workflow. Контрольная выкладка той же сборки проходит smoke и наблюдение; TMA проверяется release-time QA после выкладки. Вход E08-S07 |
| E08-S09 · P · **отменено, вне scope первого релиза** | ~~Пользователи Avari Keys получают доступ к Avari Cluster через импорт~~ | **Решение владельца 22.12.2026: E08-S09 отменён полностью.** Экспорт/миграция пользователей Avari Keys не выполняются; production CLI/экспортёр/runbook не нужны; `internal/importusers` не подключается к production. Старые пользователи регистрируются в v2 заново, старые профили/ключи/пароли не переносятся |

## Свидетельства для go/no-go

| Область | Требуется на RC |
|---|---|
| Сквозной сценарий | Чистое развёртывание, выдача, экспорт с Owner, реальное подключение, обновление и отзыв |
| Доступность и целостность | Партиция Owner, повтор и конфликт, рестарт, подтверждённая сходимость; отказ активного и всех Exit, split, отсутствие failback, потеря Collector |
| Доверие и UX | Проверка матрицы прав и Hybrid Policy, аудит без секретов, критические сценарии Web/Desktop/TMA/Mobile и смены API, проверка доступности интерфейса; самостоятельная регистрация Web ЛК и одобрение заявки Web Admin (`contracts/e06-v6`) |
| Эксплуатация | Утверждённые SLO, пакет и версии Cluster/Gate, матрица OS/архитектур и протоколов, runbooks, upgrade, backup/restore (импорт пользователей не требуется — E08-S09 отменён; 30-дневные измерения POC-006 — post-RC) |
| Выпуск | Утверждённые риски и блокеры, план контрольной выкладки и критерии остановки, ответственный за go/no-go |

По каждому свидетельству сохранить Story/PoC, окружение, версии, ссылку на отчёт, фактическое измерение, вердикт и ответственное лицо. Пропущенная обязательная проверка блокирует RC.

## Решения владельца о scope первого релиза

**21.12.2026:** session-мутации админ-доменов вынесены post-RC (400
`unsupported_action`, UI скрывает/помечает разделы,
[admin-scope-first-release.md](admin-scope-first-release.md)); `expires_at`
профиля и предел длительной изоляции отложены post-RC; SLO доступности
99.5%/30 дней утверждён.

**Обновление координации 22.12.2026:** вынесение admin-мутаций post-RC
пересмотрено — все три слоя в scope первого релиза и смержены в main
`c4fcb04`: v6 `5546c64` (регистрация/одобрение/роли), v7 `34c23c2` (Billing:
оплата в ЛК + billing review), v8 `c4fcb04` (Admin: `membership:write`,
`trust:checkpoint`, `grant:issue/revoke`, `node:write`, `cascade:write`,
`limit:write`); также в main Nodes reliability #149 и release-tooling #153;
теги `contracts/e06-v6/v7/v8` — предки main. `expires_at`/длительная
изоляция остаются post-RC.

**22.12.2026:**
1. **Самостоятельная регистрация Web ЛК, одобрение заявки в Web Admin и
   назначение ролей (`role:assign`) возвращены в scope первого релиза
   (`contracts/e06-v6`):** регистрация создаёт Pending-аккаунт, вход до
   одобрения запрещён (`registration_pending`/`registration_rejected`),
   `GET /api/v1/requests` (`request:read`) и `request:decide` (критический
   grant + свежий trust) возвращены; approve даёт роль `user` и baseline
   grants `self:profile:read/create/export`, `self:limit:read`; `role:assign`
   меняет роль существующего аккаунта `user ↔ web-admin` с optimistic
   concurrency, критическим grant/свежим trust, аудитом, запретом
   self-change/last-admin, отзывом сессий и без эскалации (`desktop-admin`
   вне релиза). **Координация 22.12.2026:** остальные admin-мутации также
   в scope первого релиза отдельными потоками: billing/оплата в ЛК +
   минимальный billing review — Billing (`contracts/e06-v7`), а
   `membership:write`, `trust:checkpoint`, `grant:issue/revoke`, `node:write`,
   `cascade:write`, `limit:write` — Admin (`contracts/e06-v8`,
   `feat/admin-mutations`). В v6 backend эти действия пока возвращают
   `400 unsupported_action` до v8; теги v7/v8 нами не заняты
   ([notice](e06-contract-v6-notice.md), [admin-scope](admin-scope-first-release.md)).
2. **E08-S02/POC-006** — 30-дневные измерения доступности вынесены за первый
   релиз (post-RC), не RC-блокер; SLO и методика сохранены
   ([poc-006-measurements.md](poc-006-measurements.md)).
3. **Реальный Telegram QA для TMA** — не RC-блокер; перенесён на этап
   выпуска/эксплуатации (release-time QA после выкладки и хотфиксы по
   необходимости); чек-лист и фикстуры сохранены
   ([tma-real-telegram-qa.md](tma-real-telegram-qa.md)).
4. **E08-S09** — импорт/экспорт пользователей Avari Keys отменён полностью:
   экспорт/миграция не выполняются, production CLI/экспортёр/runbook не нужны,
   `internal/importusers` не подключается к production. Пользователи Avari
   Keys регистрируются в v2 заново; старые профили/ключи/пароли не переносятся.
   Это фиксируется в release notes и плане контрольной выкладки
   ([go-no-go-e08-s07.md](go-no-go-e08-s07.md)).

Инженерные RC-блокеры закрыты: E05 (Hy2/Mieru Double Hop и DNS-aware
domain-suffix split на реальной Linux VM) — [vm-cascade-2026-12-21.md](evidence/vm-cascade-2026-12-21.md);
E08-S04 финальный upgrade/rollback schema **7→10** на main `c4fcb04`/merge
`8d1116c` — [vm-upgrade-schema10-2026-12-22.md](evidence/vm-upgrade-schema10-2026-12-22.md).
Финальный preflight `python3 -B backend/scripts/release/release_preflight.py
--version 0.1.0-rc.1 --channel rc` → `PREFLIGHT OK ... matching_pairs=2`;
`--require-signing-key` — ручной шаг владельца (`AVARI_RELEASE_SIGNING_KEY` в
env не задан); `test_release.py` 7/7 PASS; клиентский PR #155 (UI/E2E v6/v7/v8) в main
(`cc187d6`). Остаются ручные шаги владельца Release (signing key/Environment
`release`/required reviewers/публичный ключ/скрипты/таймер/backup hook/canary),
тег/Release workflow и решение go/no-go; POC-006 post-RC, TMA release-time,
импорт Avari Keys отменён.

Пакет свидетельств и текущий статус блокеров: [evidence.md](evidence.md). Итоговый пакет go/no-go: [go-no-go-e08-s07.md](go-no-go-e08-s07.md). Уведомление B о ревизии v5: [e06-contract-v5-notice.md](e06-contract-v5-notice.md). Admin-scope первого релиза: [admin-scope-first-release.md](admin-scope-first-release.md). Отчёты PoC: [poc-reports.md](poc-reports.md). Runbook развёртывания/обновления: [e08-deployment-runbook.md](e08-deployment-runbook.md). Измерения POC-006: [poc-006-measurements.md](poc-006-measurements.md).


## Admin-мутации, authority-подпись и эксплуатация (v8)

- **Ключи authority.** Offline authority private key (`root.key`/PKCS#8)
  хранится только у оператора в защищённом файле `0600`; Node получает только
  публичный root key. Приватный ключ не передаётся в Node, не хранится в БД
  `admin.db`/`trust.db`, не пишется в логи/аудит/API и не попадает в handoff.
- **Handoff.** Для `membership:write`, `grant:issue/revoke`, `node:write` и
  `trust:checkpoint` session-команда без подписанного события оставляет
  операцию `AcceptedLocally` и возвращает в `GET /api/v1/operations/{id}`
  `result.pending_authority` (подписываемый payload/challenge). Оператор
  подписывает его offline (`avari-membership issue-session-grant`,
  `revoke-grant`, `checkpoint` или `sign-json -record-type ...`) и доставляет
  JWS через `POST /admin/v1/admin/events` (`application/jose`), для
  checkpoint/grant допустимы существующие operator-маршруты
  `/admin/v1/trust/checkpoint` и `/admin/v1/grants`.
- **Проверки на Node.** Подпись authority root, кластер, `operation_id` и
  привязка к сохранённому намерению, версия/`expected_version`, срок действия
  события (≤24 ч), challenge/TTL/монотонность истории для checkpoint. При
  отзыве membership/grant ожидающие admin-операции переводятся в `Conflict`,
  отозванный участник получает `403 forbidden` на новые session-команды.
- **Каскады.** `cascade:write` сохраняет durable intent и применяет через
  `RuntimePort.ApplyCascade`; `Applied` фиксируется только после совпадения
  `ObserveCascade` (версия/policy version/статус/активный Exit). При
  недоступности runtime операция остаётся `Applying`, фоновая reconciliation
  повторяет наблюдение; ручной switch на нездоровый Exit отклоняется (`409`),
  `force` — только явный break-glass.
- **Лимиты.** `profiles`/`keys` реально проверяются при создании профиля;
  эффективный лимит — минимум из персонального и ролевого, превышение даёт
  `409 limit_exceeded` и запись аудита. Web ЛК читает свои лимиты через
  `GET /api/v1/self/limits`.
- **Диагностика.** `GET /api/v1/operations/{id}` (статус + handoff/result),
  `GET /api/v1/audit?operation_id=...` (без секретов), `/admin/v1/trust/challenge`
  + `/admin/v1/trust/checkpoint` (operator mTLS), `/admin/v1/admin/events`
  (доставка подписанных записей membership/node/grant/checkpoint).
- **Публикация контракта.** Срез `feat/admin-mutations` подготовлен поверх
  `main`, полный `contracts/e06-v6` (регистрация, `request:decide`,
  `role:assign`) и полный `contracts/e06-v7` (Billing) смержены и проверены
  (`c1353e8`, обновлённый v7 `50b684f`); тег `contracts/e06-v8` опубликован поверх v7. Вне scope v8: биллинг
  реализуется в v7 (сохранён),
  `expires_at`/длительная изоляция (post-RC), Desktop/Mobile, импорт Avari
  Keys и реальный TMA QA/POC-006.
