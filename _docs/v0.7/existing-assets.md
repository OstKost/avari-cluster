# Аудит и переиспользование Gate и Keys

[Карта документации](../README.md) · [Исходный PRD v0.7](../avari-v2-prd-architecture-v0.7.md) · §15

## 15. Existing Assets — аудит репозиториев и стратегия переиспользования

**Срез аудита:** 2026-12-19. Статический анализ исходного кода, OpenAPI, тестов и документации. Сборку, тесты, развертывание и PoC в данном аудите не запускали; содержимое отчетов не является результатом новых испытаний.

- [avari-server-gate — main, commit 808723f](https://github.com/OstKost/avari-server-gate/tree/808723f58cc93c9ed345919edd47a3ec126bf35a) — доступен публично, изучен непосредственно.
- [avari-keys — develop, commit bf9c7b5](https://github.com/OstKost/avari-keys/tree/bf9c7b5d4f8da3af5c168004eeb1796b097735cc) — результаты предыдущего аудита исходников и документации.

### 15.1 Решение по существующим проектам

| Репозиторий | Роль в новой версии | Стратегия |
|---|---|---|
| `avari-server-gate` | Privileged VPN Runtime на каждой Entry/Exit | Сохранить; развивать локальные протокольные операции и их гарантии |
| `avari-keys` | Legacy v1 (Master/Slave), источник готовых компонентов | Не переделывать архитектуру целиком. Извлекать проверенные компоненты, тесты, UI и эксплуатационный опыт |
| `avari-cluster` (новый, предлагаемое имя) | Control Plane, клиенты, Probe и Collector | Новый монорепозиторий, modular monolith + отдельно запускаемые процессы |

Gate уже отдельный Go-модуль с API-first подходом, systemd, BubbleTea TUI и интерфейсами контроллеров. Существующий OpenAPI — реальный интеграционный контракт. Не копируем Gate в новый репозиторий и не создаем второй универсальный VPN-оркестратор.

### 15.2 Что реально поддерживает Gate

| Протокол | Есть в коде | Ограничения для v2 |
|---|---|---|
| Mieru | Установка mita; чтение native PB/JSON, revision, управление пользователями, reset/delete, экспорт с проверкой пароля, управление сервисом | Доработать повторяемое создание по стабильному ID, безопасное локальное хранение экспортируемых credentials, достоверность apply/rollback |
| VLESS + REALITY | List/create/get/delete именованных клиентов; существующий UUID возвращается при повторном create; validation Xray, сохранение прочих полей конфигурации, rollback файла | Проверить соответствие runtime после сбоя; обработать revoke активных сессий; старые безымянные клиенты не управляются таким API |
| AmneziaWG | Install из встроенного скрипта с SHA256, status, list/create/get, экспорт .conf/vpn://, start/stop/restart | Нет DELETE клиента в контроллере и HTTP API; list опирается на файлы/скрипт, а не только на фактические peers; нет API каскада и подтверждения revoke |
| Hysteria2 | Install, чтение/изменение конфигурации, control, экспорт при общем password auth; сохраняет HTTP auth hook | Per-client auth делегирован старому Slave через фиксированный loopback URL; в Gate нет полноценного локального lifecycle индивидуальных пользователей; HTTP-auth экспорт не реализован там |
| Double Hop | В проверенных route/controller и OpenAPI нет отдельного контракта управления каскадами | AWG — известная рабочая схема вне текущего Gate API; Hy2/Mieru — PoC. Не считать поддержку Direct подтверждением каскада |

В Gate есть **37 операций** в OpenAPI и зарегистрированных маршрутах, включая установку, обслуживание, конфигурацию, локальных пользователей, экспорт, VLESS migration assessment. Это локальный API для эксплуатации, не внешний API кластера. Не нужно транслировать каждую операцию Gate на REST Node.

Проверенный capability endpoint `GET /v1/capabilities` возвращает `hysteria_http_auth: 1`, `vless_clients: 1`, `vless_empty_clients: 1`. Это контрактные версии, не фактическая доступность VPN и не возможности Double Hop. Клиент проверяет отдельно установленность, способности версии и actual state.

### 15.3 Технические находки Gate, которые нельзя игнорировать

| Приоритет | Наблюдение по исходникам | Требование к новой версии |
|---|---|---|
| P0 | AWG AddClient проверяет имя, GetClient — только непустое; получение конфигурации формирует файловые пути; логика добавления может проигнорировать ошибку fallback | Единая строгая валидация ID, проверка принадлежности локальному профилю и безопасный доступ к файлам; только подтвержденная операция; реализовать независимый revoke |
| P0 | Mieru `AdminService.applyLocked` местами игнорирует ошибки GetMitaStatus, Reload, Stop и RestoreBackup, хотя общий ApplyConfig и старый smoke описывают более строгие гарантии | Один согласованный write path, проверка runtime, явный degraded state, recovery и fault injection; не выдавать Applied по одному сохранению файла |
| P0 | Hy2 `ExportClient` для общего пароля формирует профиль с отключенной TLS verification; HTTP auth фиксирован на legacy Slave; SaveConfig сохраняет YAML, но сам не гарантирует применение в работающий runtime | Индивидуальные credentials, проверяемая TLS-идентичность, независимый локальный auth, транзакционное применение/проверка; запрет общего пароля для v2 managed mode |
| P0 | VLESS applyClients валидирует Xray, заменяет файл и восстанавливает его при неудачном restart, но повторный restart после rollback не проверяется; отсутствие подтвержденной остановки/готовности нельзя трактовать как успех | Проверять реальное состояние сервиса при каждом изменении, в том числе revoke; адаптер должен возвращать ошибку или неопределенность |
| P0 | ExportMultiProtocolBundle объединяет результаты разных контроллеров по имени; Hy2 может включать общий пароль, а не индивидуальный профиль | Не использовать bundle как механизм пользовательской авторизации. Экспорт только конкретного ProfileID после проверки Owner; пакетный экспорт возможен отдельно только после независимой проверки каждого профиля |
| P1 | Gate запускается как root; один bearer дает доступ ко всем локальным маршрутам; присутствуют команды установки и self-update; часть артефактов загружается из latest | Отдельный системный пользователь Node, scoped runtime-доступ и изоляция от install/update; версионированный supply chain, контролируемый rollout, секреты с минимально необходимыми правами |
| P1 | HTTP server имеет 15s write timeout, установщик может работать заметно дольше; текущий CI предупреждает о govulncheck, не блокируя релиз | Развести provisioning и обычные запросы; длительные jobs через ops/CLI; проверить таймауты и контракты; блокирующие security checks согласно принятой политике |

Это результаты чтения кода и требования к укреплению, а не эксплуатационный тест или полный security audit.

**Проверки, уже существующие в Gate:**

- `SMOKE.md` — исторический отчет 2026-11-12 по предшественнику Mieru Admin, Ubuntu/Debian, direct-трафику, PTY и systemd. Не подтверждает полный текущий multi-protocol Gate.
- `internal/service/client_compatibility_test.go` — сохранение Hysteria auth hook; VLESS client isolation и rollback. В том числе opt-in тест реального Xray с двумя клиентами и индивидуальным отзывом; требует TEST_REAL_XRAY, не считается выполненным обычным запуском CI без этого бинарника.
- `internal/transport/http/openapi_contract_test.go` — соответствие маршрутов спецификации, схем и ошибок. Использовать эту практику для всех новых API.
- Код VLESS migration journal/switch и тесты есть, но публичный `POST /v1/vless/migrations/commit` безусловно возвращает 503. Prepare — assessment, а не действующий перенос. Не включать скрытое автоматическое преобразование legacy Xray.

### 15.4 Что забираем из Avari Keys

| Актив | Стратегия | Модуль назначения |
|---|---|---|
| `internal/vless/gate.go`, `internal/mieru/managed.go` | Адаптацию HTTP, проверки возможностей, семантику уверенного reconcile и обработку неоднозначных ответов; переписать границы под RuntimePort | Node runtime/gateclient, Gate contract tests |
| `internal/runner/runner.go` | Интерфейсы и моки AWG lifecycle, знания эксплуатации; shell mutations перенести в Gate, не дублировать | Gate awg, Node runtime adapter |
| `internal/hysteria/store.go` | Изучить пользовательский auth и экспорт; не переносить in-memory/JSON реализацию без исправления потери ошибок записи | Gate hysteria + local credential store |
| `internal/egress/manager.go`, cascade/routing scripts | Транзакционный подход pre/post checks, journal/rollback; использовать как материал для PoC, а не переносить прежний код без проверки | Gate cascade actuation; Node cascade policy |
| `internal/monitor/healthchecker.go` и `internal/netprobe/probe.go` | Health probes, retries, cooldown, timestamp/source, тесты; решение Master о failover убрать; не выводить факт блокировки или UDP-доступность из одного TCP/ICMP теста | Node cascade; Probe; Collector |
| `internal/storage/sqlite.go`, миграции | WAL/migration patterns, полезные тестовые фикстуры; не переносить централизованную схему и auth secrets | Node storage |
| `internal/auth/*` | Только сценарии, проверки и hardening; общий JWT HS256 секрет и Bot Token на всех Node запрещены; строгая проверка Telegram initData и freshness | Node trust + Client session |
| `apps/frontend/src/*` | React UI, карточки и экспорт профиля, Web/TMA, dashboard, Playwright tests; переписать API client, state machine и auth | UI packages, Web, TMA |
| `deploy/cluster-ctl`, CI/CD, runbooks | Использовать опыт установки, doctor, release, fail-closed revoke и защиту management plane | deploy, test, docs |

Источники Keys: каталоги `apps/backend/internal/{vless,mieru,hysteria,runner,egress,monitor,netprobe,storage,auth}`, `apps/frontend/src`, документы `_docs/operations/server-gate-client-contract.md`, `_docs/architecture/CASCADE_SPLIT_AND_ROUTING_MODES.md`, `_docs/tasks/TASK-101-mieru-user-sync.md`, `_docs/tasks/TASK-120-fail-closed-key-revoke-and-health-gate.md`. Исторические результаты Mieru integration относятся к Direct; старый routing не доказывает per-user split на всех протоколах.

Не переносить: Master/Slave API, центральную БД и идентификаторы int как global ID, общий JWT secret, синхронное создание профиля с ожиданием секрета от чужого Node, master-driven failover, выдачу чужих конфигураций, небезопасные дефолты. В частности, старый revoke при недоступном Slave — важный регрессионный сценарий: Pending не равно Revoked.

### 15.5 Gate evidence — первичные источники

- [OpenAPI](https://github.com/OstKost/avari-server-gate/blob/808723f58cc93c9ed345919edd47a3ec126bf35a/api/openapi.yaml), [router и auth middleware](https://github.com/OstKost/avari-server-gate/blob/808723f58cc93c9ed345919edd47a3ec126bf35a/internal/transport/http/server.go#L113-L263), [capabilities/migration handlers](https://github.com/OstKost/avari-server-gate/blob/808723f58cc93c9ed345919edd47a3ec126bf35a/internal/transport/http/handlers.go).
- [AWG controller](https://github.com/OstKost/avari-server-gate/blob/808723f58cc93c9ed345919edd47a3ec126bf35a/internal/service/amneziawg.go), [Hy2 controller](https://github.com/OstKost/avari-server-gate/blob/808723f58cc93c9ed345919edd47a3ec126bf35a/internal/service/hysteria.go), [VLESS clients](https://github.com/OstKost/avari-server-gate/blob/808723f58cc93c9ed345919edd47a3ec126bf35a/internal/service/vless_clients.go), [Mieru user lifecycle](https://github.com/OstKost/avari-server-gate/blob/808723f58cc93c9ed345919edd47a3ec126bf35a/internal/service/admin.go#L438-L572), [bundle export](https://github.com/OstKost/avari-server-gate/blob/808723f58cc93c9ed345919edd47a3ec126bf35a/internal/service/admin.go#L635-L729).
- [SMOKE](https://github.com/OstKost/avari-server-gate/blob/808723f58cc93c9ed345919edd47a3ec126bf35a/SMOKE.md), [compatibility tests](https://github.com/OstKost/avari-server-gate/blob/808723f58cc93c9ed345919edd47a3ec126bf35a/internal/service/client_compatibility_test.go), [contract tests](https://github.com/OstKost/avari-server-gate/blob/808723f58cc93c9ed345919edd47a3ec126bf35a/internal/transport/http/openapi_contract_test.go), [CI](https://github.com/OstKost/avari-server-gate/blob/808723f58cc93c9ed345919edd47a3ec126bf35a/.github/workflows/ci.yml).
