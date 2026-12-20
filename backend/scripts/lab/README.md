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
