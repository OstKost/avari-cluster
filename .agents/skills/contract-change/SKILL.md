---
name: contract-change
description: >-
  Меняет сетевой контракт Avari Cluster (OpenAPI, Protobuf, HTTP/session/grant
  действия, fixtures потребителей) с проверкой совместимости и уведомлением клиентов.
  Использовать при правках backend/api/, backend/gen/, маршрутов API, ролей/grants
  или клиентских fixtures по контракту.
---

# Изменение контракта

## Перед работой

1. Прочитай [`AGENTS.md`](../../../AGENTS.md), [`backend/AGENTS.md`](../../../backend/AGENTS.md), [`M10-transport.md`](../../../_docs/modules/M10-transport.md), [`client-contract-freeze.md`](../../../_docs/development/client-contract-freeze.md) и последнее уведомление `_docs/development/release/e06-contract-v8-notice.md` (и v6/v7/v5 по нужной поверхности).
2. Сверь решения/статусы в [`decisions.md`](../../../_docs/v0.7/decisions.md) и [`post-rc-decisions.md`](../../../_docs/development/release/post-rc-decisions.md). Изменение состава первого релиза, trust boundary или grants требует решения владельца; не принимай его молча.
3. Зафиксируй baseline: базовый коммит/ветку и каталог его `api/` (например, `git archive <base> api | tar -x -C <tmp>`). Сравнивай с ним, а не с рабочей копией.

## Порядок

1. Сформулируй аддитивное изменение схемы, совместимость и fixtures до реализации. Ломающее изменение требует нового versioned contract/ADR и согласованного перехода потребителей (сначала поставщик, затем потребители).
2. Обнови `backend/api/openapi.yaml` и/или `backend/api/proto/avari/cluster/v1/trust.proto`. Не редактируй `backend/gen/` вручную; перегенерируй закреплёнными версиями из CI (`protoc 29.3`, `protoc-gen-go v1.36.5`, `protoc-gen-go-grpc v1.5.1`).
3. Сохраняй строгий JSON, лимиты тел, коды ошибок, `Cache-Control: no-store`, проверку Origin/CSRF, свежести trust и role-aware grants. Критические действия требуют свежий trust; неизвестный/отозванный/просроченный grant — fail closed. Для денег используй int64 копейки и идемпотентность `operation_id`, если затрагиваешь billing.
4. Добавь/обнови контрактные и негативные тесты (401/403/409/422, повтор/конфликт, чужой ресурс, отсутствие секретов в аудите/ответах). Обнови fixtures и типы потребителя (`packages/client-sdk`, при необходимости приложения), не ослабляя assertions.
5. Обнови документацию: `client-contract-freeze.md`, новое уведомление `_docs/development/release/e06-contract-vN-notice.md` (endpoints, grants, payload/ответы, идемпотентность, миграция), при необходимости `backend/README.md`, module card и app README. При изменении поведения клиента используй [`client-change`](../client-change/SKILL.md).

## Проверки

Из `backend`:

```sh
sh scripts/check-proto.sh
sh scripts/check-compatibility.sh "$BASE_API"
sh scripts/check-boundaries.sh
go test -race ./...
go vet ./...
go test -race ./internal/node/transport/httpapi -run Contract
```

Для затронутого клиента из корня: `npm run verify`, `npm run e2e:fixtures`; при работе с реальным API — `npm run e2e:real:single`/`multinode` через [`regression-e2e`](../regression-e2e/SKILL.md). В отчёте укажи baseline, результаты проверок, обновлённые notices/fixtures и оставшиеся блокеры/зависимости.
