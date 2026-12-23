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

## Исправление AWG runtime (2026-12-23)

После эксплуатационной блокировки локального управления при включённом AWG:

- в `cascaderuntime` убрана классификация локального `output`/host-трафика
  (`a8a17dd`) — в туннель уходит только пересылаемый клиентский трафик;
  полный туннель AWG экспортирует `0.0.0.0/0` и DNS, а policy version 2
  добавляет Direct-правила для `10.77.0.0/24` и `10.91.0.0/16`;
- `cascaderuntime` поддерживает повторяемый `-cascade-config` (Mieru + AWG
  одновременно), лимиты gateway не дают локальному трафику попасть в
  fail-closed blackhole;
- `8b99b4e`: `Recover` переживает несовпадение версии сохранённой policy,
  закрывая только проблемный каскад и оставляя runtime и остальные адаптеры
  работать;
- на Rivendell установлены AmneziaWG kernel module/tools и `awg-quick`,
  подняты `awg0` и `ce-bree`/`ce-narsil`/`ce-angmar`, в `/etc/nftables.conf`
  добавлены NAT для `10.77.0.0/24`, а `/etc/sysctl.d/99-avari-awg.conf`
  отключает `rp_filter`/`src_valid_mark` на `eth0`, `awg0` и `ce-*`;
- проверка через изолированный netns-клиент `10.77.0.2`: handshake с `awg0`
  и `https://example.com` / `https://api.ipify.org` = 200, `http://1.1.1.1/`
  = 301; при этом SSH и `https://keys.avari.dev` с внешнего адреса остаются
  доступны, `avari-runtime`/`avari-node`/`avari-auth`/`nginx` active;
- `cascade-awg-1`: `Active`, version 2, `policy_version` 2, активный exit
  `exit-bree`, `exit-narsil` Unavailable, `exit-angmar` Reserve;
  `cascade-mieru-1`: `Active`, активный exit `exit-narsil`.

## Ограничения и дальнейшие шаги

- AWG-каскад исправлен и проверен на Rivendell; для остальных узлов требуется
  установка AmneziaWG module/tools и применение найденных sysctl/nftables
  требований. Порт 22 остаётся явно разрешённым.
- Для публикации релиза владельцу нужно создать тег `v0.1.0-rc.2` / запустить
  workflow `Release` и подтвердить Environment `release`; после публикации
  проверить manifest/sig и выполнить canary-применение вручную после backup.
  До публикации updater-check на Rivendell может сообщать о несовпадении
  manifest `0.1.0-rc.1` и установленного `0.1.0-rc.2`.
