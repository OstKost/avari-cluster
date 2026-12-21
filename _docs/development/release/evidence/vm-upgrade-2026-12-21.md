# Реальный Linux VM прогон E08-S04: upgrade → миграция → rollback (2026-12-21)

Хост: macOS arm64, QEMU 11.2.0/HVF; образ `lab-awg-verified.qcow2`
(SHA-512 `4322dbe8…`), одноразовая копия, без внешней сети.

## Артефакты

- **Предыдущая версия `0.1.0-rc.0`** (baseline `main` @ `1b1a71c`):
  `avari-node` SHA-256 `171789596c68c959c1ee064403ffc06c26db2010eaf8ec403aa2026c6c86a0f8`,
  `avari-runtime`/`avari-backup`/`avari-membership` — сборки из `1b1a71c`.
  В baseline отсутствуют E06/E07 бинарники (`avari-auth`, `avari-collector`,
  `avari-probe`) и E08 release-скрипты, поэтому в rc.0 bundle они взяты из
  текущей сборки (не меняют Node storage/API и не влияют на проверку
  миграции Node).
- **Текущая версия `0.1.0-rc.1`** (ветка `work/platform-release` @ `a2113db`
  + изменения E05/E08 текущего раунда):
  `avari-node` SHA-256 `e94405315cf3fc4947fe45bbc5775210116b2cb6fcad1c9440ff4772f1d0e9d5`.
- `compat.json`: `node_storage_schema: 9`; принятые пары:
  `0.1.0-rc.0 → 0.1.0-rc.1` (`upgrade: verified`, `rollback: verified`),
  `0.1.0-rc.1 → 0.1.0-rc.0` (`rollback: verified`, требуется восстановление
  backup БД; downgrade upgrade не принимается).

Сборка bundle: `backend/scripts/lab/build-bundles.sh 1b1a71c /private/tmp/avari-bundles`.

Команда:

```sh
python3 -B scripts/lab/run.py <image> --sha512 <sha> \
  --release-bundle <rc1-bundle> --previous-bundle <rc0-bundle> --timeout 360
```

## Фактический вывод (serial.log)

- `AVARI_UPGRADE SCHEMA_OLD 7` — baseline Node создал `operations.db` v7.
- Через baseline Node API (`POST /api/v1/profiles` с operator mTLS) принята
  реальная операция `op`; `GET /api/v1/operations/op` → `AcceptedLocally`.
- `AVARI_UPGRADE SCHEMA_NEW 9` — `upgrade.sh --from 0.1.0-rc.0 --to
  0.1.0-rc.1 --activate` переключил `current` на rc.1, новый Node мигрировал
  схему 7→9; таблица `profile_metadata` создана, операция `op` сохранена
  (`AVARI_UPGRADE OP_AFTER {"operation_id":"op","status":"Applied"}`).
- Smoke/diagnose rc.1 PASS (`current=releases/0.1.0-rc.1`), `/api/v1/node` 200.
- **Mixed-version:** старый rc.0 Node на копии мигрированной БД завершился с
  `unsupported database version 9`; `AVARI_UPGRADE MIXED_REJECTED`.
- **Rollback:** `rollback.sh --from 0.1.0-rc.1 --to 0.1.0-rc.0 --no-systemd`
  переключил `current` на rc.0; восстановлена согласованная pre-upgrade копия
  БД (`sqlite3.backup`), сервисы запущены; `AVARI_UPGRADE SCHEMA_ROLLBACK 7`,
  операция `op` доступна (`AVARI_UPGRADE OP_ROLLBACK {"operation_id":"op",
  "status":"Applied"}`), baseline smoke PASS.
- `AVARI_UPGRADE ROLLBACK_RESTORED`; `AVARI_DIRECT UPGRADE`; exit 0
  (`Release upgrade/rollback VM OK`).

## Найденный и исправленный дефект

При первом прогоне `deploy.sh`/`rollback.sh` использовали
`ln -sfn releases/V current.tmp; mv -f current.tmp current`: при повторном
deploy `current` был symlink на каталог, и `mv` перемещал временный symlink
внутрь старого release, оставляя `current` на прежней версии. Исправлено на
прямую замену symlink (`ln -sfn ... current`), добавлен regression-тест в
`scripts/release/test_release.py`.
