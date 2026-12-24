# Admin (E06-S02)

Основной полный административный контур первого публичного релиза Avari Cluster. React 19 + TypeScript + Vite, дизайн-система `@avari/ui` 1.0.0 (`design-system/package/admin.css`) и общие компоненты `@avari/ui-react`.

## Запуск

```sh
npm install
npm run build -w @avari/admin
npm run preview -w @avari/admin     # http://127.0.0.1:4173/
npm run dev -w @avari/admin         # http://127.0.0.1:5173/
```

- **Реальный API:** приложение читает `/avari-config.json` (или `window.__AVARI_CONFIG__`):
  ```json
  {
    "cluster": "cluster-id",
    "pinnedRegistryKeyHex": "<64 hex>",
    "seedUrls": ["https://node-a.example", "https://node-b.example"],
    "allowInsecureLoopback": false,
    "passkeyEnabled": false,
    "telegramBotUsername": "AvariKeysBot"
  }
  ```
  `telegramBotUsername` включает вход через Telegram-бота (deep-link `t.me/<bot>?start=login_<token>`); без него кнопка Telegram показана отключённой с причиной.
  Если конфигурация не задана, приложение показывает явную ошибку конфигурации, а не mock-данные.
- **Fixtures (только демо/дизайн/UI E2E):** `/?fixtures=1` (сценарий: `&fixtureScenario=stale-trust|conflict|forbidden|owner-unavailable|collector-unavailable|node-b-down|all-down`). В шапке и на экране входа отображается бейдж «Fixtures — не свидетельство готовности». Демо-доступ: `admin@avari / admin-pass`.
- **Версия:** рядом с логотипом в сайдбаре и на экране входа показывается текущая версия релиза из `backend/packaging/release/compat.json` (`release`, например `v2.4.0`).

## Реализованный контур

| Срез | Что работает |
|---|---|
| Вход | логин/пароль (`POST /api/v1/auth/password/login`), ошибки 401/429, offline/повторная проверка, Telegram-бот deep-link (`t.me/<bot>?start=login_<token>` с подтверждением в боте и автополлингом, `telegramBotUsername` в `avari-config.json`), passkey-кнопка как дополнительный способ (WebAuthn-клиент в SDK; включается при серверной поддержке, в fixtures отключена с причиной); кнопки Telegram и passkey в одной строке |
| Профили | список с фильтрами Все/Активные/Ожидают/Черновик/Архив и поиском, создание, блокировка/разблокировка, ротация, отзыв, Pending/Conflict/Failed/Forbidden/StaleTrust, подтверждение критических действий, Audit ID, экспорт с Owner (включая QR-код конфигурации по явному действию) |
| Пользователи/каталог | список, поиск, создание, переименование, удаление с подтверждением, stale-реплика, OperationID с `kind=catalog` |
| Membership/trust/grants | состояние доверия, stale-trust, trust checkpoint, активация/отзыв membership, выдача/отзыв grants (legacy/authority) — критические действия с подтверждением и отказом 403 без автоповтора; доступ определяется ролью |
| Заявки (v6/v13) | новые/обработанные заявки регистрации и сброса пароля (`GET /api/v1/requests`, право роли `request:read`, `kind:"registration"|"password_reset"`), одобрение регистрации с фиксированной ролью `user`, одобрение сброса пароля с заменой пароля и завершением сессий, отклонение с обязательной причиной, подтверждение, обработка 403/stale/conflict |
| Роли (v6) | список аккаунтов (`GET /api/v1/roles` accounts[] с ролью/статусом/версией), смена роли `user ↔ admin` через `role:assign` (expected_version, подтверждение, passkey step-up), обработка self-change/last-admin/conflict/stale; справочная матрица ролей/серверов read-only с ролями доступа и исходными тарифными ролями `standard`/`premium`/`exclusive`/`test` (лимиты/серверы) |
| Узлы/каскады | список узлов, добавление узла, переключение Exit каскада с выбором резервного Exit и подтверждением |
| Биллинг (v7) | список заявок на проверке, подтверждение/отклонение с причиной (`billing:review`), ручная запись платежа (`billing:adjust`), настройка реквизитов/стоимости/периода (`billing:configure`), история платежей и аудит биллинга; критические действия требуют свежего trust; Node-локальный журнал в копейках |
| Мониторинг (E07-S05) | сводка источников/зон, Collector/partial/stale, детальная проверка (источник, время, путь, свежесть, результат); блок «Архитектура» — кластер с нодами, именами, доступностью и тултипом «Установлено на сервере» + статус по наведению/фокусу |
| Операции и аудит | все OperationID, Pending/Applying/Applied/Conflict/Forbidden/StaleTrust/AuthRequired/Rejected, опрос, продолжение с тем же ID, аудит, черновики без секретов |
| API Node | RTT-выбор, sticky, ручное закрепление, потеря связи, подтверждаемое переключение, 401 → повторный вход с сохранением OperationID, 403 без автоповтора, 403 stale-trust; браузер ходит на реальный origin узла через credentialed CORS |
| Admin-мутации v8 + billing v7 + v6 заявки/роли | Trust (membership/checkpoint/grants с authority handoff), Узлы (add/edit metadata), Каскады (create/edit/switch), Лимиты (подсказки ролей standard/premium/exclusive/test и ролей доступа admin/user/operator), Биллинг v7 (реквизиты, заявки, ручная запись, аудит/история); Заявки v6 (approve/reject с причиной); Роли v6 — accounts + `role:assign` `user ↔ admin`, матрица с исходными тарифными ролями; скрытых разделов вне релиза нет |
| MCP-токены (W4) | в «Настройках» карточка `McpTokensCard` для роли `admin`: presets «Проверка серверов» (`servers:read`, `operations:read`) и «Заявки» (`requests:read`, `requests:decide`), выбор отдельных admin-scopes, показ сырого токена один раз, копирование, список активных/отозванных/истёкших и отзыв; без привязки Telegram — предупреждение без формы; токен не сохраняется в localStorage/sessionStorage; user-scopes недоступны |
| Доступность | семантические заголовки, подписи полей, фокус-трап и возврат фокуса в шторках, начальный фокус на безопасном действии в подтверждениях, `Escape`, текстовые статусы, контраст, 3 темы, адаптация до 390 px |

## Границы

- Desktop Admin (E06-S03/S06) и Mobile Client (E06-S07) не входят.
- v0.8 M19–M23 пользовательские экраны (usage/self-service/support/AI) не добавлялись; биллинг/оплата (Admin и Web ЛК «Оплата») присутствуют как отдельный слой первого релиза v7.
- Реальные admin/self/session-маршруты зависят от потока A (см. [_docs/development/client-contract-freeze.md](../../_docs/development/client-contract-freeze.md)).
- Секреты, пароли и сессионные токены не хранятся в UI/localStorage; session token — HttpOnly cookie, CSRF — sessionStorage (SDK); черновики проходят `stripSecrets`.

## Проверки

- `npm run typecheck`, `npm run build -w @avari/admin`
- Fixtures E2E (Playwright/Chrome): `node tests/e2e/run-fixtures.mjs` — **28/28** сценариев (заявки регистрации и сброса пароля/роли, биллинг v7, лимиты/каскады v8, MCP-токены `P10-S02-MCP`, a11y).
- Реальный API: `npm run e2e:real` — **18/18** одноузловой + **6/6** двухузловой v6/v7/v8 на реальном `avari-node`: CORS без proxy, Admin, passkey CDP + rotate metadata, read-формы и grant-проверки, Collector proxy, block/unblock, v6 регистрация/одобрение/reject, role:assign, биллинг v7 (admin/user flow, история/аудит/403/XSS), v8 admin-мутации/лимиты; двухузловой failover + v6 регистрация/одобрение/роль на node-b ([billing evidence](../../_docs/development/release/billing-release-evidence.md), [v8 evidence](../../_docs/development/release/evidence/admin-mutations-v8.md)).
- **UI v8 + v7 + v6:** Trust (pending authority handoff), Узлы (add/edit metadata), Каскады (create/edit/switch), Лимиты; Web ЛК читает свои лимиты; Биллинг v7 доступен; Заявки v6 (approve/reject) и Роли v6 (accounts + role:assign `user ↔ admin`) доступны; скрытых разделов вне релиза нет. Детали — [v8 notice](../../_docs/development/release/e06-contract-v8-notice.md), [v7 notice](../../_docs/development/release/e06-contract-v7-notice.md), [v6 notice](../../_docs/development/release/e06-contract-v6-notice.md), [admin scope](../../_docs/development/release/admin-scope-first-release.md).
