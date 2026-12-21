# Scope первого релиза: регистрация/одобрение и admin-мутации вне релиза

[Контракт v6](e06-contract-v6-notice.md) · [Evidence](evidence.md) · [Go/no-go](go-no-go-e08-s07.md)

Статус: **обновлено решением владельца 22.12.2026** — самостоятельная
регистрация пользователя Web ЛК и одобрение заявки в Web Admin возвращены в
scope первого релиза (`contracts/e06-v6`). Остальные ранее вынесенные
session-мутации админ-доменов остаются вне первого релиза (post-RC) и в
backend возвращают `400 unsupported_action`; UI обязан скрывать или помечать
соответствующие элементы, не показывая пустой экран как рабочую функцию.

## В scope первого релиза (`contracts/e06-v6`)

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
  (админские роли по-прежнему заводит только оператор) и автоматически
  выдаёт baseline grants `self:profile:read`, `self:profile:create`,
  `self:profile:export`, `self:limit:read`; reject запрещает вход и пишет
  аудит. Внутренняя выдача baseline grants не открывает общий `grant:issue`.
- **Web Admin — назначение ролей (`role:assign`):** смена роли
  существующего активного аккаунта `user ↔ web-admin` (как в avari-keys;
  `desktop-admin` вне релиза и отклоняется сервером по матрице). Требуется
  критический grant + свежий trust, optimistic concurrency
  (`command.expected_version` / `payload.expected_version` из
  `GET /api/v1/roles` `accounts[].version`), аудит `role_assign` без
  секретов, запрет смены собственной роли (`403 self_role_change_forbidden`)
  и снятия последнего активного `web-admin` (`409 last_web_admin`).
  Действующие сессии целевого аккаунта отзываются; старые grants другого
  role не возвращаются и не проходят role-aware проверки, новые admin grants
  автоматически не выдаются — эскалации нет. `GET /api/v1/roles` отдаёт
  `accounts[]` и `roles[].assignable`.
- **Billing:** отдельный поток Billing, контракт `contracts/e06-v7`; в v6
  billing-домен/маршруты не добавлялись, заглушка `/api/v1/billing`
  сохранена совместимой.
- **UI потока B:** раздел «Заявки» возвращается в первый релиз, в разделе
  «Роли» возвращается назначение ролей существующим аккаунтам; форма
  регистрации Web ЛК и обработка pending/rejected сообщений — по
  [e06-contract-v6-notice.md](e06-contract-v6-notice.md). Остальные
  admin-мутации остаются скрытыми/помеченными.

## Вне scope первого релиза (post-RC, не RC-блокеры)

| UI-раздел/действие | Backend сейчас | Что скрыть/пометить в UI | Что нужно для включения |
|---|---|---|---|
| Доступ и доверие → изменение membership (`membership:write`) | `400 unsupported_action`; read `/membership` отдаёт узлы реестра | Кнопки «Активировать»/«Отозвать» и форму изменения membership | Доменный store/история membership (actor/node, role, status, expiry), подписанные события/аудит, перепроверка ожидающих операций при отзыве |
| Доступ и доверие → «Обновить trust checkpoint» (`trust:checkpoint`) | `400 unsupported_action`; operator mTLS `/admin/v1/trust/challenge` + `/admin/v1/trust/checkpoint` работает отдельно | Кнопку checkpoint в Trust и Мониторинге (или показывать только оператору) | Безопасная доставка подписанного authority checkpoint в Node (offline authority или выделенный сервис), challenge/accept/audit для session-контура |
| Доступ и доверие → выдача/отзыв grants (`grant:issue`, `grant:revoke`) | `400 unsupported_action`; `GET /grants` и grant v3 проверка работают; baseline grants выдаются только внутренне при approve | Кнопки «Выдать grant» и «Отозвать» | Authority-подпись grant events (offline `avari-membership`/сервис), запись событий/аудита, перепроверка ожидающих операций при отзыве |
| Узлы → добавление узла (`node:write`) | `400 unsupported_action`; `GET /nodes` отдаёт узлы trust-реестра и профили текущего узла | Кнопку «Добавить узел» и форму | Enrollment/identity/probe/discovery lifecycle узла, привязка ролей Entry/Exit/Owner и адресов, аудит |
| Каскады → создание/переключение Exit (`cascade:write`) | `400 unsupported_action`; `GET /cascades` — пустая форма с grant-проверкой | Раздел «Каскады»/кнопки переключения | Доменный store каскадов/политик/Exit-пула в Node, API CRUD/switch и связка с RuntimePort `ApplyCascade`/`ObserveCascade` |
| Биллинг → корректировка/лимиты (`billing:adjust`, `limit:write`) | `400 unsupported_action`; `GET /billing` — пустая сводка; `/limits` маршрутов нет | Разделы «Биллинг»/лимиты и действия пополнений | Доменные модули billing/limits, баланс/пополнения/лимиты, идемпотентные решения и аудит |

Дополнительно вне scope первого релиза (решения владельца 21–22.12.2026):
`expires_at` профиля и предельный срок длительной изоляции (post-RC);
реальные 30-дневные измерения POC-006 (post-RC); реальный Telegram QA TMA
(release-time QA после выкладки/хотфиксы, не RC-блокер); E08-S09 и
импорт/экспорт пользователей Avari Keys отменены (пользователи
регистрируются в v2 заново, старые профили/ключи/пароли не переносятся).

Реализовано и может показываться: `block`/`unblock` профиля, read-срезы
`/membership`, `/trust`, `/grants`, `/roles` (read-only), `/nodes`,
`/requests` (заявки на регистрацию + approve/reject через `request:decide`),
`/roles` (матрица + `accounts[]` + назначение ролей `role:assign`),
`/monitoring/overview` через Collector proxy, Owner export на origin
владельца, CORS для доверенных origin, регистрация Web ЛК и одобрение.
