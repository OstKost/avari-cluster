# Проверка Avari Cluster 0.1.0-rc.1 на Ubuntu 24.04 LTS и 26.04 LTS

Дата: 2026-12-22. Статус: **PASS с оговорками** (функциональные проверки на чистых
Ubuntu cloud images прошли на amd64 и arm64; см. непроверенное и ограничения ниже).
Ветка: `work/ubuntu-check`, база `origin/main` = тег `v0.1.0-rc.1` `9d9ca4c`.
Опубликованный тег/`main` не изменялись; все проверки — синтетические данные в
одноразовых QEMU VM без реальных credentials/серверов.

Свидетельства: [`evidence/ubuntu-24-26/`](evidence/ubuntu-24-26/) (логи, checks.tsv,
хеши образов/bundle, harness прогона). Индекс и команды —
[`evidence/ubuntu-24-26/README.md`](evidence/ubuntu-24-26/README.md).

## Окружение и входные данные

- Хост: macOS 27.3 arm64 (Darwin 27.3.0), QEMU 11.2.0 (`qemu-system-aarch64`,
  `qemu-system-x86_64`, `qemu-img`), Go 1.27.5, Python 3.14.7, curl 8.14.1.
  arm64 VM — QEMU/HVF; amd64 VM — QEMU TCG (`-accel tcg,thread=multi`), т.к. хост
  arm64. NoCloud seed — `hdiutil makehybrid` ISO9660. Сеть VM — QEMU user-mode;
  для DNS использованы публичные резолверы (slirp DNS на хосте не отвечал).
- Официальные Ubuntu cloud images (`https://cloud-images.ubuntu.com/`), SHA-256
  сверены с `noble-SHA256SUMS` / `resolute-SHA256SUMS`:
  - Ubuntu 24.04.5 LTS noble: amd64 `ce8aacfc51dca2628edf87901336f21d0443bb9961d8523e727f33d76c2c77e2`,
    arm64 `ea34206e23c020547e9545654f3ac9369bfd6e02b5d29e0686b143a14cbe73a7`;
  - Ubuntu 26.04.1 LTS resolute: amd64 `3deac6366b7ab3a2f0c60e96292362ec707ea245c8a5d3cbdff02f5afaa6f1c0`,
    arm64 `7fd0f52ad740e2ab1b174b3019eded655ed9334a5815098eb0e8c0056b9ee950`.
- Release `v0.1.0-rc.1` с GitHub Release
  (`https://github.com/OstKost/avari-cluster/releases/download/v0.1.0-rc.1/...`):
  - `avari-0.1.0-rc.1-linux-amd64.tar.gz` SHA-256
    `14219161c5c80fdabbe59b6098f3d8e3907ddbdc9358a0722c99eb93ee2cfe1d`;
  - `avari-0.1.0-rc.1-linux-arm64.tar.gz` SHA-256
    `32535cd8e28cdf1d77a00ad9a0296714f4d58caa5236712a44bc7ff9b806b724`.
  Хеши совпали с `release-manifest.json`; в каждой VM дополнительно проверены
  sha256 архива и `sha256sum -c SHA256SUMS` после распаковки (PASS).
- Скрипты/packaging брались из репозитория на теге `v0.1.0-rc.1`; публичный ключ
  updater — только публичная часть (`release-public-key.pem`). Upgrade-прогон
  использовал локально собранный baseline `0.1.0-rc.0` (baseline `1b1a71c` +
  текущие collector/probe/auth по методике
  [vm-upgrade-schema10-2026-12-22.md](evidence/vm-upgrade-schema10-2026-12-22.md)).

## Фактические версии ОС и пакетов

`/etc/os-release`, `lsb_release -a`, `uname -r`, systemd и версии пакетов
зафиксированы в `evidence/ubuntu-24-26/<run>/{os,pkg-versions,pkg-policy}.txt`.
Обе архитектуры внутри одной версии показали одинаковые версии основных пакетов.

| Компонент | Ubuntu 24.04.5 LTS | Ubuntu 26.04.1 LTS |
|---|---|---|
| Ядро | `6.8.0-155-generic` | `7.0.0-48-generic` |
| systemd | 255 (`255.4-1ubuntu8.19`) | 259 (`259.9-0ubuntu0.1`) |
| Python | 3.12.3 | 3.14.3 |
| OpenSSL | 3.0.13 | 3.5.5 |
| nftables | 1.0.9 | 1.1.6 |
| iproute2 | 6.1.0 | 6.19.0 |
| util-linux | 2.39.3 | 2.41.3 |
| coreutils | 9.4 | 9.5 |
| wireguard-tools | 1.0.20210914 | 1.0.20250521 |
| age | 1.1.1 | 1.2.1 |
| curl | 8.5.0 | 8.18.0 |
| kmod / jq / lsb-release | 31 / 1.7.1 / 12.0-2 | 34.2 / 1.8.1 / 12.1 |

Базовые зависимости установлены из штатных репозиториев (`apt-get update &&
apt-get install -y --no-install-recommends nftables iproute2 util-linux coreutils
wireguard-tools age curl openssl ca-certificates python3 iputils-ping jq
lsb-release kmod`) — rc=0 на всех четырёх VM. `/dev/net/tun` присутствует,
`ip netns add/delete` — ok, `nft list ruleset` — ok, модуль `wireguard` и
WireGuard-интерфейс создаются — ok (см. `capabilities.txt`).

## Матрица результатов

Обозначения: **PASS** — проверено на VM, все шаги успешны; **PASS\*** — успешно
после transient-сбоя внешней сети/повторного запуска (подробности ниже);
**FAIL** — ожидаемый продуктом шаг не прошёл; **N/A** — не применимо/не
запускалось; **UNVERIFIED** — не проверено на этой комбинации.

| Проверка | 24.04 arm64 | 24.04 amd64 | 26.04 arm64 | 26.04 amd64 |
|---|---|---|---|---|
| Чистый официальный образ, SHA-256, boot | PASS | PASS | PASS | PASS |
| Базовые пакеты, TUN/netns/nft/WireGuard | PASS | PASS | PASS | PASS |
| Пакет/модуль `amneziawg` в репозиториях Ubuntu | FAIL (нет) | FAIL (нет) | FAIL (нет) | FAIL (нет) |
| Сборка модуля AmneziaWG под `linux-headers-$(uname -r)` + `modprobe` + link create | PASS | PASS | PASS | PASS |
| Сборка `amneziawg-tools`, `awg`/`awg-quick`, genkey/pubkey | PASS | PASS | PASS | PASS |
| Bundle rc.1: скачивание, SHA-256, `SHA256SUMS` | PASS | PASS | PASS | PASS |
| `check-config.sh` (positive + negative права/секрет) | PASS | PASS | PASS | PASS |
| `deploy.sh --version 0.1.0-rc.1 --bundle ... --activate` | PASS | PASS | PASS | PASS |
| systemd units active/enabled, `systemd-analyze verify` | PASS | PASS | PASS | PASS |
| `/live`, `/ready`, `/ready/runtime`, `/api/v1/node` (`smoke.sh`) | PASS | PASS | PASS | PASS |
| Collector `/healthz`, `/readyz`, `/api/v1/monitoring/status` | PASS | PASS | PASS | PASS |
| Probe → Collector доставка `probe-local-1` | PASS | PASS | PASS | PASS |
| mTLS: защищённый endpoint без cert/с operator cert/untrusted cert | PASS | PASS | PASS | PASS |
| Runtime capabilities: Mieru (`mieru`) | PASS | PASS | PASS | PASS |
| Runtime capabilities: Hy2 (`hy2`) | PASS | PASS | PASS | PASS |
| Runtime capabilities: VLESS+REALITY (`vless`) | PASS | PASS | PASS | PASS |
| Runtime capabilities: AmneziaWG adapter (`awg`) | PASS | PASS | PASS | PASS |
| `avari-cluster-updater verify-manifest` + tampered/bad-mode negative | PASS | PASS | PASS | PASS |
| `avari-cluster-updater check` (`up-to-date`) | PASS | PASS | PASS | PASS* |
| `avari-cluster-updater.timer` / service no-op | PASS | PASS | PASS | PASS |
| `avari-cluster-updater apply --version 0.1.0-rc.1 --force` | N/A | N/A | N/A | PASS |
| Upgrade `0.1.0-rc.0 → 0.1.0-rc.1` (schema 7→10) + rollback/mixed | PASS | UNVERIFIED | UNVERIFIED | UNVERIFIED |
| Сквозной клиентский data plane Direct (реальный трафик через клиент) | UNVERIFIED | UNVERIFIED | UNVERIFIED | UNVERIFIED |
| Каскад/Double Hop на Ubuntu VM | UNVERIFIED | UNVERIFIED | UNVERIFIED | UNVERIFIED |

`FAIL (нет)` для пакета `amneziawg` — это отсутствие штатного пакета в Ubuntu
24.04/26.04 на дату проверки (`apt-cache search amnezia` пуст, `modinfo
amneziawg` rc=1, `ip link add ... type amneziawg` — `Unknown device type`,
`modprobe` — module not found). После сборки из исходников (см. ниже) все
AWG-проверки на всех четырёх VM прошли. Это не дефект Avari, а обязательный
внерепозиторный шаг для Ubuntu (главный риск поддержки Ubuntu).

### Детали AmneziaWG

Пинованные исходники (те же, что проверялись ранее; SHA-256 проверен в VM):

- kernel module: `https://codeload.github.com/amnezia-vpn/amneziawg-linux-kernel-module/tar.gz/63ed35de3d3f135b17e8eae0b84949e7700303be`
  SHA-256 `e5c598f9dcfc8815a2fcce2a3557ae46456df2bcfd894287e0871f1220fbbd89`;
- tools: `https://codeload.github.com/amnezia-vpn/amneziawg-tools/tar.gz/ee0f0a9aa34ff0a0da4b3433b9512781cfe02843`
  SHA-256 `22438f231d39ea27e4bdc69707ec3103357f3cecc9ad3eecba18a61e5b39c9b9`.

Команды (выполнены на каждой VM; заголовки ядра установлены из Ubuntu repo):

```sh
apt-get install -y --no-install-recommends build-essential dkms \
  "linux-headers-$(uname -r)" git make gcc pkg-config libc6-dev libelf-dev \
  libmnl-dev libcap-dev
tar -xzf module.tar.gz -C /root/awg-src/module --strip-components=1
tar -xzf tools.tar.gz  -C /root/awg-src/tools  --strip-components=1
( cd /root/awg-src/module && make -j"$(nproc)" -C src module && \
  make -C src module-install && depmod -a )
modprobe amneziawg
ip link add dev avari_awg_test type amneziawg && ip link del avari_awg_test
( cd /root/awg-src/tools && make -j"$(nproc)" -C src && \
  make -C src WITH_WGQUICK=yes WITH_SYSTEMDUNITS=no install )
awg --version   # amneziawg-tools v3.1.20260812
```

Результат на всех четырёх VM: `module_build_rc=0`, `modprobe_after_build_rc=0`,
`awg_link_create=ok`, `module_src_sha_rc=0`, `tools_src_sha_rc=0`,
`awg_genkey_pubkey=ok`. `modules_install` печатает штатное предупреждение
`missing 'System.map' file. Skipping depmod`, после чего выполнен явный
`depmod -a`. Модуль загружается как `/lib/modules/<kernel>/updates/amneziawg.ko`
(`vermagic` соответствует ядру 6.8.0-155-generic и 7.0.0-48-generic).
Постоянного DKMS-пакета/подписи модуля для Secure Boot нет — после обновления
ядра модуль нужно пересобирать; на реальном VPS с Secure Boot это отдельный
эксплуатационный риск (UNVERIFIED).

Runtime-адаптер AWG проверен с созданным интерфейсом (`-interface
avari_awg_e2e`, синтетические ключи): `avari-runtime` стартует, `Recover`/
наблюдение через `awg show` проходит, `/runtime/v1/capabilities` возвращает
`{"version":1,"protocols":["awg"],"export":false}` (см. `awg-runtime-test.log`,
`awg-verify.txt`). Наблюдение: имя интерфейса в `-interface` должно
удовлетворять `^[A-Za-z0-9_]{1,15}$` (дефис в имени приводит к ошибке
`AWG interface observation or mutation failed`); это ограничение CLI runtime,
не Ubuntu; в runbook добавлено примечание.

### Детали deploy, mTLS и runtime

- `check-config.sh` с синтетическими `node.json`/`runtime.env`/`collector.env`/
  `probe.env` — `config check passed`; негативные кейсы (права `0644` на
  `node.json`, литерал `BOT_TOKEN=` в env) отклонены (`rc=1`).
- `deploy.sh` развернул `/usr/local/libexec/avari/releases/0.1.0-rc.1`,
  переключил `current`, установил units; все четыре сервиса
  `avari-runtime/node/collector/probe.service` — `active=enabled`;
  `systemd-analyze verify` — `verify_rc=0` (на 26.04 есть только
  предупреждения systemd о `CPUAccounting=` в системных xfs units, не наши
  units). Права конфигов сохраняются (`node.json 0640`, `runtime.env 0600`,
  collector/probe env `0640`, token-файлы `0600`).
- `smoke.sh`: `/live=204`, `/ready=204`, `/ready/runtime=204`,
  `/api/v1/node=200`, `/healthz=204`, `/readyz=204`,
  `/api/v1/monitoring/status=200` — PASS.
- `diagnose.sh`: `current=releases/0.1.0-rc.1` и все четыре сервиса active.
  Наблюдение: `diagnose.sh` проверяет `node_url/live` без `--cacert`, поэтому
  печатает TLS-ошибку и `node_live=000` при самоподписанном стенде (rc при этом
  0); на Ubuntu это не отличается от Debian и не влияет на `smoke.sh`,
  который передаёт CA.
- mTLS (на всех VM): публичный `/api/v1/node` без клиентского сертификата —
  `200` (так задумано); защищённый `/api/v1/operations/compat-probe` без
  сертификата — `403`, с operator-сертификатом — `404` (авторизация пройдена,
  операция не найдена), с неподписанным самоподписанным сертификатом — TLS
  alert `unknown ca`/`000`. `/api/v1/nodes` требует также сессию (401 без
  сессии), это не дефект mTLS.
- Runtime capabilities (JSON из Unix-сокета `.read` под observer UID 65533):
  последовательно Mieru → `["mieru"]`, +Hy2 → `["hy2","mieru"]`,
  +VLESS+REALITY → `["hy2","mieru","vless"]`, AWG adapter отдельно →
  `["awg"]`, `export:false`; observer не может писать в основной сокет
  (`observer_writer=DENIED`). Сквозной клиентский data plane (handshake и
  передача трафика через VLESS/Hy2/Mieru/AWG) на Ubuntu VM в этом прогоне не
  запускался — **UNVERIFIED**; проверены capabilities, запуск адаптеров и
  readiness `/ready/runtime` (последний проходит, в том числе с активными
  адаптерами). Каскад/Double Hop — **UNVERIFIED** (нужен отдельный VM-стенд с
  Entry/Exit и целевыми сервисами; вне объёма этой задачи).

### avari-cluster-updater

- `verify-manifest --public-key-file ... --in release-manifest.json --signature
  ...sig` — `manifest signature OK` (rc=0) на всех VM; подделанный manifest —
  `manifest signature verification failed` (rc=1); config с правами `0666` —
  `config must not be writable by group or others` (rc=1).
- `check --config config.json` (явный `manifest_url` релиза, `channel: rc`):
  `up-to-date current=0.1.0-rc.1 available=0.1.0-rc.1` (rc=0). На `u2604-amd64`
  один раз был transient `EOF` от `release-assets.githubusercontent.com`
  (внешняя сеть); сразу после этого `systemctl start
  avari-cluster-updater.service` с тем же конфигом завершился успешно
  (`up-to-date ...`, `ExecMainStatus=0`), см. `updater-service.txt`.
- `avari-cluster-updater.timer` включён и активен; no-op service запуск — PASS
  на всех VM.
- `apply --config ... --version 0.1.0-rc.1 --force` проверен на `u2604-amd64`:
  `DRY-RUN ...`, затем `deployed version=0.1.0-rc.1 ...`,
  `applied from=0.1.0-rc.1 to=0.1.0-rc.1`, rc=0 (PASS). На остальных трёх VM
  apply не запускался (UNVERIFIED, при необходимости повторяется).

### Upgrade/rollback `0.1.0-rc.0 → 0.1.0-rc.1` (Ubuntu 24.04 arm64)

Выполнено по методике [vm-upgrade-schema10-2026-12-22.md](evidence/vm-upgrade-schema10-2026-12-22.md)
на отдельной чистой Ubuntu 24.04.5 arm64 VM (ядро 6.8.0-155-generic); baseline
rc0 — локальная сборка из `1b1a71c` (+ collector/probe/auth текущей сборки),
rc1 — опубликованный bundle `v0.1.0-rc.1` (SHA сверен).

- baseline rc0: deploy, `/live`, `/ready`, `/ready/runtime` и Collector — PASS;
  схема `operations.db` = **7**; операция `op` создана через API
  (`AcceptedLocally`).
- остановка сервисов, консистентный backup `operations.db` (schema 7),
  `upgrade.sh --from 0.1.0-rc.0 --to 0.1.0-rc.1 --bundle bundle-new --activate`
  — rc=0; схема стала **10**, таблицы `profile_metadata` и `billing_payments`
  присутствуют, операция `op` сохранена (`{"operation_id":"op","status":"Applied"}`),
  `smoke.sh`/`diagnose.sh` PASS (`current=releases/0.1.0-rc.1`).
- mixed-version: старый `avari-node` 0.1.0-rc.0 на мигрированной БД завершился
  с `unsupported database version 10` (rc=1) — PASS.
- rollback `rollback.sh --from 0.1.0-rc.1 --to 0.1.0-rc.0 --no-systemd` +
  восстановление pre-upgrade backup БД: схема снова **7**, операция доступна,
  baseline smoke PASS, `current=releases/0.1.0-rc.0`.
- Итог: `rc0_baseline_schema7`, `upgrade_activate`, `rc1_upgrade_schema10`,
  `mixed_version_rejected`, `rc0_rollback_schema7` — все PASS.
  На остальных комбинациях (24.04 amd64, 26.04 amd64/arm64) upgrade не
  запускался — UNVERIFIED.

## Найденные отличия/ограничения и минимальные доработки

1. **`compat.json` не перечисляет Ubuntu.** В `0.1.0-rc.1` `supported_os`
   содержит только Debian 13 (amd64/arm64), хотя все проверенные сценарии
   прошли на Ubuntu 24.04 и 26.04. В ветке `work/ubuntu-check` добавлены
   записи Ubuntu 24.04/26.04 (amd64, arm64) в `supported_os` (это изменение
   для следующего релиза; подписанный manifest `v0.1.0-rc.1` не меняется).
2. **AmneziaWG в Ubuntu отсутствует как пакет.** Нужны `linux-headers-$(uname -r)`,
   `build-essential` и сборка пинованных исходников module/tools (команды выше);
   при обновлении ядра — пересборка. Рекомендация: добавить в runbook
   (сделано) и в идеале сопровождаемый DKMS-пакет/скрипт сборки. Без этого
   AWG Direct/Double Hop на Ubuntu не запустятся «из коробки» — это главный
   эксплуатационный блокер для turnkey-поддержки Ubuntu, но не блокер
   совместимости при документированной сборке (PASS на обоих ядрах).
3. **Имя AWG-интерфейса runtime:** только `[A-Za-z0-9_]{1,15}` (дефис
   запрещён); отмечено в runbook. Иначе runtime падает с общей ошибкой
   `AWG interface observation or mutation failed`.
4. **`diagnose.sh` и самоподписанный CA:** без `--cacert` показывает
   `node_live=000` и TLS-ошибку, хотя smoke с CA PASS. Не Ubuntu-специфично;
   можно добавить параметры CA/mTLS в diagnose (вне объёма данной ветки).
5. **Transient сеть GitHub** на одном из четырёх VM-прогонов (`updater check`
   EOF), успешный повтор через systemd service — не дефект Ubuntu.
6. **Harness-замечания (не продукт):** для корректных прогонов потребовалось
   исправить в тестовом harness DNS в QEMU slirp, отсутствие `/root/release`,
   `systemctl restart` runtime при добавлении Hy2, имя AWG-интерфейса без
   дефиса и выбор защищённого mTLS endpoint. Все артефакты harness и
   исправленных прогонов сохранены в evidence.

## Что не проверено (UNVERIFIED) и что нужно для закрытия

- Сквозной клиентский data plane Direct на Ubuntu (VLESS/Hy2/Mieru/AWG):
  нужен запуск `backend/scripts/lab/direct.sh` / клиентских бинарников
  (`xray`, `hytest`, `mitest`) внутри Ubuntu VM с сетевым namespace/маршрутами;
  в этом прогоне проверены только capabilities и запуск адаптеров.
- Каскад/Double Hop (Entry→2 Exit, split/failover/fail-closed) на Ubuntu:
  нужен VM-стенд из `backend/scripts/lab/cascade.sh` с Ubuntu-образом.
- Upgrade/rollback на Ubuntu 24.04 amd64 и 26.04 amd64/arm64 (проверено на
  24.04 arm64; методика и артефакты те же).
- `updater apply` на трёх комбинациях (проверено на 26.04 amd64).
- Реальные VPS/облака, внешний IPv4/IPv6, Secure Boot/подпись модуля AWG,
  перезагрузка VM и длительная эксплуатация; нагрузочные/временные параметры.
- Реальные профили/credentials/инфраструктура — намеренно исключены.

## Изменения в ветке

- `backend/packaging/release/compat.json` — добавлены Ubuntu 24.04/26.04
  (amd64, arm64) в `supported_os` (для следующего релиза; тег
  `v0.1.0-rc.1` не изменён).
- `_docs/development/release/e08-deployment-runbook.md` — раздел Ubuntu:
  зависимости, сборка AmneziaWG из исходников, ограничение имени AWG-интерфейса,
  ссылка на этот отчёт.
- `_docs/development/release/ubuntu-24-26-compatibility.md` и
  `_docs/development/release/evidence/ubuntu-24-26/` — отчёт и свидетельства.
