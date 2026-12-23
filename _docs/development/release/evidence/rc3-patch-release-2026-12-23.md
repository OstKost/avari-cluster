# Патч-релиз 0.1.0-rc.3 (2026-12-23)

Статус: repo-side проверки и synthetic upgrade/rollback PASS; релиз `0.1.0-rc.3`
подготовлен после публикации rc.2, когда fleet-обновление `rc.1 -> rc.2`
остановилось до pre-apply на проверке состава bundle. Секреты и реальные адреса
инфраструктуры в документ не включены.

## Причина rc.3

`0.1.0-rc.2` содержит в bundle компонент `avari-bot`, но `avari-cluster-updater`
в rc.1 и rc.2 не включал его в `optionalComponents` и отклонял архив с ошибкой
`unexpected component in manifest: "avari-bot"` до скачивания/распаковки
рабочей версии. Узел при этом оставался active: pre-apply hooks не запускались.
rc.3 исправляет allowlist и закрывает этот сценарий регрессионным тестом.

Для уже установленных узлов rc.1/rc.2 нужен однократный bootstrap: положить
rc.3 `avari-cluster-updater` и обновлённые release-скрипты/packaging на узел,
после чего штатный `avari-cluster-updater apply` выполняет backup, upgrade и
role-aware activation.

## Состав

- `backend/internal/updater/bundle.go`: `avari-bot` добавлен в optional
  components; `updater_test.go` собирает тестовые bundle с `avari-auth` и
  `avari-bot`, поэтому все apply-сценарии проверяют новый состав.
- `avari-bot`: административные команды в личном чате только для
  `admin.allowed_user_ids` — `/trust`, `/trust_refresh`, `/requests`,
  `/approve <id> [причина]`, `/reject <id> <причина>`; trust refresh использует
  operator mTLS, offline issuer journal и authority key; ошибки не раскрывают
  секреты и JWS/challenge; без блока `admin` поведение бота прежнее.
- Node operator mTLS: `GET /admin/v1/registrations` и
  `POST /admin/v1/registrations/{id}/decision` с проверкой operator mTLS,
  свежего trust, conflict validation и аудитом решения (`telegram:<user_id>` /
  operator actor).
- Auth/TMA: `telegram_user_id` уникален между аккаунтами; TMA допускает только
  роль `user`; привязанный `web-admin` получает `403 account_not_bound`;
  `role:assign` меняет единственную роль, после повышения TMA-вход запрещён,
  после понижения снова доступен.
- TMA UI: слайдер профилей без циклического перехода, кликабельные точки и
  disabled-стрелки на краях, сохранение смонтированных экранов и исправление
  обновления операций/скролла; понятное сообщение `account_not_bound`.
- `backend/packaging/systemd/avari-bot.service`: приватный state directory
  `/var/lib/avari-bot` для admin-режима.
- `backend/packaging/release/compat.json`: `release = 0.1.0-rc.3`, добавлены
  пары `0.1.0-rc.1 -> 0.1.0-rc.3` и `0.1.0-rc.2 -> 0.1.0-rc.3`
  (`upgrade`/`rollback`: `verified-synthetic`), а также rollback-пара
  `0.1.0-rc.3 -> 0.1.0-rc.2`; Node storage schema 10 без изменений.

## Проверки

- `cd backend && go test ./...` — PASS;
- `go test -count=1 -race ./internal/telegrambot ./internal/updater
  ./internal/node/transport/httpapi ./cmd/avari-node` — PASS;
- `go vet ./...` — PASS;
- `npm run typecheck` — PASS;
- `npm test` — SDK 33/33, UI 6/6 PASS;
- `npm run build:apps` — web-admin/web-lk/tma PASS;
- `python3 -B backend/scripts/release/test_release.py` — 12/12 OK;
- `python3 -B backend/scripts/release/release_preflight.py --version
  0.1.0-rc.3 --channel rc` — `PREFLIGHT OK ... matching_pairs=2`;
- `git diff --check` — чисто.

## Synthetic upgrade rehearsal

На изолированном `--root` без systemd проверены пары на синтетических
bundle-архивах с полным составом компонентов (включая `avari-bot`):

- `deploy rc.1` → `upgrade.sh --from 0.1.0-rc.1 --to 0.1.0-rc.3` → `current ->
  releases/0.1.0-rc.3`;
- `deploy rc.2` → `upgrade.sh --from 0.1.0-rc.2 --to 0.1.0-rc.3` → `current ->
  releases/0.1.0-rc.3`;
- `rollback.sh --from 0.1.0-rc.3 --to 0.1.0-rc.2` → `current ->
  releases/0.1.0-rc.2`.
