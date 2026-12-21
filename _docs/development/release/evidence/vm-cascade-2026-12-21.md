# Реальный Linux VM прогон E05: AWG Entry + 2 Exit (POC-001/004/005)

Дата: 2026-12-21. Хост: macOS arm64, QEMU 11.2.0/HVF. Образ:
`lab-awg-verified.qcow2` (SHA-512 `4322dbe8…`), одноразовая копия, без внешней
сети, синтетические ключи/конфиги.

Команда:

```sh
python3 -B scripts/lab/run.py <image> --sha512 <sha> \
  --runtime /private/tmp/avari-runtime-cascade --cascade --timeout 360
```

`avari-runtime` SHA-256: `fcb51f22bcce20f4d4ee48778e0372ce0c156812b110a7cb41aa26d26a2e815c`
(Linux arm64, `CGO_ENABLED=0`, с `internal/cascaderuntime` и `-cascade-config`).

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
- `AVARI_CASCADE RECOVERY_MS 287` — время от остановки активного Exit-1 до
  первого успешного ответа через Exit-2 (287 мс на VM).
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
- **Domain-suffix split:** nftables L3 не матчит DNS-имена; правило
  `domain-suffix` остаётся fail-closed (Cascade) на L3 и проверено только
  синтетическим policy-тестом. Для полного domain split нужен DNS-aware
  классификатор/proxy на Entry.
- Runtime cascade не реализует протокол-специфичный exit health egress через
  Hy2/Mieru; для AWG egress проверен реальным HTTP через двойной AWG-туннель.
