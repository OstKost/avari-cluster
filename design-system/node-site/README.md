# Avari Cluster · node stub sites

Статические одностраничные заглушки для узлов кластера. Один шаблон +
индивидуальные пресеты под имена из `.vps` (без IP/хостеров/цен в репозитории):
палитра, сюжетный эпитет, оригинальная SVG-иконка/логотип (она же favicon) и
фоновая SVG-сцена по мотивам описания узла.

Графические образы — оригинальные векторные иллюстрации:
- **Иконки:** единая система для всех 11 узлов — канва 64×64, два тона
  (`ink` + `accent`), крупные силуэты и общая толщина линий; читаются как
  favicon 16–32 px и используются в гербе страницы + data-URI
  `<link rel="icon" type="image/svg+xml">`.
- **Фоны:** кинематографичные многослойные SVG-сцены 1200×700 с градиентами
  неба, глубиной, туманом, световыми акцентами и виньеткой — по мотивам
  книжных описаний мест (см. `descriptions.json`, ссылки на Википедию).
Фон встроен inline-SVG, внешних запросов и растровых файлов нет; страница
полностью автономна. Растровый AI-генератор в текущем окружении вернул
`Invalid credential`, поэтому выбран векторный путь; позже можно заменить
сцены на PNG/WebP без изменения шаблона.

## Пресеты

| Узел | Страна | Роль | Эпитет | Slug |
|---|---|---|---|---|
| M1nas | Россия | Admin | Башня над облаком | `m1nas` |
| Rivendell | Россия | Entry | Последний гостеприимный дом | `rivendell` |
| Moria | Россия | Entry | Глубокие залы | `moria` |
| Narsil | Нидерланды | Exit | Осколки клинка | `narsil` |
| Bree | Германия | Exit | Перекрёсток дорог | `bree` |
| Fangorn | Чехия | Exit (резерв) | Старый лес | `fangorn` |
| Angmar | Финляндия | Exit | Железный север | `angmar` |
| Isengard | Германия | Exit (готовится) | Чёрная башня | `isengard` |
| Mithlond | Нидерланды | Exit (админ-резерв) | Серые гавани | `mithlond` |
| Entmoot | Нидерланды | Exclusive | Совет древних | `entmoot` |
| DolGuldur | США | Exit | Тёмный холм | `dolguldur` |

## Генерация

```sh
# все пресеты + галерея превью
python3 -B generate.py --all --out preview

# один узел по имени
python3 -B generate.py --name Rivendell --out /var/www/rivendell

# один узел с локальными overrides (location/domain/status/...)
python3 -B generate.py --config site.example.json --out /var/www/rivendell

# детерминированный tar.gz (удобно для доставки на сервер)
python3 -B generate.py --all --out preview --archive-out node-stubs.tar.gz
```

Сгенерированный `index.html` полностью автономен: inline CSS, inline SVG,
никаких внешних шрифтов/скриптов/запросов и секретов. `robots` —
`noindex, nofollow`.

## Конфиг для конкретного узла

`site.example.json` — пример с синтетическими `example.invalid`; реальные
`location`/`domain` добавляются только в конфиг на сервере, не в репозиторий.

Поля: `name` (обязателен), `slug`, `role`, `role_ru`, `country`, `epigraph`, `tagline`,
`motif` (`watchtower|valley|halls|blade|crossroads|forest|north|tower|haven|grove|darkhill|generic`),
`status`, `location`, `domain`, `palette` (`bg`, `surface`, `surface2`, `accent`,
`accent_soft`, `secondary`, `ink`, `muted`).

Неизвестное имя получает generic-пресет с детерминированной палитрой и
монограммой.

## Деплой после релиза

- Это post-release компонент: в bundle `0.1.0-rc.1` и контракты e06 не входит.
- Рекомендуется отдельный лёгкий systemd-сервис/статика на
  `127.0.0.1:8088` за nginx/Caddy, либо `0.0.0.0:8080`; `80/443` — если
  свободны или через reverse proxy.
- Не занимать порты `avari-node` (`8443`/`28443` HTTPS, `9443`/`28444` gRPC),
  `avari-collector` (`8091`), протокольные порты runtime (`24443+` в примерах
  и настроенные AWG/Hy2/Mieru/VLESS listener'ы).
- Страна отображается в шапке (чип `СТРАНА · РОЛЬ`) и в галерее; город/домен
  можно добавить в `location`/`domain` локального конфига — они попадают в
  футер.
- Страница read-only; не проксировать admin/API, не публиковать профили,
  токены и внутренние адреса.

## Превью

`preview/index.html` — галерея всех 11 заглушек; отдельные страницы —
`preview/<slug>/index.html`. В каждой странице: иконка-герб, favicon, страна в
шапке, фоновая сцена и отдельная палитра под имя.
