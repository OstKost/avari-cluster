# Avari Desktop Admin — Tauri v2 spike

**Статус:** одноразовый технический спайк для E06-S01/E06-S03. Не продуктовый Desktop-клиент и не разрешение на выпуск.  
**Решение:** [Client Connection ADR (проект)](../../_docs/development/client-connection-adr.md).  
**Визуальный референс:** [design-system/desktop.html](../../design-system/desktop.html) и [desktop-spec.md](../../design-system/desktop-spec.md).

**Актуальная редакция ADR-037 (21.12.2026):** Web Admin — основной полный админ-контур первого публичного релиза (вместе с Web ЛК и TMA User); **Desktop Admin и Mobile Client вынесены за первый публичный релиз** (пост-релизный этап/бэклог). Tauri v2 + Rust-ядро с Ed25519-ключом, OS keychain и подписью команд — историческая техническая проверка спайка; для будущего Desktop-этапа выбор между Tauri v2 и Wails + Go ещё предстоит сделать. Вход первого релиза и серверные проверки описаны в [Client Connection ADR-037](../../_docs/development/client-connection-adr.md) и [Security ADR](../../_docs/development/security-adr.md).

## Что проверяет спайк

- Tauri v2 shell с узким allowlist команд и capability `core:default` без shell/fs/http-плагинов.
- Хранение Ed25519-ключа инициатора в OS keychain (`keyring`: macOS Keychain, Windows Credential Manager, Linux Secret Service) и отсутствие приватного ключа в webview.
- Подпись `avari-command-v1` и `avari-grant-v2` в компактном JWS EdDSA; форматы совпадают с Go `backend/internal/node/trust` и проверяются общим вектором.
- Локальный preflight: роль, действие, срок grant, отзыв, Owner/профиль, свежесть доверия 300 с и подтверждённая связь с API-узлом.
- FR-12 state machine: `auto` / `confirm`, ручной выбор и закрепление, блокировка автопереключения закреплённого узла, перенос закрепления, sticky без автовозврата, offline, сохранение `OperationID` при смене API-узла и повторе.
- Минимальный UI спайка: подпись, статусы связи, узлы, ожидающая операция, журнал. Стили `web/style.css` одноразовые; продуктовый экран должен использовать токены и компоненты `design-system/`.

## Чего здесь нет

- Реальной сети, HTTPS, сессии/повторной аутентификации, реального Authority, Owner и API Node.
- Реальной отправки подписанного конверта: конверт остаётся в Rust-ядре, в webview передаются только метаданные.
- Таймеров health/cooldown/гистерезиса FR-12: параметры в ADR предложены, но не утверждены; спайк реагирует на явные события отказа/восстановления.
- Updater, подписи дистрибутивов, Windows/Linux сборок и продуктовой вёрстки.

## Запуск и проверки

Из корня репозитория:

```sh
# Rust core без Tauri/сети
cargo test --manifest-path apps/desktop/core/Cargo.toml

# Tauri shell, сервис и подпись (macOS: сгенерирует ключ в OS keychain при первой подписи)
cargo test --manifest-path apps/desktop/src-tauri/Cargo.toml
cargo check --manifest-path apps/desktop/src-tauri/Cargo.toml

# Кросс-языковой вектор: Rust → Go verifier
cargo run --quiet --manifest-path apps/desktop/core/Cargo.toml --example gen_vector \
  > backend/internal/node/trust/testdata/desktop-command-vector.json
cd backend && go test -count=1 ./internal/node/trust -run TestDesktopRustCommandVector
```

Запуск UI (откроет окно Tauri; при первой подписи создаст ключ в OS keychain и синтетический grant):

```sh
cargo run --manifest-path apps/desktop/src-tauri/Cargo.toml
```

На Linux для OS keychain могут понадобиться системные пакеты Secret Service (`libdbus-1-dev`/`libsecret` в зависимости от дистрибутива); это не проверялось в спайке. Автоматические тесты используют `MemoryStore` и не пишут в пользовательский keychain.

## Структура

```text
apps/desktop/
├── core/                    # Rust library: JWS, command/grant, keychain trait, trust, FR-12
│   ├── examples/gen_vector.rs
│   └── src/
├── src-tauri/               # Tauri v2 app: allowlist commands, capability, state
│   ├── capabilities/default.json
│   ├── icons/icon.png
│   ├── src/service.rs       # Demo service (synthetic authority, no network)
│   └── tauri.conf.json
└── web/                     # Disposable spike UI (not production design-system screen)
```

## Ограничения и следующие шаги

1. Утвердить Client Connection ADR, параметры FR-12 и целевые ОС.
2. Заменить synthetic Authority и demo-события на реальные контракты E02/E03 и общий TS SDK (E06-S05).
3. Добавить реальный HTTP-транспорт, повторную аутентификацию, аудит-ID и E2E разрешения/отказа/просрочки (E06-S03).
4. Перенести `design-system/desktop.html` в `apps/desktop` на общих компонентах/токенах после появления SDK.
5. Проверить сборки и keychain на Windows/Linux, подпись дистрибутивов и updater (E06-S07-T02).
