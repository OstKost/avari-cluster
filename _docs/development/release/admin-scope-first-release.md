# Scope первого релиза: v6 (регистрация/одобрение/роли), v7 (Billing), v8 (Admin)

[Контракт v6](e06-contract-v6-notice.md) ·
[Контракт v7 (биллинг)](e06-contract-v7-notice.md) ·
[Billing ownership ADR](billing-ownership-adr.md) ·
[Evidence](evidence.md) · [Go/no-go](go-no-go-e08-s07.md)

Статус: **обновлено решениями владельца 21–22.12.2026** — все три слоя входят
в scope первого релиза и реализуются отдельными потоками поверх базового v6:

| Слой | Контракт / поток | Что входит | Статус |
|---|---|---|---|
| **v6 (наш поток)** | `contracts/e06-v6` (`6d1d0f2`), `work/platform-release` | Самостоятельная регистрация Web ЛК, одобрение/отклонение заявки Web Admin (`request:read`/`request:decide`), автоматические baseline grants при approve, назначение ролей `role:assign` (`user ↔ web-admin`) | Backend реализован и проверен; B обновляет Web ЛК/Web Admin UI и E2E по [notice](e06-contract-v6-notice.md) |
| **v7 (Billing)** | `contracts/e06-v7` (`50b684f`), поток `Billing` (`feat/billing`) | Billing/оплата в Web ЛК, минимальный billing review в Web Admin, реквизиты/стоимость, ручная запись платежа, аудит; Node-локальный SQLite ledger schema 10 | Реализован в ветке `feat/billing` поверх v6; тег `contracts/e06-v7` выпущен; v8 Admin не затрагивался; детали — [v7 notice](e06-contract-v7-notice.md), [ADR](billing-ownership-adr.md) |
| **v8 (Admin)** | `contracts/e06-v8`, поток `Admin` (`feat/admin-mutations`) | Остальные admin-мутации: `membership:write`, `trust:checkpoint`, `grant:issue`, `grant:revoke`, `node:write`, `cascade:write`, `limit:write` | Отдельный поток Admin; тег v8 не занят нами; в v6/v7 backend эти действия возвращают `400 unsupported_action` до v8 |

**Важно:** перечисленные в v7/v8 действия **не являются post-RC** — они
возвращены в scope первого релиза и реализуются отдельными потоками поверх
v6. Поток v6 их не реализует и не смешивает с v6; изменения v6 сохраняются
merge-friendly для последующих слоёв. В `feat/billing` v6 смержен дважды
(базовый v6 `f74a601` и обновление `role:assign` `6d1d0f2`) без изменения
v6-контракта; v7 расширяет только billing-маршруты/действия и аддитивно
добавляет billing-действия в baseline grants одобренного пользователя.

## В v6 (реализовано)

- **Web ЛК — самостоятельная регистрация:** `POST /api/v1/auth/register`
  (`login`, `password`, `name?`) создаёт self-registered аккаунт/заявку в
  статусе Pending; сессия/grants/профили не выдаются. Пароль — только
  Argon2id, политика 12–256 символов (буквы + не-буква), rate limit,
  защита от дублей/перечисления (generic `202 Pending`), аудит без секретов,
  CSRF/Origin/CORS как у auth. До одобрения вход (password/TMA/passkey)
  возвращает `403 registration_pending`; после reject — `403
  registration_rejected`.
- **Web Admin — заявки и одобрение:** `GET /api/v1/requests` (grant
  `request:read`) возвращает список заявок на регистрацию (`New/Approved/
  Rejected`, логин/имя/время/решение/причина). `request:decide` — критический
  grant + свежий trust; approve переводит аккаунт в Active с ролью `user`
  (админские роли оператором/назначением роли) и автоматически выдаёт
  baseline grants `self:profile:read`, `self:profile:create`,
  `self:profile:export`, `self:limit:read` (+ в v7 — `self:balance:read`,
  `self:billing:pay`, `self:billing:snooze`); reject запрещает вход и пишет
  аудит. Внутренняя выдача baseline grants не открывает общий `grant:issue`.
- **Web Admin — назначение ролей (`role:assign`):** смена роли существующего
  активного аккаунта `user ↔ web-admin` (как в avari-keys; `desktop-admin`
  вне релиза и отклоняется сервером по матрице). Требуется критический grant
  + свежий trust, optimistic concurrency (`command.expected_version` /
  `payload.expected_version` из `GET /api/v1/roles` `accounts[].version`),
  аудит `role_assign` без секретов, запрет смены собственной роли
  (`403 self_role_change_forbidden`) и снятия последнего активного
  `web-admin` (`409 last_web_admin`). Действующие сессии целевого аккаунта
  отзываются; старые grants другого role не возвращаются и не проходят
  role-aware проверки, новые admin grants автоматически не выдаются —
  эскалации нет. `GET /api/v1/roles` отдаёт `accounts[]` и
  `roles[].assignable`.
- **UI потока B:** раздел «Заявки» и назначение ролей в «Ролях» возвращаются
  в первый релиз; форма регистрации Web ЛК и обработка pending/rejected
  сообщений — по [e06-contract-v6-notice.md](e06-contract-v6-notice.md).

## В v7 — Billing (реализовано в `feat/billing`, тег `contracts/e06-v7`)

- **Node-локальный журнал** в `operations.db`, миграция schema 9→10; деньги
  только целые копейки; идемпотентность по `operation_id`, одна pending-заявка
  на пользователя, rate limit, транзакционные `pending→confirmed/rejected`,
  аудит без секретов. Детали и ownership — [v7 notice](e06-contract-v7-notice.md),
  [ADR](billing-ownership-adr.md).
- **Web ЛК — «Оплата»:** `GET /api/v1/self/billing` (grant `self:balance:read`,
  только свои данные); session-действия `self:billing:pay` (pending-заявка с
  суммой/заметкой) и `self:billing:snooze` (отложить напоминание).
  Статус due/paid/pending/snoozed, рекомендованные сумма/период/даты/дни,
  реквизиты СБП, история с причинами отклонения, loading/error/empty и a11y.
- **Web Admin — «Биллинг»:** `GET /api/v1/billing` (сводка/платежи/настройки),
  `GET /api/v1/billing/payments/{id}` (admin — любой; user — только свой,
  чужой `403`), `GET /api/v1/billing/audit`; критические session-действия
  `billing:review` (confirm/reject с причиной), `billing:adjust` (ручная
  запись платежа), `billing:configure` (реквизиты/сумма/период) — grant +
  fresh trust. Раздел «Биллинг» в Web Admin доступен, снят из
  `Вне 1-го релиза`.
- **Связка v6→v7:** `trust.RegistrationBaselineActions` дополнены
  `self:balance:read`, `self:billing:pay`, `self:billing:snooze`; реальный
  E2E `P10-REAL-13` подтверждает register→approve→login→billing на
  `avari-node`.

## Зона потока Admin (v8, в scope первого релиза)

В v6/v7 backend эти действия пока возвращают `400 unsupported_action`; UI до
выхода v8 скрывает/помечает их (не пустой экран). После v8 они включаются в
первый релиз:

| Действие | Backend v6/v7 сейчас | Что нужно для v8 |
|---|---|---|
| `membership:write` | `400 unsupported_action`; read `/membership` работает | Доменный store/история membership, подписанные события/аудит, перепроверка ожидающих операций при отзыве |
| `trust:checkpoint` | `400 unsupported_action`; operator mTLS `/admin/v1/trust/challenge` + `/checkpoint` отдельно | Безопасная доставка подписанного authority checkpoint в Node, challenge/accept/audit для session-контура |
| `grant:issue`, `grant:revoke` | `400 unsupported_action`; `GET /grants` работает; baseline grants выдаются только внутренне при approve | Authority-подпись grant events, запись событий/аудита, перепроверка ожидающих операций при отзыве |
| `node:write` | `400 unsupported_action`; `GET /nodes` работает | Enrollment/identity/probe/discovery lifecycle узла, роли/адреса, аудит |
| `cascade:write` | `400 unsupported_action`; `GET /cascades` — пустая форма с grant-проверкой | Доменный store каскадов/политик/Exit-пула, API CRUD/switch, связка с RuntimePort |
| `limit:write` | `400 unsupported_action`; `/limits` маршрутов нет | Доменный модуль limits/аудит |

`billing:adjust`, `billing:review`, `billing:configure`, `self:billing:pay`,
`self:billing:snooze` относятся к потоку Billing (`contracts/e06-v7`), а не к
Admin v8.

## Вне scope первого релиза (не RC-блокеры)

- `expires_at` профиля и предельный срок длительной изоляции (E02/POC-009) —
  post-RC (решение владельца 21.12.2026).
- Реальные 30-дневные измерения POC-006/E08-S02 — post-RC, не RC-блокер;
  SLO 99.5%/30 дней и методика сохранены.
- Реальный Telegram QA TMA — этап выпуска/эксплуатации (release-time QA после
  выкладки и хотфиксы по необходимости), не RC-блокер; чек-лист/фикстуры
  сохранены.
- E08-S09 и импорт/экспорт пользователей Avari Keys отменены полностью:
  старые пользователи регистрируются в v2 заново, старые профили/ключи/пароли
  не переносятся; production CLI/экспортёр/runbook не нужны,
  `internal/importusers` не подключён к production.
- Desktop Admin и Mobile Client — после первого релиза/бэклог; `desktop-admin`
  не назначается через `role:assign` в v6.
