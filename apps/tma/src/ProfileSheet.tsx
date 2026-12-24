import { useEffect, useState } from 'react';
import {
  McpTokensCard,
  Notice,
  Sheet,
  ThemeSwitch,
  errorMessage,
  type LoadedClient,
  type ThemeName,
} from '@avari/ui-react';
import type { NodeSelectorSnapshot, SessionState } from '@avari/client-sdk';

interface ProfileSheetProps {
  open: boolean;
  onClose: () => void;
  client: LoadedClient['client'];
  session?: SessionState;
  snapshot: NodeSelectorSnapshot;
  sessionAccepted: boolean;
  fixtureMode: boolean;
  initData: string;
  theme: ThemeName;
  setTheme: (theme: ThemeName) => void;
  onOpenRecovery: () => void;
  onLogout: () => void;
  onMessage: (message: string) => void;
  onRefresh: () => void;
}

export function ProfileSheet({
  open,
  onClose,
  client,
  session,
  snapshot,
  sessionAccepted,
  fixtureMode,
  initData,
  theme,
  setTheme,
  onOpenRecovery,
  onLogout,
  onMessage,
  onRefresh,
}: ProfileSheetProps) {
  const [displayName, setDisplayName] = useState(session?.name ?? '');
  const [nameBusy, setNameBusy] = useState(false);
  const [nameError, setNameError] = useState<string | null>(null);

  useEffect(() => {
    setDisplayName(session?.name ?? '');
  }, [session?.name]);

  useEffect(() => {
    if (!open) return;
    setNameError(null);
    setNameBusy(false);
  }, [open]);

  const saveDisplayName = async (event: React.FormEvent) => {
    event.preventDefault();
    if (nameBusy) return;
    setNameBusy(true);
    setNameError(null);
    try {
      const result = await client.updateAccountName(displayName);
      setDisplayName(result.name);
      onMessage(result.name ? `Имя профиля сохранено: ${result.name}.` : 'Имя профиля очищено: показывается идентификатор учётной записи.');
    } catch (error) {
      setNameError(errorMessage(error));
    } finally {
      setNameBusy(false);
    }
  };

  const telegramStatus = session?.telegram_bound === true
    ? 'Привязан'
    : session?.telegram_bound === false
      ? 'Не привязан'
      : 'Неизвестно';
  const signatureStatus = fixtureMode
    ? 'fixtures'
    : new URLSearchParams(initData).has('signature')
      ? 'присутствует'
      : 'отсутствует (fallback auth-сервис)';

  return (
    <Sheet
      open={open}
      onClose={onClose}
      title="Профиль и настройки"
      subtitle="Только собственные ресурсы и базовый статус серверов"
      testId="tma-profile-sheet"
    >
      <div className="av-stack">
        <form className="av-stack av-stack--sm" onSubmit={(event) => { void saveDisplayName(event); }}>
          <div className="av-field">
            <label htmlFor="tma-account-name">Отображаемое имя</label>
            <input
              id="tma-account-name"
              className="av-input"
              name="name"
              autoComplete="name"
              value={displayName}
              maxLength={128}
              onChange={(event) => setDisplayName(event.target.value)}
              placeholder="Как вас показывать в интерфейсе"
              aria-invalid={nameError ? 'true' : undefined}
              data-testid="tma-account-name-input"
            />
            <p className="av-help">Меняется только имя учётной записи; логин, роль и ключи остаются прежними.</p>
          </div>
          {nameError ? <Notice variant="danger" role="alert" title="Не удалось сохранить имя" testId="tma-account-name-error">{nameError}</Notice> : null}
          <div className="av-row">
            <button type="submit" className="av-btn av-btn--primary av-btn--sm" disabled={nameBusy} data-testid="tma-account-name-save">
              {nameBusy ? 'Сохраняем…' : 'Сохранить имя'}
            </button>
          </div>
        </form>

        <div className="av-detail-grid tma-profile-summary">
          <div><span>Текущее имя</span><strong data-testid="tma-account-name-value">{session?.name?.trim() || '—'}</strong></div>
          <div><span>Telegram</span><strong data-testid="tma-telegram-link-status">{telegramStatus}</strong></div>
        </div>

        <div className="av-field">
          <span className="av-field__label">Тема оформления</span>
          <ThemeSwitch theme={theme} onChange={setTheme} />
        </div>

        <Notice title="Восстановление стартового URL">
          Если стартовый URL недоступен, откройте бота и отправьте /start либо используйте резервный URL из сообщения бота/оператора.
          <div className="av-row" style={{ marginTop: 8 }}>
            <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={onOpenRecovery}>Показать инструкцию</button>
          </div>
        </Notice>

        <McpTokensCard client={client} fixtureMode={fixtureMode} />

        <details className="tma-details" data-testid="tma-profile-technical">
          <summary>Дополнительно</summary>
          <div className="tma-details__body">
            <div className="av-detail-grid">
              <div><span>Учётная запись</span><strong>{session?.actorId ?? '—'}</strong></div>
              <div><span>Роль</span><strong>{session?.role ?? '—'}</strong></div>
              <div><span>API Node</span><strong>{snapshot.selected?.id ?? '—'}</strong></div>
              <div><span>Сессия принята</span><strong>{sessionAccepted ? 'да' : 'нет'}</strong></div>
              <div><span>Режим</span><strong>{fixtureMode ? 'fixtures' : 'Telegram initData'}</strong></div>
              <div><span>initData signature</span><strong>{signatureStatus}</strong></div>
            </div>
            <div className="av-row">
              <button
                type="button"
                className="av-btn av-btn--secondary av-btn--sm"
                onClick={() => {
                  void client.retryConnection().then((result) => {
                    onMessage(result.ok ? `Связь с ${result.nodeId} подтверждена.` : result.error ?? 'Проверка не удалась');
                    onRefresh();
                  });
                }}
              >
                Проверить связь
              </button>
            </div>
          </div>
        </details>

        <div className="av-row">
          <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={onLogout}>Завершить сессию</button>
          <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={onClose}>Закрыть</button>
        </div>
        <p className="av-help">Административные разделы в TMA отсутствуют. VPN-подключение не меняется при переключении API Node; переключение выполняется только после подтверждения.</p>
      </div>
    </Sheet>
  );
}
