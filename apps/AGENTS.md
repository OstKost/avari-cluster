# Клиентские приложения Avari Cluster

Каталог `apps/`: Admin (`admin`), Web ЛК (`web-lk`), TMA User (`tma`) и исторический Desktop-спайк (`desktop`, вне первого публичного релиза). Стек: React 19 + TypeScript + Vite; общие компоненты — `@avari/ui-react`, входы дизайн-системы — `@avari/ui` (`design-system/package`), SDK — `@avari/client-sdk`.

## Перед изменением

- Прочитай [`apps/README.md`](README.md), README конкретного приложения и [`client-contract-freeze.md`](../_docs/development/client-contract-freeze.md); для UI — [`design-system/handoff/README.md`](../design-system/handoff/README.md) и [`client-design.md`](../_docs/development/client-design.md).
- Используй skill [`client-change`](../.agents/skills/client-change/SKILL.md); для браузерных/E2E задач — [`regression-e2e`](../.agents/skills/regression-e2e/SKILL.md).
- Контракты backend/OpenAPI/Proto принадлежат потоку A/backend: не меняй их в клиентской задаче. Если клиенту не хватает контракта, зафиксируй расхождение в issue/`client-contract-freeze.md` и продолжи независимую часть.

## Инварианты

- Сессия — HttpOnly cookie `__Host-avari_session`; CSRF хранится только в `sessionStorage`; токены, пароли, приватные ключи и сессионные секреты не пишутся в `localStorage`, логи, черновики и артефакты. Черновики проходят `stripSecrets`.
- `OperationID` стабилен и переживает reload, смену API Node и повторный вход; 403/409/422 не повторяются автоматически; после подтверждённой смены Node проверяется сессия и сохраняются черновик/операция.
- Экспорт конфигурации — только напрямую с доверенного origin Owner (`challenge` → `config`), без проксирования через другой Node и без кеширования байтов. Проверки grant/role на сервере — источник прав; UI не является границей безопасности.
- Протоколы в первом релизе: AmneziaWG, Hysteria 2, Mieru (Direct и Double Hop). VLESS + REALITY временно отключён во всех UI/SDK/валидации; черновики с VLESS сбрасываются на AmneziaWG ([`vless-disabled.md`](../_docs/development/release/vless-disabled.md)).
- Используй токены и компоненты существующей дизайн-системы; поддерживай темы dark/light/fantasy, семантику, подписи, фокус-трап/Escape/возврат фокуса, ширины 375/390 px без горизонтальной прокрутки. Fixtures — только демо/UI-проверка, не свидетельство готовности реального API.

## Проверки

Из корня репозитория; после изменений клиентов пересобирай production-сборки перед E2E.

```sh
npm run verify                 # lint + typecheck + unit SDK/UI + build:apps
npm run test:sdk
npm run test:ui
npm run e2e:fixtures
npm run e2e:web:keys           # изменения формы/сценария ключей Web ЛК
npm run e2e:web
npm run e2e:real:single        # контракт/реальный API; синтетический локальный Node
npm run e2e:real:multinode
```

Для изменений поведения обновляй README приложения/пакета и при необходимости `client-contract-freeze.md` или evidence. В отчёте укажи точные команды, счётчики тестов, пропуски и блокеры.
