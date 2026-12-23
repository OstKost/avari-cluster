# avari-bot

Telegram-бот Avari Cluster для TMA User (release-time QA/эксплуатация) и
администратора кластера:

- читает Bot Token только из отдельного файла `0600` (`token_file`), не из argv, конфига и не пишет его в логи;
- при старте настраивает список команд (`/start`, `/url`) и Menu Button `web_app` на доверенный `start_url`;
- отвечает на `/start`, `/app`, `/url`, `/help` сообщением с основным и резервным стартовым URL и inline-кнопкой Mini App;
- использует только исходящий HTTPS (`getUpdates` long polling и operator mTLS к Node), входящий порт не открывает;
- игнорирует устаревшие обновления старше `max_update_age_seconds`, чтобы после запуска не рассылать ссылку по старому backlog;
- ошибки Telegram API санитизируются: URL с токеном и сам токен не попадают в ошибки/логи;
- при наличии блока `admin` обслуживает команды администратора только в личном чате и только для `allowed_user_ids`.

## Команды администратора (trust checkpoint и заявки)

Команды доступны только пользователям из `admin.allowed_user_ids` в private-чате;
в group/supergroup и для остальных пользователей они отклоняются или игнорируются.
Для администраторов бот дополнительно регистрирует команды в scope их личного чата.

- `/trust` — проверяет свежесть trust на Node через operator mTLS (`GET /ready/trust`) и отвечает `fresh`/`stale`.
- `/trust_refresh` — выполняет полный цикл без веб-интерфейса и ручного CLI:
  1. `GET /admin/v1/trust/grants/export` (operator mTLS);
  2. идемпотентно применяет grant-события в offline-журнал издателя (`issuer_db_file`);
  3. получает одноразовый `challenge` (`GET /admin/v1/trust/challenge`);
  4. формирует и подписывает checkpoint (`avari-trust-checkpoint-v1`) ключом `authority_key_file`;
  5. доставляет его (`POST /admin/v1/trust/checkpoint`, `application/jose`).
  В ответе — число синхронизированных событий и срок действия checkpoint.
- `/requests` — показывает заявки на регистрацию в статусе `New` (до 10 последних,
  с полным ID, логином/именем и временем создания).
- `/approve <ID заявки>` — одобряет заявку (роль `user` + baseline grants). Можно
  указать уникальный префикс ID без учёта регистра.
- `/reject <ID заявки> <причина>` — отклоняет заявку; причина обязательна
  (до 512 байт) и сохраняется в решении/аудите. Для ID также работает уникальный
  префикс.

Перед одобрением/отклонением бот сам обновляет trust checkpoint (Node требует
свежий trust для `request:decide`), а после одобрения повторяет
`/trust_refresh`-цикл, потому что baseline grants меняют историю grants. Если
пост-обновление не удалось, бот явно сообщает, что заявка уже одобрена, но trust
нужно обновить командой `/trust_refresh`.
Одобрение/отклонение идёт через operator mTLS-маршруты Node
`GET /admin/v1/registrations` и `POST /admin/v1/registrations/{id}/decision`;
в решении фиксируется `decided_by=telegram:<user_id>`. Для approve на Node должен
быть настроен `Auth.Registration` (`AuthorityKeyFile`/`GrantTTL`), иначе бот
получит `503 registration_unavailable`. Бот не создаёт заявки, не назначает
роли и не заменяет Web Admin.

Checkpoint живёт не дольше `checkpoint_ttl_seconds` (максимум 300 секунд, как
`TrustMaxAge: 5m` на Node) и привязан к точной истории grants. После одобрения
заявки, изменения ролей/прав или рестарта `avari-node` trust снова становится
`stale`; `/approve` и `/reject` обновляют его автоматически, а после ручных
операций в Web Admin/CLI перед следующим критическим действием повторите
`/trust_refresh`.

### Безопасность admin-режима

- Включение блока `admin` означает, что копия `authority.key` и operator-ключ
  должны быть доступны службе `avari-bot` на этом хосте. Ключи должны быть
  обычными файлами `0600` (не symlink), принадлежать `avari-bot` и не быть
  доступны группе/другим; каталог состояния — `0700`.
- Если offline-модель требует, чтобы `authority.key` не покидал отдельный
  защищённый носитель, не включайте `admin` на публичном узле и используйте
  ручной/offline-цикл.
- Bot Token, authority key, operator key, JWS checkpoint и challenge не
  логируются и не отправляются в Telegram; в ответах и логах только статус,
  число событий, срок, ID заявки и безопасные причины ошибок.
- `/requests`, `/approve` и `/reject` не раскрывают пароли/хеши; поля заявки
  приходят только в безопасной проекции Node без секретов.
- Без блока `admin` поведение бота прежнее, admin-команды игнорируются.

## Запуск

```sh
go build ./cmd/avari-bot
./avari-bot -config /etc/avari-bot/config.json
```

Пример базовой конфигурации: [`packaging/release/avari-bot.config.example.json`](../../packaging/release/avari-bot.config.example.json). Пример с admin-режимом: [`packaging/release/avari-bot.admin.config.example.json`](../../packaging/release/avari-bot.admin.config.example.json). Unit: [`packaging/systemd/avari-bot.service`](../../packaging/systemd/avari-bot.service).

На сервере (базовая установка):

```sh
useradd --system --no-create-home --shell /usr/sbin/nologin avari-bot
install -d -m 0750 -o root -g avari-bot /etc/avari-bot
install -m 0640 -o root -g avari-bot avari-bot.config.example.json /etc/avari-bot/config.json
install -m 0600 -o avari-bot -g avari-bot /dev/null /etc/avari-bot/bot-token # затем записать токен через stdin
```

Для admin-режима используйте `avari-bot.admin.config.example.json` (или добавьте
блок `admin` в свой конфиг), заменив placeholder `allowed_user_ids` на числовые
Telegram user ID администраторов, а `node_url`/`server_name` — на фактические
параметры Node. Дополнительно положите operator mTLS-материалы и offline-журнал
в места, доступные только `avari-bot` (пути должны совпадать с конфигом):

```sh
install -d -m 0700 -o avari-bot -g avari-bot /var/lib/avari-bot
install -m 0644 -o root -g avari-bot cluster-ca.pem /etc/avari-bot/cluster-ca.pem
install -m 0644 -o root -g avari-bot operator.crt /etc/avari-bot/operator.crt
install -m 0600 -o avari-bot -g avari-bot operator.key /etc/avari-bot/operator.key
install -m 0600 -o avari-bot -g avari-bot authority.key /etc/avari-bot/authority.key
install -m 0600 -o avari-bot -g avari-bot issuer-rivendell.db /var/lib/avari-bot/issuer-rivendell.db
```

В `admin` конфиге укажите числовые Telegram user ID администраторов в
`allowed_user_ids`. `node_url` должен вести на локальный operator HTTPS Node
(`127.0.0.1:28443` или SSH-туннель), а не на nginx `:443` (там `/admin/v1/...`
недоступен). Если сертификат Node выпущен на другое имя, задайте `server_name`.
Файл issuer DB должен быть копией того же журнала, который синхронизируется с
Node; при его отсутствии бот не стартует.

Бот не заменяет fallback-сервис `cmd/avari-auth`: Node проверяет `signature` Ed25519
публичным ключом Telegram, а fallback запускается отдельным внутренним сервисом
без раздачи Bot Token всем Node.

## Проверки

```sh
go test ./internal/telegrambot ./cmd/avari-bot
```
