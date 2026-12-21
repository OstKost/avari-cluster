# M04 · profiles / operations / storage

- **Назначение:** Desired State профиля, версии/ротация/отзыв, приём стабильного OperationID, durable outbox, решения Owner, аудит, репликация и SQLite-миграции. Не вызывает Gate напрямую.
- **Контракты и инварианты:** `profiles.Command`/`Profile`, статусы `AcceptedLocally/Applying/Applied/Conflict/Rejected`; повтор того же OperationID/envelope идемпотентен, другое содержимое — конфликт; отозванный профиль не воскресает.
- **Данные и зависимости:** `operations.db` (v7), audit с хешами ID/actor; `storage` не принимает решений авторизации, `profiles` не импортирует storage/transport.
- **Security и ошибки:** отказ прав/повтор/NotOwner фиксируются в аудите; credentials не попадают в БД/снапшоты.
- **Исходники:** `backend/internal/node/{profiles,commands,storage,coordination,ownerresult,catalog}`.
- **Приёмка:** `go test -race ./internal/node/{profiles,commands,storage,coordination,ownerresult,catalog} ./cmd/avari-lab`; ADR-009/024, POC-007/008/009.
- **Открытые зависимости:** `expires_at` профиля и эксплуатационный предел изоляции; VM-проверки POC-007/008 на реальном runtime.
