# M03 · accounts / auth

- **Назначение:** аккаунты Web Admin/Web ЛК/TMA, парольные Argon2id-хеши, Node-локальные opaque-сессии и CSRF, passkey как дополнительный способ, привязка Telegram и TMA fallback-подтверждения. Не управляет VPN-профилями и правами grant.
- **Контракты и инварианты:** cookie `__Host-avari_session` (`Secure`, `HttpOnly`, `SameSite=Lax`, `Path=/`), TTL idle 30m/absolute 8h, CSRF на изменениях, trusted Origin, одноразовый `query_id`, Ed25519 initData без Bot Token на Node, fallback только без `signature` и без downgrade при неверной подписи. `telegram_user_id` уникален (один Telegram ID — не более одного аккаунта); TMA допускает только роль `user`, привязанный `web-admin` получает `403 account_not_bound`; `role:assign` меняет единственную роль (`user ↔ web-admin`), поэтому после повышения TMA-вход запрещён, после понижения снова доступен.
- **Данные и зависимости:** `auth.db` (аккаунты, passkeys, аудит, replay), `sessions.db`; зависит от trust только через HTTP/session command. Секреты не логируются.
- **Security и ошибки:** 401 недействительная сессия/учётные данные, 403 Origin/CSRF/привязка, 429 rate limit (5 ошибок/30 с); `accounts.ErrReplay` для TMA.
- **Исходники:** `backend/internal/node/auth/{session,tma,accounts,passkey}`, `backend/internal/node/transport/httpapi/auth.go`, `backend/cmd/avari-auth/`.
- **Приёмка:** `go test -race ./internal/node/auth/... ./internal/node/transport/httpapi -run 'TestPassword|TestTMA|TestSessionCommands|TestAuthOpenAPI|TestPasskey'`; ADR-037, Security ADR.
- **Открытые зависимости:** E2E реальных Web/TMA клиентов и целевых Telegram WebView (POC-010, поток B); passkey UI-поток.
