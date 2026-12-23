# Патч-релиз 0.1.0-rc.4 (2026-12-23)

Статус: repo-side проверки и synthetic upgrade/rollback PASS; релиз `0.1.0-rc.4`
подготовлен после rc.3, когда fleet-обновление Exit-узла выявило отказ
`maintenance resume-node` после обновления. Секреты и реальные адреса
инфраструктуры в документ не включены.

## Причина rc.4

`maintenance resume-node` запускает `avari-node -verify-runtime`, который сверяет
settled snapshot локальных owner-профилей с runtime inventory. Проверка
`storage.MaintenanceSnapshot` требовала хотя бы один локальный профиль
(`len(result) == 0` считался ошибкой), поэтому на Exit-узлах без выданных
owner-профилей `resume-node` падал с `cannot establish settled owner state` и
оставлял узел в `node-paused`. rc.4 принимает пустой согласованный snapshot при
условии, что он совпадает с runtime `ProfileCount=0`; остальные проверки
(схема, отсутствие pending/unsettled операций, node.id, runtime capabilities)
сохранены. Для свежего owner-узла без профилей поведение теперь валидно;
регрессионный тест обновлён в `storage/verify_test.go`.

rc.3 (`bb77a8e`, `a8d618b`) включает исправление updater allowlist для
`avari-bot`, admin-команды Telegram-бота/operator registration endpoints и
TMA-роли/slider UX; см.
[rc3-patch-release-2026-12-23.md](rc3-patch-release-2026-12-23.md).
Для установленных rc.1/rc.2 узлов перед первым обновлением требуется
однократный bootstrap rc.4 updater/release-скриптов (rc.1/rc.2 updater не знает
компонент `avari-bot`).

## Состав

- `backend/internal/node/storage/verify.go`: `MaintenanceSnapshot` разрешает
  пустой settled snapshot (Exit-only узлы без локальных профилей); runtime
  inventory всё равно должен быть равен нулю.
- `backend/internal/node/storage/verify_test.go`: тест проверяет отсутствие
  файла до Open, успешный пустой snapshot после Open, pending-операции,
  подтверждённый профиль и защиту от потерей runtime jobs.
- `backend/packaging/release/compat.json`: `release = 0.1.0-rc.4`; пары
  `0.1.0-rc.1/rc.2/rc.3 -> 0.1.0-rc.4` (`verified-synthetic`) и rollback
  `0.1.0-rc.4 -> 0.1.0-rc.3` (`verified-synthetic`); схема Node storage 10 без
  изменений.

## Проверки

- `cd backend && go test ./...` — PASS;
- `go test -count=1 ./internal/node/storage ./cmd/avari-node` — PASS;
- `go vet ./...` — PASS;
- `python3 -B backend/scripts/release/test_release.py` — 12/12 OK;
- `python3 -B backend/scripts/release/release_preflight.py --version
  0.1.0-rc.4 --channel rc` — `PREFLIGHT OK ... matching_pairs=3`;
- `git diff --check` — чисто.

## Synthetic upgrade rehearsal

На изолированном `--root` без systemd проверены:

- `deploy rc.1` → `upgrade.sh --from 0.1.0-rc.1 --to 0.1.0-rc.4`;
- `deploy rc.3` → `upgrade.sh --from 0.1.0-rc.3 --to 0.1.0-rc.4`;
- `rollback.sh --from 0.1.0-rc.4 --to 0.1.0-rc.3`.
