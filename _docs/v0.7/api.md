# API и межсервисные интерфейсы

[Карта документации](../README.md) · [Исходный PRD v0.7](../avari-v2-prd-architecture-v0.7.md) · §6

## 6. API Specification v0.7

Внешний Client API: REST/HTTPS / OpenAPI. Внутренний межузловой API: gRPC/Protobuf + mTLS. Локальный Node ↔ Gate: существующий HTTP REST на loopback, отдельный ограниченный runtime-контракт (§16.4). Форматы параметров и body намеренно опущены. Существующие Node endpoints заимствованы из v0.6; Gate endpoints не проксируются наружу.

### 6.1 Node: REST API

Префикс `/api/v1`. Каждый Node предоставляет одинаковый API и принимает авторизованные команды для удаленных ресурсов. Доступ определяется полномочиями инициатора и Hybrid Policy. Исключение: выдача конфигурации с секретами только непосредственно с Owner.

| Метод | Endpoint | Назначение |
|---|---|---|
| GET | /discovery | Подписанный публичный реестр доступных адресов |
| GET | /node | Ограниченная информация о данном Node |
| GET | /cluster | Сводка и свежесть реплики |
| GET | /nodes | Авторизованный список Node |
| GET, PATCH | /nodes/{id} | Информация и запрос изменения желаемой конфигурации узла/протоколов; критические изменения — по критическому grant для Web Admin или Desktop Admin |
| GET, POST | /users | Список, создание в пределах grant; запись подтверждает Catalog Owner по ADR-009, права выдаёт отдельно Authority |
| GET, PATCH, DELETE | /users/{id} | Управление пользователем в пределах grant; отзыв полномочий отдельно |
| GET, POST | /profiles | Список, запрос создания |
| GET, PATCH, DELETE | /profiles/{id} | Управление профилем, блокировка через PATCH |
| GET | /profiles/{id}/config | Клиентская конфигурация; исполнение только на Owner при самостоятельной проверке полномочий |
| POST | /profiles/{id}/rotate | Ротация credentials на Owner |
| GET, POST | /cascades | Список; создание только по критическому scope |
| GET, PATCH, DELETE | /cascades/{id} | Каскад и failover/split-routing policy; изменения по критическому scope |
| GET | /operations/{id} | Статус исполнения/репликации операции |

Операции с удаленным ресурсом асинхронны, если исполнение еще не подтверждено; HTTP 202 означает принятие намерения, а не новую подтвержденную версию или успешное применение. Owner проверяет ожидаемую версию. Для повторов нужен стабильный ID, пригодный при переключении Node.

Выдача конфигурации (OQ-06): Client получает сведения о владельце через обычный API профиля, проверяет адрес Owner по доверенному registry и вызывает GET /profiles/{id}/config по HTTPS непосредственно на Owner. Если клиент пришел к другому Node, тот не выдает и не проксирует секреты; сообщает, что ресурс принадлежит другому Node. При недоступности Owner — явная временная недоступность. Не передавать существующие bearer credentials произвольному адресу. Секреты не реплицируются, не помещаются в общий кеш или журнал. Конкретный код ответа не-Owner и контракт аутентификации для прямого запроса уточняются.

Публичный доступ без авторизации — только минимальные discovery/node/readiness. Остальные endpoints требуют соответствующих прав; матрица ролей — §4.3. Критические команды разрешаются только независимо выданным правом, недоступным Web/TMA, и актуальной Hybrid Trust Policy. Изменение членства кластера и выдача/отзыв полномочий не входят в общий CRUD узлов; endpoint-контракты отдельного контура фиксируются после Security ADR.

### 6.2 Node ↔ Node: gRPC

| Service | RPC | Назначение |
|---|---|---|
| ClusterService | GetNodeInfo | Идентификация, возможности, версия |
| ClusterService | Join | Получение состояния при доверенном присоединении; не самостоятельное разрешение членства |
| ReplicationService | ExchangeState | Сравнение прогресса репликации |
| ReplicationService | SyncEvents | Обмен отсутствующими событиями |
| ReplicationService | GetSnapshot | Начальная синхронизация/восстановление |

Нет отдельного межузлового CRUD для профилей, пользователей, маршрутов и каскадов: авторизованные команды и подтвержденные Owner решения распространяются через ReplicationService. Runtime Controller исполняет только локальные подтвержденные изменения. Внутренний ProfileService.GetConfig исключен: пользовательская конфигурация выдается Client непосредственно с Owner по HTTPS.

### 6.3 Probe Agent ↔ Collector: gRPC

| Service | RPC | Назначение |
|---|---|---|
| ProbeService | WatchChecks | Получение заданий и настроек |
| ProbeService | ReportResults | Пакет результатов и heartbeat |

Probe Agent не имеет входящего бизнес-API. Проверки, необходимые локальному failover, не зависят от WatchChecks. После отказа Collector Agent использует сохраненные настройки и ограниченный буфер.

### 6.4 Collector: REST API

| Метод | Endpoint | Назначение |
|---|---|---|
| GET | /api/v1/monitoring/status | Состояние и свежесть результатов |
| GET | /api/v1/monitoring/connectivity | Матрица наблюдаемой доступности |
| GET | /api/v1/monitoring/history | История проверок |

Monitoring API доступен Client только в пределах его прав; возможность проксирования через Node уточняется. Недоступный Collector не должен блокировать REST Node.

### 6.5 System API

| Метод | Endpoint | Назначение |
|---|---|---|
| GET | /health/live | Liveness |
| GET | /health/ready | Readiness API/Runtime (раздельные критерии) |
| GET | /metrics | Защищенный Prometheus endpoint |

Версию приложения и capabilities возвращает информация о Node. Нет отдельных start/stop/restart/enable/disable/status/test CRUD, если эти операции покрываются Desired State и мониторингом.

## Разделы, на которые ссылается этот документ

- [Модули и границы runtime](module-architecture.md) — §16
- [Репозитории и дерево кода](repository-layout.md) — §17
- [VPN Data Plane](data-plane.md) — §3
- [Клиенты и полномочия](clients.md) — §4
- [Данные и репликация](replication.md) — §5
- [Мониторинг](monitoring.md) — §7
- [Модель безопасности](security.md) — §8
- [Этапы реализации и миграция](roadmap.md) — §19
