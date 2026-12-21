# Web Admin (E06-S02)

Основной полный административный контур первого публичного релиза Avari Cluster. React 19 + TypeScript + Vite, дизайн-система `@avari/ui` 1.0.0 (`design-system/package/admin.css`) и общие компоненты `@avari/ui-react`.

## Запуск

```sh
npm install
npm run build -w @avari/web-admin
npm run preview -w @avari/web-admin     # http://127.0.0.1:4173/
npm run dev -w @avari/web-admin         # http://127.0.0.1:5173/
```

- **Реальный API:** приложение читает `/avari-config.json` (или `window.__AVARI_CONFIG__`):
  ```json
  {
    "cluster": "cluster-id",
    "pinnedRegistryKeyHex": "<64 hex>",
    "seedUrls": ["https://node-a.example", "https://node-b.example"],
    "allowInsecureLoopback": false,
    "passkeyEnabled": false
  }
  ```
  Если конфигурация не задана, приложение показывает явную ошибку конфигурации, а не mock-данные.
- **Fixtures (только демо/дизайн/UI E2E):** `/?fixtures=1` (сценарий: `&fixtureScenario=stale-trust|conflict|forbidden|owner-unavailable|collector-unavailable|node-b-down|all-down`). В шапке и на экране входа отображается бейдж «Fixtures — не свидетельство готовности». Демо-доступ: `admin@avari / admin-pass`.

## Реализованный контур

| Срез | Что работает |
|---|---|
| Вход | логин/пароль (`POST /api/v1/auth/password/login`), ошибки 401/429, offline/повторная проверка, passkey-кнопка как дополнительный способ (WebAuthn-клиент в SDK; включается при серверной поддержке, в fixtures отключена с причиной) |
| Профили | список с фильтрами Все/Активные/Ожидают/Черновик/Архив и поиском, создание, блокировка/разблокировка, ротация, отзыв, Pending/Conflict/Failed/Forbidden/StaleTrust, подтверждение критических действий, Audit ID, экспорт с Owner |
| Пользователи/каталог | список, поиск, создание, переименование, удаление с подтверждением, stale-реплика, OperationID с `kind=catalog` |
| Membership/trust/grants | состояние доверия, stale-trust, trust checkpoint, активация/отзыв membership, выдача/отзыв grants — критические действия с подтверждением и отказом 403 без автоповтора |
| Заявки (v6) | новые/обработанные заявки регистрации (`GET /api/v1/requests`, grant `request:read`), одобрение с фиксированной ролью `user`, отклонение с обязательной причиной, подтверждение, обработка 403/stale/conflict |
| Роли (v6) | список аккаунтов (`GET /api/v1/roles` accounts[] с ролью/статусом/версией), смена роли `user ↔ web-admin` через `role:assign` (expected_version, подтверждение, passkey step-up), обработка self-change/last-admin/conflict/stale; матрица ролей/серверов справочно read-only; `desktop-admin` вне 1-го релиза |
| Узлы/каскады | список узлов, добавление узла, переключение Exit каскада с выбором резервного Exit и подтверждением |
| Биллинг | баланс, структура начисления, ручное подтверждение/отклонение пополнений (подтверждение и аудит) |
| Мониторинг (E07-S05) | сводка источников/зон, Collector/partial/stale, детальная проверка (источник, время, путь, свежесть, результат) |
| Операции и аудит | все OperationID, Pending/Applying/Applied/Conflict/Forbidden/StaleTrust/AuthRequired/Rejected, опрос, продолжение с тем же ID, аудит, черновики без секретов |
| API Node | RTT-выбор, sticky, ручное закрепление, потеря связи, подтверждаемое переключение, 401 → повторный вход с сохранением OperationID, 403 без автоповтора, 403 stale-trust; браузер ходит на реальный origin узла через credentialed CORS |
| Ограничения backend v6 | Включены: Заявки регистрации (approve/reject), Роли (accounts + role:assign user ↔ web-admin), Мониторинг (Collector proxy), block/unblock, read-формы membership/trust/grants/roles/nodes. Trust/Nodes — read-only (ждут v8); Каскады/Биллинг скрыты/помечены `Вне 1-го релиза` (ждут v8/v7); панель ограничений первого релиза (слои v6/v7/v8) в Настройках |
| Доступность | семантические заголовки, подписи полей, фокус-трап и возврат фокуса в шторках, начальный фокус на безопасном действии в подтверждениях, `Escape`, текстовые статусы, контраст, 3 темы, адаптация до 390 px |

## Границы

- Desktop Admin (E06-S03/S06) и Mobile Client (E06-S07) не входят.
- v0.8 M19–M23 пользовательские экраны (usage/self-service/support/AI) не добавлялись; биллинг присутствует только как явно требуемый административный срез.
- Реальные admin/self/session-маршруты зависят от потока A (см. [_docs/development/client-contract-freeze.md](../../_docs/development/client-contract-freeze.md)).
- Секреты, пароли и сессионные токены не хранятся в UI/localStorage; session token — HttpOnly cookie, CSRF — sessionStorage (SDK); черновики проходят `stripSecrets`.

## Проверки

- `npm run typecheck`, `npm run build -w @avari/web-admin`
- Fixtures E2E (Playwright/Chrome): `node tests/e2e/run-fixtures.mjs` — сценарии `P10-S02-01..06`, `P10-05/P10-09/P10-16`, `P10-A11Y` (18/18).
- Реальный API (контракт `contracts/e06-v6`): `npm run e2e:real` — **16/16 pass** одноузловой (`P10-REAL-01..13`: CORS без proxy, Web Admin, passkey CDP + rotate metadata, read-формы и grant-проверки, Collector proxy available/down, block/unblock, v6 registration/approval/reject, role:assign, UI limits) и **6/6** двухузловой failover (`P10-MULTI-REAL-01..06`: реальные origin + Node CORS, RTT, автодоставка `create` через Peers, переключение на node-b, 401 reauth, OperationID/статус/черновик, Owner export/VPN, v6 регистрация/одобрение/роль на node-b).
- **UI v6:** Заявки (approve/reject с причиной) и Роли (accounts + role:assign `user ↔ web-admin`, desktop-admin вне 1-го релиза) включены; Trust/Nodes только для чтения (ждут v8); Каскады/Биллинг скрыты/помечены `Вне 1-го релиза` (ждут v8/v7); в «Настройках» панель `Ограничения первого релиза (contracts/e06-v6)` описывает слои v6/v7/v8; TMA real QA — release-time, `expires_at` и POC-006 — post-RC; импорт/экспорт Avari Keys отменён. Детали — [_docs/development/release/e06-contract-v6-notice.md](../../_docs/development/release/e06-contract-v6-notice.md).
