# M10 · transport / contracts

- **Назначение:** REST/OpenAPI и gRPC/Protobuf контракты Node, auth/session API, monitoring API, fixtures и контрактные тесты. Единственный владелец записи — поток A; поток B потребляет контракты.
- **Контракты и инварианты:** `backend/api/openapi.yaml` (OpenAPI 3.0.3), `backend/api/proto/avari/cluster/v1/trust.proto`, `backend/gen/`; строгий JSON (DisallowUnknownFields), лимиты тел, `Cache-Control: no-store`, единые коды ошибок (`permission_denied` с `action` для отказа по роли); авторизация session-действий — по роли через `trust.RoleAllows`, критические действия требуют свежий trust.
- **Зависимости:** transport вызывает application-фасады; не обращается к SQL/Gate напрямую; проверка границ `scripts/check-boundaries.sh`.
- **Исходники:** `backend/internal/node/transport/{httpapi,trustgrpc}`, `backend/internal/monitoring` HTTP handler, `backend/api/`, `backend/gen/`.
- **Приёмка:** `go test -race ./internal/node/transport/... ./internal/node/transport/httpapi -run Contract`, `scripts/check-proto.sh` (при наличии pinned protoc), `scripts/check-compatibility.sh`.
- **Открытые зависимости:** изменения после заморозки — только PR в контракт с уведомлением потока B; клиентские E2E против реального API.
