# Client contract freeze — E06-S05/S02/S04 (рабочие заметки потока B)

[Карта документации](../README.md) · [Client Connection ADR](client-connection-adr.md) · [Security ADR](security-adr.md) · [POC-010](poc-010.md) · [Контракт потока A: e06-contract-freeze.md](release/e06-contract-freeze.md)

**Статус (21.12.2026):** актуальный контракт — **`contracts/e06-v4`** (`work/platform-release` `656a306`, merge в B `ca5d848`); ранее был заморожен v2 `contracts/e06-v2` (`261d624`), документ владельца — [_docs/development/release/e06-contract-freeze.md](release/e06-contract-freeze.md) (разделы «Ревизия v2/v4») и [уведомление v4](release/e06-contract-v4-notice.md). Ветка клиентов `feat/client-release` смержила `261d624` (merge `4d4dd47`) и затем **`contracts/e06-v4` (`656a306`, merge `ca5d848`)** без редактирования backend/OpenAPI/Proto/auth-схем. Этот файл кратко фиксирует, как клиенты используют контракт и чем подтверждено соответствие; оставшиеся backend-пробелы сведены в [запрос контракта v3](release/e06-contract-v3-request.md), реальный Telegram — в [manual QA чеклист](release/tma-real-telegram-qa.md).

## Зафиксированная версия

| Артефакт | Версия / SHA |
|---|---|
| Контракт | тег `contracts/e06-v4`, `work/platform-release` `656a306` (merge в B `ca5d848`) |
| OpenAPI | `backend/api/openapi.yaml` `0.1.0-draft` в `656a306` |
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

## Подтверждение соответствия клиентов

`npm run e2e:real` против реального `avari-node` (`contracts/e06-v4`) — **12/12** одноузловой (discovery/identity, trusted CORS preflight 204 и untrusted 403, парольный вход + cookie/CSRF, grant v3/v4, создание профиля Pending→Applied, Conflict, 403, каталог, Owner export по session, аудит, rotate metadata/self-export, отключённые UI-разделы без заглушек, TMA Ed25519 initData и отказ 403, passkey WebAuthn register/login/step-up через Chromium CDP virtual authenticator) и **5/5** двухузловой (два реальных `avari-node` на реальных origin с Node CORS без test-only proxy, discovery/RTT, автоматическая межузловая доставка `create` через Peers → Owner `Applied`, подтверждаемое переключение, 401 reauth, сохранение OperationID/статуса/черновика, Owner export и VPN-профиль). Детали и логи: [client-release-evidence.md](release/client-release-evidence.md), [evidence/](release/evidence/).

## Оставшиеся вопросы/пробелы (для следующих PR потока A)

Полные method/path/body/status/permissions и текущее клиентское использование — в [e06-contract-v3-request.md](release/e06-contract-v3-request.md).

1. `block`/`unblock` профиля: handler всё ещё возвращает `400 unsupported_action` (grant и critical freshness в v4 уже поддержаны); UI отключает кнопку и показывает причину, не изображая рабочее действие.
2. Session-мутации membership/trust/grants/roles/nodes/cascades/requests/billing и полные read-формы этих доменов не реализованы; UI разделы в реальном API отключены/помечены `Недоступно` с пояснением и не показывают заглушки (`P10-REAL-09`). Collector proxy для `monitoring/overview` (`collector_available:false`) также остаётся backend-срезом.
3. ~~Grant actions `billing:read/adjust`, `limit:read/write`~~ исправлено в v4 (также `self:balance:read`, `critical:revoke`); issuance проверен в E2E. Клиент больше не отправляет request-header `Cache-Control` (CORS allowlist v4 его не содержит), использует fetch `cache: "no-store"` и проверяет `Cache-Control: no-store` ответа.
4. Реальный Telegram (iOS/Android/Desktop/WebView, тестовый бот, `signature`/fallback `cmd/avari-auth`) — **blocked внешним QA-окружением**; подготовлены [manual QA чеклист и фикстуры](release/tma-real-telegram-qa.md), автоматически проверены только синтетический Ed25519 и 403 без downgrade.
5. Passkey WebAuthn login/step-up проверен через Chromium CDP virtual authenticator на реальном Node (Web Admin/Web ЛК); отдельное аппаратное устройство не требуется контрактом первого релиза.
6. ~~Metadata после rotate, `PendingCommand`, CORS~~ исправлены в v4 и подтверждены: `P10-REAL-08` (rotate metadata + self-list/export), `P10-MULTI-REAL-01/02` (CORS без proxy, автоматическая доставка `create` через Peers → Owner `Applied`). Открытым остаётся решение по Owner export при смене API Node (Node-локальная сессия; клиент ходит на origin владельца).

Правило изменений: любые изменения OpenAPI/Proto/auth-схем/OperationID/статусов/export/fixtures — только PR потока A с новой версией тега контракта; поток B обновляет адаптер (`packages/client-sdk/src/api.ts`) и повторяет реальный E2E.
