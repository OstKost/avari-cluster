# @avari/client-sdk

Общий клиентский SDK Avari Cluster для Admin, Web ЛК, TMA User и будущих клиентов (Desktop/Mobile — после первого релиза). Версия `0.1.0`.

Документация контракта: [_docs/development/client-contract-freeze.md](../../_docs/development/client-contract-freeze.md), [Client Connection ADR](../../_docs/development/client-connection-adr.md), [Security ADR](../../_docs/development/security-adr.md).

## Состав

| Модуль | Назначение |
|---|---|
| `RegistryClient`, `verifyRegistry` | проверка Ed25519-подписи `avari.discovery.v1\0` + payload, delegated key chain, cluster/expiry/rollback/fork, кэш последнего валидного реестра, `revoked` |
| `NodeSelector` | RTT-замер только среди доверенных Node после проверки `GET /api/v1/node` (identity), выбор минимального RTT при запуске, sticky, ручной выбор с закреплением, порог подтверждённого отказа 2, предложение смены только после подтверждения, состояние `offline`, проверка сессии на новом Node |
| `HttpTransport` | `credentials: include`, JSON, `X-Avari-CSRF` на мутациях, fetch `cache: "no-store"` (без request-header `Cache-Control`, чтобы проходить CORS allowlist v4), таймауты, нормализация ошибок 401/403/409/422/429/503/network |
| `AuthSession` | логин/пароль, TMA `init_data`, вход через Telegram-бота (`startTelegramLogin` / `pollTelegramLogin` через `/api/v1/auth/telegram/bot/start|exchange`, deep-link `t.me/<bot>?start=login_<token>`), совместимый Telegram Login Widget (`/api/v1/auth/telegram/web`), привязка Telegram (`POST /api/v1/self/telegram/link`, `linkTelegramAccount`, `telegram_bound` из `GET /api/v1/session`), изменение имени (`PATCH /api/v1/self/account`, `updateAccountName`, поле `name` сессии), MCP-токены (`listMcpTokens`/`createMcpToken`/`revokeMcpToken` через `/api/v1/self/mcp/tokens*`; сырой токен возвращается только из `createMcpToken` и не сохраняется в состоянии/хранилище/логах), logout, restore сессии (CSRF только в sessionStorage), `permissions`/`hasPermission` из `GET /api/v1/session`, legacy `grants` для диагностики, passkey WebAuthn register/login (`/api/v1/auth/passkey/register[...]`, `login/challenge` → `login`), `hasPasskeyCredential`, `verifyOnNode`; `GET /api/v1/session` 401/403 очищает локальную сессию (черновики/операции сохраняются), `subscribe` уведомляет UI |
| `buildSessionCommand` | канонический `avari-session-command-v1` с ролью + SHA-256 точных JSON-байт payload; тело `POST /api/v1/session/commands`: `{command, payload}` (поле `grant` принимается сервером только для обратной совместимости) |
| `OperationTracker`, `DraftStore` | стабильный `OperationID`, локальная запись операций и черновиков без секретов (`stripSecrets`), Pending/Conflict/Forbidden/StaleTrust/AuthRequired/Rejected, повтор с тем же ID, опрос `GET /api/v1/operations/{id}` (`?kind=catalog`), `resumeAfterSwitch`, аудит |
| `OwnerExportClient` | прямой запрос конфигурации к доверенному origin Owner (`challenge` → `config`), проверка `Cache-Control: no-store`, явные `421`/`403`/`503`; никогда не проксирует через не-Owner и не кэширует байты |
| `AvariApi` | типизированные вызовы профилей, каталога, membership/trust/grants, заявок/ролей/узлов/каскадов, мониторинга, биллинга (`getOwnBilling`, `submitOwnPayment`, `snoozeOwnReminder`, `getBilling`, `getBillingAudit`, `getBillingPayment`, `reviewBillingPayment`, `recordBillingPayment`, `updateBillingSettings`), self-профилей и self-availability (`servers[]` содержит `name`/`country`/`role`/`address`/`access`/`protocols`/`supports_direct`/`supports_double_hop` для блока «Архитектура» и выбора сервера) |
| `generateClientKeyName`, `clientKeyFileName` | клиентское имя ключа после выбора пользователя, маршрута (`Прямой`/`Каскад`), протокола и сервера/страны (`Алексей · Прямой · AmneziaWG · Финляндия`; пустая строка при неполных данных) и безопасное имя `.conf`-файла с транслитерацией |
| `AvariClient` | фасад: конфиг, `connect`, сессия, Telegram-вход через бота (`startTelegramLogin`, `pollTelegramLogin`), Telegram-привязка (`linkTelegramAccount`), изменение имени (`updateAccountName`), MCP-токены (`listMcpTokens`, `createMcpToken`, `revokeMcpToken`; сырой токен не хранится на клиенте), passkey (`registerPasskey`, `stepUpWithPasskey`), смена/закрепление Node, `mutate`, `hasPermission`, `resumePendingOperations`, экспорт, подписки (`subscribeSelector`, `subscribeOperations`, `subscribeDrafts`, `subscribeAuth`); при 401 на API/команде очищает сессию для возврата на экран входа |
| `@avari/client-sdk/fixtures` | синтетический fixture-fetch для demo/UI/E2E на fixtures: два Node, реестр, сессии, вход через Telegram-бота (`startTelegramLogin`/`pollTelegramLogin`, `approveTelegramLogin` в контроллере), self-availability всех серверов (`node-a`..`node-d` с `country`/`role`/`access`/`protocols`/`supports_direct`/`supports_double_hop`, `node-c` — `Unavailable` с причиной), self-профиль сохраняет выбранные `route`/`protocol`/`server_id` и метку сервера, роли доступа и исходные тарифные роли `standard`/`premium`/`exclusive`/`test`/`admin` с лимитами/серверами, биллинг v7 (requisites/settings/payments/статусы), MCP-токены W4 (метаданные в состоянии/fixtures persist, сырой синтетический `fx-mcp-...` только в `201`, `403 telegram_required` без привязки, scopes по роли, revoke 204/404, аудит `mcp_token_issue`/`mcp_token_revoke` без секретов), ошибки, сценарии `stale-trust`, `conflict`, `forbidden`, `owner-unavailable`, `collector-unavailable`, `all-down`. **Не свидетельство готовности.** |

## Использование

```ts
import { AvariClient } from '@avari/client-sdk';

const client = new AvariClient({
  cluster: 'cluster-id',
  pinnedRegistryKeyHex: '<64 hex Ed25519 public key>',
  seedUrls: ['https://node-a.example', 'https://node-b.example'],
  useBrowserStorage: true,
});

await client.connect(); // discovery + identity + RTT + выбор Node
await client.loginPassword('admin@avari', '...');
const profiles = await client.api.listProfiles();

// Операция: OperationID сохраняется до отправки и переживает смену Node.
const operation = await client.api.createProfile({
  name: 'Ноутбук', ownerId: 'node-a', protocol: 'AmneziaWG', route: 'Direct',
});

// После подтверждённой смены Node:
const switched = await client.confirmSwitch('node-b');
if (switched.session === 'reauth-required') {
  await client.loginPassword('admin@avari', '...');
  await client.resumePendingOperations(); // тот же OperationID, без дубля
}

// Прямой экспорт с Owner:
const config = await client.exportProfileConfig(profile);
```

### Черновики

```ts
client.tracker.saveDraft({
  id: 'profile-create',
  kind: 'profile',
  action: 'create',
  payload: { name: 'Черновик', protocol: 'AmneziaWG' }, // секреты вырезаются stripSecrets
});
const draft = client.tracker.getDraft('profile-create');
```

### Переключение API Node (Web/TMA)

- `client.reportFailure(error)` вызывается после неуспешного запроса; после 2 последовательных отказов состояние становится `connection-lost` → `switch-offered` (кандидат с лучшим RTT) или `offline`.
- Скрытой смены нет: UI открывает подтверждение и вызывает `client.confirmSwitch(nodeId)` только после согласия пользователя.
- Закреплённый узел (`selectManually`) не меняется автоматически; подтверждённое переключение переносит закрепление.
- После переключения проверяется сессия: `accepted`, `reauth-required` (401) или `forbidden` (403); черновик, операция и Owner сохраняются.
- VPN-профиль и маршрут Entry → Exit SDK не изменяет.

### Ошибки

`AvariError.kind`: `unauthorized` (401), `forbidden` (403), `stale-trust` (403 fresh trust required), `conflict` (409), `rejected` (422), `not-found` (404), `rate-limited` (429), `owner-unavailable` (503 Owner/config), `unavailable`, `network`, `no-trusted-nodes`, `identity-mismatch`, `registry-rejected`, `not-supported`. Поля `retryable` и `retryWithSameOperation` задают политику повтора: 403/409/422 не повторяются автоматически. `403 permission_denied` сообщает «Недостаточно прав для действия <action>»; доступ определяется ролью сессии из `permissions`, а не сроком/наличием grant. `403 telegram_required` возвращает `AvariError('forbidden', 'Привяжите Telegram-аккаунт, чтобы создавать MCP-токены', { code: 'telegram_required' })` без автоповтора.

## Demo-клиент на fixtures

```sh
npm run build -w @avari/client-sdk
npm run build:demo -w @avari/client-sdk
npm run preview:demo -w @avari/client-sdk   # http://127.0.0.1:4180/
```

Демо показывает: discovery/RTT, вход admin@avari/admin-pass, профили, создание операции, черновик без секретов, обрыв Node A → подтверждение переключения на Node B → требование повторного входа при сохранённом OperationID. Данные синтетические.

## Проверки

```sh
npm run test:sdk      # unit-тесты (55): registry/fixtures/ошибки, NodeSelector/RTT/switch, auth/CSRF/Telegram-привязка, регистрация, OperationTracker, Owner export, v6 approval/role:assign, billing v7 fixtures, v8 limits/admin fixtures, MCP-токены W4 (create/list/revoke, telegram_required, admin/user scopes, redaction/persistence), self-availability fixtures и генерация имени ключа
npm run typecheck
npm run build:sdk
```

Биллинг v7 (`contracts/e06-v7`, поверх полного v6):
`getOwnBilling` → `GET /api/v1/self/billing`; `submitOwnPayment` /
`snoozeOwnReminder` → session-команды `self:billing:pay` / `self:billing:snooze`
(`200 Applied`); `getBilling` / `getBillingAudit` / `getBillingPayment` /
`reviewBillingPayment` / `recordBillingPayment` / `updateBillingSettings` —
admin-срез (`billing:review`/`billing:adjust`/`billing:configure` критические
с `fresh trust`). Суммы — целые копейки (`amount_kopecks`). Детали:
[e06-contract-v7-notice.md](../../_docs/development/release/e06-contract-v7-notice.md).

Покрытые сценарии POC-010: P10-01–04 (registry/identity/revoke/key rotation), P10-05–07 (обрыв/подтверждение/offline), P10-09–11 (OperationID/401/403), P10-12–13 (Owner export/no secrets), P10-14–16 (TMA/сессия Node-local). Результаты: [_docs/development/poc-010-report.md](../../_docs/development/poc-010-report.md).

## Реальные API-зависимости (поток A)

SDK выровнен по **v8 + рабочее изменение 23.12.2026 (права по роли, `permissions` в `/api/v1/session`)**, см. [v10 notice](../../_docs/development/release/e06-contract-v10-notice.md); исторически базовый контракт **`contracts/e06-v8`** поверх **v7** (billing поверх полного v6: регистрация/одобрение/`role:assign`) и **v6**: v8 admin-мутации (limits/self-limits, membership, trust checkpoint, grants, узлы, каскады, `expected_version`, `result.pending_authority` handoff), v7 billing (`self/billing`, `billing:review/adjust/configure`, `self:billing:pay/snooze`), v6 registration (`client.register`/`POST /api/v1/auth/register`, `registration_pending`/`registration_rejected`), `decideRequest` (`request:decide`, reason обязательна для reject), `getRoleMatrix` (accounts/assignable) и `assignRole` (`role:assign`, expected_version, `self_role_change_forbidden`/`last_admin`/`conflict`/`invalid_role`); см. [v8 notice](../../_docs/development/release/e06-contract-v8-notice.md), [v7 notice](../../_docs/development/release/e06-contract-v7-notice.md), [v6 notice](../../_docs/development/release/e06-contract-v6-notice.md), [_docs/development/client-contract-freeze.md](../../_docs/development/client-contract-freeze.md). Fixtures/unit обновлены; реальный E2E на полном v8 включает v6 регистрацию/одобрение/роли, биллинг v7, v8 admin-мутации, passkey, TMA Ed25519/403; реальный Telegram остаётся release-time QA (не RC-блокер).


MCP-токены W4 (контракт v14, отдельный post-RC релиз 1.3.0):
`listMcpTokens()` → `GET /api/v1/self/mcp/tokens` (только метаданные своих токенов, без сырого значения/хеша); `createMcpToken({name, scopes})` → `POST /api/v1/self/mcp/tokens` (`201` с сырым токеном **один раз**; без привязки Telegram — `403 telegram_required`; scopes `user`: `profiles:read/write/export`, `admin`: `servers:read`, `requests:read`, `requests:decide`, `operations:read`); `revokeMcpToken(id)` → `DELETE /api/v1/self/mcp/tokens/{id}` (`204`, чужой/неизвестный — `404`). Сырой токен не сохраняется в `AuthSession.state`, `localStorage`/`sessionStorage`, черновиках и логах. Общая UI-карточка `McpTokensCard` (`@avari/ui-react`) показывает токен один раз, копирует его только по действию, скрывает форму без привязки Telegram и поддерживает presets/scopes по роли. Уведомление — [e06-contract-v14-notice.md](../../_docs/development/release/e06-contract-v14-notice.md).
