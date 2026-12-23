# Открытый SSH на всех узлах (2026-12-23)

Статус: политика и шаблоны исправлены в репозитории и генераторе
deployment-бандлов; применение на уже установленных узлах требует
out-of-band-доступа (консоль хостера или вход с прежнего разрешённого IP),
поскольку правило firewall блокирует текущие SSH-подключения.

## Причина

В сгенерированном `nftables.conf` узлов кластера цепочка `input` с
`policy drop` разрешала порт `22/tcp` только с одного IP администратора
(`ip saddr @admin_ips tcp dport 22 accept`). При смене внешнего IP доступ по
SSH пропадает на всех узлах с этим шаблоном, при этом остальные разрешённые
порты продолжают работать. На Bree, Narsil, Angmar и Mithlond шаблон содержал
это ограничение; на Rivendell в rc.2 и на Dolguldur правило уже было открыто
безусловно. Отдельная проблема cascade-routing, из-за которой локальный
трафик мог попадать в fail-closed blackhole, исправлена ранее
(`a8a17dd`).

## Решение владельца

SSH `22/tcp` должен быть доступен на всех серверах для проверок, донастроек и
восстановления. Ограничение SSH по IP администратора убирается как создающее
операционные блокеры; остальные ограничения служебных портов (например,
Exit `8444/tcp` только с Entry) сохраняются.

## Изменения

- `_docs/development/release/e08-deployment-runbook.md`: требование
  безусловного `tcp dport 22 accept` на всех узлах и запрет allowlist по IP
  для SSH.
- `_docs/development/release/ubuntu-qualification.md`: пункт чек-листа
  firewall про безусловный SSH и внешнюю проверку.
- `backend/scripts/release/test_release.py`: проверка документации на
  `tcp dport 22 accept` и отсутствие старого правила.
- Внешний генератор deployment-бандлов (`tools/gen_deploy.py`, вне
  репозитория) и подготовленные `nftables.conf`/бандлы обновлены на
  `tcp dport 22 accept`.

## Применение на узлах

На каждом узле с прежним правилом (консоль хостера или временный доступ):

```sh
sed -i 's/^    ip saddr @admin_ips tcp dport 22 accept$/    tcp dport 22 accept/' /etc/nftables.conf
nft -c -f /etc/nftables.conf
nft -f /etc/nftables.conf
systemctl start nftables.service
nft list ruleset | grep -F 'tcp dport 22 accept'
```

После этого проверить `ssh -o BatchMode=yes root@<node> true` с внешнего
адреса и убедиться, что Exit-порт `8444/tcp` по-прежнему закрыт с независимого
публичного узла.

## Статус применения

- Rivendell: live ruleset содержит безусловное `tcp dport 22 accept`
  (проверено, SSH с внешнего адреса работает).
- Bree, Narsil, Angmar: исправление применено и проверено в live ruleset
  (`tcp dport 22 accept`); прямой SSH с внешнего адреса работает. Доступ к
  узлам до исправления получен через их же Mieru Exit с Rivendell: запрос
  подключал сам узел к собственному `22/tcp` через loopback. Временный
  helper и служебные процессы на Rivendell удалены.
- Dolguldur: в подготовленном конфигурационном бандле правило уже открыто.
- Mithlond: владелец открыл SSH вручную 2026-12-23; live ruleset содержит
  безусловное `tcp dport 22 accept`, SSH с внешнего адреса и `healthz=204`
  проверены. Служебный `8444/tcp` на Mithlond по-прежнему разрешён только с
  разрешённого IP администратора (admin-only Exit).

## Проверки

- `python3 -B backend/scripts/release/test_release.py` — PASS (включая
  проверку документации).
- Обновлены `tools/gen_deploy.py`, `deploy/*/files/etc/nftables.conf` и все
  подготовленные `deploy/*.tar.gz`: старый `ip saddr @admin_ips tcp dport 22
  accept` отсутствует, `tcp dport 22 accept` присутствует во всех бандлах.
- Финальная проверка всех пяти узлов (Bree, Narsil, Angmar, Rivendell,
  Mithlond) с внешнего адреса: SSH `root` работает, в live ruleset есть
  `tcp dport 22 accept`, `nftables.service` enabled, локальный `healthz=204`.
  На Mithlond `8444/tcp` остаётся ограниченным admin-allowlist.
