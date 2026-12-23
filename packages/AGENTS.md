# Общие клиентские пакеты

Каталог `packages/`: `@avari/client-sdk` (registry/RTT, сессия/CSRF, операции, Owner export, fixtures) и `@avari/ui-react` (общие React-компоненты на дизайн-системе `@avari/ui`). Общие клиентские правила см. в [`apps/AGENTS.md`](../apps/AGENTS.md); здесь — только особенности пакетов.

## Правила

- SDK — контрактный слой для Admin, Web ЛК и TMA: следи за соответствием `contracts/e06-v8` (включая v6/v7/v8), `client-contract-freeze.md` и notices. Изменение типа/ошибки/сценария синхронизируй с fixtures, unit-тестами и README пакета.
- Не сохраняй секреты/сессии в `localStorage`; CSRF — только `sessionStorage`; черновики — через `stripSecrets`; `OperationTracker` сохраняет стабильный `OperationID`, `403/409/422` не повторяются автоматически; Owner export идёт напрямую на доверенный origin Owner без кеша.
- Список активных протоколов не включает VLESS (временно отключён); не обходи проверки `isProtocolEnabled`/валидацию мутаций.
- `ui-react` использует токены/паттерны `@avari/ui` и не добавляет бизнес-логику биллинга. Публичные компоненты и состояния должны сохранять доступность и три темы.
- Не редактируй `dist/`/`dist-demo/` вручную; собирай из исходников. Изменения контракта `@avari/ui` требуют обновления `design-system/handoff/` и версии по правилам design-system; не смешивай их с бизнес-логикой приложений.

## Проверки

```sh
npm run test:sdk
npm run test:ui
npm run typecheck
npm run build:sdk
npm run e2e:fixtures
```

Для реального API/браузерных сценариев используй [`regression-e2e`](../.agents/skills/regression-e2e/SKILL.md). В отчёте укажи команды, результаты и пропущенные проверки.
