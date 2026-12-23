# E2E и регрессия Avari Cluster

Каталог `tests/e2e/`: `run-fixtures.mjs` (fixtures UI), `run-real.mjs` (локальный синтетический `avari-node` + fake runtime), `run-real-multinode.mjs` (два узла), Playwright `web/` (Web ЛК, ключи и live-smoke), `fixturegen/` и генератор сертификатов. Артефакты — в `tests/e2e/artifacts/`, временные файлы — в `tests/e2e/.tmp/` (оба пути в `.gitignore`).

## Правила

- По умолчанию используй только синтетические данные и изолированные локальные процессы на loopback. Реальные профили, credentials, токены и адреса инфраструктуры не должны попадать в код, логи, отчёты и снимки.
- `run-fixtures.mjs` проверяет UI на fixtures, но **не** доказывает работу реального API. Для реального API используй `run-real.mjs`/`run-real-multinode.mjs`; для внешнего стенда — только явно разрешённый read-only `e2e:web:live` с `WEB_LK_URL` и `E2E_USER_PASSWORD` из окружения, без сохранения секрета.
- Не ослабляй assertions и не удаляй сценарии ради прохождения. При падении сохрани команду, отчёт/вывод и причину; различай дефект, отсутствие окружения (Chrome, Go, build) и пропуск.
- Playwright запускает production-сборку Web ЛК (порт по умолчанию 4274, переопределяется `WEB_LK_PORT`; Chrome channel или `CHROME_PATH`). Перед E2E после изменений клиента пересобери приложение. Отчёт: `tests/e2e/artifacts/web-report`.
- При изменении сценариев ключей/регресса обновляй [`web-key-regression.md`](../../_docs/development/testing/web-key-regression.md) и, если меняется приёмочный результат, evidence по [`_docs/AGENTS.md`](../../_docs/AGENTS.md).

## Команды

Из корня:

```sh
npm run e2e:fixtures
npm run e2e:web
npm run e2e:web:keys
npm run e2e:real:single
npm run e2e:real:multinode
npm run e2e:real
npm run regression:release   # verify + fixtures + web + real:single
npm run regression:full      # то же + real:multinode
```

Процедура выбора и разбора проверок — skill [`regression-e2e`](../../.agents/skills/regression-e2e/SKILL.md).
