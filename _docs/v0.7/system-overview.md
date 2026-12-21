# Топология, компоненты и стек

[Карта документации](../README.md) · [Исходный PRD v0.7](../avari-v2-prd-architecture-v0.7.md) · §2, §9

## 2. Архитектура

### 2.1 Компоненты

| Компонент | Ответственность |
|---|---|
| Node (Control Plane) | REST API, репликация, управление профилями/каскадами, локальный reconciler и решение о failover; вызывает Gate |
| Server Gate (Data Plane Runtime) | Локальный daemon из существующего репозитория; единственный привилегированный исполнитель операций VPN и маршрутизации, управление нативными сервисами |
| Client | Web/Desktop/TMA; обнаружение Node, выбор, аутентификация, интерфейс управления |
| Probe Agent | Локальные и удаленные проверки; отчетность |
| External Probe + Collector | Независимые сетевые проверки, сбор, агрегация, история, API мониторинга |

Entry / Exit — роли Data Plane, а не иерархия управления. Все Node могут принимать авторизованные управляющие запросы; каждый исполняет только принадлежащие ему ресурсы. Один бинарник Node поддерживает оба режима. Совмещение ролей в одном экземпляре не требуется для MVP. На каждой VPN VPS также работает независимый Gate; Node не редактирует VPN-конфиги и не выполняет root shell-команды. Подробные границы — §16.

Collector не является источником истины для профилей, узлов, каскадов и авторизации; его потеря не блокирует VPN и управление.

### 2.2 Топология для 7 VPS (предлагаемая)

| VPS | Роль |
|---|---|
| 01 | Entry A + Gate + Probe Agent |
| 02 | Entry B + Gate + Probe Agent |
| 03–06 | Четыре Exit в разных сетях/странах + Gate + Probe Agent |
| 07 | External Probe + Collector |

Web UI может обслуживаться несколькими/всеми Node; административный frontend должен иметь доверенный источник. Web Admin (основной полный админ-контур), Desktop Admin (удобная оболочка Web Admin с теми же правами и входом) и TMA User используют общий API; права определяются выданным grant/ролью на сервере. Выдача секретов — исключение из модели «любой API Node»: Client обращается непосредственно к Owner. Дополнительный VPS для TMA не обязателен. Второй Entry — независимая точка входа; автоматическая миграция профилей и переключение уже установленного VPN-клиента между Entry не входят в scope. Для резервного Entry может понадобиться отдельный профиль.

```mermaid
flowchart TB
    C["Client: Web / Desktop / TMA"] -->|"HTTPS REST: любой доступный Node"| CP
    subgraph CP["Равноправные Node — Control Plane"]
        E1["Entry A"]
        E2["Entry B"]
        X["Exit A–D"]
        E1 <-->|"Sync"| E2
        E1 <-->|"Sync"| X
        E2 <-->|"Sync"| X
    end
    U["VPN-клиент"] --> E1
    U --> E2
    U -->|"Direct"| X
    E1 -->|"Double Hop"| X
    E2 -->|"Double Hop"| X
    X --> WAN["Internet"]
    E1 -->|"Policy: Direct"| WAN
    E2 -->|"Policy: Direct"| WAN
    CP -.->|"Probe reports"| P["External Probe + Collector"]
    P -.->|"External checks"| CP
    C -.->|"Monitoring API"| P
```

Примечание: диаграмма агрегирует четыре Exit; фактическая управляющая сеть между шестью Node — 15 пар Full Mesh при такой топологии.

### 2.3 Плоскости сети

| Plane | Трафик | Ограничение |
|---|---|---|
| Public | HTTPS Client API, опубликованные VPN-входы | Только необходимые порты и ограниченные публичные данные |
| Data | Клиентский VPN и межузловые каскады | Отдельные интерфейсы/маршруты; запрет доступа к управлению |
| Management | gRPC, репликация, необходимые служебные операции | Отдельная защищенная сеть WireGuard; индивидуальная mTLS-идентификация и ACL |
| Monitoring | Probe → Collector, внешние проверки | Отдельные права и ограниченный прием телеметрии |

Management Network не использует клиентские каскады. WireGuard предлагается для управляющего транспорта; защищенность и достижимость такой сети зависят от окружения и должны быть проверены. Отсутствие прямого IP-доступа не заменяет проверку полномочий.

## 9. Предлагаемый стек

| Компонент | Технология |
|---|---|
| Node / Probe / Collector / Gate | Go; Gate сохраняет отдельный репозиторий и процесс |
| Node Storage | SQLite WAL |
| Replication | Owner-based Event Log + Anti-Entropy |
| Internal API | gRPC / Protobuf + mTLS |
| Management Network | WireGuard Full Mesh |
| External API | REST / HTTPS / OpenAPI |
| Routing | Linux, Gate протокольные адаптеры; Node выбирает policy и active Exit |
| Collector | SQLite для истории MVP, Prometheus для инфраструктурных метрик |
| Frontend | React + TypeScript, shared SDK |
| Desktop | Удобная Tauri v2-оболочка Web Admin на общем React/TS UI с теми же правами и входом ([ADR-037](../development/client-connection-adr.md)); отдельный клиентский ключ не обязателен для первого релиза |
| TMA | React + TypeScript; отдельный ограниченный контур авторизации |
| Deploy | Ansible / systemd или контейнеры с необходимым минимумом привилегий |

## Разделы, на которые ссылается этот документ

- [Модули и границы runtime](module-architecture.md) — §16
