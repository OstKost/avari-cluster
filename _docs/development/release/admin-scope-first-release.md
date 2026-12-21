# Scope первого релиза: v6 (регистрация/одобрение/роли), v7 (Billing), v8 (Admin)

[Контракт v6](e06-contract-v6-notice.md) · [Evidence](evidence.md) · [Go/no-go](go-no-go-e08-s07.md)

Статус: **обновлено решением владельца 22.12.2026** — все три слоя входят в
scope первого релиза и реализуются отдельными потоками поверх базового v6:

| Слой | Контракт / поток | Что входит | Статус |
|---|---|---|---|
| **v6 (наш поток)** | `contracts/e06-v6`, `work/platform-release` | Самостоятельная регистрация Web ЛК, одобрение/отклонение заявки Web Admin (`request:read`/`request:decide`), автоматические baseline grants при approve, назначение ролей `role:assign` (`user ↔ web-admin`) | Backend реализован и проверен; B обновляет Web ЛК/Web Admin UI и E2E по [notice](e06-contract-v6-notice.md) |
| **v7 (Billing)** | `contracts/e06-v7`, поток `Billing` | Billing/оплата в ЛК и минимальный billing review (`billing:adjust`/биллинг) | Отдельный поток Billing; тег v7 не занят нами; в v6 billing-домен/маршруты не добавлялись, заглушка `/api/v1/billing` совместима |
| **v8 (Admin)** | `contracts/e06-v8`, поток `Admin` (`feat/admin-mutations`) | Остальные admin-мутации: `membership:write`, `trust:checkpoint`, `grant:issue`, `grant:revoke`, `node:write`, `cascade:write`, `limit:write` | Отдельный поток Admin; тег v8 не занят нами; в v6 backend эти действия возвращают `400 unsupported_action` до v8 |

**Важно:** перечисленные в v7/v8 действия **не являются post-RC** — они
возвращены в scope первого релиза и реализуются отдельными потоками поверх
v6. Наш поток v6 их не реализует и не смешивает с v6; изменения v6
сохраняются merge-friendly для последующих слоёв.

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
  `self:profile:export`, `self:limit:read`; reject запрещает вход и пишет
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
- **Billing в v6:** отдельный поток Billing, контракт `contracts/e06-v7`; в v6
  billing-домен/маршруты не добавлялись, заглушка `/api/v1/billing`
  сохранена совместимой.
- **UI потока B:** раздел «Заявки» и назначение ролей в «Ролях» возвращаются
  в первый релиз; форма регистрации Web ЛК и обработка pending/rejected
  сообщений — по [e06-contract-v6-notice.md](e06-contract-v6-notice.md).
  Billing UI/маршруты — после v7; остальные admin-мутации — после v8.

## Зона потока Admin (v8, в scope первого релиза)

В v6 backend эти действия пока возвращают `400 unsupported_action`; UI до
выхода v8 скрывает/помечает их (не пустой экран). После v8 они включаются в
первый релиз:

| Действие | Backend v6 сейчас | Что нужно для v8 |
|---|---|---|
| `membership:write` | `400 unsupported_action`; read `/membership` работает | Доменный store/история membership, подписанные события/аудит, перепроверка ожидающих операций при отзыве |
| `trust:checkpoint` | `400 unsupported_action`; operator mTLS `/admin/v1/trust/challenge` + `/checkpoint` отдельно | Безопасная доставка подписанного authority checkpoint в Node, challenge/accept/audit для session-контура |
| `grant:issue`, `grant:revoke` | `400 unsupported_action`; `GET /grants` работает; baseline grants выдаются только внутренне при approve | Authority-подпись grant events, запись событий/аудита, перепроверка ожидающих операций при отзыве |
| `node:write` | `400 unsupported_action`; `GET /nodes` работает | Enrollment/identity/probe/discovery lifecycle узла, роли/адреса, аудит |
| `cascade:write` | `400 unsupported_action`; `GET /cascades` — пустая форма с grant-проверкой | Доменный store каскадов/политик/Exit-пула, API CRUD/switch, связка с RuntimePort |
| `limit:write` | `400 unsupported_action`; `/limits` маршрутов нет | Доменный модуль limits/аудит (координация с Billing v7 по billing:adjust) |

`billing:adjust` и минимальный billing review относятся к потоку Billing
(`contracts/e06-v7`), а не к Admin v8.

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
