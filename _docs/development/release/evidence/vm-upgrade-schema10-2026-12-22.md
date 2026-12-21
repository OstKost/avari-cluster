# E08-S04 · VM-репетиция upgrade/rollback для Node storage schema 10 (billing ledger)

Дата: 2026-12-22. Статус: **PASS (финальный merged main `c4fcb04`; повторено на
`work/platform-release` merge `8d1116c`)**. Ранее ранняя репетиция на
кандидате `origin/feat/admin-mutations` @ `d2b75bf` также прошла PASS.

## Финальный код и окружение

- Финальный merged код: `origin/main` `c4fcb04` (merge PR #150: v6 `5546c64`,
  v7 `34c23c2`, v8 `c4fcb04`, Nodes reliability #149, release-tooling #153;
  теги `contracts/e06-v6/v7/v8` — предки main). Прогон выполнен на
  `work/platform-release` merge `8d1116c` (код идентичен `c4fcb04`, отличие
  только в `vm-upgrade-schema10-2026-12-22.md`).
- Baseline для rc0: `1b1a71c` (`0.1.0-rc.0`: Node/runtime/backup/membership;
  отсутствующие в baseline collector/probe/auth взяты из текущей сборки rc1,
  как в предыдущем E08-S04 отчёте).
- Образ VM: `lab-awg-verified.qcow2`, SHA-512
  `4322dbe8231716ab749915f7791196498d1f405e4b130e135347a5cc26014b142b20c334a27e632428e572d193d45cec2743eaace52e46b3599ceb92e57b97a0`
  (Debian 13 ARM64, QEMU/HVF, одноразовая VM).
- Сборка и запуск — из `work/platform-release` (main-ветка с v6/v7/v8,
  Nodes reliability и release-tooling); `compat.json` — schema 10.

## Команды

```sh
git fetch origin && git merge --no-edit origin/main
# HEAD = 8d1116c (merge c4fcb04 + локальный commit 080a3a9)

TMPDIR=/private/tmp GOCACHE=/private/tmp/avari-gocache \
  bash backend/scripts/lab/build-bundles.sh 1b1a71c /private/tmp/avari-bundles-final

python3 -B backend/scripts/lab/run.py \
  /Users/ostkost/avari-b0.rm0aTNMe/images/lab-awg-verified.qcow2 \
  --sha512 4322dbe8231716ab749915f7791196498d1f405e4b130e135347a5cc26014b142b20c334a27e632428e572d193d45cec2743eaace52e46b3599ceb92e57b97a0 \
  --release-bundle /private/tmp/avari-bundles-final/rc1 \
  --previous-bundle /private/tmp/avari-bundles-final/rc0 \
  --timeout 360
```

Результат: `Release upgrade/rollback VM OK` (exit 0).

## SHA-256 бинарников (финальная сборка)

`rc1` (`0.1.0-rc.1`, main `c4fcb04` / merge `8d1116c`):

```
2c7afdf2392c00001a5d9644b182728e461778a322789e8fcd3452964bf101f2  avari-node
6ee8e8c45e827f6fd9afbce9c4274d9a6f7dde0785c3c66c40c4a5cde47ca67d  avari-runtime
e8b0bcafd1a5e7656b1967519124e9f42742dffe0a128e01dc8ebb5eb054552f  avari-collector
8e6f6e391f9964580621c920689387ff78824bb785d581dfc452f1e37b3cf120  avari-probe
beef21252f28cdae8392f1fce009208b11dea368b7cf97420f792713c14c4cf5  avari-auth
58b0077d84123677957a57b6343628339d58e903c19a0baf62df20125c242f09  avari-backup
803982366997057d8fc8a38bbd18f87a77799eefef62e665972e39200156f83b  avari-membership
```

`rc0` (`0.1.0-rc.0`, baseline `1b1a71c`; collector/probe/auth — из rc1):

```
3d90f421de928e77f3daf0dd4898a1332f4f22b503ee0c63c6000956578b3dab  avari-node
1bcfe572db6b3845fec3e93687af2e4eddb9c3814049048e7ba2de80298e471a  avari-runtime
e8b0bcafd1a5e7656b1967519124e9f42742dffe0a128e01dc8ebb5eb054552f  avari-collector
8e6f6e391f9964580621c920689387ff78824bb785d581dfc452f1e37b3cf120  avari-probe
beef21252f28cdae8392f1fce009208b11dea368b7cf97420f792713c14c4cf5  avari-auth
2006083b112df164925296d2264581f917b5138de5298c89e5cc822c1eadc5af  avari-backup
d033adde068a3c647ea0e72f39435aa9b4c709ba55ea72edd5bd2dd7ad8a94de  avari-membership
```

## Фактический вывод VM (serial.log)

```
AVARI_UPGRADE SCHEMA_OLD 7
AVARI_UPGRADE SCHEMA_NEW 10
AVARI_UPGRADE OP_AFTER {"operation_id":"op","status":"Applied"}
AVARI_UPGRADE MIXED_REJECTED
AVARI_UPGRADE SCHEMA_ROLLBACK 7
AVARI_UPGRADE OP_ROLLBACK {"operation_id":"op","status":"Applied"}
AVARI_UPGRADE ROLLBACK_RESTORED
AVARI_DIRECT UPGRADE
```

## Что проверено сценарием

- Baseline `0.1.0-rc.0`: deploy/Node/runtime/Collector/Probe, baseline smoke,
  схема БД `operations.db` = **7**; создана реальная операция `op`
  (`AcceptedLocally`).
- Остановка сервисов и консистентный pre-upgrade backup БД (`rc0-operations.db`).
- `upgrade.sh --from 0.1.0-rc.0 --to 0.1.0-rc.1 --bundle bundle-new --activate`:
  миграция **schema 7 → 10**, наличие таблиц `profile_metadata` и
  `billing_payments`, операция `op` сохранена и читается через API
  (`{"operation_id":"op","status":"Applied"}`); `smoke.sh` и `diagnose.sh`
  PASS (`current=releases/0.1.0-rc.1`).
- Mixed-version: старый Node `0.1.0-rc.0` отвергает мигрированную БД v10
  (`unsupported database version 10`) → `MIXED_REJECTED`.
- Rollback `rc1 → rc0`: `rollback.sh --from 0.1.0-rc.1 --to 0.1.0-rc.0`,
  восстановление согласованной pre-upgrade БД; схема снова **7**, операция
  `op` доступна (`{"operation_id":"op","status":"Applied"}`), baseline smoke
  PASS → `ROLLBACK_RESTORED`.

## Свидетельства и compat

- `backend/packaging/release/compat.json` обновлён: `node_storage_schema: 10`,
  пары `0.1.0-rc.0→0.1.0-rc.1` (upgrade/rollback verified) и
  `0.1.0-rc.1→0.1.0-rc.0` (rollback verified) со ссылкой на этот отчёт;
  same-artifact synthetic оставлен.
- Бинарники: `/private/tmp/avari-bundles-final/{rc0,rc1}`; raw serial log:
  `/private/tmp/vm-upgrade-schema10-final-work/serial.log`.
- Ранняя репетиция на `d2b75bf` (до финального merge): `rc1 avari-node`
  `3089e1c1…da6fd`, тот же PASS; финальные SHA выше относятся к `c4fcb04`.
