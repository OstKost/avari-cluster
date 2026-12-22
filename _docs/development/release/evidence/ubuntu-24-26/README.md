# Evidence: Avari Cluster 0.1.0-rc.1 на Ubuntu 24.04 LTS / 26.04 LTS

Дата: 2026-12-22. Только синтетические данные; реальные credentials/серверы не
использовались. Отчёт: [ubuntu-24-26-compatibility.md](../../ubuntu-24-26-compatibility.md).

## Состав

- `host/environment.txt` — хост (macOS arm64, QEMU 11.2.0, Go 1.27.5, Python
  3.14.7), ветка/база (`work/ubuntu-check`, `9d9ca4c` = `v0.1.0-rc.1`).
- `host/image-checksums.txt`, `host/image-SHA256SUMS-excerpts.txt`,
  `host/image-download.log` — официальные Ubuntu cloud images и сверка SHA-256
  с `noble-SHA256SUMS`/`resolute-SHA256SUMS`.
- `host/release-manifest.json`, `host/release-manifest.json.sig` — manifest
  GitHub Release `v0.1.0-rc.1` (артефакты amd64/arm64, SHA-256).
- `harness/` — тестовый harness прогона (`provision.sh` для baseline,
  `provision-upgrade.sh` для upgrade/rollback, `mkrun.py`/`runvm.py`/
  `server.py` QEMU/asset server; содержит только синтетические пути/ключи).
- `<run>/checks.tsv` — итоговые проверки; `<run>/final.log` — полный лог VM;
  остальные файлы — исходные логи/JSON/выводы команд (`os.txt`,
  `pkg-versions.txt`, `pkg-policy.txt`, `apt-search-amnezia.txt`,
  `capabilities.txt`, `awg-*.log/txt`, `release-download.txt`,
  `check-config*.log`, `deploy.log`, `smoke*.log`, `diagnose*.log`,
  `probe-status.json`, `systemd.txt`, `mtls.txt`, `runtime-caps-*.json`,
  `runtime-perm.txt`, `protocols.txt`, `updater-*.log/txt/json`,
  `service-units-verify.log`, `perms.txt`, `listeners.txt`, `journal.txt`).

## Прогоны

| Каталог | ОС / arch / ядро | Что выполнено | checks.tsv |
|---|---|---|---|
| `u2404-arm64/` | Ubuntu 24.04.5 LTS, arm64, 6.8.0-155-generic | baseline deploy/HTTP/Collector/Probe/mTLS/runtime caps/updater | все PASS (`updater_apply_force` SKIPPED) |
| `u2604-arm64/` | Ubuntu 26.04.1 LTS, arm64, 7.0.0-48-generic | то же | все PASS (`updater_apply_force` SKIPPED) |
| `u2404-amd64/` | Ubuntu 24.04.5 LTS, amd64, 6.8.0-155-generic | то же | все PASS (`updater_apply_force` SKIPPED) |
| `u2604-amd64/` | Ubuntu 26.04.1 LTS, amd64, 7.0.0-48-generic | то же + `updater apply --force` | все PASS, кроме `updater_check` (transient EOF release-assets.githubusercontent.com; сразу после этого `avari-cluster-updater.service` выдал `up-to-date current=0.1.0-rc.1 available=0.1.0-rc.1`, см. `updater-service.txt`; `updater_apply_force` PASS) |
| `u2404-arm64-upgrade/` | Ubuntu 24.04.5 LTS, arm64, 6.8.0-155-generic | baseline rc0 + upgrade rc0→rc1 (schema 7→10) + mixed + rollback rc1→rc0 (schema 7) | все 5 PASS |

Примечание по `runtime-caps-awg.json`: в arm64-прогонах этот файл не выгружался
отдельно (upload list был дополнен перед amd64-прогонами); JSON
`{"version":1,"protocols":["awg"],"export":false}` и `awg_caps_rc=0` есть в
`u240{4,6}04-arm64/awg-runtime-test.log`, а `awg show public-key/allowed-ips`
— в `awg-verify.txt`. В amd64-прогонах `runtime-caps-awg.json` присутствует
отдельным файлом.

## Команды запуска (хост)

```sh
# VM создаётся из официального cloud image (qcow2 overlay) + NoCloud seed.
python3 harness/mkrun.py --run-id u2404-arm64 --osrel 24.04 --arch arm64 \
  --ssh-port 2211 --mem 4096 --smp 2 --disk-size 10G
python3 harness/runvm.py u2404-arm64
# аналогично: u2604-arm64 (26.04/arm64/2212), u2404-amd64 (24.04/amd64/2221,
# TCG, --smp 4 --timeout 3000), u2604-amd64 (26.04/amd64/2222, TCG,
# --smp 4 --timeout 3000 --do-apply).
python3 harness/mkrun.py --run-id u2404-arm64-upgrade --osrel 24.04 --arch arm64 \
  --provision upgrade --ssh-port 2231 --mem 2048 --smp 2 --disk-size 10G --timeout 2400
python3 harness/runvm.py u2404-arm64-upgrade
```

Внутри VM `provision.sh` / `provision-upgrade.sh` монтируют seed, настраивают
DNS, устанавливают пакеты, собирают AmneziaWG, разворачивают release
`0.1.0-rc.1` (bundle скачивается с хоста по HTTP после проверки SHA-256
относительно `release-manifest.json`; в upgrade также проверяется rc0 SHA-256),
запускают проверки и выгружают логи на хост.

## Ключевые SHA-256

- Образы Ubuntu — см. `host/image-checksums.txt`.
- Release bundle `0.1.0-rc.1`: arm64
  `32535cd8e28cdf1d77a00ad9a0296714f4d58caa5236712a44bc7ff9b806b724`,
  amd64 `14219161c5c80fdabbe59b6098f3d8e3907ddbdc9358a0722c99eb93ee2cfe1d`.
- Исходники AmneziaWG (module `63ed35de…`, sha256
  `e5c598f9dcfc8815a2fcce2a3557ae46456df2bcfd894287e0871f1220fbbd89`; tools
  `ee0f0a9a…`, sha256
  `22438f231d39ea27e4bdc69707ec3103357f3cecc9ad3eecba18a61e5b39c9b9`) —
  проверены `sha256sum -c` в VM (`awg-download.log`).
- Бинарники rc.1 в `diagnose*.log`: amd64 `avari-node`
  `b6d2e2d4d57cde3cc581b4e0f35193e72a097b4d9a9126252ffa70312f5744ad`;
  arm64 `avari-node`
  `4b03ec6ec5c6f997587d5346ac7e42816a6db3be0a7667a22be05eb6a103a63c`.

## Известные особенности чтения свидетельств

- `check-config-badsecret.log` — ожидаемый негативный тест (в тестовом файле
  синтетический литерал `BOT_TOKEN=...`; значение не выводится).
- `awg-verify.txt` содержит только публичный ключ и `showconf` с
  замаскированным `PrivateKey = <redacted>`.
- `u2604-amd64/updater-check.log` — transient `EOF` при скачивании manifest с
  `release-assets.githubusercontent.com`; подтверждение успешного повтора —
  `u2604-amd64/updater-service.txt` (`up-to-date`, `ExecMainStatus=0`).
- В `final.log` удалены NUL-байты, попавшие из tee-вывода тестового harness;
  содержимое остальных логов — как на VM.
