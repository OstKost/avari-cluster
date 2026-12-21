# Реальный Linux VM прогон E05: AWG Entry + 2 Exit (POC-001/004/005)

Дата: 2026-12-21. Хост: macOS arm64, QEMU 11.2.0/HVF. Образ:
`lab-awg-verified.qcow2` (SHA-512 `4322dbe8…`), одноразовая копия, без внешней
сети, синтетические ключи/конфиги.

Команда:

```sh
python3 -B scripts/lab/run.py <image> --sha512 <sha> \
  --runtime /private/tmp/avari-runtime-cascade --cascade --timeout 360
```

`avari-runtime` SHA-256 финального прогона:
`d97d4d00fd8ff8490963f05789ceec71d13116d1ff3c48b8c7ed8418a61e08d3`
(Linux arm64, `CGO_ENABLED=0`, с `internal/cascaderuntime` и `-cascade-config`);
`cascade-probe` SHA-256 `5709ee0eb5e92b185e12065ddcbdde046a293b1b0f3ba6604cbe2b6975f2a969`.

## Топология стенда

- `alice` (client netns) → AWG-туннель на Entry (`server` netns, `avtest`,
  pool `10.77.0.0/24`) — реальный `amneziawg` и `awg`.
- Entry имеет два реальных AWG-туннеля Entry→Exit: `ce1`→`exit1/ex1`
  (`10.77.2.0/24`, endpoint `10.200.1.2:51820`) и `ce2`→`exit2/ex2`
  (`10.77.3.0/24`, endpoint `10.200.2.2:51820`).
- В каждом Exit netns запущен HTTP/UDP responder на `10.90.0.10`
  (`exit-1`/`exit-2`); Direct-target `10.90.0.20` находится на Entry (`direct`).
- Entry: `nftables` маркирует трафик по версионированной политике
  (`ip-cidr` Direct для underlay/клиентского пула и `10.90.0.20`,
  `port 53`/`transport udp` Cascade, default Cascade), `ip rule fwmark
  0x1cac` направляет Cascade в таблицу 1000 с default через активный Exit;
  Direct остаётся без mark в main table. Health-check выполняется локально
  через bound-to-interface probe с отдельным probe mark/table; Collector не
  участвует.
- Runtime применяет `cascade/apply` (версия 1, exit-1 priority 1, exit-2
  priority 2, health interval 1s, threshold 1, cooldown 3s) и отвечает на
  `cascade/observe`.

## Фактические результаты (serial.log)

- `AWG Cascade VM OK`, exit 0.
- `AVARI_CASCADE RECOVERY_MS 156` — время от остановки активного Exit-1 до
  первого успешного ответа через Exit-2 (156 мс на финальном VM-прогоне).
- `AVARI_DIRECT CASCADE`.

Проверено в сценарии:

1. **POC-001 (AWG Double Hop + split):** клиент `alice` через AWG Entry
   получает ответ `exit-1` от `10.90.0.10:8080` (через реальный AWG-туннель
   Entry→Exit-1); `10.90.0.20:8080` идёт Direct (`direct`); UDP/53 на
   `10.90.0.10` → `exit-1`, на `10.90.0.20` → `direct`; профиль клиента
   побайтно не изменился после failover (`cmp alice.before alice.after`).
2. **POC-004 (sticky failover):** после остановки responder Exit-1 health
   loop переключил active на Exit-2 (`last_switch_reason=failover`), трафик
   пошёл через Exit-2; после восстановления Exit-1 автоматического failback
   нет (active остался Exit-2).
3. **POC-005 (fail closed + Direct + Collector down):** после отказа Exit-2
   трафик перешёл на восстановленный Exit-1; после отказа обоих Exit статус
   `unavailable`, `active_exit` пуст, Cascade-запрос не проходит, Direct
   HTTP/UDP продолжает работать; Collector в стенде не запускался/недоступен,
   failover остался локальным. После восстановления Exit-1 Cascade
   восстановился. Рестарт `avari-runtime` (SIGKILL + пересоздание `avtest`)
   восстановил подтверждённый active Exit-1 из SQLite и трафик через него.

## Ограничения / что не закрыто

- **POC-002 (Hy2 Double Hop) и POC-003 (Mieru Double Hop):** runtime
  `ApplyCascade/ObserveCascade`, health/failover/fail-closed и policy-routing
  реализованы протокол-независимо (nft output/prerouting + ip rule), но
  отдельный протокольный Entry→Exit tunnel client для Hy2/Mieru (аналог
  реального AWG-туннеля в этом стенде) и VM-стенд для них не реализованы;
  они остаются **BLOCKER RC**.
- **Domain-suffix split (закрыто):** на Entry реализован DNS-aware proxy
  (`dns.listen`, `direct_upstream`, `cascade_upstream`) и динамические
  nft-множества `domain_direct_v4`/`domain_cascade_v4`; DNS-ответы классифицируются
  по policy (`domain-suffix`) и устанавливают IP в классификатор с TTL. В VM
  проверено: `direct.example.test` → DNS через Direct-upstream → `10.90.0.30`
  → Direct; `cascade.example.test` → DNS через активный Exit → `10.90.0.10` →
  Cascade; при failover DNS/трафик идут через Exit-2, при fail closed
  Cascade-домен недоступен, Direct-домен работает.
- **POC-002 Hy2 Double Hop (закрыто):** отдельный VM-прогон
  `scripts/lab/cascade_proto.sh` (`--cascade-proto hy2`): Entry Hy2 server +
  два Exit Hy2 server с отдельными service credentials и реальными Hy2
  клиентскими exit-туннелями; `AVARI_DIRECT CASCADE_HY2`, recovery **2138 мс**.
  Проверены двойной туннель TCP/UDP, IP/domain split, sticky без failback,
  fail closed (Direct работает), восстановление, неизменность клиентского
  профиля.
- **POC-003 Mieru Double Hop (закрыто):** тот же сценарий для Mieru
  (`--cascade-proto mieru`): Entry Mieru server + два Exit Mieru server с
  service auth, реальные Mieru клиентские exit-туннели (TCP и UDP-associate);
  `AVARI_DIRECT CASCADE_MIERU`, recovery **1031 мс**. Проверены двойной туннель,
  IP/domain split, sticky без failback, fail closed, Direct, восстановление,
  неизменность профиля.
- **Ограничение:** manual switch/force проверен unit-тестами
  (`internal/cascade`), отдельный VM-сценарий для manual switch не добавлялся;
  POC-001/004/005 и domain-suffix split подтверждены реальными VM-прогонами
  AWG/Hy2/Mieru.
