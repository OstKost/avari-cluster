# avari-bot

Telegram-бот Avari Cluster для TMA User (release-time QA/эксплуатация) и
администратора кластера:

- читает Bot Token только из отдельного файла `0600` (`token_file`), не из argv, конфига и не пишет его в логи;
- при старте настраивает список команд (`/start`, `/url`, `/mcp`) и Menu Button `web_app` на доверенный `start_url`;
- отвечает на `/start`, `/app`, `/url`, `/help` сообщением с основным и резервным стартовым URL и inline-кнопкой Mini App (плюс кнопка «Личный кабинет», если задан `web_lk_url`);
- отвечает на `/mcp` безопасным сообщением: долгоживущие MCP-токены создаются только в Web ЛК/Web Admin (раздел настроек), бот их не печатает и не создаёт; подтверждения действий приходят inline-кнопками. Если задан `web_lk_url`, добавляет кнопку «Open MCP settings» на `<web_lk_url>#settings`, иначе — кнопку стартового URL;
- при наличии блока `link` обрабатывает deep-link `/start link_<token>` из Web ЛК: через operator mTLS вызывает `POST /admin/v1/telegram/link/claim`, привязывает Telegram user.id к аккаунту и отвечает кнопкой Mini App; токен одноразовый, в логи не пишется;
- при наличии блока `link` обслуживает и вход через бота: `/start login_<token>` показывает inline-кнопки «Подтвердить вход»/«Отмена», по нажатию вызывает `POST /admin/v1/telegram/login/claim`; только после подтверждения браузер получает сессию через `/api/v1/auth/telegram/bot/exchange`, токен одноразовый и не логируется;
- при отсутствии блока `link` deep-link входа отвечает, что вход через бота не настроен, и предлагает логин/пароль или passkey;
- использует только исходящий HTTPS (`getUpdates` long polling и operator mTLS к Node), входящий порт не открывает;
- игнорирует устаревшие обновления старше `max_update_age_seconds`, чтобы после запуска не рассылать ссылку по старому backlog;
- ошибки Telegram API санитизируются: URL с токеном и сам токен не попадают в ошибки/логи;
- при наличии блока `admin` обслуживает команды администратора только в личном чате и только для `allowed_user_ids`.

## Команды администратора (статус trust и заявки)

Команды доступны только пользователям из `admin.allowed_user_ids` в private-чате;
в group/supergroup и для остальных пользователей они отклоняются или игнорируются.
Для администраторов бот дополнительно регистрирует команды в scope их личного чата.

- `/trust` — проверяет свежесть trust на Node через operator mTLS (`GET /ready/trust`) и отвечает `fresh`/`stale`. Обновление checkpoint выполняется через Admin (Trust) или offline CLI.
- `/requests` — показывает заявки на регистрацию в статусе `New` (до 10 последних,
  с полным ID, логином/именем и временем создания).
- `/approve <ID заявки>` — одобряет заявку (роль `user`, права роли действуют
  автоматически). Можно указать уникальный префикс ID без учёта регистра.
- `/reject <ID заявки> <причина>` — отклоняет заявку; причина обязательна
  (до 512 байт) и сохраняется в решении/аудите. Для ID также работает уникальный
  префикс.

Node требует свежий trust checkpoint для `request:decide`; бот не подписывает и
не обновляет checkpoint (authority key и issuer DB ему не нужны). Если trust
устарел, обновите его через Admin (Trust) или offline CLI и повторите команду.
Baseline grants с v10 не выдаются, поэтому `Auth.Registration`
(`AuthorityKeyFile`/`GrantTTL`) для approve не нужен и игнорируется Node.
Одобрение/отклонение идёт через operator mTLS-маршруты Node
`GET /admin/v1/registrations` и `POST /admin/v1/registrations/{id}/decision`;
в решении фиксируется `decided_by=telegram:<user_id>`. Бот не создаёт заявки, не
назначает роли и не заменяет Admin.

### Безопасность admin-режима

- Включение блока `admin` означает, что operator-ключ должен быть доступен
  службе `avari-bot` на этом хосте. Ключ должен быть обычным файлом `0600`
  (не symlink), принадлежать `avari-bot` и не быть доступен группе/другим;
  каталог состояния — `0700`. Authority key и issuer DB в конфигурации бота не
  используются; deprecated-поля старых конфигов принимаются и игнорируются.
- Bot Token, operator key, JWS checkpoint и challenge не логируются и не
  отправляются в Telegram; в ответах и логах только статус, ID заявки и
  безопасные причины ошибок.
- `/requests`, `/approve` и `/reject` не раскрывают пароли/хеши; поля заявки
  приходят только в безопасной проекции Node без секретов.
- Без блока `admin` поведение бота прежнее, admin-команды игнорируются.

## Запуск

```sh
go build ./cmd/avari-bot
./avari-bot -config /etc/avari-bot/config.json
```

### Привязка Telegram через бота

В Web ЛК в разделе «Профиль» кнопка «Привязать через бота» создаёт одноразовый токен и открывает `t.me/<bot>?start=link_<token>`. Бот должен получить блок `link` с operator mTLS-доступом к Node (тот же локальный operator HTTPS `127.0.0.1:28443`):

```json
"link": {
  "node_url": "https://127.0.0.1:28443",
  "server_name": "rivendell.avari.dev",
  "ca_file": "/etc/avari-bot/cluster-ca.pem",
  "operator_cert_file": "/etc/avari-bot/operator.crt",
  "operator_key_file": "/etc/avari-bot/operator.key"
}
```

Без блока `link` команда `/start link_...` отвечает, что привязка через бота не настроена, и предлагает Web ЛК. Бот не хранит токены и не принимает секреты в аргументах команд.

### Вход через Telegram через бота

На экране входа Admin/Web ЛК кнопка «Войти через Telegram» создаёт одноразовый запрос (`POST /api/v1/auth/telegram/bot/start`) и открывает `t.me/<bot>?start=login_<token>` — в установленном Telegram Desktop/мобильном приложении или в веб-версии. Бот получает `/start login_<token>` в личном чате, показывает inline-кнопки «Подтвердить вход» и «Отмена» и только после нажатия «Подтвердить вход» вызывает operator mTLS `POST /admin/v1/telegram/login/claim` с Telegram user.id. Браузер опрашивает `POST /api/v1/auth/telegram/bot/exchange` с `token` и отдельным `poll_token`, не покидая страницу, и получает сессию после подтверждения. Нужен тот же блок `link` с operator mTLS-доступом к Node; `telegramBotUsername` в `avari-config.json` должен указывать на этого бота. Токены одноразовые (TTL 10 минут), в логи и ответы не попадают; непривязанный Telegram-аккаунт получает отказ с подсказкой привязать Telegram в профиле Web ЛК.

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
параметры Node. Дополнительно положите operator mTLS-материалы в места,
доступные только `avari-bot` (пути должны совпадать с конфигом):

```sh
install -d -m 0700 -o avari-bot -g avari-bot /var/lib/avari-bot
install -m 0644 -o root -g avari-bot cluster-ca.pem /etc/avari-bot/cluster-ca.pem
install -m 0644 -o root -g avari-bot operator.crt /etc/avari-bot/operator.crt
install -m 0600 -o avari-bot -g avari-bot operator.key /etc/avari-bot/operator.key
```

В `admin` конфиге укажите числовые Telegram user ID администраторов в
`allowed_user_ids`. `node_url` должен вести на локальный operator HTTPS Node
(`127.0.0.1:28443` или SSH-туннель), а не на nginx `:443` (там `/admin/v1/...`
недоступен). Если сертификат Node выпущен на другое имя, задайте `server_name`.

Бот не заменяет fallback-сервис `cmd/avari-auth`: Node проверяет `signature` Ed25519
публичным ключом Telegram, а fallback запускается отдельным внутренним сервисом
без раздачи Bot Token всем Node.

### Подтверждения MCP-действий

При наличии блока `mcp` (`node_url`, опциональный `server_name`, `ca_file`,
`operator_cert_file`, `operator_key_file`, `request_timeout_seconds` 1..60 по
умолчанию 15, `poll_interval_seconds` 1..60 по умолчанию 2) бот периодически
опрашивает `GET /admin/v1/mcp/confirmations/pending` по operator mTLS и
отправляет привязанному Telegram-пользователю сообщение с описанием действия и
inline-кнопками «✅ Подтвердить» / «❌ Отклонить». Нажатие обрабатывается как
`callback_query` (`callback_data` `mcp:<action_id>:a|r`): бот отвечает на
callback, вызывает `POST /admin/v1/mcp/confirmations/{id}/decision` с
`telegram_user_id` нажавшего пользователя и обновляет сообщение безопасным
итогом (`accepted`/`applied`/`rejected`/ошибка). После успешной отправки
сообщения бот отмечает уведомление через
`POST /admin/v1/mcp/confirmations/{id}/notified`; повторные опросы не дублируют
отправку.

- Бот не получает и не логирует MCP-токены, не хранит authority-ключ; в
  сообщениях только безопасное описание и ID действия, без параметров-секретов.
- Только личный чат и `from.id > 0`; чужие Telegram ID отклоняет Node (`403`),
  истёкшее подтверждение — `410 expired`, конфликт/повтор — `409 conflict`.
- Экспорт конфигурации (W3): при подтверждении (`approve`) экспортного
  действия с полем `artifact` бот проверяет base64/filename/размер/SHA-256/PNG
  и отправляет в личный чат файл `avari-<profile_id>.conf` документом
  (`sendDocument` multipart) и PNG QR фото (`sendPhoto`, подпись «QR-код
  конфигурации»). Если QR недоступен для размера конфигурации — приходит
  только документ и короткое уведомление; при ошибке отправки фото бот
  пробует отправить QR документом. Содержимое конфигурации/QR, base64 и
  подключаемые ссылки не попадают в тексты сообщений, ответы и логи;
  некорректный или слишком большой артефакт не отправляется. Одноразовый
  MCP-артефакт при этом остаётся доступным для `resources/read` до TTL
  5 минут/однократного чтения; отправка ботом его не расходует.
- Без блока `mcp` опрос подтверждений выключен, поведение бота прежнее.
  Пример с блоком `mcp` — `packaging/release/avari-bot.admin.config.example.json`.

## Проверки

```sh
go test ./internal/telegrambot ./cmd/avari-bot
```
