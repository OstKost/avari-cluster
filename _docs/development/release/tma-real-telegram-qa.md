# Manual QA: TMA на реальных Telegram-клиентах (E06-S04 / POC-010 P10-14, P10-15)

[POC-010 отчёт](../poc-010-report.md) · [Пакет свидетельств](client-release-evidence.md) · [Контракт v2](e06-contract-freeze.md#ревизия-v2-после-запроса-потока-b) · [Security ADR: TMA initData/fallback](../security-adr.md#tma-telegram-initdata-ed25519-и-fallback) · [TMA README](../../../apps/tma/README.md)

**Статус: release-time QA (не RC-блокер, решение владельца 22.12.2026).**
**Обновление 22.12.2026 (реальный прогон):** на рабочем стенде `avari-prod`
настроены `Auth.TMA` и fallback `avari-auth`, добавлен `avari-bot` (Bree);
реальный вход выполнен на **Telegram Desktop**: `/start` и Menu Button открывают
TMA, `initData signature` — `присутствует`, аудит `tma_login Allowed`. Для
Desktop P10-14 — **pass**; fallback-путь P10-15 на реальном Node/боте подтверждён
синтетическим HMAC `initData` — **partial**; остальные целевые клиенты и
реальный клиент без `signature` остаются **pending**. См.
[свидетельство](evidence/tma-real-telegram-qa-2026-12-22.md).
Ниже сохранён исходный контекст переноса QA на этап выпуска.
Реальный Telegram QA для TMA перенесён на этап выпуска/эксплуатации:
проверка выполняется после контрольной выкладки и при необходимости
исправляется хотфиксами, так как TMA — не основной сценарий. Чек-лист,
матрица и фикстуры сохранены как release-time QA. В окружении потока B нет
реального тестового Telegram-бота, публичного HTTPS-стенда и целевых
клиентов Telegram (iOS/Android/Desktop/WebView), поэтому в RC эти проверки не
выполнялись. Автоматические проверки покрывают только серверную
Ed25519-проверку синтетического `initData` и отказ `403` без downgrade
(`P10-REAL-06/07`); реальные клиенты, формат `signature` в Bot API 8.0+ и
fallback через `cmd/avari-auth` на реальном боте проверяются вручную QA по
этому чеклисту после выкладки. До заполнения свидетельств по каждому клиенту
P10-14/P10-15 остаются `blocked` в release-time QA (на RC не влияют).

Дополнительно (coordination update, 22.12.2026): полный `contracts/e06-v8`
(поверх v7 billing и v6 регистрации/одобрения/`role:assign`) опубликован и
интегрирован; v6 регистрация Web ЛК, одобрение/отклонение заявок, роли
`user ↔ web-admin`, billing v7 и admin-мутации v8 подтверждены реальным E2E
(1 узел **19/19**, 2 узла **7/7**, fixtures **21/21**); результаты отражены в
[client-release-evidence.md](client-release-evidence.md) и
[poc-010-report.md](../poc-010-report.md). Скрытых out-of-release разделов нет.
`expires_at`/предел длительной изоляции и POC-006/30-дневные измерения —
post-RC; импорт/экспорт пользователей Avari Keys отменён.

## 1. Предусловия и изоляция

- [ ] Отдельный **тестовый бот** в BotFather (не production), токен хранится
      только в файле `0600` на машине fallback-сервиса
      (`-bot-token-file`), не в репозитории, не в конфиге Node, не в логах и
      не в переписке/артефактах. Bot Token не попадает в TMA.
- [ ] Изолированный стенд: минимум один реальный `avari-node` с валидным
      HTTPS-сертификатом, `Auth.TrustedOrigins` с origin TMA, подписанный
      `Discovery` registry, synthetic `Auth.Accounts` с ролью `user` и
      `TelegramUserID`, совпадающим с тестовым Telegram-пользователем.
- [ ] Для fallback-проверки: собран и запущен `backend/cmd/avari-auth`
      на внутреннем адресе (`127.0.0.1:8090`), у Node заданы
      `Auth.TMA.FallbackURL` и `Auth.TMA.FallbackPublicKey` (raw Ed25519 hex),
      `FallbackPublicKey` соответствует `-signing-key` сервиса.
- [ ] TMA собран и раздаётся по HTTPS (`npm run build -w @avari/tma-user`);
      `/avari-config.json` содержит `cluster`, `pinnedRegistryKeyHex`,
      `seedUrls`, `startUrl`, `fallbackStartUrl`. `startUrl` — доверенный
      bootstrap-хост (при необходимости за зеркалом); `fallbackStartUrl` —
      резервный URL из сообщения бота/оператора.
- [ ] В BotFather Mini App URL / Menu Button указывает на `startUrl`; команда
      `/start` у бота возвращает актуальный `startUrl` и (если задан)
      резервный URL. При недоступности основного хоста оператор меняет URL в
      BotFather и/или бот выдаёт резервный URL.
- [ ] Контрольный тестовый пользователь привязан в `Auth.Accounts` к
      `TelegramUserID`; для негативных проверок подготовлены второй
      несвязанный Telegram-пользователь и синтетические `initData`-кейсы из
      `_docs/development/poc-010/fixtures/tma-initdata-cases.json`.
- [ ] В тестовой сессии не используются реальные профили/credentials и
      инфраструктурные адреса; скриншоты и логи редактируются (без полного
      `initData`, токена бота, session token, VPN config).

### Вариант конфигурации Node (пример, плейсхолдеры)

```json
{
  "Auth": {
    "TrustedOrigins": ["https://tma.example.invalid"],
    "Accounts": [
      {
        "ActorID": "user-tma-1",
        "Login": "tma@lab.invalid",
        "PasswordHash": "<argon2id hash>",
        "Role": "user",
        "TelegramUserID": 123456789
      }
    ],
    "TMA": {
      "BotID": 1234567890,
      "PublicKey": "<production-or-test-telegram-public-key-hex>",
      "MaxAge": "5m",
      "FallbackURL": "http://127.0.0.1:8090",
      "FallbackPublicKey": "<raw ed25519 public key hex of avari-auth signing key>"
    }
  }
}
```

`BotID` — числовой ID бота (часть токена до `:`); `PublicKey` — публичный
ключ Telegram для Ed25519-проверки `signature` (production/test из
`backend/internal/node/auth/tma/initdata.go`). Если `signature` отсутствует,
Node обращается к `FallbackURL`; fallback-сервис проверяет HMAC `initData`
по Bot Token и возвращает краткоживущее Ed25519-подтверждение (TTL 2 мин).
Если `signature` присутствует, но неверна — Node отвечает `403` и **не**
вызывает fallback.

## 2. Матрица целевых клиентов

Заполнить отдельную запись на каждый клиент/ОС/версию. Минимальная матрица:

| ID | Клиент | Что фиксируется |
|---|---|---|
| TMA-IOS | Telegram iOS (пилотная версия) | версия, Bot API/WebApp version, наличие `signature`, путь входа, fallback |
| TMA-ANDROID | Telegram Android (пилотная версия) | то же |
| TMA-DESKTOP-MAC / WIN / LINUX | Telegram Desktop (актуальные пилотные версии) | то же |
| TMA-WEB | Telegram Web (web.telegram.org, браузер) | то же |
| TMA-WEBVIEW | Встроенный WebView/mini-app на Android/iOS (если отличается от нативного клиента) | то же |

Машиночитаемая матрица и шаблон записи:
- `_docs/development/poc-010/fixtures/tma-real-qa-matrix.json`
- `_docs/development/poc-010/fixtures/tma-real-qa-evidence.template.json`
- `_docs/development/poc-010/fixtures/tma-initdata-cases.json` (негативные/синтетические случаи)

Перед реальными клиентами полезно прогнать серверную проверку на синтетике:
`node tests/e2e/run-real.mjs` (сценарии `P10-REAL-06/07`, свидетельства
`P10-REAL-06/07` в `client-release-evidence.md`).

## 3. Обязательные проверки на каждом клиенте

### 3.1 Вход через Ed25519 `signature` (P10-14)

- [ ] Открыть Mini App из бота (`/start` → кнопка Mini App) на клиенте.
- [ ] Экран загрузки сменяется основной темой TMA; в шапке отображается
      `API · <node>`; нет экрана recovery `Нужно подтвердить вход`.
- [ ] Открыть профиль/настройки (аватар в шапке): поле
      `initData signature` показывает **`присутствует`**.
- [ ] В серверном аудите `auth_audit` (таблица `auth.db`, без вывода
      `initData`) есть `action=tma_login, outcome=Allowed` для
      привязанного `TelegramUserID`/actor; повторный вход с тем же
      `initData`/`query_id` отклоняется (`403 already used`).
- [ ] Проверить, что `initData` не попал в DOM/логи/`localStorage`/
      `sessionStorage` (в хранилище только состояние сессии без `initData`,
      черновики без секретов; в логах Node/Bot-fallback нет `initData`).

### 3.2 Fallback без `signature` (P10-15)

- [ ] Для клиента, у которого в поле профиля отображается
      `initData signature: отсутствует (fallback auth-сервис)` (либо для
      отдельного тестового запуска без `signature`), убедиться, что вход
      проходит через fallback: `outcome=Allowed`, сессия выдана, профили
      загружены.
- [ ] Убедиться, что fallback-сервис доступен только по внутреннему адресу
      и хранит Bot Token; Node не содержит Bot Token; в логах `avari-auth`
      нет токена и `initData`.
- [ ] Отдельно проверить на синтетике (или с тестовым запросом) случай
      **неверной `signature` при её наличии**: сервер отвечает `403
      invalid_init_data`, fallback не вызывается (downgrade запрещён).
- [ ] Результат для каждого клиента: либо `signature` присутствует и
      проверяется Ed25519, либо для этого клиента документирован и проверен
      fallback. Неподтверждённый клиент не считается покрытым.

### 3.3 Негативные и security-проверки

- [ ] Истёкший `initData` (`auth_date` старше `MaxAge`, по умолчанию 5 мин):
      `POST /api/v1/auth/tma` → `401 invalid_init_data` (`init data
      expired`); TMA показывает recovery с понятной причиной, не пустой экран.
- [ ] Повтор того же `initData`/`query_id`: `403 invalid_init_data` (`init
      data already used`).
- [ ] Неверный `BotID`/подпись/изменённое поле `user`/`auth_date`: `403` без
      downgrade; UI TMA — recovery/ошибка, сессия не создана.
- [ ] Несвязанный `TelegramUserID` (нет `Auth.Accounts` с ролью `user`):
      `403 account_not_bound`; TMA показывает recovery, админ-разделы
      отсутствуют.
- [ ] Запрос с недоверенным `Origin`: `403 untrusted origin`.
- [ ] Проверить в DevTools/логах, что нет утечки Bot Token, `initData`,
      session token/CSRF, VPN config; `localStorage`/`sessionStorage` не
      содержат секретов.

### 3.4 Пользовательский контур TMA

- [ ] Отображаются только собственные профили; чужой профиль отсутствует
      и недоступен (`GET /api/v1/self/profiles/{чужой}` → `403`); админские
      разделы/навигация недоступны.
- [ ] Создание собственного ключа (при grant `self:profile:create`): черновик
      формы сохраняется без секретов, переживает закрытие/повторное открытие
      Mini App (в пределах WebView), OperationID сохраняется.
- [ ] После подтверждения Owner/runtime профиль получает `Applied`,
      отображается в «Мои ключи».
- [ ] «Получить конфигурацию» запрашивает Owner export напрямую у узла-
      владельца, показывает версию/размер/тип, копирование/скачивание;
      секрет не кешируется. При остановленном Owner — понятная ошибка
      временной недоступности.
- [ ] Потеря API Node (остановить активный Node / поднять второй и переключить
      сеть): баннер `role=alert` о потере связи, данные помечены устаревшими,
      автоматической смены нет; кнопка «Переключить на node-b» открывает
      подтверждение с текстом про VPN-подключение/профиль; после
      подтверждения TMA повторно проверяет `initData` на новом Node; черновик
      и OperationID сохраняются, дубль операции не создаётся.
- [ ] Все узлы недоступны: recovery-экран с `startUrl`/`fallbackStartUrl`,
      инструкцией `/start`/BotFather и копированием URL; после восстановления
      связи «Повторить проверку» возвращает в приложение.
- [ ] Мобильная ширина 390 px: нет горизонтальной прокрутки, нижняя
      навигация и шторки работают, статусы читаются текстом/контрастом.

## 4. Фиксация результатов (свидетельство)

Для каждого клиента и сценария заполнить запись по шаблону
`_docs/development/poc-010/fixtures/tma-real-qa-evidence.template.json` и
сохранить в `_docs/development/release/evidence/` (или приложить ссылку в
`client-release-evidence.md`). В записи **не** должно быть реальных
`initData`, Bot Token, session/CSRF, VPN credentials и полных инфраструктурных
адресов.

Минимальные поля:

```json
{
  "scenario_id": "P10-14",
  "client": "Telegram iOS",
  "client_version": "11.x",
  "bot_api_version": "8.0",
  "platform": "iOS 18.x",
  "environment": "isolated stand, synthetic bot/domain",
  "signature_present": true,
  "auth_path": "ed25519 | fallback | rejected | blocked",
  "steps": ["..."],
  "expected": "...",
  "actual": "...",
  "result": "pass | fail | blocked",
  "evidence": "relative link to redacted screenshot/log",
  "operator": "QA role/name",
  "timestamp": "2026-12-21T00:00:00Z"
}
```

Правила приёмки:

- P10-14 `pass` только если на конкретном целевом клиенте `signature`
  присутствует, декодируется (с паддингом и без), проверяется
  production/test ключом, `auth_date` и привязка `user.id` проверены,
  повтор отклонён, утечек нет.
- P10-15 `pass` только если для клиента без `signature` (или при отказе
  Ed25519-пути) fallback auth-сервис реально проверяет HMAC и выдаёт
  подтверждение, Bot Token не покидает сервис, а неверная `signature` не
  вызывает downgrade.
- Любой непроверенный клиент/сценарий остаётся `blocked`, а не `pass`.

## 5. Текущее состояние (release-time QA, не RC-блокер)

**Реальный прогон 22.12.2026:** Telegram Desktop — P10-14 **pass**
(`signature` присутствует, Ed25519 на Node, `/start` + Menu Button + TMA,
аудит `tma_login Allowed`); fallback `avari-auth` на реальном боте проверен
синтетическим HMAC `initData` (**P10-15 partial**); остальные клиенты — pending.
[Свидетельство](evidence/tma-real-telegram-qa-2026-12-22.md). Исходная таблица:

| Что проверено в этом окружении | Статус |
|---|---|
| Серверная Ed25519-проверка синтетического `initData` на реальном `avari-node`, создание/Applied/self-профили/Owner export, `403` при неверной подписи без fallback (`P10-REAL-06/07`) | **pass** (синтетика) |
| `avari-auth` fallback-сервис на реальном тестовом боте (HMAC + Ed25519 confirmation) | **release-time QA** — нужен тестовый бот/токен и стенд после выкладки (не RC-блокер) |
| Целевые клиенты Telegram iOS/Android/Desktop/Web/WebView, `signature` presence, fallback-матрица, реальный `/start`/BotFather URL | **release-time QA** — недоступны в окружении потока B; проверка после выкладки (не RC-блокер) |
| P10-14/P10-15 приёмка | **pending до ручного прогона QA после выкладки**; не выдавать за pass |

После выкладки и прогона QA: приложить заполненные записи и скриншоты,
обновить `client-release-evidence.md` и `poc-010-report.md`, при необходимости
выпустить хотфикс и снять/уточнить статус в `e06-contract-v3-request.md`.
Результаты реального Telegram QA не считать RC-блокером.
