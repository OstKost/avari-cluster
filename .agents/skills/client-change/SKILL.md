---
name: client-change
description: >-
  Реализует и проверяет клиентский контур Avari Cluster: client-sdk, Admin,
  Web ЛК, TMA User, ui-react и дизайн-систему @avari/ui. Использовать при задачах
  в apps/, packages/, design-system/ и связанных клиентских fixtures/тестах.
---

# Изменения клиентов

## Перед работой

1. Прочитай [`AGENTS.md`](../../../AGENTS.md), [`apps/AGENTS.md`](../../../apps/AGENTS.md) или [`packages/AGENTS.md`](../../../packages/AGENTS.md), а для дизайн-системы — [`design-system/AGENTS.md`](../../../design-system/AGENTS.md).
2. Открой [`apps/README.md`](../../../apps/README.md), README конкретного приложения/пакета, [`client-contract-freeze.md`](../../../_docs/development/client-contract-freeze.md) и нужное уведомление `e06-contract-v*-notice.md`.
3. Для UI/дизайна: [`design-system/MASTER.md`](../../../design-system/MASTER.md), [`handoff/README.md`](../../../design-system/handoff/README.md), при необходимости [`client-design.md`](../../../_docs/development/client-design.md).
4. Для формы/сценария ключей Web ЛК: [`web-key-regression.md`](../../../_docs/development/testing/web-key-regression.md).

## Границы и инварианты

- Backend-контракты, OpenAPI, Proto и auth-схемы принадлежат потоку A/backend: не меняй их в клиентской задаче. При нехватке контракта зафиксируй расхождение в issue/`client-contract-freeze.md`.
- Сессия — HttpOnly cookie; CSRF только в `sessionStorage`; секреты, пароли, токены и приватные ключи не пишутся в `localStorage`, логи, черновики и артефакты. Черновики проходят `stripSecrets`.
- `OperationID` стабилен при reload, смене API Node и повторном входе; 403/409/422 не повторяются автоматически; после смены Node проверяется сессия. Экспорт — только напрямую с доверенного origin Owner (`challenge` → `config`), без проксирования и кеширования.
- Права проверяет сервер; UI-скрытие/блокировка — не граница безопасности. Учитывай baseline grants, роли `user`/`admin`, `403 stale-trust`, `409 conflict`, `422` и Pending/Applied состояния.
- Протоколы первого релиза: AmneziaWG, Hysteria 2, Mieru (Direct/Double Hop); VLESS + REALITY временно отключён во всех UI/SDK/валидации ([`vless-disabled.md`](../../../_docs/development/release/vless-disabled.md)).
- UI: переиспользуй `@avari/ui` токены и `@avari/ui-react`; темы dark/light/fantasy; семантика, подписи, фокус-трап/Escape/возврат фокуса; 375/390 px без горизонтальной прокрутки. Не добавляй бизнес-логику биллинга в `@avari/ui`.
- Fixtures — синтетическая проверка UI, не доказательство готовности реального API. Не ослабляй тесты.

## Проверки

Из корня; после изменений клиента пересобирай production-сборки перед браузерными E2E:

```sh
npm run verify
npm run test:sdk
npm run test:ui
npm run e2e:fixtures
npm run e2e:web:keys    # изменения формы/сценария ключей Web ЛК
npm run e2e:web
npm run e2e:real:single
npm run e2e:real:multinode
```

Для разбора браузерных/E2E проверок и live-smoke используй [`regression-e2e`](../regression-e2e/SKILL.md). При изменении поведения обновляй README приложения/пакета, `handoff/` для контракта компонентов и при необходимости evidence; в отчёте укажи команды, счётчики, пропуски и блокеры.
