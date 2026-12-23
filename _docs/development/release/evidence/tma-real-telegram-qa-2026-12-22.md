# Реальный Telegram QA TMA — 2026-12-22 (release-time)

Дополняет [чеклист и матрицу](../tma-real-telegram-qa.md). Запись содержит только
обезличенные результаты: без Bot Token, `initData`, session/CSRF, Telegram user
ID, реальных профилей и полных адресов инфраструктуры.

## Условия прогона

| Параметр | Значение |
|---|---|
| Стенд | рабочий стенд `avari-prod`: бот и bootstrap TMA на Bree, API Node/fallback на Rivendell |
| Бот | существующий бот проекта (по решению владельца; отдельный тестовый бот не создавался) |
| Bot Token | только в отдельных файлах `0600` на хосте бота и fallback-сервиса; не в Node-конфиге, не в логах |
| TMA | production-сборка, HTTPS; `/avari-config.json` содержит `startUrl` и `fallbackStartUrl` |
| Node | `Auth.TMA`: production public key Telegram, `MaxAge=5m`; `Auth.TrustedOrigins` содержит origin TMA; `Auth.TMA.FallbackURL` указывает на внутренний `avari-auth` |
| Аккаунт | существующий одобренный `user` с baseline grants, привязанный к Telegram user ID владельца |
| Fallback | `cmd/avari-auth` на `127.0.0.1:8090`, отдельный Ed25519 signing key |

## Результаты

| Сценарий | Клиент | Что проверено | Результат |
|---|---|---|---|
| P10-14 | Telegram Desktop | `/start` в боте → ответ с основным/резервным URL и inline-кнопкой; Menu Button `web_app` обновлён и открывает TMA; открытие TMA, отображение «Мои ключи»; в «Профиль и настройки» поле `initData signature` = `присутствует`; роль `user`; аудит Node `tma_login Allowed` (`2026-12-22T22:22:57Z`) | **pass** (Desktop) |
| P10-14 | iOS / Android / Web / WebView | не проверялись | **pending** |
| P10-15 | Реальный клиент без `signature` | реальный клиент без `signature` не проверялся | **pending** |
| P10-15 | Синтетический `initData` (HMAC реальным Bot Token) → реальный Node → `avari-auth` → Ed25519 confirmation | `POST /api/v1/auth/tma` = `200` (cookie `HttpOnly`/`Secure`), сессия `role=user`, 7 baseline grants, `GET /api/v1/self/profiles` = `200`; неверная `signature` → `403 invalid_init_data` без downgrade; в логах `avari-auth` нет токена/`initData` | **partial** (fallback-путь на реальном Node/боте подтверждён; реальный клиент без `signature` — pending) |

## Замечания

- `setChatMenuButton` с `web_app` применился с задержкой (несколько секунд):
  первые `getChatMenuButton` ещё возвращали `commands`, затем — ожидаемый
  `web_app` с URL TMA. В `avari-bot` это не ошибка: метод возвращает `true`,
  клиенту/чату нужно время на обновление.
- Bot Token не выводился в чат/логи и не попал в артефакты; локальный `.env`
  добавлен в `.gitignore` и имеет режим `0600`. В репозитории и коммитах
  токена нет.
- Для остальных целевых клиентов и реального fallback-клиента без `signature`
  запись остаётся `pending`; общий статус P10-14/P10-15 не считается полным
  pass без матрицы по каждому клиенту.
- По решению владельца использован существующий бот проекта, а не отдельный
  тестовый бот; legacy-сервис `avari-master` на M1nas использует тот же Bot
  Token и не был остановлен (его доступ к Telegram API из РФ-сегмента не
  работал, конфликт `getUpdates` не наблюдался). Перед постоянной
  эксплуатацией нужно остановить legacy-интеграцию либо создать отдельного
  бота, чтобы исключить конфликт long polling и смену меню legacy-пользователям.
