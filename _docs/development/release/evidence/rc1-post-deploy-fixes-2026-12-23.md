# Исправления после эксплуатационной выкладки 0.1.0-rc.1 (2026-12-23)

Синтетические/локальные проверки без серверов, production-ключей и реальных
адресов. Все изменения выполнены в репозитории `avari-cluster`.

## Исправления и регрессионные тесты

| Область | Изменение | Тест |
|---|---|---|
| Cascade recovery после ManualExit | `Config.Digest()` больше не включает одноразовые `ManualExit`/`Force`; recovery канонизирует/сохраняет digest intent, поддерживает миграцию legacy-digest rc.1, сохраняет sticky failover | `internal/cascaderuntime`: `TestManualSwitchRestartIsIdempotentAndSticky`, `TestLegacyManualDigestDatabaseRecovers`; существующие тесты versioning/stale/conflict |
| Протоколы профилей | Канонический маппинг алиасов (`Mieru→mieru`, `Hysteria 2→hy2`, `AmneziaWG→awg`, `VLESS + REALITY→vless`) в SDK (`protocol.ts`, createProfile/createOwnProfile/addNode/saveCascade) и на backend-границе session/logic; UI отображает человекочитаемые названия | `packages/client-sdk`: mapping + payload для всех 4 протоколов; `internal/node/protocols`; `httpapi` registration create с алиасом; E2E fake runtime отвергает неканонический protocol |
| `check-legacy` под systemd sandbox | `ExecCondition=+/usr/local/libexec/avari/check-legacy` (полные права только для read-only условия), runtime сохраняет `CapabilityBoundingSet=CAP_NET_ADMIN CAP_CHOWN`; drop-in с `CAP_DAC_READ_SEARCH` не нужен | `test_release.py::test_runtime_unit_check_legacy_runs_with_privilege_prefix`; VM service сценарий проверяет маску Gate |
| `resume-node` после старта runtime | Ожидание сокета + успешного `-verify-runtime` (capabilities/inventory) с `AVARI_RUNTIME_READY_TIMEOUT` (30s), retry только временных `runtime unavailable`/`runtime inventory unavailable`; `node-paused` снимается только после успеха и неизменного InvocationID | `test_release.py::test_maintenance_resume_waits_for_runtime_readiness`; lab VM сценарий `service.sh` (pause → start runtime → немедленный resume-node) |
| `GET /api/v1/cascades` stale/live | `ListCascadesLive` вызывает живой `ObserveCascade` с таймаутом 2s и fallback на последнее observation; ответ содержит `stale` и безопасный `runtime_error`; UI показывает предупреждение; OpenAPI/SDK типы обновлены | `internal/node/admin`: live failover + stale fallback + отсутствие audit-мутаций; `httpapi` admin HTTP test; SDK fixtures `stale:false` |
| Синхронизация issuer DB | Operator mTLS `GET /admin/v1/trust/grants/export` (подписанные grant-события) + `avari-membership sync-grants -events <json>` (идемпотентно, проверяет подпись/кластер); E2E больше не читает SQLite напрямую | `cmd/avari-membership`: `TestSyncGrantsFromNodeExportAndIdempotency` (approve-события → checkpoint проходит; повтор идемпотентен; tampered/foreign отвергаются) |
| Health endpoint для Probe/nginx | Публичный read-only `GET /healthz` (пустой 204/503 по capabilities+Observe), `/ready/runtime` и `/ready/trust` остаются под operator mTLS/сессией; обновлены OpenAPI, smoke/diagnose, `probe.env.example`, nginx-пример | `cmd/avari-node` process test; `test_release.py` smoke; contract tests OpenAPI |
| Role-aware activation | `deploy.sh`/`rollback.sh` (`upgrade.sh` делегирует) активируют `avari-runtime`/`avari-node` всегда, `avari-collector`/`avari-probe` — только при наличии `collector.env`/`probe.env`; `--dry-run` печатает план | `test_release.py::test_role_aware_activation_without_and_with_collector` (deploy/upgrade/rollback/dry-run, full node — все 4 unit) |
| Backup failover | Документировано ограничение same-host recovery/аудита; quarantine сохранён и проверен тестами Node/runtime/backup; другой IP/Owner требует перевыпуск | `cmd/avari-runtime::TestQuarantineBlocksWriter`, `cmd/avari-node::TestQuarantinedOwnerCannotStart`, `cmd/avari-backup::TestOfflineRoundTrip` (quarantine-каталоги) + docs check |
| Nginx/ОС и Direct Hy2/VLESS/роли | Runbook: `listen 443 ssl http2;`, Ubuntu 24.04 как согласованное отклонение (compat.json остаётся Debian 13), воспроизводимые Direct Hy2/VLESS флаги/копии сертификатов/ключ/порты 8443 udp и 8445 tcp, nft/firewall с независимого узла, лимиты Direct Mieru/AWG, роль `web-mirror` + Exit требует `mieru-service-auth-file`, TMA требует `Auth.TMA`; добавлен `runtime.env.example`; `check-config.sh --node-role exit` проверяет service-auth | `test_release.py::test_check_config_exit_mieru_requires_service_auth`, `test_docs_nginx_and_os_deviation_and_direct_protocols` |
| TLS 502 bad record mac | SDK выполняет один безопасный повтор мутации с тем же `operation_id` при сетевой ошибке; сервер идемпотентен по operation_id/payload digest | `packages/client-sdk` retry test (2 одинаковых operation_id, canonical protocol) |

Frontend-хотфикс из эксплуатации (`canonicalProtocol` patch) заменён штатным
исправлением SDK + backend boundary.

## Соответствие ISSUES.md rc.1

| № | Статус | Исправление / примечание | Тест / документ |
|---|---|---|---|
| 1 | Исправлено | SDK/UI канонический маппинг протоколов + backend boundary; хотфикс заменён штатным | SDK protocol tests, httpapi test, E2E fake runtime |
| 2 | Ограничение задокументировано | Backup same-host/quarantine; другой IP/Owner — перевыпуск | backup README, E08 runbook, backup/node/runtime tests |
| 3 | Исправлено | `ExecCondition=+check-legacy`, runtime caps минимальны; drop-in не нужен | test_release unit/check-legacy test |
| 4 | Исправлено | Публичный `/healthz` 204/503 без деталей; Probe/nginx/smoke обновлены | process test, smoke test, OpenAPI |
| 5 | Исправлено | `ListCascadesLive` + `stale`/`runtime_error`, UI notice | admin + httpapi tests |
| 6 | Исправлено | `GET /admin/v1/trust/grants/export` + `avari-membership sync-grants` | membership test, E2E без SQLite |
| 7 | Исправлено | Role-aware activation по наличию collector/probe env | test_release deploy/upgrade/rollback/dry-run |
| 8 | Задокументировано | TMA требует `Auth.TMA`; реальный Telegram QA release-time | E08 runbook |
| 9 | Зафиксировано отклонение | Rivendell Ubuntu 24.04 при Debian 13 в compat.json; без расширения поддержки | E08 runbook, evidence |
| 10 | Операционное примечание | nftables oneshot active-state проверить после reboot | E08/evidence |
| 11 | Вне репозитория | Конфигурация Orca/OpenCode-воркеров не менялась | — |
| 12 | Шаблоны/проверки обновлены | check-config/docs/пробы; синтетическая проверка install в test_release | test_release |
| 13 | Вне репозитория | Транспорт доставки bundle не менялся | — |
| 14 | Исправлено в документации/тесте | `listen 443 ssl http2;`, запрет `http2 on;` в примере | docs test |
| 15 | Транзиентно | Повторная выкладка не выполнялась (production не трогали) | — |
| 16 | Исправлено | Идемпотентный recovery ManualExit, legacy digest миграция, sticky failover | gate tests |
| 17 | Исправлено | Роль `web-mirror`+Exit: `check-config --node-role exit` требует service-auth; чек-лист | check-config test, runbook |
| 18 | Исправлено | см. п.14 | docs test |
| 19 | Задокументировано | Firewall-приёмка с независимого публичного узла | E08 runbook |
| 20 | Смягчено | Один безопасный retry SDK с тем же `operation_id`; TLS не ослаблен | SDK retry test, runbook |
| 21 | Исправлено | `resume-node` ждёт socket+readiness, timeout, маркер сохраняется при ошибке | test_release, lab service.sh |
| 22 | Задокументировано | Чистый baseline backup пригоден для same-host/аудита; проверить restore после фикса на стенде | backup README/E08 |
| 23 | Исправлено в документации/примерах | Direct Hy2/VLESS флаги, копии сертификатов/renew, VLESS ключ, 8443 udp/8445 tcp | runtime.env.example, docs test |
| 24 | Задокументировано | Direct Mieru несовместим с cascade router; AWG требует module/awg | E08 runbook/evidence |

## Выполненные проверки (локально, macOS)

- `cd backend && gofmt -w <изменённые go-файлы>` — OK.
- `cd backend && go test ./...` — все пакеты PASS.
- `cd backend && go vet ./...` — OK.
- `cd backend && go test -race ./internal/cascade ./internal/cascaderuntime
  ./internal/node/admin ./internal/node/protocols
  ./internal/node/transport/httpapi ./internal/node/trust
  ./cmd/avari-membership ./cmd/avari-backup` — PASS (Linux-only
  `cmd/avari-runtime` не запускается на macOS; его Linux-тест проверяется в
  VM/CI).
- `python3 -B backend/scripts/release/test_release.py` — 12 tests OK.
- `python3 -B backend/scripts/release/release_preflight.py --version
  0.1.0-rc.1 --channel rc` — `PREFLIGHT OK ... matching_pairs=2`.
- `npm run typecheck` — OK.
- `npm test` — SDK 33/33, UI 6/6 PASS.
- `npm run build:apps` — web-admin/web-lk/tma build PASS.

## Ограничения и отклонения

- Реальный рестарт runtime/systemd на Debian 13/Ubuntu 24 и живой Direct
  Hy2/VLESS требуют повторной проверки на VM/узлах (локальные unit/shell
  тесты и VM-сценарий обновлены; production не изменялся).
- Rivendell фактически Ubuntu 24.04.4 при поддержке Debian 13 в `compat.json`:
  отклонение согласовано и зафиксировано, матрица поддержки не расширена без
  отдельной проверки.
- Backup остаётся same-host/quarantine; cold-standby на другой IP/Owner не
  поддерживается — требуется перевыпуск профилей.
- Direct Mieru несовместим с Mieru cascade router в одном runtime; AWG требует
  AmneziaWG module/`awg`.
- `nftables.service` oneshot после ручного `nft -f` может быть inactive при
  загруженных правилах; проверить после перезагрузки (операционное действие).
- TMA реальный Telegram QA — release-time, не RC-блокер; статическая раздача
  `/tma/` без `Auth.TMA` Telegram-вход не даёт.
