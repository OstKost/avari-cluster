# Scope первого релиза: регистрация/одобрение, биллинг и admin-мутации вне релиза

[Контракт v6](e06-contract-v6-notice.md) ·
[Контракт v7 (биллинг)](e06-contract-v7-notice.md) ·
[Billing ownership ADR](billing-ownership-adr.md) ·
[Evidence](evidence.md) · [Go/no-go](go-no-go-e08-s07.md)

Статус: **обновлено решениями владельца 21–22.12.2026** — в первый релиз
возвращены самостоятельная регистрация Web ЛК и одобрение заявки Web Admin
(`contracts/e06-v6`), а также биллинг/оплата (`contracts/e06-v7`,
опубликован поверх v6). Остальные ранее вынесенные
session-мутации админ-доменов остаются вне первого релиза (post-RC) и в
backend возвращают `400 unsupported_action`; UI обязан скрывать или помечать
соответствующие элементы, не показывая пустой экран как рабочую функцию.

## В scope первого релиза

### `contracts/e06-v6`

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
  `self:profile:export`, `self:limit:read` и — в v7 — baseline billing
  `self:balance:read`, `self:billing:pay`, `self:billing:snooze`; reject
  запрещает вход и пишет аудит. Внутренняя выдача baseline grants не
  открывает общий `grant:issue`.
- **UI потока B:** раздел «Заявки» возвращается в первый релиз; форма
  регистрации Web ЛК и обработка pending/rejected сообщений — по
  [e06-contract-v6-notice.md](e06-contract-v6-notice.md).

### `contracts/e06-v7` (биллинг/оплата, ветка `feat/billing`)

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

## Вне scope первого релиза (post-RC, не RC-блокеры)

| UI-раздел/действие | Backend сейчас | Что скрыть/пометить в UI | Что нужно для включения |
|---|---|---|---|
| Доступ и доверие → изменение membership (`membership:write`) | `400 unsupported_action`; read `/membership` отдаёт узлы реестра | Кнопки «Активировать»/«Отозвать» и форму изменения membership | Доменный store/история membership (actor/node, role, status, expiry), подписанные события/аудит, перепроверка ожидающих операций при отзыве |
| Доступ и доверие → «Обновить trust checkpoint» (`trust:checkpoint`) | `400 unsupported_action`; operator mTLS `/admin/v1/trust/challenge` + `/admin/v1/trust/checkpoint` работает отдельно | Кнопку checkpoint в Trust и Мониторинге (или показывать только оператору) | Безопасная доставка подписанного authority checkpoint в Node (offline authority или выделенный сервис), challenge/accept/audit для session-контура |
| Доступ и доверие → выдача/отзыв grants (`grant:issue`, `grant:revoke`) | `400 unsupported_action`; `GET /grants` и grant v3 проверка работают; baseline grants выдаются только внутренне при approve | Кнопки «Выдать grant» и «Отозвать» | Authority-подпись grant events (offline `avari-membership`/сервис), запись событий/аудита, перепроверка ожидающих операций при отзыве |
| Роли → редактирование матрицы (`role:assign`) | `400 unsupported_action`; `GET /roles` отдаёт встроенную read-only матрицу и серверы реестра | Кнопки «Редактировать»/«Сохранить», режим редактирования | Хранилище версионированной матрицы ролей/лимитов, optimistic concurrency, аудит, пересмотр доступа пользователей |
| Узлы → добавление узла (`node:write`) | `400 unsupported_action`; `GET /nodes` отдаёт узлы trust-реестра и профили текущего узла | Кнопку «Добавить узел» и форму | Enrollment/identity/probe/discovery lifecycle узла, привязка ролей Entry/Exit/Owner и адресов, аудит |
| Каскады → создание/переключение Exit (`cascade:write`) | `400 unsupported_action`; `GET /cascades` — пустая форма с grant-проверкой | Раздел «Каскады»/кнопки переключения | Доменный store каскадов/политик/Exit-пула в Node, API CRUD/switch и связка с RuntimePort `ApplyCascade`/`ObserveCascade` |
| Лимиты (`limit:read`, `limit:write`) | `limit:write` — `400 unsupported_action`; `/limits` маршрутов нет | Разделы/действия лимитов | Отдельный доменный модуль лимитов по ролям/пользователям, read/write API и аудит |

Дополнительно вне scope первого релиза (решения владельца 21–22.12.2026):
`expires_at` профиля и предельный срок длительной изоляции (post-RC);
реальные 30-дневные измерения POC-006 (post-RC); реальный Telegram QA TMA
(release-time QA после выкладки/хотфиксы, не RC-блокер); E08-S09 и
импорт/экспорт пользователей Avari Keys отменены (пользователи
регистрируются в v2 заново, старые профили/ключи/пароли не переносятся).

Реализовано и может показываться: `block`/`unblock` профиля, read-срезы
`/membership`, `/trust`, `/grants`, `/roles` (read-only), `/nodes`,
`/requests` (заявки на регистрацию + approve/reject через `request:decide`),
`/monitoring/overview` через Collector proxy, Owner export на origin
владельца, CORS для доверенных origin, регистрация Web ЛК и одобрение;
биллинг v7 (`self/billing`, `/billing`, `/billing/payments/{id}`,
`/billing/audit`, session-команды `self:billing:pay/snooze` и
`billing:review/adjust/configure`).
