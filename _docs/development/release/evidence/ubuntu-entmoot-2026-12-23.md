# Ubuntu 26.04 на Entmoot: фактическая проверка квалификации (2026-12-23)

Статус: **частичная проверка выполнена; решением владельца 2026-12-23
Ubuntu-серверы разрешены, включая публичные Entry/Exit; обнаруженные ограничения
исправляются в процессе.** Проверены хост Ubuntu 26.04.1 LTS amd64 и синтетическое
развёртывание Avari Cluster `1.1.0` на `Entmoot` в режиме Direct-only exclusive.
Все данные синтетические; реальные адреса, hostname, credentials, токены и ключи
в отчёт не включены. Исходные логи и резервная копия legacy-стека остались на
хосте вне репозитория под `/root/entmoot-qualification/` (каталог `0700`, не
коммитится).

Основание: решение владельца 2026-12-23 — разрешить использование и
эксперименты на Ubuntu 24.04/26, включая Entmoot, с фиксацией фактических
свидетельств вместо абсолютного запрета; Entmoot остаётся Direct-only
exclusive и не является Entry.

## Окружение (синтетические имена)

- Узел: `Entmoot` (тестовый Direct-only exclusive узел).
- ОС: Ubuntu 26.04.1 LTS (Resolute Raccoon), `VERSION_ID=26.04`.
- Ядро/архитектура: `7.0.0-43-generic`, `x86_64` (`amd64`), KVM VM, 2 vCPU.
- systemd: `259 (259.9-0ubuntu0.1)`.
- Ресурсы: 1642 MiB RAM, swap отсутствует, диск 40G (свободно ~33–34G).
- EFI/Secure Boot: EFI-переменные недоступны (`/sys/firmware/efi`
  отсутствует), `mokutil --sb-state`: `EFI variables are not supported on this
  system`; хост работает без Secure Boot.
- Существовавший legacy-стек до работ: standalone Direct-only exclusive
  (`avari-server-gate 1.1.5`, mita, Hysteria 2, AWG `awg0`), 1 пользователь,
  4 AWG-пира; UFW/nftables active; Docker установлен, контейнеров нет.
  443/tcp legacy-правило оставалось в firewall при неактивном Xray.
- После работ legacy-стек восстановлен: те же 4 сервиса active/enabled,
  `avari-server-gate` API отвечает, 1 пользователь и 4 AWG-пира на месте;
  синтетические сервисы, конфиги, state и systemd units удалены.

## Версия и артефакты

- Репозиторий/commit: `efaf9188490b70af446da9e3d828635d5544708a` (`main`),
  релиз `1.1.0`.
- Bundle `avari-1.1.0-linux-amd64.tar.gz`: SHA-256
  `755b8c4552fb33748480b7194cfc251eae40b696dcebcfc2c5175402196b95f6`;
  совпал с `release-manifest.json`, внутренний `SHA256SUMS` — все компоненты OK.
- Baseline bundle `avari-0.1.0-rc.4-linux-amd64.tar.gz`: SHA-256
  `56866ba6ec108e20eebc1c1ecc107546c7e3aebbd010b314c81014a408e1515a`;
  совпал с `release-manifest.json`, внутренний `SHA256SUMS` — OK.
- Пакеты Ubuntu (фактические): `amneziawg 1.0.20210914-0~202609140833+ee0f0a9~ubuntu26.04.1`,
  `amneziawg-dkms 1.0.0-0~202611131435+63ed35d~ubuntu26.04.1`,
  `amneziawg-tools 1.0.20210914-0~202609140833+ee0f0a9~ubuntu26.04.1`,
  `dkms 3.2.2-1ubuntu1`, `nftables 1.1.6-1`, `iproute2 6.19.0-1ubuntu1.1`,
  `openssl 3.5.5-1ubuntu3.8`, `wireguard-tools 1.0.20250521-1ubuntu1`,
  `curl 8.18.0-1ubuntu2.9`, `sqlite3 3.46.1-9ubuntu0.3`, `ufw 0.36.2-9build1`,
  `docker.io 29.1.3-0ubuntu4.1`; `age` не установлен (для `avari-backup` не
  требовался, использован бинарник из bundle).
- Локальные release-скрипты/packaging: из `backend/scripts/release` и
  `backend/packaging` commit `efaf918`; устанавливались по runbook в
  `/usr/local/libexec/avari/` только на время эксперимента и затем удалены.

## Безопасность и изменения на Entmoot

1. До работ снята резервная копия legacy-стека (`/etc/avari-server-gate`,
   `/etc/mita`, `/etc/hysteria`, `/etc/amnezia`, `/etc/wireguard`, `/etc/ufw`,
   `/etc/cv2`, `/etc/avari-vless`, `/var/lib/avari-server-gate`,
   `/usr/local/bin/avari-server-gate`, `/root/avari-direct-backups`, `/root/awg`
   и systemd unit-файлы) в `/root/entmoot-qualification/legacy-backup-20261223T185803Z.tar.gz`,
   SHA-256 `b3c8a3fb53b9315997a53d7fff76bf7428915e3d64aa3cfc31d16fb67de4c5db`.
   Копия также сохранена локально вне репозитория (0600, не коммитится).
2. Перед развёртыванием синтетического стека legacy `avari-server-gate.service`
   остановлен и замаскирован по процедуре `packaging/systemd/README.md` (unit
   был локальным в `/etc/systemd/system`, поэтому сначала сохранён вне пути
   systemd, затем освобождено имя и выполнено `systemctl mask`). `mita`,
   `hysteria-server` и `awg-quick@awg0` продолжали работать и обслуживать
   legacy-профили.
3. Синтетический стек слушал только loopback: Node `127.0.0.1:29443`,
   gRPC `127.0.0.1:29444`, Mieru `127.0.0.1:24445`, Hy2 `127.0.0.1:24443`,
   Collector `127.0.0.1:8091`. Публичные порты и firewall не менялись.
   AWG-адаптер проверялся на временном интерфейсе `avari_awg_qual` с
   синтетическим ключом и был удалён после проверки.
4. Выполнялись только обратимые операции: `maintenance pause` перед backup,
   upgrade и rollback; backup/restore базы; перезагрузка хоста с последующей
   проверкой и восстановлением legacy-стека.
5. **Изменение на Entmoot, оставленное после работ:** после перезагрузки
   выяснилось, что legacy `hysteria-server` не может прочитать сертификат
   (`/etc/cv2/tls/entmoot/fullchain.pem: permission denied`), потому что каталог
   `/etc/cv2/tls/entmoot` имел группу `root:root` (`0750`), хотя unit запускает
   сервис с `SupplementaryGroups=cv2-cert`. Выполнено `chgrp cv2-cert
   /etc/cv2/tls/entmoot`; после этого legacy Hy2 поднялся и активен. Это
   существовавший до работ дефект, проявившийся после reboot. Старый unit
   `avari-server-gate.service` восстановлен; новые unit-файлы
   `avari-auth/bot/cluster-updater` также удалены.
6. После восстановления: `check-host.sh` показывает `ABSENT` для новых
   `avari-{node,runtime,collector,probe,auth}.service`; legacy
   `avari-server-gate`, `mita`, `hysteria-server`, `awg-quick@awg0` —
   active/enabled; failed units — 0.

## Матрица проверок

Обозначения: **PASS** — проверено с фактическим выводом; **PASS\*** — проверено
с оговоркой/ограничением; **SKIPPED/N/A** — не проверялось или неприменимо для
Direct-only exclusive с указанной причиной; **PENDING** — не завершено.

| Пункт чек-листа | Результат | Фактическое свидетельство |
|---|---|---|
| 1.1 ОС, ядро, arch, systemd | PASS | `Ubuntu 26.04.1 LTS`, `Linux 7.0.0-43-generic x86_64`, systemd `259 (259.9-0ubuntu0.1)` |
| 1.2 Обязательные утилиты | PASS | `check-host.sh`: OK для `nft`, `ip`, `awg`, `wg`, `openssl`, `tar`, `sha256sum`, `curl`, `ss`, `sqlite3` |
| 1.3 `nft list ruleset` и сохранение правил после reboot | PASS | `nft ruleset readable`; после reboot live ruleset содержит UFW/nft цепочки и разрешённые порты (IPv4/IPv6) |
| 1.4 `systemd-analyze verify` для units Avari | PASS | `verify_rc=0`; предупреждения только у системных `xfs_scrub_all.service`, `system-xfs_scrub.slice`, `rc-local.service` (не Avari) |
| 1.5 Сторонние репозитории/пакеты | PASS* | Подключён только Amnezia PPA `resolute`; установленные `amneziawg*` совместимы с ядром, модуль собран DKMS. Docker/UFW стоят, конфликтов с ядром/утилитами не наблюдалось; полный аудит всех репозиториев не проводился |
| 2.1 AmneziaWG: модуль/DKMS | PASS | `lsmod`: `amneziawg 135168 0`; `modinfo`: `/lib/modules/7.0.0-43-generic/updates/dkms/amneziawg.ko.zst`, version `3.1.20261113-02`; `modprobe amneziawg` rc=0; `dkms status`: `amneziawg/1.0.0, 7.0.0-43-generic, x86_64: installed` |
| 2.2 DKMS после обновления ядра и reboot | PASS* / SKIPPED | После reboot модуль снова загружен, `dkms status` — installed (reboot PASS). Обновление ядра/пересборка под новое ядро не выполнялись (нового ядра не устанавливали) — SKIPPED |
| 2.3 Secure Boot / подпись модуля | SKIPPED/N/A | EFI/Secure Boot отсутствует (`EFI variables are not supported`, `/sys/firmware/efi` нет); подпись MOK не настраивалась и не проверялась; на хостах с Secure Boot требуется отдельная проверка |
| 2.4 Создание/удаление AWG интерфейса, `ip rule`, nft | PASS | Временный `avari_awg_qual` создан (`ip link add ... type amneziawg` rc=0), `awg setconf` rc=0, `awg showconf` (PrivateKey redacted), адрес `10.97.0.1/24`, интерфейс удалён; `ip rule` — только стандартные 0/32766/32767; конфликтов с `awg0`/nft нет |
| 3.1 Systemd: отдельные UID, capabilities, sandbox | PASS | `avari-runtime` active, `CapabilityBoundingSet=cap_chown cap_net_bind_service cap_net_admin`, `CapEff=0x1401`, `NoNewPrivs=1`; `avari-node/collector/probe` — отдельные UID, `CapabilityBoundingSet=`, `CapEff=0`, `NoNewPrivs=1`; у всех `ProtectSystem=strict`, `PrivateTmp=yes` |
| 3.2 Права state/сокетов, Vault-ключ, конфиги | PASS | State-каталоги `0700`; сокеты `0600`; `/etc/avari-runtime/key` `0600 root:root` вне state; `node.json` `0640 root:avari-node`; `runtime.env` `0600`; collector/probe env `0640`, токены `0600` |
| 3.3 Отказ runtime при небезопасных правах/втором писателе/конфликте listener | PASS* | `neg-unsafe-state`: `unsafe runtime directory` rc=1; `neg-unsafe-key` (0644): `unsafe vault key file` rc=1; `neg-second-writer`: `runtime state writer unavailable` rc=1; конфликт с Node `29443/tcp` и Hy2 `8443/udp` (legacy hysteria): `bind: address already in use` rc=1. Наблюдение: второй Mieru-listener на тот же TCP-порт `24445` в 5-секундном тесте не был отвергнут (вероятно `SO_REUSEPORT` в библиотеке) — требует отдельного разбора; для Node/Hy2 конфликт отклоняется |
| 3.4 AppArmor | PASS* | AppArmor active: 187 профилей, 111 enforce; отказов для Avari-процессов нет; в `journalctl -k` только несвязанные `DENIED` профиля `who` на `/etc/nsswitch.conf` и `/etc/passwd`. Собственного AppArmor-профиля Avari нет, сервисы работают unconfined |
| 4.1 Матрица портов | PASS* | Legacy UFW/nft: default deny incoming IPv4/IPv6, forward drop; разрешены `22/tcp`, `28443/tcp` (mita), `8443/udp` (Hy2), `51820/udp` (AWG), `443/tcp` (legacy правило, Xray inactive). Синтетический Avari Cluster слушал только loopback-порты и не открывал публичные порты |
| 4.2 SSH 22/tcp безусловно + внешний доступ | PASS | Live nft (IPv4 и IPv6): `tcp dport 22 ... accept` без ограничения по saddr; SSH с внешней рабочей машины работал до/после reboot и после восстановления legacy-стека |
| 4.3 Default-deny, IPv4/IPv6 | PASS | `chain INPUT policy drop` в `ip filter` и `ip6 filter`; лишние публичные порты не открывались; после reboot правила на месте |
| 4.4 443/TCP, Hy2/AWG, ACME/webmail | SKIPPED/N/A | Entmoot — Direct-only exclusive, не Entry/Web/Moria; веб/ACME/webmail и Mieru Exit 8444 на хосте не поднимались. Legacy 443/tcp правило оставлено без изменений |
| 4.5 Docker не обходит nftables | SKIPPED | Docker установлен, контейнеров и пользовательских сетей нет; цепочки DOCKER присутствуют, `FORWARD policy drop`. Проверка с реально запущенным контейнером не выполнялась |
| 5.1 Direct-протоколы | PASS* / SKIPPED | Runtime capabilities: Mieru — `{"protocols":["mieru"]}`, Mieru+Hy2 — `{"protocols":["hy2","mieru"]}`, AWG-адаптер — `{"protocols":["awg"]}`; VLESS-флаги отклонены: `VLESS + REALITY is disabled` rc=1. Реальный клиентский data plane (handshake/трафик) не запускался — SKIPPED (синтетические capabilities/запуск адаптеров проверены) |
| 5.2 Cascade (failover, cooldown, manual, fail-closed) | SKIPPED/N/A | Entmoot Direct-only exclusive, cascade-config отсутствует, Entry/Exit-стенд не разворачивался; на Ubuntu multi-node cascade не проверялся |
| 5.3 Domain-suffix split и DNS | SKIPPED/N/A | Не применяется к Direct-only exclusive в этом прогоне; отдельный DNS/cascade-стенд не запускался |
| 5.4 `ApplyCascade`/`ObserveCascade` | SKIPPED/N/A | Каскадов на узле нет; API-сценарий не проверялся |
| 5.5 Runtime restart, SIGKILL, reboot | PASS* | `systemctl restart avari-runtime` — Node остался active, `/ready/runtime=204`; `kill -9` runtime и node — systemd перезапустил (NRestarts=1), во время перезапуска `/ready/runtime=503` (fail-closed readiness), затем `204`, smoke PASS, операция `op` Applied; reboot — все 4 сервиса auto-start, module reload, UFW persist, op Applied, smoke PASS, caps `["hy2","mieru"]`. Идемпотентность дублей операций отдельно не проверялась |
| 5.6 Секреты не в логах/API/снапшотах | PASS* | Сканирование journal Avari: 0 вхождений probe/API token и `PRIVATE KEY`; права ключей/конфигов проверены; synthetic backup stage не содержит Vault-ключ. Исчерпывающий аудит всех temp/snapshot-файлов не проводился |
| 6.1 `deploy.sh`, `smoke.sh`, `diagnose.sh`, `check-config.sh` | PASS* | `check-config.sh` positive → `config check passed`; negative badperm rc=1, badsecret rc=1; deploy baseline rc.4 и upgrade 1.1.0 — rc=0; `smoke.sh` все 8 проверок PASS; `diagnose.sh` rc=0. Проверка выполнена на существующем хосте с legacy-стеком (не на чистой VM); для самоподписанного CA `smoke.sh`/`diagnose.sh` запускались с `CURL_CA_BUNDLE` |
| 6.2 Upgrade/rollback по accepted pair + pre-upgrade backup | PASS | `maintenance pause` → `avari-backup create` → `upgrade.sh --from 0.1.0-rc.4 --to 1.1.0 --dry-run` (rc=0) → `--activate` (rc=0) → `release-after-verification`, start runtime, `resume-node` (`verified 1 local owner profiles`); schema 10 без изменений, `op` Applied, smoke/diagnose PASS. Rollback `1.1.0 -> 0.1.0-rc.4` с восстановлением consistent pre-upgrade `operations.db` из staged backup: schema 10, `op` Applied, smoke PASS |
| 6.3 `avari-backup` включает `admin.db`, restore в изолированный каталог | PASS* | `avari-backup -mode create` rc=0, архив 461K, SHA-256 `a5d9548efc421873c9ebb782a4489b74876cba99ff0e9a3719a3b2ff472cf0e8`; `stage` rc=0: в дереве `node/admin.db` (90112), `node/operations.db`, `node/auth.db`, `node/trust.db`, `node/node.id`, `runtime/mieru.db`, карантинные отметки. Ограничение same-host/quarantine остаётся в силе; `compare-current` и восстановление на новом адресе не проверялись |
| 6.4 24-часовой soak | PENDING | Выполнен короткий 180-секундный soak: 88/88 проб `/healthz`, availability 100.00%, latency avg 6.8 ms, max 11 ms; PID/`NRestarts=0` без изменений; память стабильна; OOM/panic 0; ошибок Avari-сервисов в окне 0; Probe `probe-local-1` `Up/Fresh`. 24-часовой soak не завершён (см. ниже) |
| 6.5 Обновление ядра | SKIPPED | Плановое обновление ядра/пересборка DKMS под новое ядро не выполнялись; отдельный риск для Ubuntu |

## Ключевые фактические выводы команд

`check-host.sh` (сокращённо):

```text
id=ubuntu version=26.04 name=Ubuntu 26.04.1 LTS
Linux 7.0.0-43-generic x86_64
systemd 259 (259.9-0ubuntu0.1)
OK nft: /usr/sbin/nft
OK ip: /usr/sbin/ip
OK awg: /usr/bin/awg
OK wg: /usr/bin/wg
OK openssl: /usr/bin/openssl
OK tar: /usr/bin/tar
OK sha256sum: /usr/bin/sha256sum
OK curl: /usr/bin/curl
OK ss: /usr/bin/ss
OK sqlite3: /usr/bin/sqlite3
amneziawg/1.0.0, 7.0.0-43-generic, x86_64: installed
nft ruleset readable
```

AmneziaWG/DKMS и Secure Boot:

```text
modprobe_rc=0
filename: /lib/modules/7.0.0-43-generic/updates/dkms/amneziawg.ko.zst
version: 3.1.20261113-02
vermagic: 7.0.0-43-generic SMP preempt mod_unload modversions
amneziawg/1.0.0, 7.0.0-43-generic, x86_64: installed
awg_link_create=ok; setconf_rc=0; awg_interface_up=ok; удалён после проверки
EFI variables are not supported on this system
```

Runtime capabilities (observer UID 65533, Unix socket):

```json
{"version":1,"protocols":["mieru"],"export":false}
{"version":1,"protocols":["hy2","mieru"],"export":false}
{"version":1,"protocols":["awg"],"export":false}
```

VLESS negative и security negative:

```text
vless_rc=1: VLESS + REALITY is disabled
neg-unsafe-state rc=1: unsafe runtime directory
neg-unsafe-key rc=1: unsafe vault key file
neg-second-writer rc=1: runtime state writer unavailable
neg-conflict-listener rc=1: bind: address already in use (127.0.0.1:29443)
neg-conflict-hy2 rc=1: bind: address already in use (127.0.0.1:8443)
observer_writer=DENIED [Errno 13] Permission denied
```

Systemd/права процесса:

```text
avari-runtime.service active=active enabled=enabled
CapabilityBoundingSet=cap_chown cap_net_bind_service cap_net_admin
CapEff: 0000000000001401; NoNewPrivs: 1
avari-node.service active=active enabled=enabled; User=avari-node; CapEff=0
avari-collector.service active=active enabled=enabled; CapEff=0
avari-probe.service active=active enabled=enabled; CapEff=0
700 root:root /var/lib/avari-runtime
700 avari-node:avari-node /var/lib/avari-node
600 root:root /etc/avari-runtime/key
600 avari-node:root /run/avari-runtime/runtime.sock
```

Firewall после reboot:

```text
chain INPUT { type filter hook input priority filter; policy drop; }
tcp dport 22 ... accept
tcp dport 28443 ... accept
udp dport 8443 ... accept
udp dport 51820 ... accept
tcp dport 443 ... accept
(те же правила в ip6 filter; forward policy drop)
```

Upgrade/rollback и backup:

```text
instance: 0.1.0-rc.4 -> 1.1.0 (schema 10, operation op Applied)
DRY-RUN deploy version=1.1.0 ...
deployed version=1.1.0 release_dir=//usr/local/libexec/avari/releases/1.1.0
release-after-verification: Start runtime separately. Node remains paused until resume-node.
resume-node: verified 1 local owner profiles
rollback: rolled back 1.1.0 -> 0.1.0-rc.4; restored staged pre-upgrade operations.db
schema 10; op Applied; smoke_after_rollback_rc=0
backup stage tree includes: node/admin.db, node/operations.db, node/auth.db, node/trust.db, node/node.id, runtime/mieru.db
```

Maintenance fail-closed:

```text
pause_rc=0; node=inactive; runtime=inactive; node-paused present
release-after-verification: Start runtime separately. Node remains paused until resume-node.
resume-node без runtime: rc=3; node=inactive; runtime=inactive; node-paused=present
после systemctl start avari-runtime: resume-node rc=0; verified 1 local owner profiles
```

SIGKILL/reboot:

```text
restart runtime: rt_active=active, node_active=active, ready_runtime=204
SIGKILL runtime: Result=signal, ExecMainStatus=9, NRestarts=1 (после RestartSec), ready_runtime=503 -> 204
SIGKILL node: Result=signal, ExecMainStatus=9, NRestarts=1, smoke PASS, op Applied
reboot: 4 Avari units active=enabled, awg module loaded, dkms installed, ufw active,
        ready_runtime=204, caps ["hy2","mieru"], op Applied, legacy services restored later
```

Короткий soak (180 с):

```json
{"target":"https://localhost:29443/healthz","samples":88,"ok":88,"availability_percent":100.00,"latency_avg_ms":6.8,"latency_max_ms":11,"failover_seconds":null}
```

## Что не проверено / ограничения / блокеры

- **Публичный Entry/Exit не заявляется.** Для такого заявления ещё нужны:
  24-часовой soak; сквозной клиентский data plane Direct (AWG/Hy2/Mieru);
  каскад/Double Hop на Ubuntu (Entry→2 Exit, split/failover/fail-closed,
  `ApplyCascade`/`ObserveCascade`); проверка на чистой VM/новом хосте, а не
  только на существующем с legacy-стеком; Secure Boot/MOK; обновление ядра с
  пересборкой DKMS; сосуществование Docker/контейнеров с nftables; публичные
  web/ACME/webmail-порты и роли Moria; отдельная проверка Ubuntu 24.04.
- **Ubuntu 24.04 в этом прогоне не проверялась** (Entmoot — 26.04). Не
  переносить результаты 26.04 на 24.04 без отдельного evidence.
- **24-часовой soak — PENDING.** Короткий soak занял 180 с на синтетическом
  loopback-стенде. Для завершения 24h soak на тестовом Ubuntu-хосте:
  1) развернуть/оставить `avari-runtime/node/collector/probe` с синтетическим
     Direct-стендом (Mieru+Hy2 и/или AWG, `check-config.sh` PASS) и
     Probe→Collector;
  2) не менее 24 часов снимать `/healthz`, `/ready/runtime`,
     `/api/v1/monitoring/status`, `MemoryCurrent`, `NRestarts`, `free -m`,
     `journalctl -p err`, `journalctl -k` (OOM/panic), `systemctl --failed`;
  3) зафиксировать в evidence дату начала/конца, версии bundle/ядра, число
     проб/доступность, max RSS, 0 OOM/panic и отсутствие деградации Probe;
  4) следить за памятью (на хосте 1.6 GiB RAM, swap отсутствует).
- **Изменения на Entmoot:** synthetic-стек остановлен и удалён; legacy-стек
  восстановлен; оставлен только минимальный фикс `chgrp cv2-cert
  /etc/cv2/tls/entmoot` для восстановления legacy Hy2 после reboot. Каталог
  `/root/entmoot-qualification/` (логи, backup, bundle, staged backup)
  оставлен на хосте вне репозитория для аудита; в нём есть legacy backup с
  секретами, каталог `0700`, в git не входит.
- `smoke.sh`/`diagnose.sh` при самоподписанном CA требуют `CURL_CA_BUNDLE` или
  системного доверия к CA (в публичной эксплуатации сертификат доверенный);
  это не Ubuntu-специфично.
- Наблюдение по Mieru listener на порту `24445`: второй экземпляр в коротком
  тесте смог открыть listener; перед заявлением полной защиты от конфликтующих
  listener стоит проверить, является ли это намеренным `SO_REUSEPORT` поведением
  библиотеки Mieru.
