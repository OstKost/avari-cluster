# @avari/client-sdk

Общий клиентский SDK Avari Cluster для Web Admin, Web ЛК, TMA User и будущих клиентов (Desktop/Mobile — после первого релиза). Версия `0.1.0`.

Документация контракта: [_docs/development/client-contract-freeze.md](../../_docs/development/client-contract-freeze.md), [Client Connection ADR](../../_docs/development/client-connection-adr.md), [Security ADR](../../_docs/development/security-adr.md).

## Состав

| Модуль | Назначение |
|---|---|
| `RegistryClient`, `verifyRegistry` | проверка Ed25519-подписи `avari.discovery.v1\0` + payload, delegated key chain, cluster/expiry/rollback/fork, кэш последнего валидного реестра, `revoked` |
| `NodeSelector` | RTT-замер только среди доверенных Node после проверки `GET /api/v1/node` (identity), выбор минимального RTT при запуске, sticky, ручной выбор с закреплением, порог подтверждённого отказа 2, предложение смены только после подтверждения, состояние `offline`, проверка сессии на новом Node |
| `HttpTransport` | `credentials: include`, JSON, `X-Avari-CSRF` на мутациях, fetch `cache: "no-store"` (без request-header `Cache-Control`, чтобы проходить CORS allowlist v4), таймауты, нормализация ошибок 401/403/409/422/429/503/network |
| `AuthSession` | логин/пароль, TMA `init_data`, logout, restore сессии (CSRF только в sessionStorage), список grants/JWS, passkey WebAuthn register/login (`/api/v1/auth/passkey/register[...]`, `login/challenge` → `login`), `hasPasskeyCredential`, `verifyOnNode` |
| `buildSessionCommand` | канонический `avari-session-command-v1` + SHA-256 точных JSON-байт payload; тело `POST /api/v1/session/commands`: `{grant, command, payload}` |
| `OperationTracker`, `DraftStore` | стабильный `OperationID`, локальная запись операций и черновиков без секретов (`stripSecrets`), Pending/Conflict/Forbidden/StaleTrust/AuthRequired/Rejected, повтор с тем же ID, опрос `GET /api/v1/operations/{id}` (`?kind=catalog`), `resumeAfterSwitch`, аудит |
| `OwnerExportClient` | прямой запрос конфигурации к доверенному origin Owner (`challenge` → `config`), проверка `Cache-Control: no-store`, явные `421`/`403`/`503`; никогда не проксирует через не-Owner и не кэширует байты |
| `AvariApi` | типизированные вызовы профилей, каталога, membership/trust/grants, заявок/ролей/узлов/каскадов/биллинга, мониторинга, self-профилей и self-availability |
| `AvariClient` | фасад: конфиг, `connect`, сессия, passkey (`registerPasskey`, `stepUpWithPasskey`), смена/закрепление Node, `mutate`, `resumePendingOperations`, экспорт, подписки |
| `@avari/client-sdk/fixtures` | синтетический fixture-fetch для demo/UI/E2E на fixtures: два Node, реестр, сессии, операции, ошибки, сценарии `stale-trust`, `conflict`, `forbidden`, `owner-unavailable`, `collector-unavailable`, `all-down`. **Не свидетельство готовности.** |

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

`AvariError.kind`: `unauthorized` (401), `forbidden` (403), `stale-trust` (403 fresh trust required), `conflict` (409), `rejected` (422), `not-found` (404), `rate-limited` (429), `owner-unavailable` (503 Owner/config), `unavailable`, `network`, `no-trusted-nodes`, `identity-mismatch`, `registry-rejected`, `not-supported`. Поля `retryable` и `retryWithSameOperation` задают политику повтора: 403/409/422 не повторяются автоматически.

## Demo-клиент на fixtures

```sh
npm run build -w @avari/client-sdk
npm run build:demo -w @avari/client-sdk
npm run preview:demo -w @avari/client-sdk   # http://127.0.0.1:4180/
```

Демо показывает: discovery/RTT, вход admin@avari/admin-pass, профили, создание операции, черновик без секретов, обрыв Node A → подтверждение переключения на Node B → требование повторного входа при сохранённом OperationID. Данные синтетические.

## Проверки

```sh
npm run test:sdk      # 24 unit-теста: registry/fixtures/ошибки, NodeSelector/RTT/switch, auth/CSRF, OperationTracker, Owner export
npm run typecheck
npm run build:sdk
```

Покрытые сценарии POC-010: P10-01–04 (registry/identity/revoke/key rotation), P10-05–07 (обрыв/подтверждение/offline), P10-09–11 (OperationID/401/403), P10-12–13 (Owner export/no secrets), P10-14–16 (TMA/сессия Node-local). Результаты: [_docs/development/poc-010-report.md](../../_docs/development/poc-010-report.md).

## Реальные API-зависимости (поток A)

SDK выровнен по контракту **`contracts/e06-v5`** (`work/platform-release` `a2113db`; см. [_docs/development/release/e06-contract-v5-notice.md](../../_docs/development/release/e06-contract-v5-notice.md), [_docs/development/release/e06-contract-freeze.md](../../_docs/development/release/e06-contract-freeze.md) и [_docs/development/client-contract-freeze.md](../../_docs/development/client-contract-freeze.md)). Реальный E2E `npm run e2e:real` проходит **14/14** одноузловой (CORS без proxy, discovery/RTT, password login/cookie/CSRF, `GET /api/v1/session`, grant v3/v5 `POST /api/v1/session/commands`, Pending→Applied, Conflict, 403, каталог, Owner export, rotate metadata/self-export, grant-проверки read и read-формы, Collector proxy available/down, block/unblock, TMA Ed25519, passkey register/login/step-up через Chromium CDP virtual authenticator, UI limits) и **5/5** двухузловой (`run-real-multinode.mjs`: реальные origin + Node CORS, RTT, автоматическая доставка `create` через Peers, подтверждаемое переключение, 401 reauth, сохранение OperationID/статуса/черновика, Owner export/VPN). Остаются реальный Telegram (внешний QA-блокер, чеклист/фикстуры готовы); решением владельца 21.12.2026 admin-мутации админ-доменов и `expires_at`/предел длительной изоляции вынесены за первый релиз (post-RC) — [_docs/development/release/e06-contract-v3-request.md](../../_docs/development/release/e06-contract-v3-request.md).


## Admin-мутации первого релиза (v8-черновик)

В ветке `feat/admin-mutations` SDK поддерживает `GET /api/v1/limits`,
`GET /api/v1/self/limits`, `limit:write`, создание/редактирование узлов и
каскадов, `expected_version` для membership/node/cascade, а также отображение
`result.pending_authority` handoff в OperationCard (authority-подписанные
membership/node/grant/checkpoint события). Контракт v8 публикуется после
появления v7 (Billing) поверх v6 (A); см.
[_docs/development/release/e06-contract-v8-notice.md](../../_docs/development/release/e06-contract-v8-notice.md).
