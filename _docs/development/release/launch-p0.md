# Launch P0/P1 · управление существующими Gate-нодами

Статус: рабочий план первого запуска. Runtime и datapath уже проверены в
`avari-server-gate`; новый код не меняет протоколы и каскады на нодах.

## P0 — минимальный запуск

| ID | Задача | Критерий готовности | Статус |
|---|---|---|---|
| P0-1 | Зафиксировать минимальный контракт Admin API и конфигурацию сервиса | Есть JSON-конфиг нод, описание endpoint'ов и пример для приложений | Готово в `backend/internal/admin` и этом документе |
| P0-2 | Реализовать клиент к API `avari-server-gate` | Клиент читает статус, capabilities, каскады, пользователей Mieru, AWG/VLESS клиентов, создаёт/удаляет их и экспортирует bundle; ошибки не раскрывают токены | Готово, покрыто unit-тестами |
| P0-3 | Реализовать минимальный admin-сервис | Логин по паролю или фиксированный Bearer token, CORS, `GET /api/v1/nodes`, карточка ноды и каскады, понятные коды ошибок | Готово, покрыто unit-тестами |
| P0-4 | Реализовать управление ограниченными пользователями | Создание пользователя на Entry с выдачей Mieru/AWG/VLESS, список, экспорт профилей, отзыв; пароль Mieru хранится в state-файле `0600`; частичный сбой откатывается | Готово, покрыто unit-тестами; Hysteria 2 добавлена в экспорт как общий серверный профиль (Gate читает `/etc/hysteria/config.yaml` → symlink на `/etc/cv2/hysteria/direct.yaml`), per-user отзыв Hysteria недоступен |
| P0-5 | Подготовить сборку и установку | Бинарник `avari-admin`, systemd unit, пример конфига, install-скрипт, инструкция подключения к трём Gate-нодам через SSH-туннели | Готово в `backend/deploy/avari-admin` |
| P0-6 | Проверить на реальных трёх нодах | `GET /nodes` показывает entry + 2 exit online; создание тестового пользователя, экспорт bundle, подключение по выданным профилям, отзыв; перезапуск сервиса не ломает Gate | Частично: smoke с m1nas прошёл на 7 нодах (moria entry + 6 exit, включая новые reserve/exclusive после базовой установки): 7 online, создание, сброс пароля, экспорт Mieru/Hysteria2/AWG/VLESS, отзыв. Две новые ноды (`mithlond`, `entmoot`) настроены как прямые Exit со всеми четырьмя протоколами (Mieru, Hysteria 2, AmneziaWG, VLESS+REALITY) и проверены smoke через `?node=mithlond` и `?node=entmoot`. Экспорт нормализует Hysteria SNI/insecure и AWG Endpoint на домен ноды. Hysteria 2 включена через symlink конфига Gate на всех нодах; реальное подключение клиентом — проверить на устройстве. Целевой каскадный профиль остаётся вне Gate API |
| P0-7 | Выполнить чистую установку и smoke | На чистом хосте установлен admin-сервис, подключены три ноды, smoke-скрипт проходит; описаны откат и переустановка | Готово: `avari-admin` установлен на `m1nas.avari.dev`, слушает `127.0.0.1:18090`, три SSH-туннеля к Gate активны, smoke прошёл |
| P0-8 | Открыть Admin API приложениям | HTTPS/домен или reverse proxy, доступный Web Admin; проверить вход и сценарий из браузера | Готово: `https://keys-test.avari.dev` через OpenResty на m1nas с Let's Encrypt; healthz, вход, `/nodes`, smoke создания/экспорта/отзыва прошли |

## P1 — после запуска или при запасе времени

| ID | Задача | Критерий |
|---|---|---|
| P1-1 | Управление каскадами из Admin API | switch/block/refresh/apply с проксированием в Gate | Готово в API (`PUT /nodes/{id}/cascades/{protocol}`, `POST .../switch|block|refresh`); на установленном Gate 1.1.5 эндпоинты каскадов ещё не поддерживаются, вернут ошибку Gate |
| P1-2 | Управление сервисами нод | start/stop/restart Mieru, Hysteria 2, AWG, VLESS через Admin API | Готово: `POST /api/v1/nodes/{id}/services/{protocol}` `{action}` |
| P1-3 | Сброс пароля пользователя | PATCH Mieru password + обновление state | Готово: `POST /api/v1/users/{name}/password` |
| P1-4 | История операций и базовый аудит | Кто, когда, что создал/отозвал/экспортировал | Готово: JSONL-журнал изменяющих запросов без тел/секретов, `GET /api/v1/operations?limit=100` |
| P1-5 | Резервная копия конфигов Gate перед изменениями | Снимок перед созданием/удалением пользователя или каскада |
| P1-6 | Автоматизация чистой установки нод | Воспроизводимый bootstrap Gate + admin-сервиса без секретов в репозитории | Частично: две новые ноды развёрнуты, подключены к Admin API и настроены как прямые Exit для Mieru/Hysteria 2/AWG/VLESS; автоматизация полного bootstrap протоколов ещё не оформлена скриптом |

## Минимальный API

Все `/api/v1/*`, кроме `POST /api/v1/auth/login`, требуют
`Authorization: Bearer <token>`. `GET /healthz` публичный.

- `POST /api/v1/auth/login` — `{"password":"..."}` → `{"token":"...","expires_at":"..."}`.
- `POST /api/v1/auth/logout` — отзыв сессии.
- `GET /api/v1/nodes` — список нод: `id`, `role`, `access` (`public`/`exclusive`/`admin`), `online`, `protocols`, `status`, `capabilities`, ошибка.
- `GET /api/v1/nodes/{id}` — карточка ноды + `cascades`.
- `GET /api/v1/nodes/{id}/cascades` — состояние каскадов Gate как есть.
- `GET /api/v1/users` — объединённый список пользователей Entry-ноды (`mieru`, `awg`, `vless`). Для прямой Exit-ноды добавляется `?node=<id>` (`mithlond`, `entmoot`); `?node=` поддерживается также для создания, удаления, сброса пароля и экспорта, state хранит пароли отдельно по ноде.
- `POST /api/v1/users` — `{"name":"...","password":"..."}`; пароль можно не указывать — будет сгенерирован и сохранён в state.
- `DELETE /api/v1/users/{name}` — отзыв пользователя на Entry-ноде; повтор безопасен.
- `POST /api/v1/users/{name}/profiles/export` — `{}` или `{"password":"...","server_host":"..."}` → bundle профилей Gate; ответ `no-store`.
- `POST /api/v1/users/{name}/password` — `{}` или `{"password":"..."}` → сброс пароля Mieru и state.
- `POST /api/v1/nodes/{id}/services/{protocol}` — `{"action":"start|stop|restart"}` для `mieru`, `hy2`, `awg`, `vless`.
- `PUT /api/v1/nodes/{id}/cascades/{protocol}` и `POST .../{protocol}/switch|block|refresh` — проксирование версионируемых каскадных операций Gate.
- `GET /api/v1/operations?limit=100` — последние изменяющие операции из JSONL-журнала (без паролей и конфигураций).

## Подключение к существующим нодам

Admin-сервис не требует публиковать Gate API наружу. На хосте с admin-сервисом
поднимаются три SSH-туннеля до `127.0.0.1:9081` каждой ноды, например
`19081`, `19082`, `19083`; токены копируются из `/etc/avari-server-gate/token`
каждой ноды в отдельные файлы `0600`. В конфиге нод указываются локальные
адреса туннелей и файлы токенов.

## Добавление новой ноды

1. Добавить публичный SSH-ключ `/etc/avari-admin/tunnel_key.pub` (с ограничением `restrict,port-forwarding,permitopen="127.0.0.1:9081"`) в `/root/.ssh/authorized_keys` ноды; для relay-ноды используется отдельный `jump_key` с `permitopen` только на её SSH-порт.
2. Скопировать `/etc/avari-server-gate/token` ноды в `/etc/avari-admin/gate-<id>.token` (`0600`, владелец `avari-admin`).
3. Если Hysteria 2 запущена из `/etc/cv2/hysteria/direct.yaml`, создать symlink `/etc/hysteria/config.yaml`.
4. Добавить host key ноды в `/etc/avari-admin/known_hosts` (для недоступных по прямому маршруту — через relay/`ProxyCommand`).
5. Создать `avari-admin-tunnel-<id>.service` с локальным портом `1908N → 127.0.0.1:9081`, включить и проверить `systemctl is-active`.
6. Добавить ноду в `/etc/avari-admin/config.json` (`id`, `role`, `gate_url`, `token_file`, при необходимости `server_host`), перезапустить `avari-admin` и прогнать smoke.

## Классы доступа нод

- `public` — обычные Entry/Exit ноды, доступные пользователям;
- `exclusive` — Exit только для пользователей с отдельной ролью (например, `entmoot`);
- `admin` — резервный админский Exit, скрытый от обычных пользователей (например, `mithlond`).

Класс задаётся полем `access` в конфиге ноды и возвращается в Admin API; скрытие/маршрутизация по ролям на стороне приложений и отдельный пул Entry для exclusive/admin Exit остаются следующими шагами.

## Ограничения запуска

- Hysteria 2 в Gate не имеет per-user клиентов: выдаётся общий серверный
  профиль; отзыв отдельного пользователя по Hysteria 2 недоступен.
- Профили экспортируются тем API, который предоставляет Gate. Если целевой
  каскадный профиль готовится отдельным provisioning-слоем, его выдача
  добавляется после проверки на реальной ноде.
- Пользовательские пароли Mieru хранятся только в локальном state admin-сервиса
  с правами `0600`; в логи и ответы списков они не попадают.
