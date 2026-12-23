# Avari Cluster · node stub sites

Статические одностраничные заглушки для узлов кластера. Один шаблон +
индивидуальные пресеты под имена из `.vps` (без IP/хостеров/цен в репозитории):
палитра, сюжетный эпитет, оригинальная PNG-пиктограмма (она же favicon) и
фоновая сцена по мотивам описания узла.

Графические образы:
- **Иконки:** контурные знаки на тёмных плитках с прозрачными углами. Палитра каждого герба строится из графита, светлого тона и одного цветового акцента. В `assets/icons/`
  лежат PNG 512×512 для приложений и PNG 128×128 для карточек и favicon.
- **Фоны:** отдельные фотореалистичные сцены GPT Image для всех 11 узлов.
  Источник, описание места и постановка каждого кадра записаны в
  `descriptions.json`. Главный объект справа, герб и текст слева. На узком
  экране кадр расположен под текстом. Генератор встраивает WebP из `assets/`
  как data URI, поэтому страницы открываются автономно.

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

Сгенерированный `index.html` полностью автономен: inline CSS, SVG и встроенный WebP,
никаких внешних шрифтов/скриптов/запросов и секретов. `robots` —
`noindex, nofollow`.

## Конфиг для конкретного узла

`site.example.json` — пример с синтетическими `example.invalid`; реальные
`location`/`domain` добавляются только в конфиг на сервере, не в репозиторий.

Поля локального конфига: `name` (обязателен), `slug`, `role`, `role_ru`, `country`, `epigraph`, `tagline`,
`motif` (`watchtower|valley|halls|blade|crossroads|forest|north|tower|haven|grove|darkhill|generic`),
`status`, `location`, `domain`, `palette` (`bg`, `surface`, `surface2`, `accent`,
`accent_soft`, `secondary`, `ink`, `muted`).

Неизвестное имя получает generic-пресет с детерминированной палитрой и
монограммой.

## Деплой после релиза

- Workflow Release публикует отдельный архив `avari-<версия>-node-sites.tar.gz`
  с галереей и 11 автономными страницами. Для выкладки возьмите из архива
  `<slug>/index.html` нужного узла. Архивы backend и pull-updater не меняются.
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
