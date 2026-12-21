# Avari Cluster

Монорепозиторий Avari Cluster: backend Node/runtime (`backend/`), клиентские приложения и общий SDK (`apps/`, `packages/`), дизайн-система (`design-system/`), документация (`_docs/`) и E2E-набор (`tests/e2e/`).

## Клиентский поток (E06)

- SDK: [`packages/client-sdk`](packages/client-sdk/README.md)
- Web Admin: [`apps/web-admin`](apps/web-admin/README.md)
- Web ЛК: [`apps/web-lk`](apps/web-lk/README.md)
- TMA User: [`apps/tma`](apps/tma/README.md)
- Обзор приложений: [`apps/README.md`](apps/README.md)
- Контракты и блокеры: [`_docs/development/client-contract-freeze.md`](_docs/development/client-contract-freeze.md)
- POC-010: [`_docs/development/poc-010-report.md`](_docs/development/poc-010-report.md)
- Свидетельства E08-S07/S08: [`_docs/development/release/client-release-evidence.md`](_docs/development/release/client-release-evidence.md)

## Проверки клиентского потока

```sh
npm install
npm run verify          # lint + typecheck + unit SDK/UI + production builds
npm run e2e:fixtures    # Playwright/Chrome по production-сборкам на fixtures
npm run e2e:real        # реальный avari-node: проверка готовности и явные блокеры
```

Backend-проверки остаются в [`backend/README.md`](backend/README.md) и запускаются из каталога `backend` (`go test -race ./...`, `go vet ./...`, `sh scripts/check-boundaries.sh`).

## Документация

Начните с [карты документации](_docs/README.md). AI PDLC и правила работы агентов — [`_docs/development/workflow.md`](_docs/development/workflow.md), [`AGENTS.md`](AGENTS.md).
