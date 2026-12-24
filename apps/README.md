# Клиентские приложения Avari Cluster

Монорепозиторий клиентского потока B (E06) первого публичного релиза:

| Каталог | Назначение | Статус против реального API |
|---|---|---|
| [packages/client-sdk](../packages/client-sdk/README.md) | общий TS SDK: registry/RTT, сессия/CSRF, register/approval/role:assign v6, grant v3/v5/v6/v7/v8, billing v7, limits/admin v8, MCP-токены (list/create/revoke), все серверы `self/availability`, авто-имя ключа `generateClientKeyName`, Operation Tracker, Owner export, passkey, Telegram-привязка, fixtures POC-010 | unit 55/55 + UI 19/19 + fixtures E2E 31/31 + реальный E2E pass на `contracts/e06-v8` (одноузловой 20/20, включая MCP `P10-REAL-17`; многоузловой real E2E в текущем окружении не подтверждён из-за macOS-лимита пути сокета) |
| [apps/admin](admin/README.md) | Admin — основной полный админ-контур (E06-S02) | fixtures + A11Y + реальный E2E pass (`contracts/e06-v8`); v6 Заявки/Роли, v7 Биллинг, v8 Trust/Nodes/Каскады/Лимиты, block/unblock/Collector, MCP-токены W4 в настройках, optional node name/country в форме узла (2.4.0); скрытых разделов нет |
| [apps/web-lk](web-lk/README.md) | Web ЛК — пользовательский кабинет | 4 раздела «Ключи/Архитектура/Оплата/Профиль» (2.4.0), создание ключа с русским названием, типом Прямой/Каскад, выбором страны/сервера из всех серверов кластера, авто-протоколом и авто-именем после выборов, авто-статусом Pending; fixtures + A11Y + реальный E2E pass (`contracts/e06-v8`, включая публичную регистрацию/одобрение, billing v7 с карточкой «Баланс», self-лимиты, Telegram-привязку в профиле без авто-модалки и MCP-токены W4) |
| [apps/tma](tma/README.md) | TMA User — Telegram Mini App (E06-S04) | 3 вкладки «Профили/Мониторинг/Оплата» (2.4.0), создание ключа с теми же шагами и авто-именем, мониторинг всех серверов, оплата с карточкой «Баланс»; fixtures + A11Y (включая MCP-токены W4) + реальный E2E pass на v6 (Ed25519 initData, отказ 403); реальные Telegram-клиенты — **release-time QA** (не RC-блокер; [чеклист и фикстуры](../_docs/development/release/tma-real-telegram-qa.md)) |

Общие React-компоненты (`@avari/ui-react`, включая `McpTokensCard` W4) и дизайн-система (`@avari/ui` 1.0.0, каталог `design-system/`) переиспользуются Admin, Web ЛК и TMA.

## Быстрый старт

```sh
npm install
npm run test
npm run typecheck
npm run lint
npm run build:apps
npm run e2e:fixtures   # Playwright/Chrome по production-сборкам + fixtures (31/31)
npm run e2e:real       # реальный avari-node (contracts/e06-v8): одноузловой 20/20 (включая MCP P10-REAL-17); многоузловой real в текущем окружении не подтверждён (macOS-лимит пути сокета)
```

Подробности контракта и блокеров: [_docs/development/client-contract-freeze.md](../_docs/development/client-contract-freeze.md), отчёт POC-010: [_docs/development/poc-010-report.md](../_docs/development/poc-010-report.md), пакет свидетельств: [_docs/development/release/client-release-evidence.md](../_docs/development/release/client-release-evidence.md), запрос контракта v3: [_docs/development/release/e06-contract-v3-request.md](../_docs/development/release/e06-contract-v3-request.md), manual QA TMA: [_docs/development/release/tma-real-telegram-qa.md](../_docs/development/release/tma-real-telegram-qa.md).

## Границы первого релиза

- Входят Admin, Web ЛК, TMA User и общий SDK (E06-S05).
- Desktop Admin (E06-S03/S06) и Mobile Client (E06-S07) вынесены за первый релиз/бэклог.
- v0.8 M19–M23 пользовательские экраны (usage, billing, self-service, support, AI assistant) не добавлялись; административный биллинг оставлен по явному требованию Admin.
- Backend-контракты, OpenAPI, Proto и auth-схемы принадлежат потоку A (Release); клиентская ветка их не изменяет.
