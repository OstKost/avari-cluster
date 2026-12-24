# Backend Avari Cluster

Локальный проверочный сценарий запускается из каталога `backend` командой

```sh
go run ./cmd/avari-lab
```

Сценарий создаёт временные базы двух Node и FakeGate. Он принимает команду при недоступном Owner, перезапускает Node A, доставляет команду Owner B и моделирует потерю ответа после записи в FakeGate. После перезапуска Owner и FakeGate повторное наблюдение подтверждает результат. Затем Node A принимает отзыв при отложенной доставке. На этапах AcceptedLocally и Applying FakeGate показывает активную версию 1. После подтверждения отзыва Node A показывает Applied, а FakeGate — версию 2 с revoked=true. Временный каталог удаляется после завершения.

FakeGate моделирует состояние профиля и идентификаторы операций, он не создаёт VPN-подключений. Доставка в этом сценарии выполняется прямыми вызовами внутри процесса и использует синтетическое доверие. Сетевой обмен, проверка подписей, полномочия и настоящий Gate ещё разрабатываются.

Проверки backend

```sh
sh scripts/check-boundaries.sh
go test -race ./...
go vet ./...
```

Тесты включают валидацию [черновика OpenAPI](api/openapi.yaml) и проверку запросов и ответов HTTP-обработчиков по контракту.

Для проверки сгенерированного Protobuf-кода используется `scripts/check-proto.sh`. Нужны `protoc 29.3`, `protoc-gen-go v1.36.5` и `protoc-gen-go-grpc 1.5.1` в `PATH`. Скрипт генерирует код во временный каталог и сравнивает его с `gen/cluster/v1`.

Черновой gRPC-контракт `api/proto/avari/cluster/v1/trust.proto` передаёт страницы подписанных событий. Транспорт требует mTLS и отдельной проверки членства peer. Подписание событий и проверка их при приёме выполняются реестром доверия. Полнота истории и свежесть доверия пока не подтверждаются протоколом.

## Проверки E01

Из backend выполнить следующие команды с установленными инструментами. Переменная BASE_API указывает на каталог backend/api из базового коммита. Версии инструментов и установка для Linux x86_64 в GitHub Actions заданы в [install-ci-tools.sh](scripts/install-ci-tools.sh).

```sh
sh scripts/check-proto.sh
sh scripts/check-compatibility.sh "$BASE_API"
gitleaks dir --verbose --redact --no-banner ..
```

RuntimePort v1 для Ensure и Observe проверяется командой `go test ./internal/node/runtime -run TestRuntimePortV1`. Ensure принимает ID операции и целевое состояние. Observe возвращает фактическую версию профиля. При потере ответа после записи задание остаётся Pending. Повторное наблюдение подтверждает Applied без второй записи. Тест выполняется напрямую и через Unix-сокет с FakeGate. На Linux AllowUID проверяет UID процесса на другом конце сокета. При отсутствии проверки сервер отклоняет запрос.

| Метод | Запрос | Результат |
|---|---|---|
| POST /runtime/v1/ensure | JSON с operation_id и profile (ID, OwnerID, Protocol, Version, Revoked) | 204 после Ensure. Фактическое состояние проверяется отдельно |
| POST /runtime/v1/observe | JSON с profile_id | 200 и JSON профиля или null при отсутствии |

Лимит тела запроса — 16 КиБ. При потере ответа или ошибке следует проверить состояние через Observe. Операции с экспортируемыми секретами относятся к локальному Vault на Owner по OQ-11B и будут проверяться в E04.

Для E01-S02 выполните из backend `go test -race ./internal/node/transport/trustgrpc -run TestSignedCommandDeliveryToAuthenticatedOwner`. Тест поднимает gRPC-сервер Node A в дочернем процессе с отдельным соединением к базе A. В основном процессе Owner B получает команду по mTLS и применяет её через FakeGate. Проверяющий клиент читает подписанный результат Owner по сети и сверяет состояния Applying и Applied в базе A. Сертификаты и команды синтетические.

### Совместимость grant v2 при переходе с лабораторной версии

Для выполнения команд требуется подписанный grant v2 с ролью. Версия v1 сохраняется для чтения истории и отзыва. Для critical:create дополнительно требуется проверка точного grant и полноты истории через CheckCritical. Отсутствие свежести запрещает выполнение. Ошибка чтения журнала не доказывает отзыв.

До выпуска первого v2 обновите все экземпляры, читающие историю доверия. Читатель только v1 остановится на первом событии v2 и не получит последующие отзывы. Перед переходом остановите выдачу v1, синхронизируйте узлы и проверьте оставшиеся Pending v1. При наличии таких операций отложите переход до их разрешения. Подмена старого grant в подписанной команде недопустима. После записи v2 откат к читателю только v1 небезопасен.

## POC-011

Стенд Direct для E04-S02–S06 работает в одноразовой Debian 13 ARM64 под QEMU без внешней сети. Для воспроизведения соберите [образ и AWG](scripts/lab/awg.md), затем выполните четыре режима с `--cluster` из той же инструкции и отдельные [проверки адаптеров](scripts/lab/README.md). Для Xray нужен режим с `--runtime`. Проверяйте и код выхода 0, и маркер каждого режима.

В [TestDistributedReplay](cmd/avari-node/process_test.go) три процесса Node работают внутри одной VM. У B реальный runtime, у A и C синтетические Gate. Посредник удерживает ответ после записи в runtime. Тест убивает B через SIGKILL при создании и снова при ротации. После второго сбоя ожидается `Applying`, новый подписанный checkpoint, запись `recovery` и `Applied` на трёх Node. Пока B остановлен, повторный запрос отзыва через A и C даёт `AcceptedLocally`, а версия 2 остаётся активной. После возврата B все три базы содержат отозванную версию 3. За весь сценарий посредник регистрирует три вызова Ensure.

| Direct | Режим трёх Node | Отдельная проверка runtime |
|---|---|---|
| AWG | `AWG Direct CLUSTER` | HTTP через awg-quick, второй писатель на том же интерфейсе, SIGKILL и пересоздание интерфейса. С `--reboot` нужны `SAVED` и `RESTORED` |
| Hy2 | `--combined` → `AWG Direct COMBINED` | `Hy2 Direct OK` · QUIC, TCP/UDP, TLS. После SIGKILL обе старые конфигурации получают AuthError до повтора отзыва, второй клиент работает |
| Mieru | `--mieru-cluster` → `AWG Direct MIERU_CLUSTER` | `Mieru Direct OK` · TCP и UDP. После SIGKILL обе старые конфигурации не достигают эхо-сервера, контрольное соединение проверяется до и после попыток |
| VLESS+REALITY (временно отключён 23.12.2026) | `--vless-cluster` → `VLESS cluster OK` | `VLESS RuntimePort OK` · внешний Xray, закрытие активного TCP, восстановление после SIGKILL при ротации и отзыве, второй профиль сохраняет доступ |

Ограничения проверки. Остановка B моделирует недоступность Owner. Разделение сети между независимыми VM и восстановление из offsite backup требуют отдельных испытаний. Проверки известных секретов в файлах и журналах имеют ограниченный охват. Блокировка второго экземпляра на общей БД и проверка AWG-интерфейса не подтверждают блокировку всех сторонних CLI/TUI. Для E04-S01 нужна отдельная проверка managed mode совместно с Gate.

## Единственный писатель runtime

На Linux выделите отдельный UID только для Node. Все процессы с этим UID имеют одинаковый доступ к RuntimePort. Не запускайте под ним CLI или TUI. Используйте локальную файловую систему с flock. Путь до каталога состояния и каталога сокета должен проходить только через каталоги root без символических ссылок и без права записи для группы и остальных. Для состояния используйте режим 0700, для каталога сокета — 0711. Указывайте /run напрямую.

До открытия адаптеров runtime удерживает две независимые блокировки на весь срок работы. Первая защищает каталог состояния даже для разных протоколов. Вторая защищает путь сокета через файл рядом с ним с суффиксом `.lock` и режимом 0600. Не удаляйте этот файл. После аварии ядро освобождает блокировки. При наличии файла блокировки runtime очищает оставшийся сокет только после отказа соединения ECONNREFUSED и повторной проверки inode.

Перед переходом со старой сборки остановите приём изменений, дождитесь сверки операций, отключите автоматический перезапуск старых служб и остановите все прежние писатели. Проверьте отсутствие их процессов и слушателей. Если остался сокет без файла блокировки, запуск завершится отказом. После подтверждения остановки удалите только этот остаточный сокет. Запустите один новый runtime, проверьте capabilities, сверку поколений и отзывов через Observe до возобновления изменений. При откате также исключите одновременный запуск версий.

Это кооперативные блокировки. Они не сдерживают произвольный процесс root или стороннюю программу с CAP_NET_ADMIN. Одновременный запуск старой версии, игнорирующей блокировки, не поддерживается. Для релиза ещё требуется обеспечить эти ограничения при установке и обновлении и проверить режим чтения CLI/TUI.

### Локальная диагностика CLI/TUI

По умолчанию диагностический сокет выключен. Для доверенного локального оператора задайте `-observer-uid` с отдельным непривилегированным UID без доступа к учётной записи Node, sudo, CAP_NET_ADMIN и каталогу состояния. Оператор сможет читать метаданные **любого** локального профиля по его ID. Это не пользовательский API.

Runtime создаёт рядом с основным сокетом второй, с суффиксом `.read`, режимом 0600 и собственной блокировкой. Сервер проверяет UID через SO_PEERCRED. На этом сокете доступны только два запроса RuntimePort v1.

- `POST /runtime/v1/capabilities` с телом `{}` возвращает версию, протоколы и `export: false`.
- `POST /runtime/v1/observe` с телом `{"profile_id":"alice"}` возвращает метаданные или null. Ошибка чтения не означает отсутствие профиля.

Пример диагностики от UID оператора для синтетического профиля на стенде

```sh
curl --fail --silent --show-error --unix-socket /run/avari-runtime/runtime.sock.read \
  --json '{"profile_id":"alice"}' http://localhost/runtime/v1/observe
```

Запросы Ensure и Export получают HTTP 403 до вызова адаптера. При недоступности диагностики запрещён переход на основной сокет или прямое изменение VPN. Эта защита относится к RuntimePort. Отдельный привилегированный standalone Gate должен оставаться остановленным.

### Сверка количества записей RuntimePort v1

На основном сокете Node запрос `POST /runtime/v1/profile-count` с телом `{}` возвращает HTTP 200 и одно неотрицательное целое JSON. Суммируются активные и отозванные записи подключённых адаптеров, без журнала операций. При недоступности подсчёта сервер возвращает 503, диагностический сокет отвечает 403. Для `-verify-runtime` сначала обновите runtime. При отсутствии метода у старой сборки проверка завершается ошибкой. [Условия проверки](packaging/systemd/README.md).

## Аутентификация Admin/Web ЛК/TMA (E06)

Маршруты аутентификации подключены в `cmd/avari-node/main.go` и используют
Node-локальную SQLite `auth.db` (аккаунты, passkeys, аудит входов, одноразовые
TMA replay-маркеры) и `sessions.db` (хеши opaque-сессий). Пароли хранятся только
как Argon2id с версией параметров; получить хеш для конфигурации можно командой
`go run ./cmd/avari-auth -hash-password` (пароль читается из stdin). Секреты,
пароли, session/CSRF-токены и initData не пишутся в логи и аудит.

- `POST /api/v1/auth/register` — публичная самостоятельная регистрация
  (`{login,password,name?}`), создаёт Pending-аккаунт без сессии; пароль
  хранится только как Argon2id-хеш, политика 6–256 символов, минимум одна
  буква и одна цифра; дубликат/невалидный вход не раскрывает существование
  аккаунта (`202 Pending` / `400`), действует rate limit.
- `POST /api/v1/auth/password/reset` — публичная заявка на сброс пароля
  (`{login,password}`): для активного логина сохраняет только Argon2id-хеш
  нового пароля в pending-заявке `auth_password_resets`; старый пароль
  действует до одобрения администратором. Валидный запрос (включая
  неизвестный/неактивный логин) получает generic `202 {"status":"Pending"}`;
  rate limit, Origin/CORS и аудит без секретов. `GET /api/v1/requests` отдаёт
  заявки сброса с `kind:"password_reset"`; `request:decide` approve заменяет
  пароль и отзывает все сессии аккаунта, reject требует причину и сохраняет
  текущий пароль; предложенный хеш очищается после любого решения.
- `POST /api/v1/auth/password/login` — вход по логину/паролю, rate limit по
  аккаунту и адресу, cookie `__Host-avari_session` (`Secure`, `HttpOnly`,
  `SameSite=Lax`, `Path=/`), ответ `{actor_id, role, csrf_token}`.
- `POST /api/v1/auth/tma` — проверка Telegram `initData` по Ed25519 на Node
  (production/test публичный ключ, `auth_date`, одноразовость `query_id`).
  При отсутствии `signature` используется только выделенный fallback-сервис
  `cmd/avari-auth` (HMAC Bot Token, подписанное Ed25519 краткоживущее
  подтверждение); неверная `signature` не вызывает downgrade.
- `POST /api/v1/auth/telegram/bot/start` и `POST /api/v1/auth/telegram/bot/exchange` — вход
  в Admin/Web ЛК через Telegram-бота: экран входа создаёт одноразовый запрос
  (`token` для `https://t.me/<bot>?start=login_<token>`, отдельный `poll_token`
  остаётся в браузере), открывает Telegram (десктоп/мобильный/веб) и опрашивает
  `exchange` (`202 pending` → `200` сессия + cookie). Бот по `/start login_<token>`
  показывает inline-кнопки «Подтвердить вход»/«Отмена» и через operator mTLS
  `POST /admin/v1/telegram/login/claim` подтверждает Telegram user.id. TTL 10 минут,
  в `auth.db` только SHA-256 хеши, повторный обмен невозможен, аудит без секретов;
  `403 account_not_bound` для непривязанного Telegram, `404 telegram_login_invalid`,
  `410 telegram_login_expired`. Домен/имя бота передаются в `avari-config.json`
  полем `telegramBotUsername`.
- `POST /api/v1/auth/telegram/web` — совместимый вход через Telegram Login Widget
  (`data` — поля callback с `id`, `auth_date`, `hash` и профилем). Node отправляет
  данные во внутренний `cmd/avari-auth` (`HMAC-SHA256(bot_token)` и проверка
  `auth_date`), получает краткоживущее Ed25519-подтверждение и выдаёт сессию
  аккаунту, привязанному к Telegram ID; роль проверяет приложение. Bot Token на
  Node не хранится. Веб-экраны входа используют bot deep-link, виджет остаётся
  только для совместимости/привязки; домен виджета должен быть добавлен у
  @BotFather командой `/setdomain`.
- `POST /api/v1/self/telegram/link` — привязка Telegram-аккаунта к текущей
  учётной записи из настроек: session cookie + `X-Avari-CSRF` + доверенный
  `Origin`, body `{data}` — callback Telegram Login Widget. Подпись и
  `auth_date` проверяются тем же fallback `cmd/avari-auth` (HMAC Bot Token на
  Node не хранится). Telegram ID уникален между аккаунтами: повторная привязка
  другого ID к аккаунту — `409 telegram_already_bound`, чужого уже занятого ID
  — `409 telegram_already_linked`, повтор того же ID идемпотентен; аудит
  `telegram_link` без данных виджета. `GET /api/v1/session` возвращает
  `telegram_bound` для экрана настроек и модального окна после входа, а
  также `name` (отображаемое имя аккаунта).
- `PATCH /api/v1/self/account` — изменение собственного отображаемого имени:
  session cookie + `X-Avari-CSRF` + доверенный `Origin`, body `{name}` (trim,
  до 128 байт, без управляющих символов, пустая строка очищает имя), ответ
  `{actor_id, name}`. `actor_id`, логин, роль и права не меняются; аудит
  `account_rename` не содержит значение имени.
- `cmd/avari-bot` — минимальный Telegram-бот TMA: читает Bot Token из файла
  `0600`, настраивает Menu Button `web_app` на доверенный `startUrl` и отвечает
  на `/start`/`/url` основной и резервной ссылкой с inline-кнопкой. При блоке
  `link` обрабатывает `/start link_<token>` (привязка) и `/start login_<token>`
  (вход через бота с inline-подтверждением и operator mTLS claim). Только
  исходящий HTTPS long polling; токен не пишется в логи. См.
  [`cmd/avari-bot/README.md`](cmd/avari-bot/README.md) и systemd units
  `avari-bot.service`/`avari-auth.service`.
- `POST /api/v1/auth/logout` — требует сессию, доверенный `Origin` и заголовок
  `X-Avari-CSRF`, отзывает сессию и очищает cookie.
- `POST /api/v1/auth/passkey/login/challenge` и
  `POST /api/v1/auth/passkey/login` — passkey как дополнительный способ входа
  (WebAuthn assertion, ES256/EdDSA, RP ID, trusted origin, challenge one-time,
  проверка счётчика). Регистрация passkey для авторизованной сессии —
  `/api/v1/auth/passkey/register/challenge` и `/api/v1/auth/passkey/register`.
- `POST /api/v1/session/commands` — команда Web/TMA в авторизованной сессии:
  cookie + `X-Avari-CSRF` + trusted `Origin` и канонический
  `avari-session-command-v1` с `role`, `actor_id`, `payload_sha256`. Сервер
  авторизует действие по роли сессии через `trust.RoleAllows`; критические
  действия требуют свежий trust checkpoint. Отказ `permission_denied` содержит
  `action`, состояние не меняется, а OperationID остаётся стабильным (повтор
  того же payload идемпотентен, другой payload — `409 Conflict`). Поле `grant`
  принимается только для совместимости старых клиентов и не участвует в
  проверке прав.
- Session-wrapper для `/api/v1/` возвращает `401 {"error":{"code":"unauthenticated"}}`
  при отсутствии/истечении сессии и `403` для недоверенного `Origin` или
  неверного `X-Avari-CSRF`; пустой `403` без тела для невалидной сессии не
  используется, чтобы клиенты не принимали истёкшую сессию за отказ grant.
- В конфигурации `avari-node` блок `Auth` задаёт `Accounts` (ActorID, Login,
  PasswordHash, Role, TelegramUserID), `TrustedOrigins`, `TMA` (BotID,
  PublicKey, MaxAge, FallbackURL, FallbackPublicKey) и `Passkey` (RPID,
  Origins). Без `Auth` маршруты существуют, но вход невозможен до настройки
  аккаунтов/доверенных origin.
- Один Telegram ID (`telegram_user_id UNIQUE`) привязан не более чем к одному
  аккаунту; повторная привязка к другому аккаунту возвращает `ErrConflict`.
  TMA-вход разрешён только аккаунту с ролью `user`; аккаунт `admin` с
  привязанным Telegram ID получает `403 account_not_bound`. `role:assign`
  меняет единственную роль аккаунта: после повышения до `admin` вход в TMA
  запрещён, после понижения обратно в `user` снова доступен.

Проверки E06:

```sh
go test -race ./internal/node/auth/... ./internal/node/transport/httpapi ./internal/node/trust
go test -race ./cmd/avari-node
```

Контрактные тесты проверяют OpenAPI ответов login/ошибок, cookie/CSRF/Origin,
TMA Ed25519/fallback/replay, passkey, grant v3 и отсутствие секретов в аудите.

## MCP-доступ для агентов (ADR-038, релиз 1.3.0)

Встроенный feature-flagged MCP-сервер Node (`internal/node/transport/mcp`) и
scoped bearer-токены (ADR-038). По умолчанию выключен; в конфигурации
`avari-node` блок `MCP` задаёт `{"enabled":bool,"token_ttl_days":int}`
(`token_ttl_days` 1..365, по умолчанию 90; неизвестные поля отклоняются).
При `enabled=false` (или отсутствии блока) `POST /mcp/v1` отвечает `404`, а
session/operator-обёртка его не открывает. Включённый endpoint принимает
только `Authorization: Bearer <token>`, отвечает `application/json` с
`Cache-Control: no-store`, лимит тела 256 KiB; session cookie/CSRF/operator
mTLS не принимаются.

- Токены: `GET /api/v1/self/mcp/tokens` (метаданные своих токенов),
  `POST /api/v1/self/mcp/tokens` (`{name,scopes}` → `201` с сырым `token`
  один раз; без привязки Telegram → `403 telegram_required`),
  `DELETE /api/v1/self/mcp/tokens/{id}` (`204`, чужой/неизвестный `404`).
  Требуют session cookie; мутации — доверенный `Origin` и `X-Avari-CSRF`.
  Доступны ролям `user` и `admin` без `self:*` policy. В `auth.db` хранится
  только SHA-256 hex (`auth_mcp_tokens`, аддитивная таблица;
  `node_storage_schema`/`compat.json` не меняются). Сырой токен — 32
  случайных байта base64url, показывается один раз.
- Scopes v1 (`internal/node/mcp`): `user` — `profiles:read`,
  `profiles:write`, `profiles:export`; `admin` — `servers:read`,
  `requests:read`, `requests:decide`, `operations:read`. Неизвестные,
  дублирующиеся и несовместимые с ролью значения отклоняются; на каждом
  `tools/call` дополнительно проверяются `trust.RoleAllows(role, action)` и
  владение объектом.
- `POST /mcp/v1`: JSON-RPC 2.0 Streamable HTTP (`initialize` с
  `protocolVersion: 2025-03-26`, `capabilities: {"tools":{},"resources":{}}`,
  notifications → `202`, `ping`, `tools/list`, `tools/call`,
  `resources/list`, `resources/read`). Rate limit — in-memory fixed window 60
  запросов/минуту на `token_id` (fallback actor): HTTP `429 rate_limited` +
  `Retry-After: 60` + аудит без токена. Актуальный манифест
  `api/mcp/tools-v3.json` (`avari-mcp-tools-v3`, 15 инструментов;
  `tools-v1.json`/`tools-v2.json` — исторические): read-only `get_me` (любой
  валидный токен); `user` (`profiles:read`): `list_profiles`, `get_profile`,
  `get_availability`, `get_limits`, `get_operation` (только свои объекты);
  `admin`: `list_requests`/`get_request` (`requests:read`),
  `list_nodes`/`get_node`/`check_servers` (`servers:read`), `get_operation`
  (`operations:read`). `check_servers` отражает Collector down/partial/stale и
  stale trust без секретов и Collector-токена. Write-инструменты W2:
  `prepare_create_profile` (`user`, `profiles:write`, `self:profile:create`;
  canonical protocol/route/name и id), `prepare_approve_request`/
  `prepare_reject_request` (`admin`, `requests:decide`, `request:decide`;
  reason обязателен для reject); они не меняют состояние, а создают
  pending-действие в аддитивной `auth.db` `auth_mcp_pending` (TTL 10 минут,
  digest параметров, идемпотентность по `(actor_id, operation_id)`).
  Подтверждение — только operator mTLS endpoints
  `GET /admin/v1/mcp/confirmations/pending`, `POST .../{id}/notified` и
  `POST .../{id}/decision` (`{"decision":"approve"|"reject",
  "telegram_user_id":...}`), которые перепроверяют токен/роль/scope,
  привязку Telegram, TTL, свежий trust для `request:decide`, лимит профилей
  и исполняют действие существующим session/request pipeline. Telegram-бот
  (блок `mcp` в конфиге, см. `cmd/avari-bot/README.md`) опрашивает pending по
  operator mTLS и показывает inline-кнопки; бот не получает MCP-токены.
- Экспорт W3 (`profiles:export`, `self:profile:export`):
  `prepare_export_profile` (`{profile_id, operation_id?}`) проверяет
  владение/активность/подтверждённость профиля и создаёт pending-действие без
  конфигурации/QR/ссылок. Approve экспортирует через runtime gate (лимит
  12000 байт) в процесс-локальный одноразовый артефакт (`TTL 5 минут`,
  max 64, память процесса; в БД/диск не пишется) с файлом
  `avari-<profile_id>.conf` и PNG QR (`go-qrcode` 256 px; >2953 байт →
  `qr_available:false`). Ответ подтверждения содержит `artifact:
  {filename, config_base64, qr_png_base64?, qr_available, size, sha256?,
  expires_at}` только оператору/боту; в `result_json`/аудите — только
  метаданные и SHA-256 хеш. Бот отправляет файл документом и QR фото
  (`sendDocument`/`sendPhoto` multipart, безопасные подписи, fallback
  документом/сообщением; base64 валидируется строго). MCP resources
  (bearer + `profiles:export` + `user`): `resources/list` отдаёт только свои
  готовые артефакты `avari://exports/<id>`, `resources/read` одноразово
  потребляет и возвращает только base64 `blob` конфигурации и (если есть)
  QR `image/png`; чужой/истёкший/потреблённый → `-32002`, нет scope/роли →
  `-32003`, неверные params → `-32602`. Доставка ботом артефакт не
  потребляет. UI/SDK (W4) реализованы 24.12.2026; реальный E2E на
  синтетическом Node (`P10-REAL-17`, 20/20), `compat.json` 1.3.0, preflight и
  synthetic upgrade/rollback rehearsal (W5) выполнены 24.12.2026; публикация
  `v1.3.0` и ручная проверка живым MCP-клиентом/Telegram остаются
  release-time. `user` `rotate/revoke/block/unblock` не экспонируются
  действующей политикой ролей.
- Аудит: `mcp_token_issue`, `mcp_token_revoke`, `mcp_tool_call` (actor, tool,
  `Allowed|Denied|Error`, безопасный detail/id или код ошибки),
  `mcp_action_prepare`, `mcp_action_confirm`, `mcp_action_result`,
  `mcp_resource_call`, `mcp_export_artifact` (profile_id/artifact_id/size/
  qr_available/outcome и SHA-256 хеш конфигурации) без сырого токена, хеша,
  паролей, содержимого конфигурации/QR и ссылок.
- Проверки: `go test -race ./internal/node/mcp ./internal/node/auth/accounts
  ./internal/node/transport/httpapi ./internal/node/transport/mcp
  ./internal/telegrambot ./cmd/avari-node`; `sh scripts/check-boundaries.sh`;
  `go test -race ./...`; `go vet ./...`. Детали, результаты 1.3.0 и
  ограничения (реальный MCP-клиент/Telegram — release-time, `oasdiff`/`protoc`
  отсутствуют, multinode на macOS не прошёл из-за длины пути сокета):
  `_docs/development/mcp-agent-adr.md`, `_docs/modules/M14-mcp-agent-access.md`,
  `_docs/development/release/e06-contract-v14-notice.md`,
  `_docs/development/release/evidence/1.3.0-release-2026-12-24.md`.

## Наблюдаемость E07: Probe и Collector

Реализованы отдельные `cmd/avari-collector` и `cmd/avari-probe` на пакете
`internal/monitoring`. Collector хранит историю в SQLite с retention, принимает
пакеты наблюдений и heartbeat с отдельным токеном Probe (только отчётность) и
отдаёт read-only API по отдельному токену: `/api/v1/monitoring/status`,
`/connectivity`, `/history`, `/alerts`. Наблюдение содержит `probe_id`, `point`,
`type`, `target`, `observed_at`, `status`, `latency_ms`/`detail` без секретов.
Повтор `id` идемпотентен (дедупликация). Retention удаляет старые наблюдения.

- `Fresh` — последнее наблюдение/heartbeat моложе `stale-after`; `Down` в этом
  окне — подтверждённый отказ. `Stale` — данные устарели (сохраняется
  `last_known_status`). `Unknown` — подтверждённого наблюдения ещё нет.
- Алерт открывается после `alert-threshold` последовательных `Down` и
  закрывается при `Up`; история алертов доступна в `/alerts`.
- Probe использует ограниченную очередь (по умолчанию 100): при недоступности
  Collector старые наблюдения вытесняются, а после восстановления отправляется
  явный маркер `type=gap` с числом потерянных; `/history` возвращает `gaps`.
  VPN/runtime и локальный failover не обращаются к Collector и продолжают работу.

Проверки:

```sh
go test -race ./internal/monitoring
```

Синтетические тесты покрывают дедупликацию, retention, Stale/Unknown, алерты,
недоступность Collector с ограниченной очередью и восстановлением с видимым
пробелом в истории. Отказ Collector во время каскадного failover и развёртывание
на чистых Linux VM проверяются отдельными свидетельствами E05/E07/E08-S01.

## Каскады E05: политика, sticky failover и RuntimePort cascade

Пакет `internal/cascade` реализует решения ADR-036 без секретов:
- `Policy`/`Rule` поддерживают упорядоченные правила `domain-suffix`,
  `ip-cidr`, `port` (включая диапазон) и `transport` (TCP/UDP) с действиями
  `Direct`/`Cascade`; первое совпадение выигрывает, default — `Cascade`.
  DNS и UDP матчатся теми же правилами. Невалидная политика, неизвестный
  профиль или несовпавшая версия политики дают fail closed (`Cascade`), а не
  неявный Direct.
- `Engine.ApplyCascade` сохраняет durable intent до вызова Gate, затем
  подтверждает результат только через `ObserveCascade`. Повтор того же
  `operation_id` и содержимого идемпотентен; другое содержимое под тем же ID —
  конфликт; устаревшая версия отклоняется. Потеря ответа/рестарт оставляет
  `Pending`, `Recover` повторно наблюдает без второй мутации; состояние хранится
  в памяти или SQLite (`OpenSQLiteStore`).
- `Evaluate`/`ApplyHealth` выполняют локальный health-check с порогами,
  cooldown и sticky failover без автоматического failback; при отсутствии
  здорового Exit состояние `unavailable` (fail closed только для Cascade-класса).
  Ручное переключение разрешено только на включённый и здоровый Exit; `force`
  явно фиксируется в аудите. Collector в решении не участвует.
- RuntimePort расширен совместимо: `Capabilities.Cascade`, эндпоинты
  `POST /runtime/v1/cascade/apply` и `POST /runtime/v1/cascade/observe`
  (клиент `ApplyCascade`/`ObserveCascade`). Существующий `/runtime/v1` не
  изменён; observer-сервер не открывает мутацию.

Проверки:

```sh
go test -race ./internal/cascade ./internal/runtimeport
```

Синтетические тесты подтверждают version fencing, идемпотентность, recovery
после потери ответа/рестарта, TCP/UDP/DNS split, sticky failover без failback,
fail closed, ручное переключение с аудитом и независимость от Collector.
Реальный Linux VM datapath POC-001–005 (AWG/Hy2/Mieru Double Hop, фактический
egress, split на маршрутах, Collector down во время failover) подтверждён
отдельными VM-прогонами: `_docs/development/release/evidence/vm-cascade-2026-12-21.md`.

## Импорт пользователей Avari Keys E08-S09 — отменён, вне scope

**Решение владельца 22.12.2026: E08-S09 отменён полностью.** Экспорт/миграция
пользователей Avari Keys не выполняются; production CLI/экспортёр/runbook не
нужны; пакет `internal/importusers` не подключается к production и сохранён
только как исторический синтетический артефакт. Старые пользователи Avari Keys
регистрируются в v2 заново; старые профили, ключи и пароли не переносятся.

Пакет `internal/importusers` (исторический) реализует синтетическую репетицию:
- `ParseExport` принимает только белый список полей (`source`,
  `legacy_user_id`, `name`, `login`, `telegram_user_id`). Любые лишние поля
  (`profiles`, `credentials`, права/роли/токены и т.п.) помечают строку
  `Invalid` с именем поля и никогда не импортируются; значения не попадают в
  отчёт и аудит.
- `Service.DryRun` не меняет состояние и классифицирует строки `New`,
  `Existing`, `Duplicate`, `Conflict` (несовпадение имени/удалённая карточка,
  занятый логин/Telegram, дубликат legacy ID в партии) и `Invalid`.
- `Service.Apply` по умолчанию отказывает при `Invalid`/`Conflict`; явные
  `SkipInvalid`/`KeepExistingOnConflict` разрешают контролируемое продолжение с
  сохранением отчёта. Импорт карточки идемпотентен (source + legacy_user_id),
  привязывает локальный аккаунт (`login`/`telegram_user_id`, роль `user`) и
  выдаёт **новый** профиль через `NodeProfileIssuer` (реальные `commands`,
  `storage`, reconciler и FakeGate в синтетической репетиции) со стабильным
  OperationID. Повторный импорт не создаёт второй профиль и не меняет
  существующие данные; партии сохраняются в SQLite-аудите без секретов.

Проверка синтетической репетиции (dry-run, конфликты, дубликаты, лишние поля,
повторный импорт, привязка аккаунта и выдача нового профиля):

```sh
go test -race -v ./internal/importusers
```

Профили, credentials и прежние права в переносимых данных отсутствуют по
построению; реальная выгрузка Avari Keys не выполняется — импорт отменён,
пользователи регистрируются в v2 заново (см. release-документацию).

## Самостоятельная регистрация и одобрение (`contracts/e06-v6`)

- `POST /api/v1/auth/register` (`{login,password,name?}`) создаёт
  self-registered аккаунт в статусе Pending (`202 {"status":"Pending"}` без
  cookie); пароль — Argon2id, политика 12–256 (буквы + не-буква), rate limit,
  generic `202` для дубликата, аудит без секретов.
- Password/TMA/passkey login для Pending/Rejected отвечает `403
  registration_pending`/`registration_rejected` без сессии/grants.
- `GET /api/v1/requests` (`request:read`) отдаёт заявки `New/Approved/Rejected`;
  `POST /api/v1/session/commands` action `request:decide` (критический grant +
  свежий trust) выполняет approve/reject (`202 {"status":"Applied"}`).
  Approve даёт роль `user`; права роли (`self:profile:*`, `self:limit:read`,
  billing) действуют автоматически по `trust.RoleAllows` без baseline grants
  и без authority key. Блок `Auth.Registration`
  (`AuthorityKeyFile`/`GrantTTL`) принимается для совместимости старых
  конфигураций и игнорируется.
- Назначение ролей: `GET /api/v1/roles` отдаёт `accounts[]` (`version`) и
  `roles[].assignable`; `POST /api/v1/session/commands` action `role:assign`
  (критический grant + свежий trust, `command.profile_id=actor_id`,
  `expected_version`, payload `{"role":"user"|"admin"}`) меняет роль
  существующего аккаунта, отзывает сессии цели, запрещает self-change и
  снятие последнего admin, не допускает эскалации/старых grants;
  неизвестная роль отклоняется. В справочной матрице `roles[]` также
  возвращаются исходные тарифные роли `standard` (Стандарт, 6 ключей),
  `premium` (Премиум, 20 ключей), `exclusive` (Эксклюзив, назначенные
  серверы) и `test` (Тест, 1 профиль на 7 дней) с `kind:"tariff"` и
  `assignable:false`; `limit:write` принимает эти роли как субъекты лимитов
  наряду с `admin`/`user`/`operator`. Billing в v6 не
  добавлялся.
- Тесты: `go test -race ./internal/node/transport/httpapi -run 'TestRegistration|TestRoleAssign'`.
  Контракт: `contracts/e06-v6`, уведомление B —
  `_docs/development/release/e06-contract-v6-notice.md`.

## Pull-обновление

`cmd/avari-cluster-updater` проверяет подписанный `release-manifest.json`, сверяет
пару версий с `packaging/release/compat.json`, скачивает и проверяет bundle, затем
запускает `scripts/release/upgrade.sh` с настроенными хуками backup/maintenance.
Workflow `.github/workflows/release.yml` собирает архивы для `linux/amd64` и
`linux/arm64`, подписывает manifest и публикует GitHub Release без адресов
серверов. Установка, ключи и конфигурация — в
[runbook E08](../_docs/development/release/e08-deployment-runbook.md#автоматическое-pull-обновление-avari-cluster-updater),
порядок действий перед тегом — в
[чеклисте релиза](../_docs/development/release/release-checklist.md).

Проверки updater:

```sh
go test -race ./internal/updater ./cmd/avari-cluster-updater
```

## Клиентские session/admin/self маршруты (ревизия v2)

Подключено в `cmd/avari-node/main.go`:
`GET /api/v1/node`, `GET /api/v1/discovery` (проверенный подписанный registry из
`Discovery` конфигурации или `POST /admin/v1/discovery`), `GET /api/v1/session`
(actor/role/node/cluster/permissions; `grants` — deprecated для диагностики), `GET /api/v1/operations/session-probe`,
`GET /api/v1/profiles`, `GET /api/v1/self/profiles[/{id}]`,
`GET /api/v1/self/availability`, `GET /api/v1/audit?operation_id=`,
`GET /api/v1/users[/{id}]` (session admin или прежний signed catalog),
`GET /api/v1/{membership,trust,grants,nodes,cascades,requests,roles,billing,monitoring/overview}`.

`POST /api/v1/session/commands` принимает `{command, payload}` (legacy `grant` игнорируется); расширенный
payload профиля `{protocol, name?, route?, owner_id?, user_id?, profile_id?,
server_id?}` поддержан для `create`/`critical:create`/`self:profile:create`;
`revoke`/`critical:revoke`, `rotate`/`critical:rotate` и `user:write`
(каталог через session) также поддержаны. Для `self:profile:create` непустой
`server_id` проверяется по агрегированному каталогу серверов (локальный узел,
admin metadata и trust registry): неизвестный или недоступный сервер даёт
`400 invalid_request`, пустой `server_id` сохранён для обратной совместимости,
маршруты `Direct` и `Double Hop` принимаются как прежде.

`GET /api/v1/self/availability` и MCP `get_availability` возвращают безопасную
проекцию всех серверов кластера (не только текущего узла): `id`, `name`
(отображаемое имя из admin metadata или `id`), `country?`, `role`
(`Entry`/`Exit`/`Owner`/`Node`), `access?`, `protocols`, `status`
(`Available`/`Checking`/`Unavailable`), `at`, `source` (`Local`/`Metadata`/
`Registry`), `reason?`, `supports_direct` и `supports_double_hop` (по
сохранённым metadata/cascades), а также `checked_at` и `stale`. `address`,
секреты, токены и внутренние ключи не возвращаются; при сбое чтения registry
или admin metadata локальный узел остаётся в проекции, а ответ помечается
`stale=true` без деталей ошибки. Admin metadata узлов (`node:write`) принимает
необязательные `name` (до 128 символов, включая кириллицу) и `country` (до 64
символов) с обратной совместимостью существующих payload/событий и additive
миграцией `admin.db`.

Owner export
`/api/v1/profiles/{id}/config/{challenge,}` работает по session cookie
(admin — любой профиль, user — только свой) и по прежнему
operator mTLS+proof.

Конфигурация стенда: `Auth.TrustedOrigins`, `Auth.Accounts` (Argon2id-хеш через
`go run ./cmd/avari-auth -hash-password`), `Discovery` (подписанный registry).
Точечные `Grants` (события `avari-membership issue-session-grant`) больше не
требуются для обычной работы и остаются legacy/диагностическим контуром.
Подробности и ограничения: `_docs/development/release/e06-contract-freeze.md`
(ревизия v2). Проверки: `go test -race ./internal/node/transport/httpapi
./internal/node/trust ./cmd/avari-node`.
