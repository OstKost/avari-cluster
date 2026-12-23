# M01 · trust

- **Назначение:** проверка authority-подписанных событий membership, grants v1/v2/catalog/v3, свежести доверия, критических операций и подписанных результатов. Не исполняет доменные операции и не хранит credentials.
- **Контракты и инварианты:** `avari-node-event-v1`, `avari-grant-v2`, `avari-catalog-grant-v1`, `avari-grant-v3`, `avari-session-command-v1`, `avari-trust-checkpoint-v1`. Обычные session-действия авторизуются по роли через `RoleAllows(role, action)`; неизвестный/просроченный/отозванный legacy grant и отсутствие свежести критического действия fail closed. Для legacy grant контура подпись grant и команды проверяется независимо; role-конверт сессии проверяет политику роли и свежесть критического действия.
- **Данные и зависимости:** SQLite `trust.db` (identity, nodes, grants, grant_events, trust_events), только stdlib/crypto + go-jose; не импортирует storage/transport.
- **Security и ошибки:** `ErrUnauthorized`, `ErrStale`, `ErrGrantRevoked`, конфликты истории; отказ не меняет состояние. Аудит хранит хеши, не секреты.
- **Исходники:** `backend/internal/node/trust/`; write scope — только владелец контрактов (stream A). Doubles: in-memory registry/freshness в тестах.
- **Приёмка:** `go test -race ./internal/node/trust ./cmd/avari-node`, контрактные тесты grant v3/checkpoint; ADR-012/022, OQ-01–03/09.
- **Открытые зависимости:** численный предел длительной изоляции и `expires_at` профиля до POC-009/RC; реальные клиентские сертификаты вне стенда.
