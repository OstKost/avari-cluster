---
name: release-prep
description: >-
  Готовит релиз Avari Cluster по release checklist: сверяет compat.json, запускает
  preflight и обязательный регресс, проверяет артефакты и передаёт владельцу ручные шаги.
  Использовать при подготовке тега v*, запуске workflow Release или проверке готовности релиза.
---

# Подготовка релиза Avari Cluster

## Границы

Выполняй публикацию, tag/push, запуск workflow `Release` и изменение инфраструктуры только по явному запросу пользователя. Для запроса «проверь готовность» или «покажи план» выполняй только read-only проверки и dry-run/предпросмотр. Не обходи preflight и не коммить секреты/ключи/адреса серверов.

## Порядок

1. **Контекст.** Прочитай [`AGENTS.md`](../../../AGENTS.md), [`release-checklist.md`](../../../_docs/development/release/release-checklist.md), [`e08-deployment-runbook.md`](../../../_docs/development/release/e08-deployment-runbook.md), [`post-rc-decisions.md`](../../../_docs/development/release/post-rc-decisions.md), [`maintenance-window.md`](../../../_docs/development/release/maintenance-window.md) и [`compat.json`](../../../backend/packaging/release/compat.json). Проверь `git status --short`, текущую ветку/коммит, предыдущий тег и CI выбранного коммита.
2. **Версия и канал.** `-rc.N` → `rc`, иначе `stable`; версия должна совпадать с `release` в `compat.json` и именем тега `v<V>`.
3. **Совместимость.** Проверь `node_storage_schema`, протоколы (VLESS отключён), `supported_os` (только Debian 13, если Ubuntu не прошла PASS) и `accepted_pairs`. Добавь проверенную пару `from -> to` со статусом `verified`/`verified-synthetic`, rollback-политикой и ссылкой на evidence в `note`; при смене схемы БД нужна проверка upgrade/rollback, иначе `rollback_requires_backup`.
4. **Проверки.**
   - backend: `cd backend && sh scripts/check-boundaries.sh && go test -race ./... && go vet ./...`;
   - release-скрипты: `python3 -B backend/scripts/release/test_release.py`;
   - регресс клиентов: `npm run regression:release` (при риске/изменении многоузлового поведения — `npm run regression:full`); при падении любого шага релиз блокируется;
   - preflight: `python3 -B backend/scripts/release/release_preflight.py --version <V> --channel <stable|rc>`;
   - при изменении `compat.json`/схемы — synthetic upgrade/rollback на изолированном `--root` и фиксация evidence;
   - `git diff --check`; секреты — `gitleaks` при наличии.
5. **Evidence и документация.** Оформи `_docs/development/release/evidence/<version>-release-YYYY-MM-DD.md` по [`docs-evidence`](../docs-evidence/SKILL.md): состав, версии/коммит, окружение, команды и фактические результаты, compat-пары, synthetic upgrade/rollback, ограничения и ручные шаги. Обнови связанные release notes/ссылки в `_docs/README.md` и матрицу статуса, если изменилась возможность. Не включай реальные адреса/секреты.
6. **Публикация (только по запросу).** После подтверждения владельца создай тег `v<V>` или запусти workflow `Release` с версией/каналом; подтверди Environment `release`. Проверь опубликованные assets, `release-manifest.json` и `.sig`, а также результат preflight/CI. Дополни evidence фактическим run ID/статусом.
7. **Ручные действия владельца.** Если не хватает signing key (`AVARI_RELEASE_SIGNING_KEY` в Environment `release`), required reviewers, публичного ключа/скриптов/systemd/config/backup hook/timer на серверах, токена приватного release-репозитория — остановись и перечисли конкретные оставшиеся пункты из checklist. Не публикуй релиз в обход preflight. Дальнейшее применение на серверах — по [`server-ops`](../server-ops/SKILL.md): canary-порядок и окно 03:00–06:00 МСК.
