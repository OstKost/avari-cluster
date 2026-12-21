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
| Заявки | новые/обработанные, одобрение с выбором роли, отклонение с причиной, подтверждение |
| Роли | матрица роль × сервер, просмотр/редактирование/отмена, подтверждение со списком изменений |
| Узлы/каскады | список узлов, добавление узла, переключение Exit каскада с выбором резервного Exit и подтверждением |
| Биллинг (v7) | список заявок на проверке, подтверждение/отклонение с причиной (`billing:review`), ручная запись платежа (`billing:adjust`), настройка реквизитов/стоимости/периода (`billing:configure`), история платежей и аудит биллинга; критические действия требуют grant и свежего trust; Node-локальный журнал в копейках |
| Мониторинг (E07-S05) | сводка источников/зон, Collector/partial/stale, детальная проверка (источник, время, путь, свежесть, результат) |
| Операции и аудит | все OperationID, Pending/Applying/Applied/Conflict/Forbidden/StaleTrust/AuthRequired/Rejected, опрос, продолжение с тем же ID, аудит, черновики без секретов |
| API Node | RTT-выбор, sticky, ручное закрепление, потеря связи, подтверждаемое переключение, 401 → повторный вход с сохранением OperationID, 403 без автоповтора, 403 stale-trust; браузер ходит на реальный origin узла через credentialed CORS |
| Admin-мутации v8 + billing v7 | Trust (membership/checkpoint/grants с authority handoff), Узлы (add/edit metadata), Каскады (create/edit/switch), Лимиты, Биллинг v7 (реквизиты, заявки, ручная запись, аудит/история); заявки v6 и backend role:assign сохранены; UI назначения ролей обновляется потоком B |
| Доступность | семантические заголовки, подписи полей, фокус-трап и возврат фокуса в шторках, начальный фокус на безопасном действии в подтверждениях, `Escape`, текстовые статусы, контраст, 3 темы, адаптация до 390 px |

## Границы

- Desktop Admin (E06-S03/S06) и Mobile Client (E06-S07) не входят.
- v0.8 M19–M23 пользовательские экраны (usage/self-service/support/AI) не добавлялись; биллинг/оплата (Web Admin и Web ЛК «Оплата») присутствуют как отдельный слой первого релиза v7.
- Реальные admin/self/session-маршруты зависят от потока A (см. [_docs/development/client-contract-freeze.md](../../_docs/development/client-contract-freeze.md)).
- Секреты, пароли и сессионные токены не хранятся в UI/localStorage; session token — HttpOnly cookie, CSRF — sessionStorage (SDK); черновики проходят `stripSecrets`.

## Проверки

- `npm run typecheck`, `npm run build -w @avari/web-admin`
- Fixtures E2E (Playwright/Chrome): `node tests/e2e/run-fixtures.mjs` — 18/18 сценариев (включая заявки, лимиты/каскады, биллинг v7, a11y).
- Реальный API: биллинг v7 проверен потоком Billing (15/15 одноузловой + 5/5 двухузловой по [billing evidence](../../_docs/development/release/billing-release-evidence.md)); v8 admin-мутации проверены локальными Go/HTTP-тестами и fixtures, live VM-прогон не переигрывался.
- **UI v8:** Trust (pending authority handoff), Узлы (add/edit metadata), Каскады (create/edit/switch), Лимиты; Web ЛК читает свои лимиты; Биллинг v7 доступен; Заявки v6 доступны; Роли — backend v6 `role:assign` есть, UI назначения ролей обновляет поток B. Детали — [v8 notice](../../_docs/development/release/e06-contract-v8-notice.md), [v7 notice](../../_docs/development/release/e06-contract-v7-notice.md), [admin scope](../../_docs/development/release/admin-scope-first-release.md).
