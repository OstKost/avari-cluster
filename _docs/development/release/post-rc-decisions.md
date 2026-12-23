# Послерелизные решения: один Control Node и границы развития (2026-12-23)

Статус: решения владельца зафиксированы 2026-12-23. Документ дополняет
[release-operations.md](release-operations.md) и
[release-checklist.md](release-checklist.md) и разрешает расхождения между
документами, кодом и планами площадок.

## 1. Владение аккаунтами и профилями

- **Один Control Node — Rivendell.** Пользовательские аккаунты, сессии, роли,
  grants, billing и Owner-профили принадлежат Rivendell. Репликация аккаунтов,
  multi-master billing и централизованный вход между Node не реализуются.
- Профиль исполняется и экспортируется Node-владельцем. Поэтому Node, не
  являющийся Control, не получает пользовательские Owner-профили.
- Mithlond, Moria, Bree и остальные Node работают как Exit, Collector, Probe,
  почта или локальный административный контур. Локальные административные
  учётные записи Mithlond не синхронизируются с пользовательскими аккаунтами
  Rivendell.

## 2. Mithlond

- Mithlond **не является standby Control/Entry**. Переключение
  `keys.avari.dev` на Mithlond и автоматический DNS-failover не планируются.
- Роли Mithlond: приёмник зашифрованных бэкапов, admin-консоль
  (`admin-bck.avari.dev`), Direct-only Exit для администраторов, Probe и
  updater.
- Admin Exit не входит в каскады, публичный пул Exit и discovery. Доступ к нему
  выдаётся только через локальный ограниченный контур Mithlond; метка
  `access=admin` сама по себе изоляцией не считается.
- При потере Rivendell Control восстанавливается на новом или заменяемом
  сервере из offsite-бэкапа и restore-kit. Восстановление на Mithlond как
  замена Control не предусмотрено.
- 1 GB RAM / 10 GB диска допустимы для указанных ролей при ограниченной
  ретенции логов и бэкапов; при OOM или росте ретенции площадка расширяется.

## 3. Бэкапы и restore-kit

- Ежедневное окно обслуживания — **с 03:00 до 06:00 по Москве**
  (`Europe/Moscow`, UTC+3, без перехода на летнее время; 00:00–03:00 UTC).
  В окно входят ежедневный backup, обновление restore-kit, плановые обновления
  и canary-проверки на конкретной ноде. Работы выполняются последовательно:
  `maintenance pause` → `avari-backup` (включая `node/admin.db`) → отдельный
  restore-kit → проверки → `resume-node`.
- Окно — разрешённый интервал, а не обязательный трёхчасовой простой: после
  успешного завершения работ `resume-node` выполняется сразу. Новые операции не
  начинаются после 05:30; к 05:30–06:00 узел должен быть проверен и возвращён
  в работу либо откатан на подтверждённое состояние. Незавершённый backup не
  публикуется и не считается резервной копией. Если `resume-node` или
  verification не проходят до 06:00, узел остаётся в maintenance, а оператор
  поднимает инцидент; частично восстановленный узел в работу не возвращается.
  Пересекающиеся окна обновлений на нескольких нодах не запускаются: canary и
  последующие ноды обновляются в разные ночи. Порядок действий и критерии
  остановки — в [maintenance-window.md](maintenance-window.md).
- Политика хранения: 7 daily, 4 weekly, 3 monthly; offsite с версионированием и
  object lock не менее 30 дней. Удаление выполняет приёмник/offsite, а не
  источник. Restore-kit — последние 3 версии при изменении конфигурации.
- В архив входят данные Node и runtime; ключ Vault, TLS/nginx, `node.json`,
  конфиги и токены хранятся отдельным restore-kit. Root authority key не входит
  ни в архив, ни в restore-kit, ни на Mithlond.
- Восстановление проверяется ежемесячно для последней daily-копии и
  ежеквартально полным учением на отдельной площадке.

## 4. Каскады и закрытые Exit

- Целевая схема Entry: три каскада AWG, Hy2 и Mieru в **одном процессе
  `avari-runtime`** с несколькими каскадными gate, изолированными state DB,
  routing marks/table, DNS и health loop. Одиночный `-cascade-config` остаётся
  режимом совместимости.
- Закрытые каскады для admin/exclusive не создаются. Mithlond Admin Exit и
  Entmoot exclusive — Direct-only, вне публичных каскадов и discovery.
- Entmoot остаётся Direct-only exclusive навсегда; публичные пользователи
  Rivendell не получают туда профили автоматически.
- Moria **не становится Entry**. Она остаётся почтовым сервером и после
  Ubuntu PASS может выполнять вспомогательные роли Exit/Collector/Probe.
  Второй Entry откладывается; возврат возможен только через отдельное решение
  о remote runtime или пересмотр модели входа.

## 5. Authority key

- Root authority key остаётся только в offline-контуре оператора. На Rivendell
  и Mithlond его нет.
- Rivendell использует делегированный registration key: подписанный root-ом
  сертификат с ограничением на регистрацию/baseline grants, cluster, срок,
  версию и отзыв. Потребители проверяют цепочку и область действия.
- До реализации делегирования действуют компенсирующие меры и, при
  необходимости, временное ограничение автоматической регистрации. Ротация
  root выполняется только по отдельной церемонии при признаках компрометации.

## 6. Обновления

- `avari-cluster-updater.timer` и `avari-cluster-updater.service` выполняют
  только `check` и не применяют релиз автоматически.
- Применение — вручную после canary-проверки, maintenance pause, исправленного
  backup и restore-kit. Canary-порядок: непубличные ноды → Mithlond → Exit-ноды
  → Rivendell последним.
- Автоматический откат бинарника не заявляется. Откат выполняется по принятой
  паре `compat.json`; при несовместимой схеме БД — восстановление pre-upgrade
  backup.

## 7. Ubuntu и матрица поддержки

- Ubuntu 24.04 и 26 квалифицируются отдельно по чек-листу (ядро/headers,
  AmneziaWG/DKMS, nftables, systemd, порты, upgrade/rollback, reboot, soak).
- До PASS Ubuntu-ноды не получают публичных Entry/Exit и не заявляются в
  `compat.json`. После PASS матрица, runbook и evidence обновляются.
- Moria может быть квалифицирована как почтовый сервер и auxiliary-нода; это не
  делает её Entry.

## 8. Статусы документации

- Источник истины — код, автоматические тесты и VM-свидетельства. Документ без
  ссылки на актуальное свидетельство не подтверждает возможность.
- Статус возможностей ведётся в матрице ниже. Устаревшие утверждения в
  `cascade-single-entry-plan.md`, `nodes-runtime-reliability-audit.md`,
  `release-operations.md` и `implementation-tasks.md` считаются историческими,
  пока не исправлены, и не должны использоваться для заявлений о поддержке.
- Возможность нельзя одновременно заявлять в `compat.json`/README и не иметь
  актуального свидетельства. Ограничения формулируются явно: «не реализовано»,
  «не поддерживается», «ограничено решением владельца».

### Матрица фактического статуса

| Возможность | Код | Тест | VM/эксплуатация | Заявление |
|---|---|---|---|---|
| Node-каскады v8 (`ApplyCascade`/`ObserveCascade`, cascade:write) | `internal/node/admin/cascade.go`, `internal/runtimeport/cascade.go` | unit/HTTP-тесты v8 | по evidence соответствующего релиза | реализовано для одного каскада на runtime |
| Multi-cascade runtime (AWG+Hy2+Mieru) | не реализовано | — | — | не заявляется; план после rc |
| Mithlond standby Control/Entry | не реализуется | — | — | запрещено решением владельца |
| Admin/Entmoot Direct-only Exit | требуется серверная проверка доступа | — | после проверки | вне публичных каскадов и discovery |
| `avari-backup` с `admin.db` | `cmd/avari-backup/archive.go` | `cmd/avari-backup` tests | требуется restore-учение | архив данных включает admin.db; Vault/TLS/конфиги — отдельный restore-kit |
| Check-only updater | `packaging/systemd/avari-cluster-updater.service` | release tests | требуется canary-окно | таймер не применяет обновления |
| Делегированный registration key | не реализовано | — | — | root на серверах запрещён; до реализации — компенсирующие меры |
| Ubuntu 24.04/26 | не заявляется | qualification | до PASS | только после PASS и обновления `compat.json` |
| VLESS + REALITY Direct | временно отключён во всех слоях; пакет и тесты сохранены | unit/HTTP/SDK/E2E fixtures; Linux runtime test скомпилирован | не используется | не заявляется до повторного включения и отдельной приёмки; см. [vless-disabled.md](vless-disabled.md) |

## 9. VLESS + REALITY

Решение владельца 2026-12-23: VLESS работает плохо, поэтому временно
отключён везде — backend validation/API, runtime, SDK, Web Admin, Web ЛК, TMA,
`compat.json` и документация. Код `internal/vlessruntime` и его unit-тесты
сохранены для возможного возврата. Детали и проверки —
[vless-disabled.md](vless-disabled.md).
