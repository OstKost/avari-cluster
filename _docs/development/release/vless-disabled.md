# VLESS + REALITY временно отключён (2026-12-23)

Статус: решение владельца — VLESS работает плохо, поэтому протокол временно
отключён на всех поверхностях до отдельного повторного включения и приёмки.
Код адаптера и его unit-тесты сохранены для будущего возврата.

## Что изменено

- **Backend Protocol API:** `internal/node/protocols.Canonical` больше не
  принимает VLESS-алиасы; `httpapi` профили (Owner API) и session-команды
  отклоняют создание VLESS-профилей, authority-валидация `node:write` не
  принимает VLESS в `protocols`, fallback-discovery не показывает VLESS.
- **Runtime:** `avari-runtime` при любых VLESS-параметрах завершается ошибкой
  `VLESS + REALITY is disabled`. Существующий блок адаптера оставлен под явный
  будущий возврат.
- **SDK и клиенты:** `ENABLED_RUNTIME_PROTOCOLS`/`PROTOCOL_CHOICES` исключают
  VLESS; `isProtocolEnabled` возвращает `false`; мутации
  `createProfile`/`createOwnProfile`/`addNode`/`saveCascade` отклоняют VLESS до
  сетевого запроса. Web Admin, Web ЛК и TMA показывают только AmneziaWG,
  Hysteria 2 и Mieru; черновики с сохранённым VLESS сбрасываются на
  AmneziaWG. Исторические VLESS-профили по-прежнему отображаются, если они
  уже есть в данных.
- **Release/docs:** `compat.json` больше не заявляет `vless+reality` в Direct;
  runbook, пример `runtime.env`, systemd README и реестр решений обновлены.
  VLESS-порт/ключ больше не требуются в эксплуатации.

Существующие VLESS-профили и файлы состояния больше не хранятся на активных
узлах, доступных по SSH: 2026-12-23 удалены записи профиля в
`operations.db` (включая `profiles`, `profile_metadata`, `operations`,
`decisions`, `runtime_jobs`, `signed_commands`, `confirmed_feed` и
`confirmed_remote`-реплики), runtime-состояние VLESS и VLESS-параметры из
`runtime.env`; порт `8445` закрыт, VLESS-флаги в runtime отсутствуют. На
каждом затронутом узле перед изменением снята резервная копия БД/runtime.env
в `/var/backups/avari-vless-cleanup-20261223` (`0700`, вне репозитория).
Проверено: `avari-node -verify-runtime` PASS, сервисы активны, `/healthz`
отвечает `204`, записей VLESS в БД нет. Узлы, недоступные по SSH, этим
действием не проверялись.

## Проверки

Выполнено локально:

- `cd backend && go test ./...` — PASS;
- `cd backend && go vet ./...` — PASS;
- `cd backend && GOOS=linux GOARCH=amd64 go test -c -o /tmp/avari-runtime-test ./cmd/avari-runtime` — PASS (Linux-only test binary; на macOS не запускался);
- `npm run test:sdk` — 35/35 PASS;
- `npm run test:ui` — 7/7 PASS;
- `npm run lint` — 0 errors (10 существующих warnings);
- `npm run typecheck` — PASS;
- `npm run build:apps` — PASS;
- `npm run e2e:fixtures` — 21/21 PASS;
- `python3 -B backend/scripts/release/test_release.py` — 12/12 PASS;
- `python3 -B backend/scripts/release/release_preflight.py --version 0.1.0-rc.4 --channel rc` — `PREFLIGHT OK`;
- `git diff --check` — чисто.
