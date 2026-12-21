# Свидетельства биллинга первого релиза (v7)

Дата: 22.12.2026. Ветка: `feat/billing` (worktree `Billing`).
База: `origin/main` `460b205` (E05) + `contracts/e06-v5` (`a2113db`) +
`contracts/e06-v6` (`6d1d0f2`, регистрация/одобрение/`role:assign`) + billing-слой;
опубликованный тег **`contracts/e06-v7`** = `50b684f` (см. `git show
contracts/e06-v7`; финальный коммит ветки добавляет только обновлённые
evidence-логи). Контракт и notice:
[e06-contract-v7-notice.md](e06-contract-v7-notice.md), ownership:
[billing-ownership-adr.md](billing-ownership-adr.md).
Окружение: macOS arm64 (Darwin), Go 1.27.5, Node 26.8.2, Chrome headless;
синтетические PKI/аккаунты/данные, без production credentials.

## Синхронизация с v6

`contracts/e06-v6` (`6d1d0f2`) смержен в `feat/billing` после публикации
тега v6; конфликты разрешены с сохранением обеих ревизий (v6: регистрация
`POST /api/v1/auth/register`, `GET /api/v1/requests`, `request:decide` +
baseline grants, `role:assign` с optimistic concurrency/no-escalation и
`GET /api/v1/roles.accounts[]`; v7: billing-маршруты/действия). В
`trust.RegistrationBaselineActions`
аддитивно добавлены `self:balance:read`, `self:billing:pay`,
`self:billing:snooze`, чтобы одобренный через v6 пользователь мог
register→approve→login→billing; реальный E2E `P10-REAL-13` подтверждает
связку на `avari-node` (baseline grants, `GET /api/v1/self/billing` → `due`,
session-команда `self:billing:pay` → `200 Applied`, заявка видна в
`GET /api/v1/billing`). Клиентские UI-формы v6 (регистрация в Web ЛК, раздел
«Заявки» Web Admin) остаются обязанностью потока B; в этой ветке проверен
серверный контракт и billing-клиенты.

## Реализованный vertical slice

- Node-локальный durable SQLite-журнал в `operations.db` (миграция
  `user_version` 9→10): `billing_settings`, `billing_payments`,
  `billing_user_state`, `billing_operations`, `billing_audit`.
- Деньги только `int64` копейки; строгая валидация JSON (`DisallowUnknownFields`,
  лимит тела, отказ float/отрицательных/нулевых/переполняющих сумм), одна
  pending-заявка на пользователя, rate limit 5 отправок / 5 минут на actor.
- Идемпотентность по `operation_id` (`billing_operations`: kind, actor,
  request_digest, payment_id); переходы `pending→confirmed|rejected` в одной
  транзакции с `WHERE status='pending'`, повторное решение → `409`.
- Grants: `self:balance:read`, `self:billing:pay`, `self:billing:snooze`
  (только `user`); `billing:read`, `billing:review`, `billing:adjust`,
  `billing:configure` (только admin; review/adjust/configure критические с
  fresh trust). Остальные admin-мутации (`membership:write`,
  `trust:checkpoint`, `grant:issue/revoke`, `node:write`, `cascade:write`,
  `limit:write`) в billing-срез не входят и остаются `400 unsupported_action`
  до отдельного потока Admin / `contracts/e06-v8`.
- Endpoints: `GET /api/v1/self/billing`, `GET /api/v1/billing`,
  `GET /api/v1/billing/payments/{id}`, `GET /api/v1/billing/audit`;
  мутации через `POST /api/v1/session/commands` (`200 Applied`) с session
  cookie + CSRF + trusted Origin + grant v3.
- Аудит без секретов (нет заметок, session/CSRF/grant токенов, паролей,
  значений реквизитов); история платежей с `pending/confirmed/rejected`,
  причиной отклонения, периодом; `Cache-Control: no-store`.
- Web ЛК: раздел «Оплата» (статус due/paid/pending/snoozed, рекомендованные
  сумма/период/даты/дни, реквизиты, snooze, отправка подтверждения, история,
  XSS-безопасный вывод, loading/error/empty, a11y).
- Web Admin: раздел «Биллинг» (список заявок, confirm/reject с причиной,
  ручная запись платежа, настройка реквизитов/суммы/периода, история, аудит);
  снят из `Вне 1-го релиза`; Web ЛК/Web Admin/SDK fixtures обновлены.
- OpenAPI обновлён (новые paths/schemas, enums действий, `200` session
  commands, AuthError-ответы) с сохранением v5-полей `/api/v1/billing`
  (`summary.balance/currency/breakdown`, `topups`).

## Результаты проверок

| Проверка | Команда | Результат | Лог/артефакт |
|---|---|---|---|
| Backend race (без кэша) | `cd backend && go test -race -count=1 ./...` | **PASS** (все пакеты) | [billing-backend-race.log](evidence/billing-backend-race.log) |
| Backend vet | `cd backend && go vet ./...` | **PASS** | [billing-backend-vet.log](evidence/billing-backend-vet.log) |
| Границы импортов | `cd backend && sh scripts/check-boundaries.sh` | **PASS** | [billing-boundaries.log](evidence/billing-boundaries.log) |
| OpenAPI/биллинг contract tests | `cd backend && go test ./internal/node/transport/httpapi -run 'TestBilling\|TestOpenAPIContract\|TestAuthOpenAPIContract' -v` | **PASS**: `TestBillingVerticalSliceHTTP`, `TestBillingRateLimitHTTP`, `TestBillingOpenAPIContract`, `TestOpenAPIContract`, `TestAuthOpenAPIContract` | [billing-contract-tests.log](evidence/billing-contract-tests.log) |
| Storage billing tests | `go test -race ./internal/node/storage -run TestBilling` (в общем race-прогоне) | **PASS**: миграция/restart, идемпотентность, конкурентный confirm, reject reason, границы сумм, manual/settings/snooze/audit, owner mismatch | billing-backend-race.log, `storage/billing_test.go` |
| Proto check | `cd backend && sh scripts/check-proto.sh` | **не выполнен в окружении**: `protoc: command not found`; proto-файлы не менялись | — |
| Web typecheck | `npm run typecheck` | **PASS** | [billing-web-checks.log](evidence/billing-web-checks.log) |
| Web lint | `npm run lint` | **PASS** (0 errors, 10 warnings fast-refresh/exhaustive-deps) | billing-web-checks.log |
| SDK unit tests | `npm run test:sdk` | **PASS 25/25** (включая новый billing fixture flow) | billing-web-checks.log |
| UI unit tests | `npm run test:ui` | **PASS 5/5** | billing-web-checks.log |
| Production builds | `npm run build:apps` | **PASS** (web-admin, web-lk, tma) | billing-web-checks.log |
| Fixtures E2E | `npm run e2e:fixtures` | **PASS 19/19** (включая `P10-S02-05`, `P10-S02-07` Web Admin billing, `P10-S02-LK-03` Web ЛК billing, XSS-as-text, a11y) | [billing-fixtures-summary.log](evidence/billing-fixtures-summary.log), [billing-fixtures-report.json](evidence/billing-fixtures-report.json), [billing-fixtures-run.log](evidence/billing-fixtures-run.log) |
| Реальный E2E, 1 узел | `npm run e2e:real:single` | **PASS 16/16** на реальном `avari-node`: `P10-REAL-12` billing, `P10-REAL-13` register→approve→login→billing, плюс все прежние сценарии | [billing-real-api-summary.log](evidence/billing-real-api-summary.log), [billing-real-api-report.json](evidence/billing-real-api-report.json), [billing-real-api-run.log](evidence/billing-real-api-run.log), [billing-real-node.log](evidence/billing-real-node.log) |
| Реальный E2E, 2 узла | `npm run e2e:real:multinode` | **PASS 5/5** (регрессия failover/Peers/OperationID/export) | [billing-real-multinode-summary.log](evidence/billing-real-multinode-summary.log), [billing-real-multinode-report.json](evidence/billing-real-multinode-report.json), [billing-real-multinode-run.log](evidence/billing-real-multinode-run.log) |
| Release scripts | `python3 -B backend/scripts/release/test_release.py` | **PASS 5/5** (compat schema 10; `bash -n upgrade.sh` ok) | [billing-release-script-tests.log](evidence/billing-release-script-tests.log) |
| Совместимость контракта | `sh scripts/check-compatibility.sh` (CI «Compare contracts with PR base» против `main`) | **PASS** после восстановления схем `Error{error:string}` для существующих `POST /api/v1/session/commands` `400/404/409/415`; новые `200 BillingMutationApplied`, `429`, `500` добавлены аддитивно; billing-мутации возвращают плоский `{"error":"..."}` для `400/404/409` и `AuthError` для `403/429/5xx`. Контрактный тег `contracts/e06-v7` обновлён на коммит исправления `50b684f` (поверх v6 `6d1d0f2`) | GitHub Actions PR #152 (`test` + `Compare contracts with PR base` + GitGuardian — PASS) |
| Секреты | `gitleaks dir --no-banner --redact .` (после удаления ignored dist/.tmp) | **PASS**, `no leaks found` | [billing-gitleaks.log](evidence/billing-gitleaks.log) |

Примечание: `gitleaks` по рабочему дереву с собранными `apps/*/dist` даёт
ложные срабатывания правила `generic-api-key` на минифицированный SDK-код
(`delegated_key`); в source-скане после удаления ignored build-каталогов
утечек нет.

### Реальный E2E биллинга (`P10-REAL-12`, 1 узел, `avari-node`)

Сценарий прошёл через реальные UI и API (изолированный временный data dir,
синтетические PKI/аккаунты `admin-main`/`user-main`, реальный HTTPS origin
узла + credentialed CORS, без proxy):

1. Web Admin по паролю → раздел «Биллинг»; настройка реквизитов/суммы/периода
   (`250 ₽` / 30 дней, СБП телефон/банк/комментарий) критической session
   командой `billing:configure` с grant v3 + fresh trust; проверено
   `GET /api/v1/billing` (`settings`, `summary`).
2. Web ЛК (роль `user`) видит только свои данные: `status=due`,
   `recommended_amount_kopecks=25000`, реквизиты, пустую историю
   (`Платежей пока нет`), сумму `250,00 ₽`.
3. Snooze → `status=snoozed`, `snoozed_until` заполнен.
4. Отправка подтверждения оплаты `250 ₽` с заметкой
   `<script>window.__avariXss=1</script> перевод` → `200 Applied`,
   `status=pending`, история содержит pending, `amount_kopecks=25000`,
   заметка отрендерена как текст (нет `<script>` в DOM, `window.__avariXss`
   undefined).
5. Повтор точного сохранённого тела session-команды с тем же `operation_id`
   → `200 Applied`, тот же `payment_id`, в истории 1 запись (дубля нет);
   тот же `operation_id` с изменённым payload → `409 conflict`.
6. Web Admin видит pending-заявку `user-main`; подтверждает (`billing:review`)
   → в истории `confirmed`, период задан; Web ЛК показывает `paid`,
   `days_remaining=30`, snooze очищен.
7. Вторая заявка `100 ₽` → pending; Web Admin отклоняет с причиной
   «Не найден перевод» → `rejected` с причиной в истории Web Admin и Web ЛК;
   оплаченный период сохраняется (`status=paid`).
8. Ручная запись (`billing:adjust`) для `admin-main` на `100 ₽` → `source=admin`,
   `status=confirmed`; пользователь `user-main` получает `403` на
   `GET /api/v1/billing/payments/{чужой id}`, `GET /api/v1/billing`,
   `GET /api/v1/billing/audit`, но `200` на свой платёж.
9. `GET /api/v1/billing/audit` содержит `settings_updated`,
   `payment_submitted`, `payment_confirmed`, `payment_rejected`,
   `payment_recorded_admin`; в аудите нет `<script>`, заметок («ошибочный
   перевод», «ручная запись») и CSRF-токена.
10. `auditPage` (доступность/контраст/фокус/без overflow) на реальных
    Web ЛК и Web Admin billing-экранах; консоль без ошибок.

Скриншоты: [billing-real-web-lk-billing.png](evidence/billing-real-web-lk-billing.png),
[billing-real-web-admin-billing.png](evidence/billing-real-web-admin-billing.png);
fixtures: [billing-fixtures-web-lk-billing.png](evidence/billing-fixtures-web-lk-billing.png),
[billing-fixtures-web-admin-billing.png](evidence/billing-fixtures-web-admin-billing.png).

### Связка v6 → v7 (`P10-REAL-13`, 1 узел)

На том же изолированном `avari-node` с `Auth.Registration` (синтетический
authority key = synthetic root, `GrantTTL: 1h`):

1. `POST /api/v1/auth/register` новым логином/паролем/именем → `202
   {"status":"Pending"}`, без Set-Cookie/сессии.
2. Вход до одобрения → `403 registration_pending`.
3. Web Admin (grant `request:read`/`request:decide` с owner wildcard) видит
   заявку в `GET /api/v1/requests` (`kind:"registration"`, `status:"New"`,
   `requested_role:"user"`, без пароля/хеша) и одобряет через критическую
   session-команду `request:decide` (fresh trust) → `202 Applied`.
4. Вход нового пользователя → `200`, роль `user`; `GET /api/v1/session`
   возвращает baseline grants v6 (`self:profile:*`, `self:limit:read`) и
   добавленные v7 `self:balance:read`, `self:billing:pay`,
   `self:billing:snooze`.
5. `GET /api/v1/self/billing` нового пользователя → `200`, `status:"due"`;
   session-команда `self:billing:pay` с baseline grant → `200 Applied`,
   `GET /api/v1/self/billing` → `pending` + история; платёж виден в
   `GET /api/v1/billing` Web Admin.

## Ограничения и оставшиеся шаги

- **Клиентские UI v6** (форма самостоятельной регистрации Web ЛК, раздел
  «Заявки» Web Admin) остаются в потоке B (`feat/client-release`): эта ветка
  владеет billing-срезом и синхронизированным v6 backend/OpenAPI; серверная
  связка register→approve→login→billing проверена `P10-REAL-13`.
- **VM upgrade 9→10**: локальные миграция/rollback-тесты и
  `test_release.py` проходят; Linux VM-прогон E08 upgrade для schema 10
  (billing-таблицы, mixed-version отказ старой сборки) остаётся пунктом
  релизного стенда.
- **`check-proto.sh`**: не запускался из-за отсутствия `protoc` в окружении;
  proto в v6/v7 не менялся.
- Биллинг Node-локальный (v7): другие доверенные Node не видят журнал до
  отдельного дизайна репликации; смена API Node требует повторного входа и
  показывает журнал выбранного Node (см. ADR).
- Единственная pending-заявка на пользователя и rate limit 5/5 минут —
  осознанные пилотные параметры; при необходимости меняются в
  `storage/billing.go`/`AuthService`.
