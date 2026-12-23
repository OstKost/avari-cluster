# E08-S01/S04 · Развёртывание, диагностика и обновление

[Карта релиза](README.md) · [Release operations](release-operations.md) · [Backend](../../../backend/README.md)

## Версионированный пакет

`backend/scripts/release/deploy.sh` устанавливает версию из проверенного bundle:
`avari-node`, `avari-runtime` (managed Gate/runtime), `avari-collector`,
`avari-probe` и (при наличии) `avari-auth`, `avari-backup`,
`avari-membership`. Bundle содержит `SHA256SUMS`; скрипт проверяет каждый хеш,
отклоняет неизвестные компоненты и path traversal, копирует бинарники в
`/usr/local/libexec/avari/releases/<version>/`, атомарно переключает
`current` и устанавливает systemd units `avari-{node,runtime,collector,probe}.service`.
Секреты не передаются в argv и не печатаются.

Сопоставление версий и допустимых пар обновления/отката ведётся в
[`backend/packaging/release/compat.json`](../../../backend/packaging/release/compat.json)
(схема, ОС/архитектуры, протоколы, `node_storage_schema`, `accepted_pairs`).
`upgrade.sh`/`rollback.sh` отказываются работать с парой вне матрицы; каждая
запись матрицы должна ссылаться на артефакт/свидетельство в evidence-отчёте.

## Чистая Linux VM: Node, Gate/runtime, Probe, Collector

Выполнять на одноразовой Debian 13 VM без рабочих профилей/credentials.

1. Создать системных пользователей без входа: `avari-node`, `avari-runtime`,
   `avari-collector`, `avari-probe`; подготовить `/etc/avari-node/node.json`
   (0640), `/etc/avari-runtime/runtime.env` (0600), отдельный ключ Vault
   (0600), `/etc/avari-collector/collector.env` и token-файлы (0600),
   `/etc/avari-probe/probe.env` и token (0600). Примеры:
   [`collector.env.example`](../../../backend/packaging/release/collector.env.example),
   [`probe.env.example`](../../../backend/packaging/release/probe.env.example).
   Для Node/`avari-auth`/Vault использовать синтетические ключи стенда; токены
   Bot/Probe/API хранить только в отдельных 0600-файлах.
2. Проверить конфигурацию: `sh backend/scripts/release/check-config.sh
   --node-config /etc/avari-node/node.json --runtime-env ... --collector-env ...
   --probe-env ...` (права, обязательные поля, запрет секретных литералов).
3. Развернуть: `sh backend/scripts/release/deploy.sh --version <V> --bundle
   <dir> --activate`. Для managed runtime заранее выполнить шаги маски
   standalone Gate из [systemd README](../../../backend/packaging/systemd/README.md).
4. Smoke: `sh backend/scripts/release/smoke.sh --node-url https://<node> --ca
   <ca> --cert <operator> --key <key> --collector-url http://<collector>
   --api-token-file <file>`. Проверяются `/live`, `/ready`, `/ready/runtime`,
   `/api/v1/node`, `/healthz`, `/readyz`, `/api/v1/monitoring/status`.
5. Диагностика: `sh backend/scripts/release/diagnose.sh --node-url ... --collector-url ...
   --api-token-file ...` — версия/хеши установленного `current`, состояние
   systemd, права конфигов и health-коды без секретов.
6. Зафиксировать в evidence: версию/хеши bundle, окружение, вывод smoke и
   diagnose, дату и ответственного.

## Обновление, миграция данных и откат

1. Плановое обновление выполнять в окне обслуживания 03:00–06:00 МСК по
   [maintenance-window.md](maintenance-window.md): остановить приём изменений,
   дождаться сверки операций, сделать проверяемую резервную копию
   (`avari-backup`, E08-S03), сохранить маску standalone Gate. Вне окна —
   только аварийное восстановление по инциденту.
2. `upgrade.sh --from <V1> --to <V2> --bundle <dir> --dry-run` проверяет пару в
   `compat.json` (или в переданном `--compat` файле) и план установки; затем
   `--activate` устанавливает новую версию и перезапускает службы. После запуска
   выполнить `avari-node -verify-runtime` и smoke на новой сборке; при
   несовместимой схеме БД — восстановление из backup по
   [avari-backup](../../../backend/cmd/avari-backup/README.md), а не откат
   бинарника поверх мигрированной БД.
3. `rollback.sh --from <V2> --to <V1>` переключает `current` только для
   принятой пары из матрицы и требует последующей проверки состояния/логов.
   Смешанные версии допускаются только в пределах записей `accepted_pairs`.

**Ограничение backup failover:** `avari-backup` предназначен для same-host
recovery/аудита остановленного Owner. `stage` намеренно создаёт карантин
(`node/quarantine`, `runtime/maintenance/quarantine`), который блокирует запуск
Node/runtime; `compare-current` требует доступный остановленный исходник с
идентичными БД/WAL; Mieru DB привязана к IP endpoint, а экспорт профиля
содержит IP, не DNS. Восстановление архива на другом IP или под другим Owner
как cold-standby не поддерживается: требуется перевыпуск профилей под новым
Owner/адресом (OQ-09), а не снятие карантина и активация staged-каталога.

## Автоматическое pull-обновление `avari-cluster-updater`

Сервер сам проверяет подписанный `release-manifest.json` и устанавливает новую
версию. В GitHub Actions и GitHub Secrets не хранятся адреса серверов, SSH-ключи
или доступ к инфраструктуре: публикуются только артефакты и подпись.
Чеклист владельца и агента перед релизом:
[release-checklist.md](release-checklist.md). Workflow `Release` автоматически
запускает `backend/scripts/release/release_preflight.py` и добавляет список
ручных действий в Step Summary.

### Публикация релиза

1. Один раз сгенерировать пару ключей Ed25519:

   ```sh
   cd backend
   go run ./cmd/avari-cluster-updater keygen \
     --out-private /secure/avari-release-private-key.pem \
     --out-public /secure/avari-release-public-key.pem
   ```

   Приватный ключ (`0600`) хранится только у владельца релиза и в GitHub
   Environment `release` как secret `AVARI_RELEASE_SIGNING_KEY`. Публичный ключ
   устанавливается на серверы в
   `/etc/avari-cluster-updater/release-public-key.pem` (`0644`, `root:root`).
   Приватный ключ в репозиторий не коммитится.
2. Перед тегом добавить проверенную пару `from -> to` в
   `backend/packaging/release/compat.json` (она войдёт в подписанный manifest).
   Workflow сначала запускает preflight и остановится, если `release`/пара не
   обновлены; чеклист владельца см. в
   [release-checklist.md](release-checklist.md). Затем запушить тег `vX.Y.Z` или
   вручную запустить workflow `Release` с версией и каналом (`stable`/`rc`).
   Workflow собирает
   `avari-<version>-linux-{amd64,arm64}.tar.gz` с `SHA256SUMS`, формирует и
   подписывает `release-manifest.json`, затем создаёт GitHub Release. Для
   стабильного релиза он становится `latest`; для `rc` — prerelease. Без
   `AVARI_RELEASE_SIGNING_KEY` публикация завершается ошибкой.
3. В настройках GitHub включить для Environment `release` required reviewers,
   чтобы публикация происходила после подтверждения владельца.

URL подписанного manifest для стабильного канала:

```text
https://github.com/OstKost/avari-cluster/releases/latest/download/release-manifest.json
```

Для `rc` укажите явный URL нужного релиза:

```text
https://github.com/OstKost/avari-cluster/releases/download/v<version>/release-manifest.json
```

### Установка на сервер

На сервере должны быть установлены release-скрипты и packaging в штатном
дереве (тогда `deploy.sh`/`upgrade.sh` находят `compat.json` и systemd units):

```sh
install -d -m 0755 \
  /usr/local/libexec/avari/scripts/release \
  /usr/local/libexec/avari/packaging/release \
  /usr/local/libexec/avari/packaging/systemd \
  /etc/avari-cluster-updater
install -m 0755 backend/scripts/release/*.sh /usr/local/libexec/avari/scripts/release/
install -m 0644 backend/packaging/release/compat.json /usr/local/libexec/avari/packaging/release/
install -m 0755 backend/packaging/systemd/check-legacy backend/packaging/systemd/maintenance /usr/local/libexec/avari/
install -m 0644 backend/packaging/systemd/avari-*.service \
  backend/packaging/systemd/avari-cluster-updater.timer \
  /usr/local/libexec/avari/packaging/systemd/
install -m 0644 avari-release-public-key.pem /etc/avari-cluster-updater/release-public-key.pem
install -m 0600 backend/packaging/release/updater.config.example.json /etc/avari-cluster-updater/config.json
```

`avari-cluster-updater` входит в release bundle и устанавливается/обновляется
как остальные компоненты. Включить таймер (проверка каждые 30 минут с
случайной задержкой до 5 минут):

```sh
systemctl daemon-reload
systemctl enable --now avari-cluster-updater.timer
```

Проверить вручную и применить обновление (таймер сам применяет только `check`):

```sh
/usr/local/libexec/avari/avari-cluster-updater check --config /etc/avari-cluster-updater/config.json
# после canary-проверки, maintenance pause и backup:
/usr/local/libexec/avari/avari-cluster-updater apply --config /etc/avari-cluster-updater/config.json
```

Принудительный запуск конкретной версии из manifest:

```sh
/usr/local/libexec/avari/avari-cluster-updater apply \
  --config /etc/avari-cluster-updater/config.json --version <V>
```

### Конфигурация и хуки

`config.json` должен быть `0600`/`0640` без права записи для group/other. Поля:
`manifest_url`, `public_key_file`, `channel`, `state_file`, `staging_dir`,
`root`, `prefix`, `compat_file`, `upgrade_script`, опционально
`auth_token_file` (0600, read-only токен для приватного release-репозитория).
Перед установкой updater:

- скачивает manifest и `.sig`, проверяет подпись, канал, версию и отсутствие
  downgrade;
- проверяет пару `from -> to` по подписанному manifest (`accepted_pairs` из
  матрицы релиза); при отсутствии поля использует локальный `compat.json` и
  передаёт матрицу в `upgrade.sh --compat`;
- скачивает bundle, сверяет SHA-256 и размер, безопасно распаковывает и проверяет
  `SHA256SUMS`;
- запускает `upgrade.sh --dry-run`, затем `pre_apply_commands`, затем
  `upgrade.sh --activate`, `post_apply_commands`, `healthcheck_commands`.

Хуки — массивы argv без shell, выполняются от root в указанном порядке. Им
передаются переменные `AVARI_UPDATE_FROM`, `AVARI_UPDATE_TO`,
`AVARI_UPDATE_VERSION`, `AVARI_UPDATE_BUNDLE`, `AVARI_UPDATE_ROOT`,
`AVARI_UPDATE_PREFIX`.

Пример в `updater.config.example.json` использует штатный maintenance-порядок:
`maintenance pause` → `backup-before-update.sh` (обёртка над `avari-backup`,
создающая проверяемую резервную копию) → установка → `maintenance
release-after-verification` → запуск runtime → `maintenance resume-node` →
healthcheck. Обёртку резервной копии нужно создать на сервере под свои Owner,
age-получателя и путь хранения; при ошибке backup updater останавливается и
оставляет узел в maintenance для оператора. Updater не знает доменных операций:
если перед `maintenance pause` нужна проверка завершения операций и сверки
поколений, добавьте её отдельной командой в `pre_apply_commands` перед pause.
Автоматический откат бинарника при несовместимой схеме БД не выполняется:
действуют правила `compat.json` и восстановление из backup по runbook.

Состояние и кэш: `/var/lib/avari-cluster-updater/state.json` (`0600`) и
`/var/cache/avari-cluster-updater/` (`0700`). Параллельные запуски блокируются
через `flock`. Сервис использует только исходящий HTTPS; входящий порт не
открывается. Если нужно скрыть от GitHub даже egress-IP серверов, разместите
подписанные артефакты и manifest на собственном HTTPS-зеркале и укажите его URL
в `manifest_url`.

## Роли узлов, Direct Hy2 и совместимость окружения

### Роли узлов и сервисы

Роли задаются набором сервисов и конфигурацией, а не одним именем: `web-lk`,
`web-admin`, `tma` (статические клиенты + API), `web-mirror` (зеркало Web и
Entry/Exit), `exit` (Exit-сервис для каскада), `admin`/`admin-bck` (Web Admin +
admin-only Exit), `collector`, `probe`. Роль `web-mirror` **не исключает**
exit-настройки: узел с `-mieru-listen` в роли Exit обязан иметь
`-mieru-service-auth-file` (`mieru-service-auth.json`, 0600). Проверяйте
`check-config.sh --runtime-env ... --node-role web-mirror,exit` — при наличии
`-mieru-listen` без service-auth команда завершится ошибкой. Состав сервисов
активации `deploy.sh`/`upgrade.sh`/`rollback.sh --activate` определяется
наличием `collector.env`/`probe.env`: узел без них перезапускает только
`avari-runtime` и `avari-node`; полноценный узел — все четыре unit'а.

### Direct Hysteria 2 (VLESS + REALITY отключён)

Штатная установка без дополнительных флагов остаётся дефолтной и не включает
Direct-протоколы. Включение Direct Hy2 выполняется через
`/etc/avari-runtime/runtime.env` (пример: `backend/packaging/release/runtime.env.example`),
который `deploy.sh` не перезаписывает. Держите его в конфигурационном
управлении и проверяйте `check-config.sh` перед перезапуском.

- **Direct Hy2:** флаги `-hy2-listen`, `-hy2-endpoint`, `-hy2-name`,
  `-hy2-allow`, `-hy2-cert`, `-hy2-key`. Runtime читает сертификат/ключ как
  обычные файлы и не следует symlink, поэтому после `certbot renew` копируйте
  сертификат и ключ в отдельные файлы (0600) и перезапускайте
  `avari-runtime` (добавьте идемпотентный deploy-hook). Не храните ключи в
  одном файле с параметрами.
- **Direct VLESS + REALITY временно отключён:** решение владельца 2026-12-23.
  Web Admin, Web ЛК, TMA и SDK не предлагают протокол и отклоняют его при
  создании профиля/узла; API и authority-валидация отвергают VLESS-алиасы;
  `avari-runtime` завершается ошибкой при любых параметрах VLESS. Для
  существующих узлов уберите VLESS-параметры из `runtime.env` до перезапуска;
  прежние VLESS-профили не исполняются и требуют отдельного вывода из
  эксплуатации после сверки и резервной копии. Отдельный X25519-ключ и порт
  VLESS больше не нужны.
- **nftables:** на **всех** узлах порт SSH `22/tcp` должен быть открыт
  безусловно (`tcp dport 22 accept`), без allowlist по IP администратора:
  доступ нужен для проверок, донастроек и восстановления, а смена внешнего IP
  иначе приводит к потере управления. Откройте на Direct Hy2-узле `8443/udp`
  (или выбранный порт), а служебный порт Exit (`8444/tcp`) —
  только с адреса Entry. После изменений проверяйте доступность SSH и
  закрытость Exit-портов с **независимого публичного узла** (другой
  Entry/`Mithlond`), а не только с рабочей машины, где egress может давать
  ложноположительный результат.
- **Ограничения:** Direct Mieru несовместим с Mieru cascade router в одном
  runtime; AWG требует установленного ядра/модуля AmneziaWG и `awg` tools.
  Комбинация с Mieru cascade проверяется `ObserveCascade`, smoke и реальным
  подключением после рестарта; Direct-флаги не должны менять cascade-config.

### Nginx, TLS и требования к ОС

Ubuntu 24.04 использует nginx 1.24, который не понимает директиву
`http2 on;` (появилась в nginx 1.25.1). Используйте совместимый синтаксис:

```nginx
server {
    listen 443 ssl http2;
    server_name <node-fqdn>;
    ssl_certificate /etc/letsencrypt/live/<node-fqdn>/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/<node-fqdn>/privkey.pem;

    location = /healthz {
        proxy_pass https://127.0.0.1:8443/healthz;
        proxy_ssl_verify off; # loopback; Node cert validation для внешних клиентов сохраняется
    }
    location / {
        proxy_pass https://127.0.0.1:8443;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_ssl_server_name on;
    }
}
```

`/healthz` — публичная read-only проверка готовности runtime (пустой 204/503)
для Probe/nginx; `/ready/runtime` и `/ready/trust` по-прежнему требуют
operator mTLS/сессию. Для Probe используйте `-check-url https://<node>/healthz`
(или loopback `http://127.0.0.1:8443/healthz`). Единичный
`SSL_read ... bad record mac` на связке nginx 1.24 ↔ Node TLS 1.3 не является
причиной отключать проверку сертификатов: клиент SDK выполняет один безопасный
повтор мутации с тем же `operation_id` при сетевой ошибке, а сервер
идемпотентно дедуплицирует операцию.

`compat.json` подтверждает Debian 13 и содержит отдельную запись для
экспериментально проверенной Ubuntu 26.04 amd64 (Direct-only, см.
[ubuntu-entmoot-2026-12-23.md](evidence/ubuntu-entmoot-2026-12-23.md)).
Использование и эксперименты на Ubuntu 24.04/26 разрешены решением владельца
2026-12-23, включая Entmoot Direct-only exclusive; это не является заявлением
публичного Entry/Exit и не расширяет матрицу на непроверенные комбинации
ОС/архитектур.

### TMA

Статическая раздача `/tma/` без блока `Auth.TMA` (BotID, публичный ключ,
MaxAge, при необходимости fallback) не даёт Telegram-вход. Для входа нужны
настроенный `Auth.TMA` и доверенный Origin; реальный Telegram QA выполняется
на этапе выпуска и не является RC-блокером
([tma-real-telegram-qa.md](tma-real-telegram-qa.md)).

## Проверки без Linux VM (выполнены локально)

`go test -race ./...` (включая `internal/updater` и
`cmd/avari-cluster-updater`), `go vet ./...`, `sh scripts/check-boundaries.sh`,
`gitleaks`, `python3 -B scripts/release/test_release.py` (проверяет deploy в
изолированный root, проверку SHA256SUMS/path traversal, права конфигов,
smoke/measure против локального HTTP, upgrade/rollback-матрицу и `--compat`),
`bash scripts/release/build-bundle.sh --version <V> --arch <arch> --out <dir>`
(сборка версионированного архива с `SHA256SUMS`).

**Выполнено на VM (2026-12-21):** сценарий
`python3 -B scripts/lab/run.py <image> --sha512 <sha> --release-bundle <bundle>`
на чистой Debian 13 ARM64 VM поднял Node, runtime/Gate, Collector и Probe через
`deploy.sh`, проверил `check-config.sh`, `smoke.sh`, `diagnose.sh` и доставку
наблюдения Probe→Collector (`Release deploy OK`). Детали и SHA бинарников:
[evidence/vm-runs-2026-12-21.md](evidence/vm-runs-2026-12-21.md).

**E08-S04 выполнено на VM (2026-12-21):** baseline-артефакт `0.1.0-rc.0`
(`main` `1b1a71c`: Node/runtime/backup/membership; для отсутствующих в baseline
E06/E07 бинарников collector/probe/auth использована текущая сборка) →
`0.1.0-rc.1`: deploy baseline, реальная операция через API, `upgrade.sh
--activate`, миграция Node DB schema 7→9, smoke/diagnose PASS; mixed-version —
старый Node отвергает v9; `rollback.sh` rc1→rc0 + восстановление согласованной
pre-upgrade БД (schema 7), smoke PASS. В `compat.json` зафиксированы пары
`0.1.0-rc.0→0.1.0-rc.1` (upgrade/rollback verified) и
`0.1.0-rc.1→0.1.0-rc.0` (rollback verified, требует backup БД). Найден и
исправлен дефект `deploy.sh`/`rollback.sh`: `mv current.tmp current` при
`current`-symlink на каталог не переключал версию; заменено на `ln -sfn`.
Детали: [evidence/vm-upgrade-2026-12-21.md](evidence/vm-upgrade-2026-12-21.md).
Сборка версионированных bundle для репетиции:
`backend/scripts/lab/build-bundles.sh [baseline-ref] [out-dir]` (baseline —
`main` `1b1a71c`; бинарники не коммитятся).

## Release notes и контрольная выкладка

- **Пользователям Avari Keys нужно зарегистрироваться в v2 заново:** старые
  профили, ключи и пароли не переносятся. Импорт/экспорт пользователей Avari
  Keys отменён полностью (E08-S09 вне scope первого релиза, решение владельца
  22.12.2026); production CLI/экспортёр/runbook импорта не используются, шаги
  dry-run/разрешения конфликтов в план выкладки не входят.
- **TMA:** после контрольной выкладки выполняется release-time QA по
  [tma-real-telegram-qa.md](tma-real-telegram-qa.md); при выявлении проблем
  выпускаются хотфиксы (не RC-блокер).
- **Доступность POC-006/E08-S02:** SLO 99.5% за 30-дневное окно сохранён;
  реальные 30-дневные измерения выполняются после релиза (post-RC, не
  RC-блокер) по [poc-006-measurements.md](poc-006-measurements.md).
- **Backup:** архив `avari-backup` предназначен только для same-host
  recovery/аудита; карантин staged-копии обязателен. Cold-standby на другой
  IP/Owner не поддерживается — требуется перевыпуск профилей под новым
  Owner/адресом.
- **Direct Hy2 и роли:** Direct Mieru несовместим с Mieru cascade router
  в одном runtime; AWG требует установленного AmneziaWG-модуля/`awg`.
  Включение Direct Hy2 должно быть воспроизводимым (флаги runtime,
  не-симлинковые копии сертификатов Hy2 с обновлением при renew, nft-правила
  8443/udp); установка без этих флагов остаётся дефолтной. Direct VLESS +
  REALITY временно отключён на всех поверхностях (23.12.2026). Роль `web-mirror`
  не отменяет exit-настройки: Exit с Mieru обязан иметь
  `mieru-service-auth-file`; проверяйте это чек-листом.
- **TMA:** статическая раздача `/tma/` без `Auth.TMA` не даёт Telegram-вход;
  нужны `Auth.TMA` (BotID/PublicKey/MaxAge и при необходимости fallback);
  реальный Telegram QA — release-time, не RC-блокер.
