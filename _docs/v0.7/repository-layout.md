# Репозитории и дерево кода

[Карта документации](../README.md) · [Исходный PRD v0.7](../avari-v2-prd-architecture-v0.7.md) · §17

## 17. Репозитории и структура кода

### 17.1 Предлагаемый новый monorepo

```text
avari-cluster/
  AGENTS.md                         # общие правила + карта модулей
  README.md
  docs/
    prd.md                          # продуктовые требования
    architecture.md                 # HLD, invariants, dependency rules
    adr/                            # решения 001.., в т.ч. open questions
    modules/                        # module cards с портами, owner и тестами
    runbooks/                       # bootstrap, backup, recovery, upgrade
    tasks/                          # маленькие agent task specs
    poc/                            # PoC plans и фактические результаты
  api/
    node/v1/openapi.yaml             # источник истины client contract
    cluster/v1/*.proto              # peer replication contract
    monitoring/v1/*.proto           # probe/collector contract
    monitoring/v1/openapi.yaml
    vendor/gate/v1/openapi.yaml     # закрепленная версия из Gate + SHA
  backend/
    go.mod                          # один Go module на старте
    cmd/
      node/
      probe/
      collector/
      adminctl/                     # bootstrap/diagnostic CLI, без Master
    internal/
      node/
        app/
        trust/
        membership/
        accounts/
        profiles/
        operations/
        replication/
        runtime/
          gateclient/               # generated types + adapter
        cascade/
        storage/
        transport/
      probe/
      collector/
      platform/                     # только технические общие helpers
        observability/
        clock/
      gen/                          # generated proto/OpenAPI Go types
  apps/
    web/
    desktop/                        # Tauri v2-оболочка Web Admin на общем React/TS UI (ADR-037)
    tma/
  packages/
    api-client/                     # generated TS transport types/client
    client-sdk/                     # discovery, auth ports, operations, Owner lookup
    ui/                             # UI primitives
    features/                       # профиль, admin, monitoring, connection views
  deploy/
    ansible/
    systemd/
    local/                          # непривилегированное окружение с FakeGate
  tests/
    contracts/                      # межрепозиторные API fixtures
    integration/                    # несколько Node + isolation/faults
    e2e/                            # UI journeys, disposable Linux VM
    fixtures/
  .github/workflows/
  Makefile
  pnpm-workspace.yaml
  package.json
```

Не размножать независимые Go modules внутри backend на каждом feature. Desktop — отдельный build target (тонкая Tauri v2-оболочка общего React/TS UI Web Admin по [ADR-037](../development/client-connection-adr.md); Wails остаётся альтернативой) из-за платформенного окружения. TypeScript packages управляются workspace; рекомендуемый единый pnpm lockfile. Конкретный Rust/Node toolchain зафиксировать на этапе scaffolding; не переносить версии из legacy автоматически.

### 17.2 Варианты, которые отклоняем

| Вариант | Почему не сейчас |
|---|---|
| Переписать все в одном новом бинарнике, включая Gate | Потеря готового runtime и локальной эксплуатационной архитектуры; публичный API смешивается с root-привилегиями |
| Продолжить Avari Keys как есть | Master, централизованный storage и авторизация противоречат утвержденной модели |
| Микросервис на каждую feature или VPN-протокол | Избыточная эксплуатация для 6 VPN VPS, лишние внутренние API и распределенные транзакции; параллельную работу агентов обеспечивают интерфейсы, не deployables |
| Отдельный репозиторий для каждого frontend/sdk/feature | Сложные cross-repo изменения контрактов и тестов; Gate — обоснованное исключение из-за привилегий и самостоятельного жизненного цикла |
| Один универсальный `common` или `utils` для доменной логики | Размывание границ и скрытые зависимости; общий код только при стабильном контракте |
