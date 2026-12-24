# Послерелизные решения: один Control Node и границы развития (2026-12-23)

Статус: решения владельца зафиксированы 2026-12-23. Документ дополняет
[release-operations.md](release-operations.md) и
[release-checklist.md](release-checklist.md) и разрешает расхождения между
документами, кодом и планами площадок.

## 1. Владение аккаунтами и профилями

- **Один Control Node — Rivendell.** Пользовательские аккаунты, сессии, роли,
  grants, billing и Owner-профили принадлежат Rivendell. Репликация аккаунтов,
  multi-master billing и централизованный вход между Node не реализуются.
- Профиль исполняется и экспортируется Node-владельцем. Поэтому Node, не
  являющийся Control, не получает пользовательские Owner-профили.
- Mithlond, Moria, Bree и остальные Node работают как Exit, Collector, Probe,
  почта или локальный административный контур. Локальные административные
  учётные записи Mithlond не синхронизируются с пользовательскими аккаунтами
  Rivendell.

## 2. Mithlond

- Mithlond **не является standby Control/Entry**. Переключение
  `keys.avari.dev` на Mithlond и автоматический DNS-failover не планируются.
- Роли Mithlond: приёмник зашифрованных бэкапов, admin-консоль
  (`admin-bck.avari.dev`), Direct-only Exit для администраторов, Probe и
  updater.
- Admin Exit не входит в каскады, публичный пул Exit и discovery. Доступ к нему
  выдаётся только через локальный ограниченный контур Mithlond; метка
  `access=admin` сама по себе изоляцией не считается.
- При потере Rivendell Control восстанавливается на новом или заменяемом
  сервере из offsite-бэкапа и restore-kit. Восстановление на Mithlond как
  замена Control не предусмотрено.
- 1 GB RAM / 10 GB диска допустимы для указанных ролей при ограниченной
  ретенции логов и бэкапов; при OOM или росте ретенции площадка расширяется.

## 3. Бэкапы и restore-kit

- Ежедневное окно обслуживания — **с 03:00 до 06:00 по Москве**
  (`Europe/Moscow`, UTC+3, без перехода на летнее время; 00:00–03:00 UTC).
  В окно входят ежедневный backup, обновление restore-kit, плановые обновления
  и canary-проверки на конкретной ноде. Работы выполняются последовательно:
  `maintenance pause` → `avari-backup` (включая `node/admin.db`) → отдельный
  restore-kit → проверки → `resume-node`.
- Окно — разрешённый интервал, а не обязательный трёхчасовой простой: после
  успешного завершения работ `resume-node` выполняется сразу. Новые операции не
  начинаются после 05:30; к 05:30–06:00 узел должен быть проверен и возвращён
  в работу либо откатан на подтверждённое состояние. Незавершённый backup не
  публикуется и не считается резервной копией. Если `resume-node` или
  verification не проходят до 06:00, узел остаётся в maintenance, а оператор
  поднимает инцидент; частично восстановленный узел в работу не возвращается.
  Пересекающиеся окна обновлений на нескольких нодах не запускаются: canary и
  последующие ноды обновляются в разные ночи. Порядок действий и критерии
  остановки — в [maintenance-window.md](maintenance-window.md).
- Политика хранения: 7 daily, 4 weekly, 3 monthly; offsite с версионированием и
  object lock не менее 30 дней. Удаление выполняет приёмник/offsite, а не
  источник. Restore-kit — последние 3 версии при изменении конфигурации.
- В архив входят данные Node и runtime; ключ Vault, TLS/nginx, `node.json`,
  конфиги и токены хранятся отдельным restore-kit. Root authority key не входит
  ни в архив, ни в restore-kit, ни на Mithlond.
- Восстановление проверяется ежемесячно для последней daily-копии и
  ежеквартально полным учением на отдельной площадке.

## 4. Каскады и закрытые Exit

- Целевая схема Entry: три каскада AWG, Hy2 и Mieru в **одном процессе
  `avari-runtime`** с несколькими каскадными gate, изолированными state DB,
  routing marks/table, DNS и health loop. Одиночный `-cascade-config` остаётся
  режимом совместимости.
- Закрытые каскады для admin/exclusive не создаются. Mithlond Admin Exit и
  Entmoot exclusive — Direct-only, вне публичных каскадов и discovery.
- Entmoot остаётся Direct-only exclusive навсегда; публичные пользователи
  Rivendell не получают туда профили автоматически. Использование и
  эксперименты на Entmoot явно разрешены владельцем 2026-12-23; это не меняет
  его Direct-only/exclusive статус.
- Moria **не становится Entry**. Она остаётся почтовым сервером и может
  выполнять вспомогательные роли Exit/Collector/Probe. Второй Entry
  откладывается; возврат возможен только через отдельное решение о remote
  runtime или пересмотр модели входа.

## 5. Authority key

- Root authority key остаётся только в offline-контуре оператора. На Rivendell
  и Mithlond его нет.
- Регистрация и одобрение self-registered аккаунтов больше не используют
  authority key и подписанные baseline grants: approve даёт роль `user`, а
  права определяются серверной политикой ролей (`trust.RoleAllows`).
  `Auth.Registration` (`AuthorityKeyFile`/`GrantTTL`) принимается только для
  совместимости старых конфигураций и игнорируется. Делегированный registration
  key не реализуется как избыточный.
- Root authority key по-прежнему нужен для offline-authority операций
  (membership/node/admin events, legacy grants и checkpoint/trust-контур).
  Ротация root выполняется только по отдельной церемонии при признаках
  компрометации.

## 6. Обновления

- `avari-cluster-updater.timer` и `avari-cluster-updater.service` выполняют
  только `check` и не применяют релиз автоматически.
- Применение — вручную после canary-проверки, maintenance pause, исправленного
  backup и restore-kit. Canary-порядок: непубличные ноды → Mithlond → Exit-ноды
  → Rivendell последним.
- Автоматический откат бинарника не заявляется. Откат выполняется по принятой
  паре `compat.json`; при несовместимой схеме БД — восстановление pre-upgrade
  backup.

## 7. Ubuntu и матрица поддержки

- Ubuntu 24.04 и 26 **разрешены для использования**, включая публичные
  Entry/Exit, auxiliary-роли и Entmoot (Direct-only exclusive). Абсолютный
  запрет снят решением владельца 2026-12-23: обнаруженные ограничения
  фиксируются в evidence и исправляются в процессе эксплуатации.
- Чек-лист `ubuntu-qualification.md` (ядро/AmneziaWG/DKMS, nftables/порты,
  systemd/права, Direct/каскады, upgrade/rollback, reboot, soak) остаётся
  инструментом фиксации фактического состояния и известных ограничений, а не
  блокирующим гейтом для запуска Ubuntu-серверов. Обязательные инварианты
  безопасности (права, секреты, fail-closed, безусловный SSH 22/tcp)
  сохраняются.
- Фактическая проверка Ubuntu 26.04 amd64 на Entmoot: см.
  [ubuntu-entmoot-2026-12-23.md](evidence/ubuntu-entmoot-2026-12-23.md)
  (PASS/PASS* для Direct-only, upgrade/rollback, reboot, 180s soak; 24h soak
  PENDING и остальные непроверенные пункты указаны в отчёте).
- Moria может быть квалифицирована как почтовый сервер и auxiliary-нода; это не
  делает её Entry.

## 8. Статусы документации

- Источник истины — код, автоматические тесты и VM-свидетельства. Документ без
  ссылки на актуальное свидетельство не подтверждает возможность.
- Статус возможностей ведётся в матрице ниже. Устаревшие утверждения в
  `cascade-single-entry-plan.md`, `nodes-runtime-reliability-audit.md`,
  `release-operations.md` и `implementation-tasks.md` считаются историческими,
  пока не исправлены, и не должны использоваться для заявлений о поддержке.
- Возможность нельзя одновременно заявлять в `compat.json`/README и не иметь
  актуального свидетельства. Ограничения формулируются явно: «не реализовано»,
  «не поддерживается», «ограничено решением владельца».

### Матрица фактического статуса

| Возможность | Код | Тест | VM/эксплуатация | Заявление |
|---|---|---|---|---|
| Node-каскады v8 (`ApplyCascade`/`ObserveCascade`, cascade:write) | `internal/node/admin/cascade.go`, `internal/runtimeport/cascade.go` | unit/HTTP-тесты v8 | по evidence соответствующего релиза | реализовано для одного каскада на runtime |
| Multi-cascade runtime (AWG+Hy2+Mieru) | не реализовано | — | — | не заявляется; план после rc |
| Mithlond standby Control/Entry | не реализуется | — | — | запрещено решением владельца |
| Admin/Entmoot Direct-only Exit | требуется серверная проверка доступа | — | после проверки | вне публичных каскадов и discovery |
| `avari-backup` с `admin.db` | `cmd/avari-backup/archive.go` | `cmd/avari-backup` tests | требуется restore-учение | архив данных включает admin.db; Vault/TLS/конфиги — отдельный restore-kit |
| Check-only updater | `packaging/systemd/avari-cluster-updater.service` | release tests | требуется canary-окно | таймер не применяет обновления |
| Делегированный registration key | не требуется: одобрение регистрации роль-based без authority key; `Auth.Registration` игнорируется | unit/HTTP-тесты регистрации | — | не реализуется как избыточный; root на серверах не хранится |
| MCP-доступ (ADR-038, отдельный post-RC релиз 1.3.0) | `internal/node/mcp/{scopes,export_artifact}.go`, `internal/node/auth/accounts/{mcp_tokens,mcp_pending}.go`, `internal/node/transport/httpapi/{mcp_tokens,operator_mcp_confirmations,export,export_eligibility}.go`, `internal/node/transport/mcp/`, `internal/telegrambot/{bot,mcp,mcp_export_test}.go`, `cmd/avari-node/main.go`, `cmd/avari-bot/`, `api/mcp/tools-v3.json` (+ исторические `tools-v2.json`/`tools-v1.json`), OpenAPI v14, `packages/client-sdk/src/{types,errors,auth,client}.ts`, `packages/client-sdk/src/fixtures/index.ts`, `packages/ui-react/src/mcp.tsx`, `apps/web-lk/`, `apps/admin/src/pages/SettingsPage.tsx`, `apps/tma/`, `tests/e2e/run-fixtures.mjs`, `tests/e2e/run-real.mjs` | unit/race/контрактные тесты W1+W2+W3: токены/scopes, `/mcp/v1`, read + prepare + export tools, pending store TTL/digest/actor binding, operator endpoints (stale/wrong Telegram/conflict/expired/revoked/limit/replay), `prepare_export_profile` → approve → файл/QR артефакт, `resources/list`/`read` одноразовость/изоляция/TTL, бот multipart `sendDocument`/`sendPhoto`/fallback, rate limit `429`, redaction аудита/логов/ответов; Collector down/stale trust; W4: SDK unit 46/46 (MCP create/list/revoke, `telegram_required`, reset/admin scopes, raw token не в storage/persist), UI 19/19 (`McpTokensCard`), fixtures E2E 28/28 (`P10-LK-MCP`, `P10-S02-MCP`, `P10-TMA-MCP`, unbound notice), bot `/mcp` tests; W5a: merge 1.2.1 (`be712ec`), real E2E **20/20** (`P10-REAL-17`: токен из UI, `/mcp/v1`, prepare/confirm create+export, QR/файл, `resources/read` один раз, revoke `401`, raw token не в storage); W5b: `regression:release` PASS (fixtures 28/28, Playwright Web 4 passed/1 skipped, real single 20/20), свежий `go test -race -count=1 ./...` 38 ok/8 без тестов/0 FAIL, `test_release.py` 12/12, preflight `matching_pairs=1`, synthetic upgrade/rollback rehearsal PASS; `e2e:real:multinode` FAIL 0/7 из-за macOS-лимита длины пути сокета | на реальном узле по умолчанию не включён (`MCP.Enabled=false`, в E2E синтетического узла включён); метрики rate limit, реальный MCP-клиент/Telegram/runtime gate export не проверялись (release-time); admin MCP-токен в real E2E не проверялся (нет TelegramID у синтетического ADMIN; admin-инструменты покрыты unit/HTTP); executing-action после сбоя Node не восстанавливается автоматически; экспортные артефакты процесс-локальные (TTL 5 мин, max 64, не реплицируются) | W1+W2+W3+W4 реализованы 24.12.2026: scoped bearer-токены в аддитивной `auth.db` (`node_storage_schema`/`compat.json` не менялись), `/api/v1/self/mcp/tokens*`, read-инструменты, `prepare_create_profile`/`prepare_approve_request`/`prepare_reject_request`/`prepare_export_profile` (манифест v3), pending store, operator mTLS `GET/POST /admin/v1/mcp/confirmations*`, Telegram-бот подтверждения/доставка файлом/QR и `/mcp`, MCP `resources/list`/`read`, rate limit 60/мин; W4 — SDK/types, fixtures, UI `McpTokensCard` в Web ЛК/Admin/TMA; W5a — ветка объединена с 1.2.1, normalizing legacy role для MCP scopes/principal, реальный E2E `P10-REAL-17` и `npm run verify` зелёные; W5b — release 1.3.0 подготовлен: `compat.json` `release=1.3.0` с парами `1.2.1 -> 1.3.0` (`upgrade/rollback: verified-synthetic`) и `1.3.0 -> 1.2.1` (`upgrade: not-verified`, `rollback: verified-synthetic`), схема 10 без изменений, preflight PASS, synthetic rehearsal PASS, evidence `_docs/development/release/evidence/1.3.0-release-2026-12-24.md`; релиз `v1.3.0` опубликован 24.12.2026 (workflow `Release` `51455115099`, assets/подпись проверены; выкладка на серверы не выполнялась) и ручные release-time проверки живым MCP-клиентом/Telegram остаются владельцу; user rotate/revoke/block/unblock не экспонируются по действующей политике |
| Упрощение UI/UX и все серверы кластера (релиз 2.4.0) | `apps/web-lk/src/{App,BillingSection,TelegramLinkCard}.tsx`, `apps/tma/src/{App,ProfilesScreen,CreateKeySheet,MonitorScreen,BillingScreen,ProfileSheet}.tsx`, `apps/admin/src/pages/NodesPage.tsx`, `packages/client-sdk/src/{types,key-name,fixtures/index}.ts`, `backend/internal/node/transport/httpapi/{self_projection,session_commands,operator_mcp_confirmations}.go`, `backend/internal/node/admin/{nodes,authority,store}.go`, `backend/api/openapi.yaml`, `tests/e2e/{run-fixtures,run-real,run-real-multinode}.mjs`, `tests/e2e/web/specs/{keys,live}.spec.ts` | unit/race/HTTP/SDK 55/55/UI 19/19; fixtures E2E 31/31 (`P10-S02-LK-CREATE`, `P10-TMA-CREATE-MONITOR`, `P10-TMA-BILLING`, A11Y/overflow), Playwright 4 passed/1 skipped, real single 20/20; backend 38 ok/8 no tests/0 fail; `test_release.py` 12/12; preflight 2.4.0 PASS; synthetic upgrade/rollback 1.3.0 <-> 2.4.0 PASS; evidence `_docs/development/release/evidence/2.4.0-release-2026-12-24.md` | `e2e:real:multinode` не проходил в macOS-окружении из-за длины пути сокета; `oasdiff`/`protoc` отсутствуют; реальный Telegram/MCP/runtime — release-time; `GET /self/billing` не отдаёт числовой баланс (карточка «Баланс» выводится из статуса); группировка Admin-разделов не входила | реализовано 24.12.2026: Web ЛК 4 раздела, TMA 3 вкладки, создание ключа (русское название, прямой/каскад, страна/сервер, авто-протокол, авто-имя после всех выборов), все серверы кластера в self availability/мониторинге/архитектуре, выбор сервера валидируется, node metadata name/country с аддитивной миграцией admin.db, `node_storage_schema` 10 без изменений, `compat.json` release 2.4.0 |
| Ubuntu 24.04/26 | qualification/evidence | [ubuntu-entmoot-2026-12-23.md](evidence/ubuntu-entmoot-2026-12-23.md) | Entmoot 26.04 amd64: 1.1.0 synthetic Direct-only, upgrade/rollback, reboot, 180s soak; 24h soak pending; 24.04 amd64 в эксплуатации | разрешено решением владельца 2026-12-23 для всех ролей, включая публичные Entry/Exit; ограничения исправляются в процессе |
| VLESS + REALITY Direct | временно отключён во всех слоях; пакет и тесты сохранены | unit/HTTP/SDK/E2E fixtures; Linux runtime test скомпилирован | не используется | не заявляется до повторного включения и отдельной приёмки; см. [vless-disabled.md](vless-disabled.md) |

## 9. VLESS + REALITY

Решение владельца 2026-12-23: VLESS работает плохо, поэтому временно
отключён везде — backend validation/API, runtime, SDK, Admin, Web ЛК, TMA,
`compat.json` и документация. Код `internal/vlessruntime` и его unit-тесты
сохранены для возможного возврата. Детали и проверки —
[vless-disabled.md](vless-disabled.md).

## 10. Релиз 1.3.0 (MCP-доступ, 2026-12-24)

- Стабильный релиз `1.3.0` поверх `1.2.1` подготовлен в ветке
  `OstKost/mcp-agent-access`: MCP-подсистема (ADR-038, W1–W4) и
  совместимость с legacy-ролями 1.2.1; `MCP.Enabled=false` по умолчанию,
  `node_storage_schema: 10` без миграций `node.db`/`admin.db` (только
  аддитивные таблицы `auth.db`).
- `compat.json`: `release=1.3.0`, сохранены все пары 1.2.1, добавлены
  `1.2.1 -> 1.3.0` (`upgrade/rollback: verified-synthetic`) и
  `1.3.0 -> 1.2.1` (`upgrade: not-verified`, `rollback:
  verified-synthetic`); preflight PASS (`matching_pairs=1`), synthetic
  upgrade/rollback rehearsal на изолированном root PASS.
- Проверки и ограничения: `regression:release` PASS (fixtures 28/28,
  Playwright Web 4 passed/1 skipped, реальный одноузловой E2E 20/20 с
  `P10-REAL-17`), `go test -race -count=1 ./...` 38 ok/8 без тестов/0 FAIL,
  `go vet`, `check-boundaries.sh`, `test_release.py` 12/12; реальный внешний
  MCP-клиент/Telegram/runtime gate export — release-time ручная проверка,
  `e2e:real:multinode` не прошёл из-за macOS-лимита длины пути сокета,
  `oasdiff`/`protoc` отсутствуют. Релиз `v1.3.0` опубликован 24.12.2026
  (workflow `Release` run `51455115099`, assets и подпись проверены);
  выкладка на серверы не выполнялась и остаётся владельцу (maintenance
  window/canary/backup), ручная проверка живым MCP-клиентом/Telegram —
  release-time.

## 11. Релиз 2.4.0 (упрощение Web ЛК/TMA и все серверы кластера, 2026-12-24)

- Стабильный релиз `2.4.0` поверх `1.3.0` подготовлен в ветке
  `OstKost/release-2.4.0` (отдельный Orca workspace): пользовательский UX
  упрощён — Web ЛК 4 раздела («Ключи», «Архитектура», «Оплата», «Профиль»),
  TMA 3 вкладки («Профили», «Мониторинг», «Оплата»), создание ключа по шагам
  «русское название → тип Прямой/Каскад → страна/сервер → авто-протокол»,
  авто-имя ключа формируется SDK `generateClientKeyName` после всех выборов,
  Pending обновляется автоматически, технические Owner/OperationID убраны в
  «Подробности», авто-модалка Telegram удалена; архитектура/мониторинг
  показывают все серверы кластера со статусами; оплата показывает карточку
  «Баланс» из существующего `BillingStatus` (числовой ledger-баланс не
  добавлялся).
- Backend/контракт аддитивно: `GET /api/v1/self/availability` агрегирует
  локальный Node + admin-метаданные + trust-реестр без адресов/секретов;
  `self:profile:create` и MCP `prepare_create_profile` валидируют непустой
  `server_id`; node metadata получили опциональные `name`/`country` с
  идемпотентной миграцией `admin.db` (`node.db`/`node_storage_schema: 10` без
  изменений); OpenAPI — уведомление
  [e06-contract-v15-notice.md](e06-contract-v15-notice.md); `compat.json`
  `release=2.4.0` с парами `1.3.0 -> 2.4.0` (`verified-synthetic`) и
  `2.4.0 -> 1.3.0` (`upgrade: not-verified`, `rollback: verified-synthetic`).
- Проверки: `regression:release` PASS (SDK 55/55, UI 19/19, fixtures 31/31,
  Playwright 4 passed/1 skipped, real single 20/20), backend `go test -race
  -count=1 ./...` 38 ok/8 без тестов/0 FAIL, `go vet`,
  `check-boundaries.sh`, `test_release.py` 12/12, preflight PASS,
  synthetic upgrade/rollback rehearsal PASS. Ограничения: `e2e:real:multinode`
  не проверялся (macOS-лимит пути сокета), `oasdiff`/`protoc` отсутствуют,
  реальные Telegram/MCP/runtime — release-time, группировка Admin-разделов не
  выполнялась. Evidence:
  [2.4.0-release-2026-12-24.md](evidence/2.4.0-release-2026-12-24.md).
- Публикация: `v2.4.0` опубликован как стабильный GitHub Release 24.12.2026
  (workflow `Release` run `51469969265`; Environment `release` подтверждён;
  assets/`release-manifest.json`/`.sig` проверены; `amd64` SHA-256 совпал с
  rehearsal). Выкладка на серверы не выполнялась — ручные шаги canary/
  maintenance/backup и release-time проверки остаются владельцу.

## 12. Релиз 2.5.0 (вход через Telegram-бота и версия приложений, 2026-12-24)

- Стабильный релиз `2.5.0` поверх `2.4.0`: аддитивный вход через
  Telegram-бота по deep-link (`/api/v1/auth/telegram/bot/start|exchange`,
  operator mTLS `/admin/v1/telegram/login/claim`, inline-подтверждение в
  `avari-bot`), кнопки Telegram/passkey в одной строке, версия релиза из
  `compat.json` в Admin/Web ЛК/TMA; сохранены MCP-доступ 1.3.0 и
  UX/агрегация всех серверов 2.4.0. `node_storage_schema: 10` без изменений
  (`auth.db` — аддитивная `auth_telegram_login_tokens`, `admin.db` — ранее
  добавленные `name`/`country`).
- `compat.json`: `release=2.5.0`, сохранены все прежние пары, добавлены
  `1.2.1 -> 2.5.0` и `2.4.0 -> 2.5.0` (`upgrade/rollback:
  verified-synthetic`) и обратные пары (`upgrade: not-verified`, `rollback:
  verified-synthetic`); после инвентаризации Isengard (`1.1.0`) добавлены
  `1.1.0 -> 2.5.0` и `2.5.0 -> 1.1.0` (в опубликованный manifest `2.5.0` они
  не входят); preflight PASS (`matching_pairs=2`, затем `3`), synthetic
  upgrade/rollback rehearsal `1.2.1`/`2.4.0`/`1.1.0` <-> `2.5.0` PASS.
- Проверки: `regression:release` PASS (SDK 56/56, UI 19/19, fixtures 31/31,
  Playwright 4 passed/1 skipped, real single 20/20), backend `go test -race
  -count=1 ./...` 38 ok/8 без тестов/0 FAIL, `go vet`,
  `check-boundaries.sh`, `test_release.py` 12/12. Ограничения: живой Telegram
  deep-link — release-time, `e2e:real:multinode` не запускался из-за
  macOS-лимита пути сокета, `oasdiff`/`protoc` отсутствуют. Evidence:
  [2.5.0-release-2026-12-24.md](evidence/2.5.0-release-2026-12-24.md).
- Публикация: `v2.5.0` опубликован как стабильный GitHub Release 24.12.2026
  (workflow `Release` run `51524670116`; Environment `release` подтверждён;
  assets/`release-manifest.json`/`.sig` проверены, подпись `manifest
  signature OK`, `amd64` SHA-256 совпал с rehearsal).
- По явному указанию владельца 24.12.2026 выполнена принудительная выкладка
  `2.5.0` вне окна обслуживания: Mithlond (canary), Bree, Narsil, Angmar,
  Dolguldur — через `avari-cluster-updater apply` с maintenance pause,
  pre-apply backup, dry-run/activate, resume и healthcheck; Isengard
  (`1.1.0`) — вручную через `upgrade.sh --compat` после rehearsal пары
  `1.1.0 <-> 2.5.0`. Статические интерфейсы Mithlond/Bree обновлены с
  бэкапом до production-сборок `2.5.0`. Rivendell остаётся недоступным;
  authority-подписанные `node:write` metadata, проверки availability/Web
  ЛК/TMA под `forve@avari.dev` и живой Telegram остаются ручными шагами
  (evidence [2.5.0-release-2026-12-24.md](evidence/2.5.0-release-2026-12-24.md)).
