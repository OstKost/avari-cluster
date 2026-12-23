# Дизайн-система Avari Cluster

Пакет `@avari/ui` 1.0.0 и прототипы/спецификации. Источник истины — [`MASTER.md`](MASTER.md), входы и API пакета — [`package/README.md`](package/README.md) и [`handoff/README.md`](handoff/README.md).

## Правила

- Используй семантические токены `--color-*`, `--space-*`, `--text-*`, `--radius-*`, `--duration-*`; не хардкодь палитру мимо тем dark/light/fantasy. Общий `core` не должен получать правила конкретного контура или биллинга.
- Новые/изменённые классы, `data-*`, события или API `window.AvariUI` — это изменение контракта: обнови `handoff/components-api.md`, `states.md`, `acceptance.md` и версию в `package/package.json` по semver (`MAJOR` — несовместимые, `MINOR` — новые, `PATCH` — визуальные/документационные).
- В пакете и handoff нет формул/параметров биллинга — только презентационные элементы оплаты.
- Desktop Admin и Mobile Client остаются вне первого публичного релиза; прототипы не считать реализованным контуром.
- Проверяй доступность (фокус, контраст, подписи, `Escape`, `prefers-reduced-motion`), отсутствие горизонтальной прокрутки на 320/375/768/1440 px и отсутствие ошибок консоли. После изменения токенов/паттернов проверь затронутые приложения через `npm run verify` и при необходимости E2E/fixtures.

Для изменений клиентских приложений и UI-компонентов используй skill [`client-change`](../.agents/skills/client-change/SKILL.md).
