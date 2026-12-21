# Модули и границы runtime

[Карта документации](../README.md) · [Исходный PRD v0.7](../avari-v2-prd-architecture-v0.7.md) · §16

## 16. Целевая модульная архитектура Avari v2

**Рекомендация:** модульный монолит Control Plane на Go, отдельный привилегированный Gate, независимый Monitoring Plane, общий клиентский SDK. Модуль — граница ответственности, тестов и работы агента; он не обязан быть микросервисом.

### 16.1 Runtime boundary и процессы

```mermaid
flowchart LR
    W["Web Admin"] --> SDK["Client SDK"]
    D["Desktop Admin"] --> SDK
    T["Telegram Mini App"] --> SDK
    SDK -->|"HTTPS REST"| N1["Node A · Go"]
    SDK -->|"HTTPS REST / Owner export"| N2["Node B · Go"]
    N1 <-->|"mTLS gRPC · replication"| N2
    N1 -->|"local runtime API"| G1["Server Gate A"]
    N2 -->|"local runtime API"| G2["Server Gate B"]
    G1 --> R1["VPN services / OS"]
    G2 --> R2["VPN services / OS"]
    P1["Node Probe"] -->|"observations"| C["External Probe + Collector"]
    P2["External Probe"] --> C
    SDK -.->|"monitoring read"| C
```

| Процесс (логические deployables) | Привилегии | Состояние / роль |
|---|---|---|
| avari-node | Отдельный непривилегированный service account | SQLite: команды, Owner decisions, проекции, trust metadata, локальные jobs; локальные Node keys отдельно. Entry/Exit — role config |
| avari-server-gate | Минимально возможные права для выбранных операций; сейчас root | Управляет протокольными файлами, runtime credentials, локальной политикой исполнения и OS. Не знает пользователей кластера, кроме стабильных runtime ProfileID |
| VPN services | Нативные системные сервисы | Собственный datapath; пользовательские соединения не проходят через Node REST или Collector |
| avari-probe | Непривилегированный, отдельная identity | Проверки, ограниченная очередь результатов. Не имеет Node/Gate mutation credentials |
| avari-collector | Непривилегированный | Telemetry storage отдельно; не является Master; включает external checker либо запускает его рядом |
| avari-support (v0.8, предложено) | Непривилегированный отдельный процесс | Telegram/Web поддержка, LLM adapter, внутренний MCP, Support API/хранилище; нет доступа к VPN Runtime, Node SQLite и секретам; отказ не влияет на VPN |
| Web / Desktop / TMA | Клиентские приложения | Один REST contract, отдельные grants; Web Admin — основной полный админ-контур, Desktop — удобная Tauri v2-оболочка того же UI, TMA — пользовательский клиент; права проверяются на сервере |

Первый релиз не требует отдельных сервисов на каждую функциональность. В 7 VPS развертываются 6 одинаковых пар Node + Gate, локальные Probe и 1 External Probe/Collector. Web размещается на выбранных Node/доверенных зеркалах; TMA — по согласованному bootstrap URL. Desktop — локально у администратора. Биллинг, тарифы, Self Service и AI-поддержка не входят в состав первого публичного релиза E01–E08; они описаны в [PRD v0.8](../v0.8/prd.md) и планируются отдельными Epic. Дополнительный VPS и VPN data client в MVP v0.7 не входят.

### 16.2 Правило единственного писателя

- **Node** — источник Desired State профиля/каскада и владелец решений управления. Он принимает подписанные команды, проверяет их и реплицирует только разрешенные метаданные.
- **Gate** — единственный привилегированный модификатор локального VPN Runtime и его файлов. Хранит/управляет локальным материалом credentials и сообщает наблюдаемое состояние; сам не принимает решений о членстве или маршрутах кластера.
- **Reconciler (Node)** — переводит утвержденное Desired State в ограниченные runtime operations. Gate не читает SQLite Node, Node не редактирует файлы VPN, не исполняет shell и не вызывает systemctl напрямую.
- **Cascade Controller (Node)** — принимает автономное решение о допустимом Exit и versioned policy, а Gate безопасно применяет решение. Не допускается аналогичное параллельное решение в Probe/Collector или старом Master.
- **Gate TUI** — оставить для установки, диагностики и standalone режима. В cluster-managed режиме изменяющие профиль/маршрутизацию операции через TUI/CLI и legacy writer блокируются либо требуют явного break-glass режима, который приостанавливает reconcile до контролируемого восстановления. Gate должен проверять режим сам, не только UI.
- **Секреты**: предлагаемый target — экспортируемые VPN credentials сохраняются в защищенном локальном vault Gate, либо только на Client, если генерация клиентская; существующий Mieru hash не позволяет восстановить пароль. Для миграции нужно либо получить законно сохраненный local secret, либо выдать новый профиль. Node вправе получить только собственный разрешенный секрет transient для непосредственного ответа клиенту; не пишет его в event log/SQLite metadata, telemetry или общие snapshots.
- **Служебные cascade credentials** не являются пользовательскими профилями; отдельно выдаются и привязаны к разрешенной Entry→Exit паре. Для MVP предлагается локальное provisioning через доверенный admin workflow; не вводить универсальный межузловой экспорт. Автоматическая выдача machine credentials — отдельный ADR, если потребуется.

### 16.3 Архитектурные модули нового Control Plane

Пакетные пути ниже — предлагаемая структура; названия можно утвердить до создания репозитория.

| ID | Модуль / путь внутри backend/internal | Ответственность и данные | Узкая граница |
|---|---|---|---|
| M01 | trust | Node/Admin identity, grants, подписи, scope, enrollment/revocation, Hybrid Policy; ключевой контур | VerifyCommand, Authorize, VerifyPeer; не исполняет доменные операции |
| M02 | membership | Подписанный registry, discovery, зарегистрированные identity/endpoint/roles, capabilities | ReadRegistry, ApplyMembershipDecision; не выдает права самостоятельно |
| M03 | accounts | User metadata и права на собственные профили; authority глобального ресурса в ADR | AuthorizeOwnership, ReadUser, DecideUserCommand |
| M04 | profiles | Aggregate Profile, владелец, Desired State, версии, tombstone; create/update/revoke/rotate | DecideCommand, GetProfile, ListProfiles; не вызывает Gate |
| M05 | operations | Прием стабильного OperationID, дедупликация, статус приема/исполнения, pending | Submit, GetOperation, RecordDecision; не формирует чужой Owner result |
| M06 | replication | Подписанный append-only log, causal/source progress, обмен пакетами, snapshots, проверка целостности и применение проекций | Append, Sync, Snapshot; domain-specific проверка в соответствующем модуле |
| M07 | runtime | Локальный reconciliation worker, persisted jobs, адаптер Gate, normalize capabilities/errors, actual state, прямой export Owner | RuntimePort: EnsureProfile, RevokeProfile, ObserveProfile, ExportProfile; Reconcile/Observe, отдельный read-only query |
| M08 | cascade | Cascade policy, split routing association, active/standby state machine, local datapath health и switch decision | EvaluateHealth, PlanSwitch, ReconcilePolicy; mutation делегируется runtime/Gate |
| M09 | storage | SQLite migrations, транзакции, outbox, сохранность log/jobs/projections; технический адаптер | Реализует интерфейсы хранилищ модулей; не содержит бизнес-решений |
| M10 | transport | REST/OpenAPI, gRPC/Protobuf, middleware и mapping DTO, health/metrics | Вызов application фасадов; без прямого обращения к SQL/Gate |
| M11 | app | Composition root, config, lifecycle, dependency wiring, logging | Только сборка зависимостей/оркестрация; не место для правил |

Рекомендуем организовать **вертикальные feature-модули**: `profiles/domain.go`, `service.go`, `ports.go`, `service_test.go`; подкаталоги domain/application/adapters — только когда объём оправдывает. Не создавать десятки каталогов с одним файлом.

**Dependency rules:** transport → application use cases → domain/ports ← adapters. App wiring — единственное место, которому разрешено знать все реализации. Trust, membership и accounts предоставляют узкие интерфейсы; профили не импортируют storage, transport или конкретный Gate client. Репликация не принимает решений за профили. Runtime не зависит от HTTP handler; каскадная state machine тестируется без реального VPN. Межмодульные транзакции управляются application layer через unit-of-work; не вызывать один модуль внутри чужой SQL-транзакции по сетевому/API пути.

```mermaid
flowchart TB
    H["REST / gRPC adapters"] --> O["Operations / application use cases"]
    O --> A["Trust + Membership"]
    O --> U["Accounts"]
    O --> P["Profiles"]
    O --> K["Cascade policy"]
    O --> L["Event Log / Replication"]
    P --> J["Persisted jobs / Desired State"]
    K --> J
    J --> R["Runtime Reconciler"]
    R --> G["Gate adapter"]
    G --> S["Server Gate API"]
    L --> DB["SQLite adapter"]
    J --> DB
    R --> DB
```

Диаграмма показывает зависимости/потоки концептуально; внутри Go зависимость направляется к интерфейсу потребителя. Runtime worker не должен запускать доменную команду рекурсивно. Event/operation/job записи атомарны там, где необходима согласованность; внешняя мутация Gate всегда за пределами SQL-транзакции.

### 16.4 Контракт Node ↔ Gate: текущий и целевой

**Текущий интеграционный минимум:** использовать опубликованный `/v1` API только локально; `GET /v1/status`, `GET /v1/capabilities`, существующие protocol-specific CRUD/export; отдельный типизированный adapter на Go с pinned OpenAPI и тестами. Generated client внутри Gate — Go internal package и не является внешней библиотекой; генерировать клиента в новом репозитории из закрепленной версии спецификации. Не импортировать domain Gate и не полагаться на непубличные структуры.

**Предлагаемые семантические контракты** (не существующие HTTP routes; окончательные endpoints и схемы — после POC-011). Сохранять совместимость v1, добавляя только недостающий runtime API либо вводя версионированный contract.

| Операция порта | Назначение | Инвариант |
|---|---|---|
| Capabilities / Observe | Проверить функции версии, установленность, фактическое состояние | Capability ≠ health; ответ не содержит секреты |
| EnsureProfile | Создать или привести профиль к desired generation | Стабильный ProfileID и mutation ID; повторы не создают новую credential |
| RevokeProfile | Деактивировать профиль/удалить peer, обеспечить прекращение авторизации | Не подтверждать эффект до достоверной проверки; статус существующих сессий по возможностям протокола |
| ExportProfile | Получить только указанный локальный профиль | Только Owner Node после отдельной проверки клиента; no-store и отсутствие секретов в логах |
| RotateProfile | Сменить credential ровно один раз для данной операции | Идемпотентность, проверка состояния после неизвестного результата |
| ObserveCascade / ApplyCascade | Наблюдать/применить допустимый активный Exit и локальную политику | Version fencing, атомарность/проверяемый rollback; Fail Closed при неопределенности |

Семантические операции не нужно превращать в 1:1 новые endpoints: existing routes допустимы, если гарантируют контракт. Не добавлять API для произвольных команд shell, чтения файлов или смены глобального default route.

**Критический сценарий reconcile:** принятая команда → подтвержденная Owner версия → durable job → local Gate mutation с безопасным ID → observe → подписанный Actual State. Сбой между успешным Gate и записью результата Node переводит job в reconciliation, не создает вторую credential. Если Gate не знает исход операции, Node не имеет права считать профиль примененным/отозванным. Revoke проверяется независимо от наличия записи в metadata. Persisted mutation ledger или эквивалентный устойчивый механизм требуется Gate; точный дизайн в Runtime ADR.

**Разделение доступа:** для MVP literal loopback + отдельный локальный секрет в системном credential provisioning (не открывать порт наружу). У Node не должно быть всего root bearer доступа, включая произвольную установку/обновление; target — scoped token или Unix socket с ограниченным runtime endpoint set и peer permission. Gate в managed mode ограничивает локальные TUI/admin writes. Прямая связь Desktop→Gate по SSH применяется только для out-of-band обслуживания, не обычного UI. Доступ Node→Gate повышает локальный blast radius, но не дает полномочий других Node.

### 16.5 Gate: внутренняя декомпозиция без переписывания с нуля

Текущая структура `internal/domain`, `internal/service`, `internal/transport/http`, `internal/tui` уже полезна. По мере доработок выделяем независимые вертикальные контроллеры:

```text
avari-server-gate/
  api/openapi.yaml                 # источник истины Gate API
  cmd/avari-server-gate/           # composition, CLI
  internal/
    runtime/                       # managed lifecycle, operation ledger, fencing
    protocol/
      mieru/                       # user lifecycle, native config, export
      amneziawg/                   # peers, config, runtime observation
      hysteria/                    # user lifecycle + локальный auth
      vless/                       # named clients, Xray validation
    cascade/                       # локальное применение; не выбор Exit
    credential/                    # локальные секреты и безопасный экспорт
    system/                        # fs, process, systemd adapters
    provisioning/                  # setup/install/update (отдельный scope)
    transport/http/
    tui/
    gateclient/                    # существующая генерация для внутренних клиентов
  packaging/
  test/
  AGENTS.md
```

Это целевое расположение, а не фактические каталоги текущего commit. Не проводить большой rename до контрактных тестов: сначала стабилизировать behavior, затем извлекать по одному протоколу. Не выносить общий универсальный domain для AWG/Hy2/Mieru/VLESS: разные форматы и семантика. Общими только lifecycle contract, error classes, infrastructure interfaces и тестовые сценарии. Остальные части существующего кода сохранять в текущем месте, пока миграция не завершена.

### 16.6 Monitoring и Client — самостоятельные модули

| ID | Модуль | Граница |
|---|---|---|
| M12 | probe/checks | Пассивные runtime observations и активные сетевые/protocol probes через ограниченные тестовые credentials, scheduler, bounded report buffer |
| M13 | collector | Принимает идентифицированные observations, хранит TTL/history, получает независимые измерения, строит connectivity matrix, read-only API |
| M14 | client SDK | Сгенерированный REST client, directory/selection, подписанная авторизация через платформенный port, state machine, polling operations, Owner URL validation |
| M15 | shared UI + features | Profile list/detail/QR/import, connection status, operation progress, admin dashboard, общие компоненты; не знают raw transport и Gate |
| M16 | Web | JS bootstrap, ограниченный Admin scope, connection lost/switch confirmation; доверенный origin |
| M17 | Desktop | Удобная Tauri v2-оболочка Web Admin (общий React/TS UI, те же права и вход — логин/пароль, passkey дополнительно) по [ADR-037](../development/client-connection-adr.md); FR-12; отдельный клиентский ключ/keychain не обязателен для первого релиза |
| M18 | Telegram Mini App | Telegram identity exchange, только User scope, собственные профили, switch confirmation; не включает Admin screens/keys |

Для SDK: transport и connection state общие TypeScript; desktop private key остается в Rust/OS secure storage, не в webview. Web/TMA получают только свой разрешенный механизм авторизации. Один SDK не означает один credential или один набор полномочий. Общий UI не содержит platform-specific авторизацию.

Local datapath check (M08) должен продолжать работу при остановке M12/M13. Можно переиспользовать pure probe library, но не делать HTTP/gRPC запрос к Collector для каждой failover decision. Отдельная загруженная версия monitoring rules не может менять cluster routing. Проверка транспорта и реального прикладного трафика — разные виды наблюдений.

### 16.7 Модули расширения v0.8

Номера M19–M23 продолжают реестр M01–M18 и не меняют существующие модули. Продуктовые правила утверждены; детализация зафиксирована в [ADR-031–035](../v0.8/prd.md).

| ID | Модуль / путь | Ответственность и данные | Узкая граница |
|---|---|---|---|
| M19 | usage | Агрегированный учёт трафика, активных профилей и использованных серверов по расчётным периодам; проверка полноты измерений | Record/Observe/Summarize; не рассчитывает деньги, не хранит историю посещений, DNS и содержимое; не отдаёт персональную статистику в AI |
| M20 | billing | Справочник расходов, бюджет с резервом, распределение, финансовый журнал, баланс, прогноз и рекомендация | Calculate/ClosePeriod/Ledger; не меняет профили и VPN, не зависит от LLM; журнал неизменяем и идемпотентен |
| M21 | selfservice | Персональные лимиты аккаунта, атомарное резервирование мест, заявки администратору, правила автосоздания | Reserve/DecideRequest; создание профиля делегирует M04/M05, не вызывает Gate напрямую и не хранит ключи |
| M22 | support | Утверждённая база знаний, публичные инциденты, обращения, статусы и эскалация администратору | Search/Tickets; не имеет административных прав и доступа к секретам; работает при отказе LLM |
| M23 | assistant / `avari-support` | Единое ядро диалогов Telegram/Web, LLMProvider, внутренний MCP, проверка контекста и подтверждений | Tools только read/prepare; не исполняет изменения состояния, не получает ключи и конфигурации, не входит в контур VPN |

**Dependency rules v0.8:**

- M19 и M20 — самостоятельные бизнес-модули; их работа не зависит от M23, LLM, Telegram и Support API.
- M21 использует существующие M04 Profiles и M05 Operations; глобальный авторитет финансового журнала и лимита аккаунта зафиксирован в [ADR-035](../development/account-authority-adr.md) и расширении ADR-009.
- `avari-support` (M22–M23) обращается к доменам только через ограниченный Support API и внутренний MCP; MCP не доступен из публичной сети.
- Изменения состояния (создание профиля, отправка заявки, обращение) выполняются серверными правилами после подтверждения пользователя или администратора вне LLM.
- Новые контракты должны быть аддитивными к существующим REST/Protobuf v1; существующий Data Plane и runtime не зависят от модулей v0.8.
