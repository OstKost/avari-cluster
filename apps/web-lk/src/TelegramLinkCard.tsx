import { useEffect, useRef, useState } from 'react';
import { Notice, errorMessage, type LoadedClient } from '@avari/ui-react';

/**
 * Telegram account linking card for the profile settings. The Telegram Login
 * Widget returns signed callback data; the server verifies it and binds the
 * Telegram user.id to the authenticated account.
 */
export function TelegramLinkCard({
  client,
  telegramBound,
  telegramBotUsername,
  fixtureMode,
}: {
  client: LoadedClient['client'];
  telegramBound?: boolean;
  telegramBotUsername?: string;
  fixtureMode: boolean;
}) {
  const bound = telegramBound === true;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [linkedNotice, setLinkedNotice] = useState(false);
  const [widgetFailed, setWidgetFailed] = useState(false);
  const [deepLinkBusy, setDeepLinkBusy] = useState(false);
  const [deepLinkOpened, setDeepLinkOpened] = useState(false);
  const [checkBusy, setCheckBusy] = useState(false);
  const widgetRef = useRef<HTMLDivElement | null>(null);
  const clientRef = useRef(client);
  clientRef.current = client;

  useEffect(() => {
    if (bound || fixtureMode || !telegramBotUsername) return;
    const container = widgetRef.current;
    if (!container) return;
    container.innerHTML = '';
    setWidgetFailed(false);
    setError(null);
    const handler = async (raw: Record<string, unknown>) => {
      setBusy(true);
      setError(null);
      try {
        const data: Record<string, string> = {};
        for (const [key, value] of Object.entries(raw ?? {})) {
          if (typeof value === 'string' || typeof value === 'number') data[key] = String(value);
        }
        await clientRef.current.linkTelegramAccount(data);
        setLinkedNotice(true);
      } catch (cause) {
        setError(errorMessage(cause));
      } finally {
        setBusy(false);
      }
    };
    const windowWithCallback = window as Window & { __avariTelegramLinkAuth?: (user: Record<string, unknown>) => void };
    windowWithCallback.__avariTelegramLinkAuth = handler;
    const script = document.createElement('script');
    script.async = true;
    script.src = 'https://telegram.org/js/telegram-widget.js?22';
    script.setAttribute('data-telegram-login', telegramBotUsername);
    script.setAttribute('data-size', 'large');
    script.setAttribute('data-radius', '12');
    script.setAttribute('data-onauth', '__avariTelegramLinkAuth(user)');
    script.setAttribute('data-request-access', 'write');
    script.onerror = () => setWidgetFailed(true);
    container.appendChild(script);
    return () => {
      container.innerHTML = '';
      if (windowWithCallback.__avariTelegramLinkAuth === handler) delete windowWithCallback.__avariTelegramLinkAuth;
    };
  }, [bound, fixtureMode, telegramBotUsername]);

  const openBotDeepLink = async () => {
    if (!telegramBotUsername) return;
    setDeepLinkBusy(true);
    setError(null);
    try {
      const { token } = await clientRef.current.createTelegramLinkToken();
      const url = `https://t.me/${telegramBotUsername}?start=link_${encodeURIComponent(token)}`;
      window.open(url, '_blank', 'noopener,noreferrer');
      setDeepLinkOpened(true);
    } catch (cause) {
      setError(errorMessage(cause));
    } finally {
      setDeepLinkBusy(false);
    }
  };

  const checkLink = async () => {
    setCheckBusy(true);
    setError(null);
    try {
      const info = await clientRef.current.auth.loadSessionInfo(clientRef.current.auth.session?.nodeId ?? '');
      if (info?.telegram_bound) {
        setLinkedNotice(true);
        window.location.reload();
      } else {
        setError('Telegram ещё не подтверждён ботом. Отправьте /start в боте и повторите проверку.');
      }
    } catch (cause) {
      setError(errorMessage(cause));
    } finally {
      setCheckBusy(false);
    }
  };

  return (
    <section className="av-card lk-card-list" aria-labelledby="lk-telegram-title" data-testid="telegram-link-card">
      <div className="av-card__head" style={{ marginBottom: 0 }}>
        <div>
          <h2 className="av-card__title" id="lk-telegram-title">Telegram</h2>
          <p className="av-card__sub">Привязка Telegram открывает быстрый вход, уведомления о серверах и TMA для минимального управления ключами.</p>
        </div>
        <span className={`av-badge ${bound ? 'av-badge--success' : 'av-badge--warning'}`} data-testid="telegram-link-status">
          {bound ? 'Привязан' : 'Не привязан'}
        </span>
      </div>
      <ul className="av-stack av-stack--sm av-small" style={{ paddingLeft: 18, margin: 0 }}>
        <li>Быстрый вход через Telegram без пароля.</li>
        <li>Уведомления о доступности серверов и статусах.</li>
        <li>TMA для минимального управления ключами с телефона.</li>
      </ul>
      {bound ? (
        <Notice variant="success" role="status" title="Telegram привязан" testId="telegram-link-bound">
          Вход через Telegram, уведомления и TMA используют этот аккаунт. Для смены Telegram-аккаунта обратитесь к администратору.
        </Notice>
      ) : (
        <>
          {linkedNotice ? (
            <Notice variant="success" role="status" title="Telegram привязан" testId="telegram-link-success">
              Аккаунт привязан. Теперь доступны быстрый вход через Telegram, уведомления и TMA.
            </Notice>
          ) : null}
          {fixtureMode ? (
            <Notice variant="info" role="status" title="Режим fixtures" testId="telegram-link-fixture-note">
              Telegram-привязка недоступна в режиме fixtures: нужен реальный бот и API Node.
            </Notice>
          ) : telegramBotUsername ? (
            <>
              <div className="av-stack av-stack--sm" data-testid="telegram-link-deeplink">
                <button type="button" className="av-btn av-btn--primary" onClick={() => { void openBotDeepLink(); }} disabled={deepLinkBusy} data-testid="telegram-link-bot">
                  {deepLinkBusy ? 'Готовим ссылку…' : 'Привязать через бота'}
                </button>
                {deepLinkOpened ? (
                  <Notice variant="info" role="status" title="Подтвердите привязку в Telegram" testId="telegram-link-deeplink-opened">
                    Открыли бота. Нажмите Start в Telegram, затем вернитесь и проверьте статус.
                    <div style={{ marginTop: 8 }}>
                      <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => { void checkLink(); }} disabled={checkBusy} data-testid="telegram-link-check">
                        {checkBusy ? 'Проверяем…' : 'Проверить привязку'}
                      </button>
                    </div>
                  </Notice>
                ) : null}
              </div>
              <div className="login-telegram" data-testid="telegram-link-widget">
                <div ref={widgetRef} className="login-telegram__widget" />
                {widgetFailed ? (
                  <Notice variant="warning" role="status" title="Привязка Telegram">
                    Не удалось загрузить Telegram Login Widget. Проверьте доступ к telegram.org или откройте <a href={`https://t.me/${telegramBotUsername}`} target="_blank" rel="noreferrer">бота</a>.
                  </Notice>
                ) : null}
                {busy ? <p className="av-note" role="status">Проверяем Telegram-аккаунт…</p> : null}
              </div>
            </>
          ) : (
            <Notice variant="warning" role="status" title="Привязка Telegram не настроена" testId="telegram-link-unavailable">
              Сервер не передал имя Telegram-бота (telegramBotUsername), поэтому привязка из интерфейса сейчас недоступна.
            </Notice>
          )}
          {error ? <Notice variant="danger" role="alert" title="Не удалось привязать Telegram" testId="telegram-link-error">{error}</Notice> : null}
        </>
      )}
    </section>
  );
}
