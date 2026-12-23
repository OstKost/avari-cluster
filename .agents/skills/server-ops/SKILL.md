---
name: server-ops
description: >-
  Планирует и выполняет безопасные операции эксплуатации Avari Cluster: deploy,
  upgrade/rollback по compat.json, backup/restore-kit, maintenance pause/resume,
  canary и диагностику узлов. Использовать при развёртывании, обновлении флота,
  восстановлении и обслуживании.
---

# Эксплуатация узлов

## Перед работой

Прочитай [`AGENTS.md`](../../../AGENTS.md), [`e08-deployment-runbook.md`](../../../_docs/development/release/e08-deployment-runbook.md), [`maintenance-window.md`](../../../_docs/development/release/maintenance-window.md), [`release-operations.md`](../../../_docs/development/release/release-operations.md), [`post-rc-decisions.md`](../../../_docs/development/release/post-rc-decisions.md), [`backend/packaging/systemd/README.md`](../../../backend/packaging/systemd/README.md), [`avari-backup/README.md`](../../../backend/cmd/avari-backup/README.md) и [`ubuntu-qualification.md`](../../../_docs/development/release/ubuntu-qualification.md). Сверь `compat.json` и `vless-disabled.md`.

## Незыблемые ограничения

- Окно обслуживания — **03:00–06:00 МСК** (`Europe/Moscow`, 00:00–03:00 UTC). Новые операции не начинаются после 05:30; пересечение окон на разных нодах запрещено; вне окна — только аварийное восстановление по инциденту.
- Штатный порядок: `maintenance pause` → проверить завершение операций/сверку поколений → `avari-backup` (включая `node/admin.db`, runtime/cascade БД и WAL) → restore-kit → `upgrade.sh --dry-run` → `--activate` → `smoke.sh`/`diagnose.sh`/`avari-node -verify-runtime` → `maintenance resume-node`. При ошибке не возвращай частично восстановленный узел в работу: откат по `compat.json` или узел остаётся в maintenance и инцидент открыт.
- `avari-cluster-updater.timer` выполняет только `check`; `apply` — вручную после canary. Порядок canary: непубличные ноды → Mithlond → Exit-ноды → Rivendell последним.
- Один Control Node — Rivendell; Mithlond не standby Control/Entry; импорт Avari Keys отменён; root authority key остаётся offline и не попадает на Rivendell/Mithlond. Закрытые/admin Exit — Direct-only, вне публичных каскадов и discovery.
- `avari-runtime` — единственный писатель; сохраняй постоянную маску standalone Gate и не запускай второй экземпляр/старый writer. Backup предназначен только для same-host recovery/аудита: не снимай карантин вручную и не используй staged-каталог как cold-standby.
- Ubuntu 24.04/26 не заявляется и не получает публичных Entry/Exit до PASS по [`ubuntu-qualification.md`](../../../_docs/development/release/ubuntu-qualification.md) и обновления `compat.json`.
- Реальные адреса, ключи, токены и пароли не коммить, не печатай в логах/отчётах и не передавай в argv (только 0600-файлы/stdin). Для локальной репетиции используй `--root`/fake `systemctl`, одноразовую VM/синтетические данные; не запускай `scripts/lab` на рабочем узле.

## Проверки и диагностика

Локальная репетиция без реальных сервисов:

```sh
python3 -B backend/scripts/release/test_release.py
python3 -B backend/scripts/release/release_preflight.py --version <V> --channel <stable|rc>
sh backend/scripts/release/upgrade.sh --from <V1> --to <V2> --bundle <dir> --dry-run
```

На узле (штатные пути и плейсхолдеры, без секретов в выводе):

```sh
sh backend/scripts/release/check-config.sh --node-config <...> --runtime-env <...> --collector-env <...> --probe-env <...>
sh backend/scripts/release/smoke.sh --node-url <...> --ca <...> --cert <...> --key <...> --collector-url <...> --api-token-file <...>
sh backend/scripts/release/diagnose.sh --node-url <...> --collector-url <...> --api-token-file <...>
/usr/local/libexec/avari/maintenance pause
/usr/local/libexec/avari/avari-node -config <...> -verify-runtime
/usr/local/libexec/avari/maintenance resume-node
```

Фиксируй версию/хеши, SHA-256 backup, команды и фактические результаты, вердикт и оставшиеся действия владельца в evidence через [`docs-evidence`](../docs-evidence/SKILL.md). Не заявляй PASS по локальной симуляции вместо реальной проверки на узле/VM.
