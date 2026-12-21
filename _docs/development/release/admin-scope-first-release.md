# Admin-мутации вне первого релиза: скрытые UI-разделы и условия включения

[Контракт v5](e06-contract-v5-notice.md) · [Контракт v7 (биллинг)](e06-contract-v7-notice.md) · [Evidence](evidence.md) · [Go/no-go](go-no-go-e08-s07.md)

Статус: **утверждено владельцем 2026-12-21** — session-мутации
админ-доменов вынесены за первый релиз (post-RC). В backend
`contracts/e06-v5` эти действия возвращают `400 unsupported_action`; UI
обязан скрывать или помечать соответствующие элементы, не показывая пустой
экран как рабочую функцию. Это не RC-блокер, а зафиксированное ограничение
scope первого релиза.

**Обновление 22.12.2026 (ветка `feat/billing`, контракт `contracts/e06-v7`):**
по отдельной задаче владельца **биллинг/оплата возвращены в первый релиз**
как Node-локальный слой: `GET/POST`-срез `self/billing`, `billing` admin
сводка/аудит/карточка платежа, действия `billing:review`, `billing:adjust`,
`billing:configure`, `self:billing:pay`, `self:billing:snooze` (см.
[v7 notice](e06-contract-v7-notice.md), [billing ownership ADR](billing-ownership-adr.md)).
Остальные admin-мутации ниже по-прежнему `400 unsupported_action` и скрыты/
отключены в UI.

| UI-раздел/действие | Backend сейчас | Что скрыть/пометить в UI | Что нужно для включения |
|---|---|---|---|
| Доступ и доверие → изменение membership (`membership:write`) | `400 unsupported_action`; read `/membership` отдаёт узлы реестра | Кнопки «Активировать»/«Отозвать» и форму изменения membership | Доменный store/история membership (actor/node, role, status, expiry), подписанные события/аудит, перепроверка ожидающих операций при отзыве |
| Доступ и доверие → «Обновить trust checkpoint» (`trust:checkpoint`) | `400 unsupported_action`; operator mTLS `/admin/v1/trust/challenge` + `/admin/v1/trust/checkpoint` работает отдельно | Кнопку checkpoint в Trust и Мониторинге (или показывать только оператору) | Безопасная доставка подписанного authority checkpoint в Node (offline authority или выделенный сервис), challenge/accept/audit для session-контура |
| Доступ и доверие → выдача/отзыв grants (`grant:issue`, `grant:revoke`) | `400 unsupported_action`; `GET /grants` и grant v3 проверка работают | Кнопки «Выдать grant» и «Отозвать» | Authority-подпись grant events (offline `avari-membership`/сервис), запись событий/аудита, перепроверка ожидающих операций при отзыве |
| Роли → редактирование матрицы (`role:assign`) | `400 unsupported_action`; `GET /roles` отдаёт встроенную read-only матрицу и серверы реестра | Кнопки «Редактировать»/«Сохранить», режим редактирования | Хранилище версионированной матрицы ролей/лимитов, optimistic concurrency, аудит, пересмотр доступа пользователей |
| Узлы → добавление узла (`node:write`) | `400 unsupported_action`; `GET /nodes` отдаёт узлы trust-реестра и профили текущего узла | Кнопку «Добавить узел» и форму | Enrollment/identity/probe/discovery lifecycle узла, привязка ролей Entry/Exit/Owner и адресов, аудит |
| Каскады → создание/переключение Exit (`cascade:write`) | `400 unsupported_action`; `GET /cascades` — пустая форма с grant-проверкой | Раздел «Каскады»/кнопки переключения | Доменный store каскадов/политик/Exit-пула в Node, API CRUD/switch и связка с RuntimePort `ApplyCascade`/`ObserveCascade` |
| Заявки → решение (`request:decide`) | `400 unsupported_action`; `GET /requests` — пустая форма | Кнопки approve/reject и экран заявок | Доменный store заявок, workflow approve/reject, применение роли/доступа, аудит |
| Биллинг/оплата (`billing:review`, `billing:adjust`, `billing:configure`, `self:billing:pay/snooze`, `limit:write`) | **биллинг v7 реализован** (Node-локальный SQLite ledger, schema 10, grant+fresh trust, аудит); `/limits` по-прежнему нет, `limit:write` — `400 unsupported_action` | Раздел «Биллинг» и Web ЛК «Оплата» доступны; лимиты вне релиза | Для лимитов — отдельный доменный модуль лимитов; для биллинга v7 — merge поверх v6 и VM-прогон schema 10 |

Реализовано в v5 и может показываться: `block`/`unblock` профиля,
read-срезы `/membership`, `/trust` (`checkpoint_version/authority`),
`/grants`, `/roles` (read-only), `/nodes`, `/monitoring/overview` через
Collector proxy (при заданном `Monitoring` в конфиге Node), Owner export на
origin владельца, CORS для доверенных origin.

Реализовано в v7 (ветка `feat/billing`, тег поверх v6 ожидается): биллинг/
оплата Web ЛК и Web Admin, `GET /api/v1/self/billing`,
`GET /api/v1/billing`, `GET /api/v1/billing/payments/{id}`,
`GET /api/v1/billing/audit`, session-команды `self:billing:pay`,
`self:billing:snooze`, `billing:review`, `billing:adjust`,
`billing:configure`. Остальные admin-мутации из таблицы выше не менялись.
