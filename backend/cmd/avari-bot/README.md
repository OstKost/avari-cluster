# avari-bot

Минимальный Telegram-бот Avari Cluster для TMA User (release-time QA/эксплуатация):

- читает Bot Token только из отдельного файла `0600` (`token_file`), не из argv, конфига и не пишет его в логи;
- при старте настраивает список команд (`/start`, `/url`) и Menu Button `web_app` на доверенный `start_url`;
- отвечает на `/start`, `/app`, `/url`, `/help` сообщением с основным и резервным стартовым URL и inline-кнопкой Mini App;
- использует только исходящий HTTPS long polling (`getUpdates`), входящий порт не открывает;
- игнорирует устаревшие обновления старше `max_update_age_seconds`, чтобы после запуска не рассылать ссылку по старому backlog;
- ошибки Telegram API санитизируются: URL с токеном и сам токен не попадают в ошибки/логи.

## Запуск

```sh
go build ./cmd/avari-bot
./avari-bot -config /etc/avari-bot/config.json
```

Пример конфигурации: [`packaging/release/avari-bot.config.example.json`](../../packaging/release/avari-bot.config.example.json). Unit: [`packaging/systemd/avari-bot.service`](../../packaging/systemd/avari-bot.service).

На сервере:

```sh
useradd --system --no-create-home --shell /usr/sbin/nologin avari-bot
install -d -m 0750 -o root -g avari-bot /etc/avari-bot
install -m 0640 -o root -g avari-bot avari-bot.config.example.json /etc/avari-bot/config.json
install -m 0600 -o avari-bot -g avari-bot /dev/null /etc/avari-bot/bot-token # затем записать токен через stdin
```

Бот не заменяет fallback-сервис `cmd/avari-auth`: Node проверяет `signature` Ed25519
публичным ключом Telegram, а fallback запускается отдельным внутренним сервисом
без раздачи Bot Token всем Node.

## Проверки

```sh
go test ./internal/telegrambot ./cmd/avari-bot
```
