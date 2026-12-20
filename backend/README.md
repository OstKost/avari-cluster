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
