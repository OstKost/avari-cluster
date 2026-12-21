# Клиентские приложения Avari Cluster

Монорепозиторий клиентского потока B (E06) первого публичного релиза:

| Каталог | Назначение | Статус против реального API |
|---|---|---|
| [packages/client-sdk](../packages/client-sdk/README.md) | общий TS SDK: registry/RTT, сессия/CSRF, grant v3/session command, Operation Tracker, Owner export, fixtures POC-010 | SDK-тесты пройдены; реальный bootstrap/сессия **blocked** потоком A |
| [apps/web-admin](web-admin/README.md) | Web Admin — основной полный админ-контур (E06-S02) | fixtures E2E + A11Y пройдены; реальный API **blocked** потоком A |
| [apps/web-lk](web-lk/README.md) | Web ЛК — пользовательский кабинет | fixtures E2E + A11Y пройдены; реальный API **blocked** потоком A |
| [apps/tma](tma/README.md) | TMA User — Telegram Mini App (E06-S04) | fixtures E2E + A11Y пройдены; реальный API и Telegram-окружение **blocked** |

Общие React-компоненты (`@avari/ui-react`) и дизайн-система (`@avari/ui` 1.0.0, каталог `design-system/`) переиспользуются Web Admin, Web ЛК и TMA.

## Быстрый старт

```sh
npm install
npm run test
npm run typecheck
npm run lint
npm run build:apps
npm run e2e:fixtures   # Playwright/Chrome по production-сборкам + fixtures
npm run e2e:real       # запускает реальный avari-node; фиксирует блокеры потоком A
```

Подробности контракта и блокеров: [_docs/development/client-contract-freeze.md](../_docs/development/client-contract-freeze.md), отчёт POC-010: [_docs/development/poc-010-report.md](../_docs/development/poc-010-report.md), пакет свидетельств: [_docs/development/release/client-release-evidence.md](../_docs/development/release/client-release-evidence.md).

## Границы первого релиза

- Входят Web Admin, Web ЛК, TMA User и общий SDK (E06-S05).
- Desktop Admin (E06-S03/S06) и Mobile Client (E06-S07) вынесены за первый релиз/бэклог.
- v0.8 M19–M23 пользовательские экраны (usage, billing, self-service, support, AI assistant) не добавлялись; административный биллинг оставлен по явному требованию Web Admin.
- Backend-контракты, OpenAPI, Proto и auth-схемы принадлежат потоку A (Release); клиентская ветка их не изменяет.
