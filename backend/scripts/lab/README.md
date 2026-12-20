# E01-S04-T04.a · Проверка возможностей Linux VM

Нужны macOS на Apple Silicon с HVF, Homebrew QEMU в `/opt/homebrew` с ARM64 UEFI, Python 3.9+ и штатный hdiutil. Запускайте от обычного пользователя. Гостю выделяются 2 vCPU и 2 ГиБ RAM. На диске должно хватать места на полную копию образа и изменения гостя.

Используйте только доверенный чистый Debian 13 ARM64 cloud image qcow2 с NoCloud, cloud-init и systemd. Укажите SHA-512 из проверенного манифеста этой сборки. Образ должен быть автономным, без backing file, внешних данных, пользовательских ключей и реальных профилей. Для полной проверки заранее включите iproute2, nftables, wireguard-tools, модуль AmneziaWG для ядра гостя и amneziawg-tools. Внешней сети у гостя нет.

Из каталога backend выполните

```sh
python3 -B scripts/lab/run.py "$IMAGE" --sha512 "$SHA512" --timeout 240
```

Сценарий копирует образ в закрытый временный каталог, сверяет хеш копии и создаёт ISO NoCloud. Гость через serial передаёт результаты проб, затем запрашивает выключение. При выходе и таймауте удаляются копия диска, переменные UEFI, ISO и журнал. Таймаут в секундах относится к QEMU. Не запускайте probe.sh отдельно.

- Код 0 означает, что все проверки прошли.
- Код 1 означает ошибку подготовки, запуска, таймаут или неполный отчёт.
- Код 2 означает ошибку аргументов либо полный отчёт со строками UNAVAILABLE.

Проверяются ядро Linux, Debian 13, systemd, эффективные CAP_NET_ADMIN, CAP_NET_RAW и CAP_SYS_ADMIN процесса пробы, создание netns, TUN, таблицы nftables, интерфейсов WireGuard и AmneziaWG, доступность CLI. При отказе netns зависящие от него пробы также покажут UNAVAILABLE. Подключение VPN и права production-служб проверяются отдельно.

Для отчёта сохраните версию QEMU, идентификатор сборки и SHA-512 образа, SHA проекта, вывод и код завершения. Проверки без виртуальной машины

```sh
bash -n scripts/lab/probe.sh
python3 -B scripts/lab/test_lab.py
```

## Контрольный образ

На macOS arm64 с QEMU 11.2.0 проверена [сборка Debian 13 generic arm64 20261217-2695](https://cloud.debian.org/images/cloud/trixie/20261217-2695/). Для воспроизведения из каталога backend задайте путь к скачанному файлу и сверьте хеш с SHA512SUMS этой сборки.

```sh
IMAGE=debian-13-generic-arm64-20261217-2695.qcow2
SHA512=659b0c994ed75fc74aeeb1b199b25c584caac2128726546343165e9b5bf5598f838cd6ed72c0a8114498722b796bb5cb3b39fce2a7c435f7f431b3ba03b10a9d
python3 -B scripts/lab/run.py "$IMAGE" --sha512 "$SHA512" --timeout 240
```

Без сети systemd ожидает интерфейс при загрузке. Лимит 100 секунд оказался недостаточным. При лимите 240 секунд получен полный отчёт с кодом 2. Прошли linux, debian13, systemd, capabilities, netns, tun и wireguard. Недоступны nftables, amneziawg, wg_tools и awg_tools. Проверка wireguard подтверждает создание интерфейса. Для проверки VPN-подключений потребуется подготовленный образ.

[Подготовка отдельной копии с nftables и инструментами WireGuard](build.md) выполняется в гостевой системе.

## E04-S04 · Hysteria 2 Direct

Для автономной проверки нужен локальный Debian ARM64 с systemd, OpenSSL, setpriv и Python 3. Подходит проверенный образ из [AWG-стенда](awg.md). Выполните из backend на macOS arm64 без sudo с Go 1.26 или новее. Используйте только собственные сборки.

```sh
(
  set -eu
  bin=$(mktemp -d)
  export GOOS=linux GOARCH=arm64 CGO_ENABLED=0
  go build -o "$bin/runtime" ./cmd/avari-runtime
  go test -c -o "$bin/hytest" ./internal/hy2runtime
  python3 -B scripts/lab/run.py "$AWG_IMAGE" --sha512 "$AWG_SHA512" \
    --runtime "$bin/runtime" --hy2-test "$bin/hytest" --timeout 310
)
```

Гость создаёт временную TLS-идентичность hy2.test, приватный ключ Vault вне каталога состояния и отдельный runtime на 127.0.0.1:24443. Тест под UID 65534 обращается к Unix-сокету и устанавливает реальные соединения QUIC. Разрешён только 127.0.0.1/32 для синтетического эха TCP и UDP. Проверяются две учётные записи, отказ при неверном имени сервера, ротация, отзыв и восстановление после штатного перезапуска процесса. Успех требует отметки `Hy2 Direct OK` и кода возврата 0. Этот режим не запускает Node и не проверяет работу через внешнюю сеть.

Для AWG и Hy2 указывайте абсолютные нормализованные пути к ключу Vault, сертификату и приватному ключу TLS. Все каталоги пути и сами файлы должны принадлежать root и исключать запись для группы и остальных пользователей. Runtime отклоняет символические ссылки, файлы с несколькими жёсткими ссылками и специальные файлы. Секреты размещайте вне каталога состояния с режимом 0600. Для обновления TLS установите обычные файлы в защищённый каталог.

## E04-S05 · Mieru Direct

Из backend на macOS arm64 используйте тот же одноразовый образ и проверенный SHA-512. Режим Mieru запускается отдельно от Hy2.

```sh
(
  set -eu
  bin=$(mktemp -d)
  export GOOS=linux GOARCH=arm64 CGO_ENABLED=0
  go build -o "$bin/runtime" ./cmd/avari-runtime
  go test -c -o "$bin/mitest" ./internal/mieruruntime
  python3 -B scripts/lab/run.py "$AWG_IMAGE" --sha512 "$AWG_SHA512" \
    --runtime "$bin/runtime" --mieru-test "$bin/mitest" --timeout 310
)
```

Runtime слушает TCP на 127.0.0.1:24444. Два клиента используют экспортированные профили для доступа к локальному эхо-серверу. Стенд проверяет повтор выдачи, закрытие активной сессии после ротации и отзыва, непрерывность второй сессии до перезапуска, восстановление после перезапуска процесса и запрет экспорта отозванного профиля. Успех требует кода возврата 0 и отметки `Mieru Direct OK`. В рамках этого же теста клиент отправляет синтетический запрос DNS для lab.test по UDP через Mieru к локальному серверу, получает NXDOMAIN и проверяет закрытие UDP-ассоциации при ротации. Пакеты адресуются по IP. Имена в заголовке SOCKS5 не разрешаются. Это не проверка системного DNS или каскадов.

Для одной ассоциации runtime принимает ответы только от адресов и портов, к которым клиент отправлял пакеты за последнюю минуту. В таблице хранится до 256 таких пар. Это параметры локальной реализации Direct. Для каждого пакета проверяется разрешённый префикс назначения.

### E04-S06 · VLESS + REALITY Direct

Из backend соберите Xray и тест для Linux arm64 в отдельном временном каталоге.
Для сборки Xray используется отдельный модуль вне go.mod проекта.

```sh
lab=$(mktemp -d)
mkdir "$lab/bin"
(cd "$lab" && go mod init example.test/xray-lab &&
 go get github.com/xtls/xray-core/main@v1.260327.0 &&
 GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o bin/xray github.com/xtls/xray-core/main)
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c -o "$lab/bin/test" ./internal/vlessruntime
python3 -B scripts/lab/run.py "$image" --sha512 "$sha512" \
  --xray "$lab/bin/xray" --xray-test "$lab/bin/test" --timeout 310
```

Сценарий запускает Xray от UID 65534 с локальным TLS-сервером и HTTP-целью.
Клиент использует параметры экспортированного URI. Ожидается `Xray Direct OK`
при успешном запросе, отказе неизвестному UUID и повторном успехе выданного профиля.
Это проверка транспорта до подключения RuntimePort. Ротация, отзыв активной
сессии и восстановление остаются отдельными проверками POC-011.
