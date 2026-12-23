# Патч-релиз 0.1.0-rc.2 (2026-12-23)

Статус: repo-side подготовка и локальные проверки PASS, synthetic
upgrade/rollback PASS; патч `0.1.0-rc.2` установлен на Rivendell после чистой
переустановки ОС. Секреты и реальные адреса инфраструктуры в документ не
включены.

## Состав

Ветка `main` после интеграции `fix/rc1-post-deploy-fixes` (HEAD `7029bf7`):

- `c503dec` — rc.1 stability fixes: recovery ManualExit/legacy digest, канонические
  протоколы SDK/UI/backend, `check-legacy` sandbox, `resume-node` readiness,
  live/stale cascades, `/healthz`, issuer `sync-grants`, role-aware activation,
  безопасный retry мутации SDK;
- `1347335` — post-RC решения, `admin.db` в backup, check-only updater,
  `ubuntu-qualification.md`, `check-host.sh`;
- `7029bf7` — `avari-bot`, `telegrambot`, `avari-auth` unit/интеграция в
  release-скрипты, слайдер TMA, evidence Telegram Desktop QA;
- перед патчем в `main` также вошёл `345f5d1` с реальным v8 admin E2E
  evidence из `feat/client-release`.

Подробности исправлений:
[rc1-post-deploy-fixes](rc1-post-deploy-fixes-2026-12-23.md),
[Telegram QA](tma-real-telegram-qa-2026-12-22.md),
[post-rc-decisions](../post-rc-decisions.md).

## Compat

`backend/packaging/release/compat.json`:

- `release = 0.1.0-rc.2`;
- добавлена пара `0.1.0-rc.1 -> 0.1.0-rc.2` (`upgrade`/`rollback`:
  `verified-synthetic`, схема Node storage 10 без изменений);
- добавлена rollback-пара `0.1.0-rc.2 -> 0.1.0-rc.1` (`rollback`:
  `verified-synthetic`, `upgrade`: `not-verified`).

## Проверки

- `cd backend && go test ./...` — PASS;
- `go vet ./...`, `scripts/check-boundaries.sh` — PASS;
- `go test -race ./internal/cascade ./internal/cascaderuntime
  ./internal/node/admin ./internal/node/protocols
  ./internal/node/transport/httpapi ./internal/node/trust
  ./internal/telegrambot ./cmd/avari-membership ./cmd/avari-backup` — PASS;
- `npm run typecheck` — PASS;
- `npm run lint` — 0 errors (существующие warnings);
- `npm test` — SDK 33/33, UI 6/6 PASS;
- `npm run build:apps` — web-admin/web-lk/tma PASS;
- `npm run e2e:fixtures` — 21/21 PASS;
- `python3 -B backend/scripts/release/test_release.py` — 12/12 OK;
- `python3 -B backend/scripts/release/release_preflight.py --version
  0.1.0-rc.2 --channel rc` — `PREFLIGHT OK ... matching_pairs=1`;
- `git diff --check` — чисто.

## Synthetic upgrade rehearsal (isolated root)

Собраны бандлы `avari-0.1.0-rc.1-linux-amd64.tar.gz` (ранее опубликованный
rc.1) и `avari-0.1.0-rc.2-linux-amd64.tar.gz` из HEAD (`00f7135e5176df060fe9a39f6e216fd1c615b4bf86f877e2e2e102abd581db54`).

На изолированном `--root` без systemd выполнено:

- `deploy.sh --version 0.1.0-rc.1` → установлен rc.1;
- `upgrade.sh --from 0.1.0-rc.1 --to 0.1.0-rc.2` → `current ->
  releases/0.1.0-rc.2`, в релизе присутствуют все компоненты, включая
  `avari-bot`;
- `rollback.sh --from 0.1.0-rc.1` → `current -> releases/0.1.0-rc.1`;
- повторный `upgrade.sh --dry-run` → план role-aware активации
  `avari-runtime.service avari-node.service` без Collector/Probe.

## Установка на Rivendell (2026-12-23)

После чистой переустановки ОС (Ubuntu 24.04.4 LTS, amd64) установлен архив
`rivendell-0.1.0-rc.2-fresh.tar.gz`:

- `current -> releases/0.1.0-rc.2`; активны `avari-runtime`, `avari-node`,
  `avari-probe`, `nginx`, `wg-quick@wg0` (4 peers), `avari-auth`,
  `avari-grpc-ingress`/peer units и `avari-cluster-updater.timer`;
- в `/etc/nftables.conf` и live ruleset `tcp dport 22 accept` открыт
  безусловно; правила применены, `nftables.service` enabled;
- `ip rule` содержит только local/main/default; таблиц/маршрутов `blackhole`
  нет; AWG/Hy2/VLESS в `runtime.env` не включены — запущен штатный Mieru-каскад;
- локальные проверки: `/healthz` и `/live` = 204, публичные `/api/v1/node`,
  `/api/v1/discovery`, `/lk/`, `/admin/`, `/tma/` = 200; TLS-сертификат
  перевыпущен; новый TMA frontend со слайдером раздаётся с Rivendell;
- восстановлены аккаунты `admin@avari.dev` (web-admin), `forve@avari.dev`
  (TelegramUserID привязан) и `testuser1@avari.dev` (user, 7 baseline grants);
  TMA `Auth.TMA` настроен, `avari-auth` active (`/healthz` 204);
- локальный issuer journal синхронизирован с Node (`sync-grants`, 59 events),
  checkpoint принят; synthetic HMAC `initData` → `POST /api/v1/auth/tma` = 200
  (role user, 7 grants), неверная подпись = 403;
- Collector/Probe отвечают: `collector_available=true`, узлы Active.

Данные прежнего `admin.db`/профили/billing-история после чистой переустановки не
восстанавливались автоматически (аккаунты пересозданы через register/approve).

## Ограничения и дальнейшие шаги

- В патч-конфигурации по умолчанию AWG-каскад не включается; перед повторным
  включением AWG нужно исправить классификацию локального output в
  `cascaderuntime` и добавить регрессионный тест, что SSH/HTTPS не попадают в
  fail-closed blackhole. Порт 22 остаётся явно разрешённым.
- Для публикации релиза владельцу нужно создать тег `v0.1.0-rc.2` / запустить
  workflow `Release` и подтвердить Environment `release`; после публикации
  проверить manifest/sig и выполнить canary-применение вручную после backup.
  До публикации updater-check на Rivendell может сообщать о несовпадении
  manifest `0.1.0-rc.1` и установленного `0.1.0-rc.2`.
