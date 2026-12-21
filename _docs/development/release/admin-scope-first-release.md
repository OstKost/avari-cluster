# Admin-мутации вне первого релиза: скрытые UI-разделы и условия включения

[Контракт v5](e06-contract-v5-notice.md) · [Evidence](evidence.md) · [Go/no-go](go-no-go-e08-s07.md)

Статус: **утверждено владельцем 2026-12-21** — session-мутации
админ-доменов вынесены за первый релиз (post-RC). В backend первого релиза
(`contracts/e06-v5`) эти действия возвращают `400 unsupported_action`; UI
обязан скрывать или помечать соответствующие элементы, не показывая пустой
экран как рабочую функцию. Это не RC-блокер, а зафиксированное ограничение
scope первого релиза.

| UI-раздел/действие | Backend сейчас | Что скрыть/пометить в UI | Что нужно для включения |
|---|---|---|---|
| Доступ и доверие → изменение membership (`membership:write`) | `400 unsupported_action`; read `/membership` отдаёт узлы реестра | Кнопки «Активировать»/«Отозвать» и форму изменения membership | Доменный store/история membership (actor/node, role, status, expiry), подписанные события/аудит, перепроверка ожидающих операций при отзыве |
| Доступ и доверие → «Обновить trust checkpoint» (`trust:checkpoint`) | `400 unsupported_action`; operator mTLS `/admin/v1/trust/challenge` + `/admin/v1/trust/checkpoint` работает отдельно | Кнопку checkpoint в Trust и Мониторинге (или показывать только оператору) | Безопасная доставка подписанного authority checkpoint в Node (offline authority или выделенный сервис), challenge/accept/audit для session-контура |
| Доступ и доверие → выдача/отзыв grants (`grant:issue`, `grant:revoke`) | `400 unsupported_action`; `GET /grants` и grant v3 проверка работают | Кнопки «Выдать grant» и «Отозвать» | Authority-подпись grant events (offline `avari-membership`/сервис), запись событий/аудита, перепроверка ожидающих операций при отзыве |
| Роли → редактирование матрицы (`role:assign`) | `400 unsupported_action`; `GET /roles` отдаёт встроенную read-only матрицу и серверы реестра | Кнопки «Редактировать»/«Сохранить», режим редактирования | Хранилище версионированной матрицы ролей/лимитов, optimistic concurrency, аудит, пересмотр доступа пользователей |
| Узлы → добавление узла (`node:write`) | `400 unsupported_action`; `GET /nodes` отдаёт узлы trust-реестра и профили текущего узла | Кнопку «Добавить узел» и форму | Enrollment/identity/probe/discovery lifecycle узла, привязка ролей Entry/Exit/Owner и адресов, аудит |
| Каскады → создание/переключение Exit (`cascade:write`) | `400 unsupported_action`; `GET /cascades` — пустая форма с grant-проверкой | Раздел «Каскады»/кнопки переключения | Доменный store каскадов/политик/Exit-пула в Node, API CRUD/switch и связка с RuntimePort `ApplyCascade`/`ObserveCascade` |
| Заявки → решение (`request:decide`) | `400 unsupported_action`; `GET /requests` — пустая форма | Кнопки approve/reject и экран заявок | Доменный store заявок, workflow approve/reject, применение роли/доступа, аудит |
| Биллинг → корректировка/лимиты (`billing:adjust`, `limit:write`) | `400 unsupported_action`; `GET /billing` — пустая сводка; `/limits` маршрутов нет | Разделы «Биллинг»/лимиты и действия пополнений | Доменные модули billing/limits, баланс/пополнения/лимиты, идемпотентные решения и аудит |

Реализовано в v5 и может показываться: `block`/`unblock` профиля,
read-срезы `/membership`, `/trust` (`checkpoint_version/authority`),
`/grants`, `/roles` (read-only), `/nodes`, `/monitoring/overview` через
Collector proxy (при заданном `Monitoring` в конфиге Node), Owner export на
origin владельца, CORS для доверенных origin.
