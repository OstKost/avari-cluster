# Уведомление потоку B: контракт `contracts/e06-v5`

[Контракт потока A](e06-contract-freeze.md) · [v4](e06-contract-v4-notice.md) · [Запрос B](e06-contract-v3-request.md)

В `work/platform-release` (PR #145) выпущена ревизия `contracts/e06-v5`.
Она дополняет `contracts/e06-v4` и закрывает backend-часть E06 acceptance из
запроса v3, которую можно реализовать в первом релизе.

## Реализовано в v5

1. **`block`/`unblock` профиля:** `POST /api/v1/session/commands` с
   `action:"block"|"unblock"`, payload `{"access":"blocked"|"active"}`,
   критический grant и свежий trust (`403 stale_trust`), `expected_version`,
   версия +1; `Profile.status = Blocked`; `Blocked` не отдаёт Owner export;
   runtime снимает/восстанавливает доступ; Owner result реплицирует blocked.
2. **Read-срезы и grant-проверки:** `/profiles`, `/self/profiles*`,
   `/self/availability`, `/audit`, `/membership`, `/trust`, `/grants`, `/nodes`,
   `/cascades`, `/requests`, `/roles`, `/billing`, `/monitoring/overview`
   проверяют активный grant action (`401` без сессии, `403` без grant).
3. **Формы read-ответов:** `/membership` — `node_id/subject/role/status/
   key_fingerprint`; `/trust` — `checkpoint_version/authority/valid_until`;
   `/grants` — все grants для admin, свои для user; `/roles` — встроенная
   матрица ролей и серверы реестра; `/nodes` — узлы реестра и фактическое
   число профилей текущего узла.
4. **Collector proxy:** `GET /api/v1/monitoring/overview` при конфигурации
   `Monitoring: {CollectorURL, CollectorToken}` агрегирует `status`/
   `connectivity` Collector server-side (Bearer-токен не попадает в браузер) и
   отдаёт `sources`/`zones`; при недоступности Collector — `200`,
   `collector_available:false`, `collector_error`.
5. **Owner export:** подтверждён контракт входа на origin владельца
   (delegation не вводится); клиент показывает `owner-unavailable/401` и
   сохраняет OperationID/черновик.
6. **CORS/Origin и `PendingCommand` metadata, metadata после rotate,
   `validGrantActions`** — из v4.

## Сознательно вне первого релиза (возвращает `400 unsupported_action`)

- Session-мутации: `membership:write`, `trust:checkpoint`, `grant:issue`,
  `grant:revoke`, `role:assign`, `node:write`, `cascade:write`,
  `request:decide`, `billing:adjust`, `limit:write`.
- `trust:checkpoint` остаётся operator mTLS потоком
  `/admin/v1/trust/challenge` + `/admin/v1/trust/checkpoint`.
- Read `/cascades`, `/requests`, `/billing` — пустые формы с grant-проверкой;
  `/limits` маршрутов нет; матрица `/roles` только для чтения; роли/адреса
  узлов в trust-реестре не хранятся.

Потоку B: смержить `contracts/e06-v5`, добавить в стенд grants для read
действий (включая `billing:read` при проверке биллинга), прогнать
`e2e:real:single`/`e2e:real:multinode` без тестового CORS proxy и без ручного
повтора межузлового `create`, приложить обновлённые отчёты; разделы вне
первого релиза скрыть/пометить в UI.
