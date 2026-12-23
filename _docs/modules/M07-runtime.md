# M07 · runtime / Gate boundary

- **Назначение:** единый писатель VPN-ресурсов (`avari-runtime`), RuntimePort Ensure/Observe/Rotate/Revoke/Export и cascade-контракт; Node reconciler подтверждает только наблюдением.
- **Контракты и инварианты:** Unix-сокет с SO_PEERCRED, лимит тела, mutation ID/version fencing, потеря ответа → повторный Observe, capabilities отдельно от health, observer-сокет только чтение, `ApplyCascade/ObserveCascade` не ломают `/runtime/v1`.
- **Данные и зависимости:** Vault/зашифрованные БД адаптеров, flock единственного писателя; не импортирует HTTP handlers Node.
- **Security и ошибки:** credentials только на Owner/в Vault, не в логах/снапшотах/Node SQLite; отказ/неизвестный исход не считается Applied.
- **Исходники:** `backend/internal/runtimeport`, `backend/internal/{awgruntime,hy2runtime,mieruruntime,vlessruntime}`, `backend/internal/node/runtime`, `backend/cmd/avari-runtime/`, `backend/packaging/systemd/`.
- **Приёмка:** `go test -race ./internal/runtimeport ./internal/{awgruntime,hy2runtime,mieruruntime,vlessruntime} ./internal/node/runtime`; POC-011 VM-сценарии `scripts/lab` и `cmd/avari-node/*_vm_test.go`.
- **VLESS + REALITY:** временно отключён на всех поверхностях (решение владельца 23.12.2026). Пакет `internal/vlessruntime` и его unit-тесты сохранены для будущего включения; `avari-runtime` отклоняет VLESS-параметры, API/SDK/UI не создают VLESS-профили и узлы.
- **Открытые зависимости:** реальные Linux VM логи POC-011 и POC-001–005; managed cascade datapath в адаптерах ещё не подключён (контракт/движок готовы).
