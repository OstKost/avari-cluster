# E08-S04 · VM-репетиция upgrade/rollback для Node storage schema 10 (billing ledger)

Дата: 2026-12-22. Статус: **PASS (ранняя VM-репетиция на кандидате
`origin/feat/admin-mutations` @ `d2b75bf`)**. Финальный merged SHA v7/v8 ещё
не опубликован; после merge требуется подтверждение на финальном коммите и
обновление `compat.json`/evidence (см. «Остаётся»).

## Кандидат и окружение

- Кандидат кода: `origin/feat/admin-mutations` @
  `d2b75bf` (merge `origin/main` в `feat/admin-mutations`; содержит полный
  v6+v7+v8, `node_storage_schema: 10`, `billing_payments` в Node storage).
  Billing-фикс OpenAPI схему БД не меняет.
- Baseline для rc0: `1b1a71c` (`0.1.0-rc.0`: Node/runtime/backup/membership;
  отсутствующие в baseline collector/probe/auth взяты из текущей сборки rc1,
  как в предыдущем E08-S04 отчёте).
- Образ VM: `lab-awg-verified.qcow2`, SHA-512
  `4322dbe8231716ab749915f7791196498d1f405e4b130e135347a5cc26014b142b20c334a27e632428e572d193d45cec2743eaace52e46b3599ceb92e57b97a0`
  (Debian 13 ARM64, QEMU/HVF, одноразовая VM).
- Сборка и запуск выполнялись из отдельного detached worktree кандидата
  `/private/tmp/avari-vm-candidate`, чтобы использовать именно его
  `scripts/release/*`, `scripts/lab/upgrade.sh` (schema 10), systemd units и
  `compat.json` (`node_storage_schema: 10`).

## Команды

```sh
git worktree add --detach /private/tmp/avari-vm-candidate d2b75bf
cd /private/tmp/avari-vm-candidate

TMPDIR=/private/tmp GOCACHE=/private/tmp/avari-gocache \
  bash backend/scripts/lab/build-bundles.sh 1b1a71c /private/tmp/avari-bundles-schema10

python3 -B backend/scripts/lab/run.py \
  /Users/ostkost/avari-b0.rm0aTNMe/images/lab-awg-verified.qcow2 \
  --sha512 4322dbe8231716ab749915f7791196498d1f405e4b130e135347a5cc26014b142b20c334a27e632428e572d193d45cec2743eaace52e46b3599ceb92e57b97a0 \
  --release-bundle /private/tmp/avari-bundles-schema10/rc1 \
  --previous-bundle /private/tmp/avari-bundles-schema10/rc0 \
  --timeout 360
```

Результат: `Release upgrade/rollback VM OK` (exit 0).

## SHA-256 бинарников

`rc1` (`0.1.0-rc.1` кандидат, `d2b75bf`):

```
3089e1c1b193c16a57ad00a6372550fcd8ae983e1975bdacec6cbaaac08da6fd  avari-node
7a6717970404f5a20f701c27b2e93fe629037c4a5575f892034ee0cd0ff9748d  avari-runtime
66bbe891692c979fbd16524eacbe4d45af746244c849facc4678080911629288  avari-collector
7c9ca4f5f9a2cb8922a8df46fb614b028483007fa88cbb4ea69e740d468ee4eb  avari-probe
5a48253148c873d3c544f53ed50cdb9e2ee44b6a4ee3e57cf5badd76f15e7d4a  avari-auth
445ac5c9efb311fc153118cf902bf7ed3db4f6dec98202ca99e943c9708e082e  avari-backup
2e47dcba1c465f88b9612295cd7d1e781b0c06df3719c97b3b5f491c7eff55a1  avari-membership
```

`rc0` (`0.1.0-rc.0`, baseline `1b1a71c`; collector/probe/auth — из rc1):

```
c32efa327640e4e9fc66e2313ced100d2b1c6ee4c7962f2f50bda1dbd0744860  avari-node
9b4d3c8213373f01d9c91add472ad259f6117d0c9473eecbc2aa3701d234c371  avari-runtime
66bbe891692c979fbd16524eacbe4d45af746244c849facc4678080911629288  avari-collector
7c9ca4f5f9a2cb8922a8df46fb614b028483007fa88cbb4ea69e740d468ee4eb  avari-probe
5a48253148c873d3c544f53ed50cdb9e2ee44b6a4ee3e57cf5badd76f15e7d4a  avari-auth
a4adf4bd02cccf2d7d9eb4b3722f37238c227228fb3877423e4799bd98d4d24b  avari-backup
868eaad99819a21cdd16f2bf45ef01e75d29ce61471604c3ad2f9d757c51f032  avari-membership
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

## Остаётся для финального merged SHA

- Повторить/подтвердить сценарий на финальном коммите `main` после merge
  v7/v8 (кандидат `d2b75bf` может отличаться от финального merge SHA).
- Обновить `backend/packaging/release/compat.json` в финальном `main`:
  убрать в note «Linux VM upgrade rerun for schema 10 is pending RC»,
  сослаться на этот отчёт/финальный прогон, подтвердить
  `node_storage_schema: 10` и пары `rc.0→rc.1` / `rc.1→rc.0`.
- После merge v7/v8 и релизного tooling (preflight/release.yml/updater)
  обновить `evidence.md`/`go-no-go-e08-s07.md` и выполнить финальный
  preflight с `--require-signing-key`.
- Кандидат `d2b75bf` и бинарники в `/private/tmp/avari-bundles-schema10`
  не коммитились; raw serial log остаётся в
  `/private/tmp/vm-upgrade-schema10-work/serial.log`.
