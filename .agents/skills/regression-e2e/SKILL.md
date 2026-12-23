---
name: regression-e2e
description: >-
  Запускает и отлаживает E2E/регрессию Avari Cluster: fixtures, Playwright Web ЛК,
  локальный одно-/многоузловой avari-node и read-only live smoke; фиксирует результаты.
  Использовать перед релизом, после изменений клиентов/API или при падении E2E.
---

# Регрессия и E2E

## Перед запуском

1. Прочитай [`AGENTS.md`](../../../AGENTS.md), [`tests/e2e/AGENTS.md`](../../../tests/e2e/AGENTS.md), [`web-key-regression.md`](../../../_docs/development/testing/web-key-regression.md); для релизного gate — [`release-checklist.md`](../../../_docs/development/release/release-checklist.md).
2. Проверь `git status --short` и что production-сборки соответствуют текущему коду; после изменений клиента пересобери (`npm run build:apps` или `npm run verify`).
3. Окружение: Node/npm, Go для реального E2E, Chrome (channel `chrome` или `CHROME_PATH`). Playwright Web ЛК использует порт `4274` (переопределяется `WEB_LK_PORT`), отчёт — `tests/e2e/artifacts/web-report`.

## Слои проверок

| Команда | Что проверяет | Доказательство |
|---|---|---|
| `npm run e2e:fixtures` | UI на fixtures и production-сборках (Admin/ЛК/TMA) | UI-регресс, **не** реальный API |
| `npm run e2e:web` / `e2e:web:keys` | Playwright Web ЛК: фокус, Pending→Applied, 403, Owner, ключи | браузерный слой Web ЛК |
| `npm run e2e:real:single` | Локальный синтетический `avari-node` + fake runtime + приложения на loopback | реальный API Node, синтетические данные |
| `npm run e2e:real:multinode` | Два локальных Node: failover, CORS, auth/roles, Owner export | многоузловой сценарий |
| `npm run e2e:web:live` | Read-only smoke внешнего стенда при `WEB_LK_URL` и `E2E_USER_PASSWORD` | только явно разрешённый стенд; без env пропускается |
| `npm run regression:release` | `verify` + fixtures + web + real:single | обязательный gate перед тегом |
| `npm run regression:full` | То же + real:multinode | полный цикл |

## Правила

- Используй только синтетические данные и локальные процессы; реальные профили, credentials, токены и адреса инфраструктуры не сохраняй в коде, логах, отчётах и снимках.
- `test@avari.dev` и внешний стенд — только для разрешённого read-only/live smoke; пароль бери из окружения, не коммить. Создание/очистка ключей на общем стенде требует явного разрешения.
- Не ослабляй assertions и не удаляй проверки, чтобы получить зелёный прогон. При падении сохрани команду, exit code, summary/report и причину; отличай дефект кода от отсутствия Chrome/Go/сборки/сети.
- `tests/e2e/.tmp/` и `tests/e2e/artifacts/` — игнорируемые временные/рабочие результаты. В репозиторий добавляй только осмысленные свидетельства в `_docs/development/release/evidence/` по правилам [`docs-evidence`](../docs-evidence/SKILL.md).
- При изменении сценариев обновляй `web-key-regression.md` и, если меняется приёмочный результат, evidence приложения/релиза.

## Отчёт

Укажи каждую запущенную команду, её результат (счётчики/маркер), окружение (Node/Chrome/Go/ОС), пропущенные проверки с причинами и оставшиеся блокеры. Не называй fixtures доказательством реального API.
