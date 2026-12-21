# Уведомление потоку B: контракт `contracts/e06-v4`

[Контракт потока A](e06-contract-freeze.md) · [Запрос B](e06-contract-v3-request.md)

В ветке `work/platform-release` (PR #145) выпущена ревизия `contracts/e06-v4`
по результатам реального E2E потока B. Потоку B нужно смержить ветку/тег и
перепроверить реальные E2E без тестового CORS proxy.

## Исправлено

1. **5.1 metadata после rotate:** `ProfileView`/`ProfileUserID`/self-list/export
   сохраняют `name/route/user_id/server_id` после rotate/revoke (БД Node v8,
   `profile_metadata`, миграция с backfill).
2. **5.2 PendingCommand:** gRPC `PendingCommand` передаёт
   `name/route/user_id/server_id`; межузловой `create` доходит до Owner и
   применяется.
3. **5.3 CORS:** credentialed CORS и preflight `OPTIONS` для
   `Auth.TrustedOrigins`; недоверенный origin получает `403` на preflight и не
   получает CORS-заголовков.
4. **Grant/критические действия:** в grant v3 и OpenAPI добавлены
   `billing:read`, `billing:adjust`, `limit:read`, `limit:write`,
   `self:balance:read`, `critical:revoke`; `block`/`unblock`/`billing:adjust`/
   `limit:write` требуют свежий trust checkpoint.

## Ещё не реализовано (остаётся блокером backend/RC)

- `block`/`unblock` профиля (`400 unsupported_action`).
- Session-мутации и полные read-формы membership/trust/grants/roles/nodes/
  cascades/requests/billing/limits.
- Прокси Collector для `/api/v1/monitoring/overview`.
- Решение по Owner export при смене API Node (сессия Node-локальна; сейчас
  клиент работает через owner origin и показывает `owner-unavailable/401`).

## Что ожидается от B после merge

- Прогнать `e2e:real:single` и `e2e:real:multinode` против `contracts/e06-v4`
  без тестового CORS proxy и без ручного повтора межузловой команды на Owner;
  приложить обновлённые `real-api-report.json`/`real-multinode-report.json`.
- Зафиксировать, какие разделы Web Admin остаются скрытыми/помеченными до
  реализации backend-срезов выше.
- TMA на реальных Telegram-клиентах остаётся внешним QA-блокером.
