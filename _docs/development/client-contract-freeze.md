# Client contract freeze — E06-S05/S02/S04 (рабочие заметки потока B)

[Карта документации](../README.md) · [Client Connection ADR](client-connection-adr.md) · [Security ADR](security-adr.md) · [POC-010](poc-010.md) · [Контракт потока A: e06-contract-freeze.md](release/e06-contract-freeze.md)

**Статус (21.12.2026):** актуальный контракт — **`contracts/e06-v5`** (`work/platform-release` `a2113db`, merge в B `6d70f36`); ранее были v2 `contracts/e06-v2` (`261d624`) и v4 `contracts/e06-v4` (`656a306`). Документ владельца — [_docs/development/release/e06-contract-freeze.md](release/e06-contract-freeze.md) (разделы «Ревизия v2/v4/v5») и [уведомление v5](release/e06-contract-v5-notice.md). Ветка клиентов `feat/client-release` смержила теги без редактирования backend/OpenAPI/Proto/auth-схем. Этот файл кратко фиксирует, как клиенты используют контракт и чем подтверждено соответствие; оставшиеся вопросы сведены в [запрос контракта v3](release/e06-contract-v3-request.md), реальный Telegram — в [manual QA чеклист](release/tma-real-telegram-qa.md).

**Обновление координации (21.12.2026):** admin-мутации **не post-RC** — возвращаются в первый релиз слоями: **v6** (A: регистрация, одобрение `request:read/request:decide`, `role:assign`), **v7** (Billing/Orca: billing в ЛК и минимальный admin review по контракту), **v8** (Admin: `membership:write`, `trust:checkpoint`, `grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write`). До публикации v6/v7/v8 действует зафиксированное ниже поведение v5; после публикации клиентский адаптер/fixtures/E2E обновляются по notice. TMA real QA перенесён на этап выпуска/хотфиксов (**не RC-блокер**, до ручного прогона не pass); `expires_at`/предел длительной изоляции и POC-006/30-дневные измерения — post-RC; импорт/экспорт Avari Keys отменён.

## Зафиксированная версия

| Артефакт | Версия / SHA |
|---|---|
| Контракт | тег `contracts/e06-v5`, `work/platform-release` `a2113db` (merge в B `6d70f36`) |
| OpenAPI | `backend/api/openapi.yaml` `0.1.0-draft` в `a2113db` |
| Auth/session/grant v3 | `backend/internal/node/auth/`, `trust/grantv3.go`, `transport/httpapi/auth.go`, `session_commands.go`, `client_routes.go` |
| Fixtures POC-010 | `_docs/development/poc-010/fixtures/*.json` |
| SDK | `@avari/client-sdk 0.1.0` |

## Что реализовано в backend v2 и потребляется SDK

- Публичные `GET /api/v1/node`, `GET /api/v1/discovery` (подписанный `avari.discovery.v1\0` registry; `Discovery` в конфиге Node или `POST /admin/v1/discovery`).
- `POST /api/v1/auth/password/login`, `POST /api/v1/auth/tma`, `POST /api/v1/auth/logout`, passkey `challenge/login/register`, cookie `__Host-avari_session` (Secure/HttpOnly/SameSite=Lax/Path=/), `Origin` allowlist, `X-Avari-CSRF`.
- `GET /api/v1/session` → `{actor_id, role, node_id, cluster, grants[]}`; grant содержит `grant_id, token (JWS avari-grant-v3), action, role, owner_id?, profile_id?, not_before, not_after, revoked?`. `csrf_token` не возвращается (хранится клиентом с момента входа).
- `POST /api/v1/session/commands` с телом `{grant, command, payload}`; `payload_sha256` — SHA-256 точных JSON-байт `payload`; действия: `create`/`critical:create`/`self:profile:create`, `revoke`/`critical:revoke`, `rotate`/`critical:rotate`, `user:write`; ошибки `{"error":{"code","message"}}`, `stale_trust` → 403 `fresh trust required`.
- `GET /api/v1/profiles` (admin), `GET /api/v1/self/profiles`, `/self/profiles/{id}`, `/self/availability`; `GET /api/v1/users` (session admin или operator signed read); `GET /api/v1/audit?operation_id=`.
- Session read-маршруты: `/api/v1/membership`, `/trust`, `/grants`, `/nodes`, `/cascades`, `/requests`, `/roles`, `/billing`, `/monitoring/overview` (часть возвращает пустую/неполную сводку — см. ограничения).
- Owner export: `POST /api/v1/profiles/{id}/config/challenge` и `GET /api/v1/profiles/{id}/config` по session cookie (web-admin — любой профиль, user — только свой) с `X-Avari-Owner`, `X-Avari-Challenge`, `Cache-Control: no-store`; operator mTLS + proof сохранён.
- `GET /api/v1/operations/{id}` (и `?kind=catalog`), `GET /api/v1/operations/session-probe` (401/404), статусы `AcceptedLocally/Applying/Applied/Conflict`, терминальный `Rejected` 422.
- **v4:** credentialed CORS и preflight `OPTIONS` для `Auth.TrustedOrigins` (недоверенный origin `403` без CORS-заголовков); `ProfileView`/`ProfileUserID` сохраняют `name/route/user_id/server_id` после `rotate`/`revoke`; gRPC `PendingCommand` передаёт metadata (`name/route/user_id/server_id`) — межузловой `create` применяется Owner автоматически; grant actions `billing:read/adjust`, `limit:read/write`, `self:balance:read`, `critical:revoke`; `block/unblock/billing:adjust/limit:write` требуют fresh trust checkpoint.
- **v5:** `block`/`unblock` профиля (`POST /api/v1/session/commands`, payload `{access}`, critical grant + fresh trust, `Blocked` без Owner export, версия +1); grant-проверки read-маршрутов (`401` без сессии, `403` без grant); read-формы `/membership`, `/trust`, `/grants` (admin — все, user — свои), `/roles`, `/nodes`; Collector proxy для `GET /api/v1/monitoring/overview` при `Monitoring: {CollectorURL, CollectorToken}` (токен не отдаётся браузеру; Collector down → `200 collector_available:false`); Owner export подтверждён на origin владельца (без delegation). На v5 admin-мутации временно возвращали `400 unsupported_action` (возвращаются слоями v6/v7/v8, см. обновление координации выше).

## Подтверждение соответствия клиентов

`npm run e2e:real` против реального `avari-node` (`contracts/e06-v5`) — **14/14** одноузловой (discovery/identity, CORS trusted 204/untrusted 403 без proxy, парольный вход + cookie/CSRF, grant v3/v5, создание профиля Pending→Applied, Conflict, 403, каталог, Owner export, аудит, rotate metadata/self-export, grant-проверки read и полные формы v5, Collector proxy available/down без токена, block/unblock `Blocked`/403 export/`Applied`, TMA Ed25519/403, passkey WebAuthn register/login/step-up через Chromium CDP virtual authenticator, UI read-only/скрытие admin-мутаций вне релиза) и **5/5** двухузловой (два реальных `avari-node` на реальных origin с Node CORS без test-only proxy, автоматическая доставка межузлового `create` через Peers → Owner `Applied`, подтверждаемое переключение, 401 reauth, сохранение OperationID/статуса/черновика, Owner export/VPN). Детали и логи: [client-release-evidence.md](release/client-release-evidence.md), [evidence/](release/evidence/).

## Оставшиеся вопросы/пробелы (для следующих PR потока A)

Полные method/path/body/status/permissions и текущее клиентское использование — в [e06-contract-v3-request.md](release/e06-contract-v3-request.md).

1. ~~`block`/`unblock`, read-формы membership/trust/grants/roles/nodes, grant-проверки и Collector proxy~~ реализованы в v5 и подтверждены `P10-REAL-09/10/11`; metadata после rotate, `PendingCommand`, CORS, grant-действия — в v4/v5.
2. **Admin-мутации, регистрация/одобрение и роли — в первом релизе слоями v6/v7/v8 (обновление 21.12.2026):** v6 (A) — регистрация, `request:read/request:decide`, `role:assign`; v7 (Billing/Orca) — billing в ЛК/admin review; v8 (Admin) — `membership:write`, `trust:checkpoint`, `grant:issue/revoke`, `node:write`, `cascade:write`, `limit:write`. На v5 действовало временное `400 unsupported_action` и read-only/скрытие разделов; после публикации контрактов и реального прогона адаптер/UI/E2E обновляются. `trust:checkpoint` остаётся operator mTLS потоком. Не post-RC.
3. ~~Grant actions `billing:read/adjust`, `limit:read/write`~~ исправлено в v4 (также `self:balance:read`, `critical:revoke`); issuance проверен в E2E. Клиент не отправляет request-header `Cache-Control` (CORS allowlist v4/v5 его не содержит), использует fetch `cache: "no-store"` и проверяет `Cache-Control: no-store` ответа.
4. Реальный Telegram (iOS/Android/Desktop/WebView, тестовый бот, `signature`/fallback `cmd/avari-auth`) — **release-time (этап выпуска/хотфиксов), не RC-блокер**; до ручного прогона не pass. Подготовлены [manual QA чеклист и фикстуры](release/tma-real-telegram-qa.md), автоматически проверены только синтетический Ed25519 и 403 без downgrade.
5. Passkey WebAuthn login/step-up проверен через Chromium CDP virtual authenticator на реальном Node (Web Admin/Web ЛК); отдельное аппаратное устройство не требуется контрактом первого релиза.
6. Owner export при смене API Node: контракт v5 подтверждён (вход на origin владельца, без delegation); клиент показывает `owner-unavailable/401` и сохраняет OperationID/черновик.
7. `expires_at` профиля и предел длительной изоляции (POC-009) решением владельца 21.12.2026 вынесены за первый релиз (post-RC); SLO 99.5% за 30 дней утверждены владельцем (для справки).

Правило изменений: любые изменения OpenAPI/Proto/auth-схем/OperationID/статусов/export/fixtures — только PR потока A с новой версией тега контракта; поток B обновляет адаптер (`packages/client-sdk/src/api.ts`) и повторяет реальный E2E.
