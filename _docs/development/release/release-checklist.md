# Чеклист релиза и pull-обновления

Этот файл читают владелец релиза и агент перед тегом/запуском workflow
`Release`. Часть шагов автоматизирована CI, часть требует действий владельца на
серверах или в GitHub. Агент при подготовке релиза обязан сверить чеклист,
выполнить доступные ему шаги и явно напомнить владельцу оставшиеся.

## Что делает CI автоматически

- Workflow [`.github/workflows/release.yml`](../../../.github/workflows/release.yml)
  при теге `v*` или `workflow_dispatch` запускает
  `backend/scripts/release/release_preflight.py`.
- Preflight проверяет, что `backend/packaging/release/compat.json` содержит
  `release == <версия>` и хотя бы одну пару `to == <версия>` с
  `upgrade: verified` или `verified-synthetic`. При нарушении релиз
  останавливается до сборки.
- Preflight добавляет в GitHub Actions Step Summary список действий владельца.
- После preflight workflow собирает `avari-<version>-linux-{amd64,arm64}.tar.gz`
  с `SHA256SUMS`, формирует `release-manifest.json` с `accepted_pairs`,
  подписывает его Ed25519-ключом из `AVARI_RELEASE_SIGNING_KEY` и публикует
  GitHub Release (`stable` → `latest`, `rc` → prerelease).
- В GitHub не хранятся адреса серверов, SSH-ключи и доступ к инфраструктуре.

## Действия владельца: однократная настройка

- [ ] Сгенерировать пару ключей подписи:
  ```sh
  cd backend
  go run ./cmd/avari-cluster-updater keygen \
    --out-private /secure/avari-release-private-key.pem \
    --out-public /secure/avari-release-public-key.pem
  ```
- [ ] Приватный ключ (`0600`) добавить в GitHub Environment `release` как secret
  `AVARI_RELEASE_SIGNING_KEY` (PEM Ed25519 PKCS#8). Не коммитить и не хранить в
  репозитории.
- [ ] Включить для GitHub Environment `release` required reviewers, чтобы
  публикация происходила только после подтверждения владельца.
- [ ] Установить публичный ключ на каждый сервер:
  `/etc/avari-cluster-updater/release-public-key.pem` (`0644`, `root:root`).
- [ ] Установить на сервер release-скрипты, `compat.json`, systemd units,
  `config.json` и обёртку резервной копии по
  [runbook E08](e08-deployment-runbook.md#автоматическое-pull-обновление-avari-cluster-updater).
- [ ] Создать на сервере `backup-before-update.sh` под свои Owner,
  age-получателя и путь хранения; проверить порядок хуков
  `maintenance pause` → backup → установка → `resume-node`.
- [ ] Включить таймер:
  ```sh
  systemctl daemon-reload
  systemctl enable --now avari-cluster-updater.timer
  ```
- [ ] Выполнить проверку без установки:
  ```sh
  /usr/local/libexec/avari/avari-cluster-updater check \
    --config /etc/avari-cluster-updater/config.json
  ```
- [ ] Если release-репозиторий приватный: создать на сервере read-only токен
  (`0600`) и указать `auth_token_file` в `config.json`; иначе публиковать
  подписанные артефакты через публичное зеркало.

## Действия перед каждым релизом

1. Обновить `backend/packaging/release/compat.json`:
   - `release` должен совпадать с версией релиза;
   - добавить проверенную пару `from -> to` с `upgrade: verified` (или
     `verified-synthetic` для репетиции) и ссылкой на свидетельство в `note`.
2. Убедиться, что CI на выбранном коммите зелёный.
3. Выполнить обязательный браузерный регресс:
   ```sh
   npm run regression:release
   ```
   Он включает `verify`, fixtures E2E, Playwright-сценарии Web ЛК и реальный
   одноузловой E2E. Падение любого шага блокирует релиз; отчёт Playwright
   сохраняется в `tests/e2e/artifacts/web-report`. Полный цикл с многоузловым
   E2E — `npm run regression:full`; сценарии и матрица описаны в
   [документе по ключам](../testing/web-key-regression.md).
4. Локально повторить preflight:
   ```sh
   python3 -B backend/scripts/release/release_preflight.py --version <V> --channel <stable|rc>
   ```
5. Для prerelease-версии (`-rc.N`) использовать канал `rc`, для стабильной —
   `stable`.
6. Создать тег `v<V>` или запустить workflow `Release` вручную; подтвердить
   Environment `release`.
7. Проверить опубликованные assets, `release-manifest.json` и
   `release-manifest.json.sig`.
8. На контрольном сервере выполнить `avari-cluster-updater check`, затем
   ручное применение `avari-cluster-updater apply --config
   /etc/avari-cluster-updater/config.json` после maintenance pause и backup,
   проверить smoke и журнал. Таймер на серверах выполняет только `check` и не
   применяет обновления автоматически; остальные серверы обновляются вручную
   по canary-порядку.

## Что должен сделать агент при релизе

- Прочитать этот чеклист и [runbook E08](e08-deployment-runbook.md).
- Проверить/подготовить `compat.json`, запустить preflight и сообщить результат.
- Не коммитить приватные ключи, токены и адреса серверов.
- При изменении состава release bundle проверить `requiredComponents`/
  `optionalComponents` в `backend/internal/updater/bundle.go`, регрессионный
  тест на новый компонент и необходимость однократного bootstrap обновлённого
  updater/release-скриптов на уже установленных узлах.
- Если для релиза не хватает действий владельца (секрет, Environment, ключ на
  серверах, токен, таймер), остановиться и перечислить владельцу конкретные
  оставшиеся пункты из этого файла; не публиковать релиз в обход preflight.
