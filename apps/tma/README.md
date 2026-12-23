# TMA User — Telegram Mini App (E06-S04)

Пользовательский контур Telegram Mini App первого публичного релиза. React 19 + TypeScript + Vite, дизайн-система `@avari/ui` 1.0.0 (`design-system/package/tma.css`) и общие компоненты `@avari/ui-react`.

## Запуск

```sh
npm run build -w @avari/tma-user
npm run preview -w @avari/tma-user   # http://127.0.0.1:4175/
```

- **Реальный Telegram:** стартовый URL Mini App ведёт на доверенный bootstrap-хост; приложение читает `Telegram.WebApp.initData` и отправляет его на `POST /api/v1/auth/tma`. Bot Token в клиент не попадает. Проверка Ed25519 выполняется на Node; fallback auth-сервис включается сервером только без `signature` (неверная подпись — отказ без downgrade).
- **Конфигурация:** `/avari-config.json` или `window.__AVARI_CONFIG__`; дополнительные поля `startUrl` и `fallbackStartUrl` используются в экране восстановления стартового URL.
- **Fixtures:** `/?fixtures=1` (+ `fixtureScenario=all-down` для проверки recovery-экрана); в fixture-режиме без Telegram подставляется синтетический `init_data` и показывается бейдж `Fixtures`.

## Реализованный контур

- Автоматическая проверка Telegram-сессии при старте; состояния: загрузка, `initData` отсутствует вне Telegram, истёк/отклонён (401/403), серверная роль не `user`.
- Анимированный слайдер активных подключений на главной: плавный `translate3d`-переход, свайп/драг, стрелки, точки, счётчик, клавиатура, `aria-live`/`inert` и `prefers-reduced-motion`.
- Роль `admin` после проверки Telegram initData видит минимальный экран администратора: статус trust, новые заявки на регистрацию и сброс пароля (с типом заявки), одобрение/отклонение с обязательной причиной и последние решения. Полный Admin (роли, grants, billing, узлы) остаётся в Web Admin.
- Только собственные профили (`/api/v1/self/profiles`), без административной навигации; создание собственного ключа при праве роли `self:profile:create`, черновик формы без секретов переживает reload и смену Node.
- В шторке «Профиль и настройки» доступна карточка MCP-токенов (`McpTokensCard`): пользователь `user` создаёт токен с presets/scopes, видит его один раз и может отозвать; без привязки Telegram показывается предупреждение без формы; токен не попадает в storage, ширина 390 px без горизонтальной прокрутки. Административные MCP-токены создаются в Web Admin.
- В шторке «Профиль и настройки» доступно редактирование собственного отображаемого имени (`PATCH /api/v1/self/account`, `updateAccountName`); логин, роль и ключи не меняются.
- Экран «Получить конфигурацию» запрашивает её напрямую с Owner, показывает версию/размер/тип, копирование/скачивание и QR-код по явному действию «Показать QR-код» (с отказом при превышении ёмкости QR); Owner unavailable — явная ошибка, секреты не кешируются.
- **Потеря API Node / FR-11:** индикатор API в шапке без постоянного селекта; баннер `role="alert"`, пометка данных как устаревших, «Повторить проверку» и подтверждаемое переключение на резервный Node. После переключения TMA повторно проверяет Telegram initData на новом Node (сессия Node-локальна; 401 → повторная проверка, 403 → отказ без автоповтора), сохраняя черновик и OperationID.
- **Восстановление стартового URL:** документированный экран/шторка: основной доверенный bootstrap URL, резервный URL (если задан конфигом), инструкция `/start` у бота, резервный URL от бота/оператора и обновление URL в BotFather, копирование стартового URL. При недоступности всех Node показывается этот экран, а не пустой экран.
- Базовый мониторинг доступности серверов, обновление со спиннером, stale/offline.
- Доступность и мобильный контур: колонка до 600 px, safe-area, нижняя навигация, шторки с `Escape`/фокус-трапом/возвратом фокуса, статусы текстом, контраст, три темы, 390 px без горизонтальной прокрутки.

## Проверка на реальном Telegram-окружении

В изолированном стенде fixture/E2E проверены: synthetic initData, отсутствие утечки `initData` в DOM/логи/хранилище, recovery-экран, смена Node и повторная сессия. На реальном `avari-node` (`contracts/e06-v6`) пройдены: вход по Ed25519-подписанному синтетическому `initData` через `POST /api/v1/auth/tma`, только свои профили, создание→Applied, Owner export по session и отказ 403 при неверной подписи без downgrade. Проверка на целевых клиентах Telegram (iOS/Android/Desktop/WebView) с реальным тестовым ботом и матрицей `signature`/fallback — **release-time QA (этап выпуска/хотфиксов), не RC-блокер**; до ручного прогона не pass ([чеклист](../_docs/development/release/tma-real-telegram-qa.md)). Приложение выводит только факт наличия поля `signature`, не показывая `initData`. Bot Token не используется в клиенте и репозитории.

## Проверки

- `npm run typecheck`, `npm run build -w @avari/tma-user`
- Fixtures E2E: `P10-S04-01`, `P10-12/P10-15`, `P10-05/P10-09/P10-14`, `P10-07/P10-15`, `P10-TMA-MCP` (MCP-токен в шторке профиля, показ один раз, 390 px без overflow), `P10-TMA-A11Y`, `P10-TMA-ADMIN` (`node tests/e2e/run-fixtures.mjs`, 28/28).
- Реальный API: `P10-REAL-06`, `P10-REAL-07`, `P10-A11Y-REAL-TMA` — **pass** на `contracts/e06-v6` (CORS direct); реальное Telegram-окружение — release-time QA (не RC-блокер).
- Реальный Telegram (iOS/Android/Desktop/Web/WebView, тестовый бот, `signature`/fallback `cmd/avari-auth`): **release-time QA (не RC-блокер, до прогона не pass)**; воспроизводимый чеклист и фикстуры — [_docs/development/release/tma-real-telegram-qa.md](../../_docs/development/release/tma-real-telegram-qa.md), `_docs/development/poc-010/fixtures/tma-real-qa-matrix.json`, `tma-real-qa-evidence.template.json`.
