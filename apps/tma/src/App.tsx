import { useCallback, useEffect, useRef, useState } from 'react';
import {
  APP_VERSION_LABEL,
  AppShellError,
  ConfigExportSheet,
  ConnectionBanner,
  Icon,
  Notice,
  Sheet,
  Skeleton,
  StatusBadge,
  errorMessage,
  loadClient,
  loadRuntimeConfig,
  useClientState,
  useTheme,
  type LoadedClient,
  type RuntimeClientConfig,
  type ThemeName,
} from '@avari/ui-react';
import {
  isAvariError,
  protocolDisplayName,
  type AccessRequest,
  type Profile,
  type TrustState,
} from '@avari/client-sdk';
import { BillingScreen } from './BillingScreen';
import { CreateKeySheet } from './CreateKeySheet';
import { MonitorScreen } from './MonitorScreen';
import { ProfileSheet } from './ProfileSheet';
import { ProfilesScreen } from './ProfilesScreen';
import { formatDateTime, profileStatusLabel, routeLabel } from './format';

declare global {
  interface Window {
    Telegram?: {
      WebApp?: {
        initData?: string;
        colorScheme?: string;
        ready?: () => void;
        expand?: () => void;
        disableVerticalSwipes?: () => void;
        close?: () => void;
      };
    };
  }
}

type TmaView = 'profiles' | 'monitor' | 'billing';

const TMA_TABS = [
  ['profiles', 'Профили', 'key'],
  ['monitor', 'Мониторинг', 'monitor'],
  ['billing', 'Оплата', 'wallet'],
] as const;

function initialView(): TmaView {
  if (typeof location === 'undefined') return 'profiles';
  if (location.hash === '#monitor') return 'monitor';
  if (location.hash === '#billing') return 'billing';
  return 'profiles';
}

export function App() {
  const [loaded, setLoaded] = useState<LoadedClient | null>(null);
  const [config, setConfig] = useState<RuntimeClientConfig | null>(null);
  const [theme, setTheme] = useTheme();
  useEffect(() => {
    let active = true;
    const telegram = window.Telegram?.WebApp;
    try {
      telegram?.ready?.();
      telegram?.expand?.();
      telegram?.disableVerticalSwipes?.();
    } catch {
      // Telegram WebApp API is optional outside Telegram.
    }
    Promise.all([loadClient(), loadRuntimeConfig()]).then(([client, runtimeConfig]) => {
      if (!active) return;
      setLoaded(client);
      setConfig(runtimeConfig);
    });
    return () => { active = false; };
  }, []);
  if (!loaded) return <div className="tma-loading"><Skeleton label="Загрузка Telegram Mini App" /></div>;
  if (loaded.configError) return <AppShellError message={loaded.configError} onRetry={() => location.reload()} />;
  return <TmaWorkspace loaded={loaded} config={config} theme={theme} setTheme={setTheme} />;
}

interface RecoveryProps {
  title: string;
  description: string;
  startUrl: string;
  fallbackUrl?: string;
  busy?: boolean;
  error?: string | null;
  onRetry: () => void;
  retryLabel?: string;
  fixtureMode: boolean;
  children?: React.ReactNode;
}

function RecoveryScreen({ title, description, startUrl, fallbackUrl, busy, error, onRetry, retryLabel = 'Повторить проверку', fixtureMode, children }: RecoveryProps) {
  const [copied, setCopied] = useState(false);
  const copy = async (value: string) => {
    try {
      await navigator.clipboard?.writeText(value);
      setCopied(true);
      setTimeout(() => setCopied(false), 2200);
    } catch {
      setCopied(false);
    }
  };
  return (
    <main className="tma-recovery" data-testid="tma-recovery">
      <div className="av-card tma-recovery-card">
        <div className="av-row av-between">
          <span className="av-brand">
            <span className="av-brand__mark" aria-hidden="true"><span className="av-brand__water" /></span>
            <span className="av-brand__text">
              <span className="av-brand__name">Avari<span className="av-brand__accent">.Keys</span></span>
              <small>{APP_VERSION_LABEL} · Telegram Mini App</small>
            </span>
          </span>
          {fixtureMode ? <span className="av-badge av-badge--warning">Fixtures</span> : null}
        </div>
        <h1>{title}</h1>
        <p className="av-secondary">{description}</p>
        {error ? <Notice variant="danger" role="alert" title="Причина" testId="tma-auth-error">{error}</Notice> : null}
        {children}
        <div className="tma-recovery-actions">
          <button type="button" className="av-btn av-btn--primary" onClick={onRetry} disabled={busy} data-testid="tma-retry">
            {busy ? 'Проверяем…' : retryLabel}
          </button>
        </div>
        <section className="av-card av-stack">
          <h2 className="av-card__title">Восстановление стартового URL</h2>
          <p className="av-small av-muted">
            Mini App запускается по стартовому URL из Telegram. Доверенный bootstrap-хост проверяет подписанный реестр и выбирает API Node; внутри приложения API Node не меняется без подтверждения.
          </p>
          <ol className="av-small av-muted" style={{ paddingLeft: 18, margin: 0, display: 'grid', gap: 4 }}>
            <li>Откройте бота в Telegram и отправьте <strong>/start</strong> — бот выдаст актуальный стартовый URL.</li>
            <li>Если основной хост недоступен, используйте резервный URL из сообщения бота или запросите у оператора обновление URL в BotFather.</li>
            <li>После открытия по актуальному URL вернитесь к проверке связи.</li>
          </ol>
          <div className="ad-confirm-target">
            <span>Текущий доверенный стартовый URL</span>
            <strong className="av-mono">{startUrl}</strong>
          </div>
          {fallbackUrl ? (
            <div className="ad-confirm-target">
              <span>Резервный URL</span>
              <strong className="av-mono">{fallbackUrl}</strong>
            </div>
          ) : null}
          <div className="av-row">
            <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => copy(startUrl)}>
              <Icon name="copy" className="av-icon--sm" /> {copied ? 'Скопировано' : 'Скопировать стартовый URL'}
            </button>
          </div>
        </section>
      </div>
    </main>
  );
}

function TmaWorkspace({
  loaded,
  config,
  theme,
  setTheme,
}: {
  loaded: LoadedClient;
  config: RuntimeClientConfig | null;
  theme: ThemeName;
  setTheme: (theme: ThemeName) => void;
}) {
  const { client, fixtureMode } = loaded;
  const state = useClientState(client);
  const [view, setView] = useState<TmaView>(initialView);
  const [phase, setPhase] = useState<'checking' | 'need-telegram' | 'authenticating' | 'ready' | 'failed'>('checking');
  const [authError, setAuthError] = useState<string | null>(null);
  const [reauthNotice, setReauthNotice] = useState<string | null>(null);
  const [opsTick, setOpsTick] = useState(0);
  const lastOpsSignature = useRef(state.operations.map((operation) => `${operation.operationId}:${operation.status}`).join('|'));
  const [message, setMessage] = useState<string | null>(null);
  const [profileSheetOpen, setProfileSheetOpen] = useState(false);
  const [recoverySheetOpen, setRecoverySheetOpen] = useState(false);
  const [exportProfile, setExportProfile] = useState<Profile | null>(null);
  const [selectedProfile, setSelectedProfile] = useState<Profile | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [busy, setBusy] = useState(false);

  const startUrl = config?.startUrl ?? (typeof location !== 'undefined' ? location.origin : 'https://bootstrap.avari.invalid');
  const fallbackUrl = config?.fallbackStartUrl;

  const telegramInitData = window.Telegram?.WebApp?.initData ?? '';
  const fixtureAdmin = fixtureMode && typeof location !== 'undefined' && new URLSearchParams(location.search).get('fixtureRole') === 'admin';
  const initData = fixtureMode && !telegramInitData ? (fixtureAdmin ? 'query_id=synthetic-valid&user=fixture-admin' : 'query_id=synthetic-valid&user=fixture') : telegramInitData;

  useEffect(() => {
    const signature = state.operations.map((operation) => `${operation.operationId}:${operation.status}`).join('|');
    if (signature === lastOpsSignature.current) return;
    lastOpsSignature.current = signature;
    setOpsTick((value) => value + 1);
  }, [state.operations]);

  const authenticate = useCallback(async (options: { silent?: boolean } = {}) => {
    if (!initData) {
      setPhase('need-telegram');
      return;
    }
    if (client.snapshot.state === 'offline' || !client.snapshot.selected) {
      setAuthError('Нет доступного доверенного API Node. Проверьте связь или восстановите стартовый URL.');
      setPhase('failed');
      return;
    }
    setPhase('authenticating');
    setAuthError(null);
    setBusy(true);
    try {
      if (!client.isSessionAccepted() || (fixtureAdmin && client.auth.session?.role !== 'admin')) {
        const session = await client.loginTma(initData);
        if (session.role !== 'user' && session.role !== 'admin') {
          await client.logout().catch(() => undefined);
          setAuthError('Telegram Mini App доступен только ролям user и admin.');
          setPhase('failed');
          state.refresh();
          return;
        }
      }
      state.refresh();
      await client.resumePendingOperations().catch(() => []);
      setPhase('ready');
      setReauthNotice(null);
      if (!options.silent) setMessage('Сессия Telegram подтверждена Node.');
    } catch (error) {
      const messageText = isAvariError(error)
        ? error.kind === 'unauthorized'
          ? 'initData истёк или не принят Node. Переоткройте Mini App из Telegram.'
          : error.kind === 'forbidden'
            ? error.code === 'account_not_bound'
              ? 'Telegram-аккаунт не привязан к учётной записи. Привяжите Telegram в Web ЛК или через бота (/start), затем откройте Mini App снова.'
              : 'Telegram initData отклонён: подпись или привязка user.id не подтверждены. При неверной подписи fallback auth-сервис не включается автоматически.'
            : error.message
        : errorMessage(error);
      setAuthError(messageText);
      setPhase('failed');
    } finally {
      setBusy(false);
    }
  }, [client, fixtureAdmin, initData, state]);

  useEffect(() => {
    if (phase !== 'checking') return;
    void authenticate();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [phase]);

  useEffect(() => {
    if (phase !== 'ready') return;
    const pending = state.operations.filter((operation) => (
      operation.status === 'AcceptedLocally' || operation.status === 'Applying' || operation.status === 'Submitting'
    ));
    if (pending.length === 0) return;
    const poll = () => {
      const now = Date.now();
      for (const operation of pending) {
        if (operation.status === 'Submitting') continue;
        if (now - new Date(operation.updatedAt).getTime() < 1200) continue;
        void client.tracker.poll(operation.operationId).catch(() => undefined);
      }
    };
    const timer = window.setInterval(poll, 2000);
    return () => window.clearInterval(timer);
  }, [client, state.operations, phase]);

  const retryAll = async () => {
    setBusy(true);
    setAuthError(null);
    try {
      await client.connect().catch(() => undefined);
      await client.refreshRegistry().catch(() => undefined);
    } finally {
      setBusy(false);
    }
    await authenticate();
  };

  if (phase === 'checking' || phase === 'authenticating') {
    return (
      <div className="tma-loading">
        <div className="av-card tma-recovery-card">
          <Skeleton label="Проверяем Telegram-сессию" />
          <p className="av-muted av-small">Проверяем Telegram initData на Node и доступность доверенного API Node…</p>
        </div>
      </div>
    );
  }

  if (phase === 'need-telegram' && !fixtureMode) {
    return (
      <RecoveryScreen
        title="Откройте Mini App из Telegram"
        description="Вне Telegram Telegram initData отсутствует. Mini App не использует пароль и не показывает административные разделы."
        startUrl={startUrl}
        fallbackUrl={fallbackUrl}
        busy={busy}
        onRetry={() => { void retryAll(); }}
        retryLabel="Проверить снова"
        fixtureMode={fixtureMode}
      />
    );
  }

  if (phase === 'failed' && !client.isSessionAccepted()) {
    return (
      <RecoveryScreen
        title="Нужно подтвердить вход в Telegram"
        description="Сессия Node-локальна: после смены API Node или истечения initData требуется повторная проверка Telegram-сессии. Черновик и OperationID сохранены."
        startUrl={startUrl}
        fallbackUrl={fallbackUrl}
        busy={busy}
        error={authError}
        onRetry={() => { void retryAll(); }}
        retryLabel="Проверить Telegram-сессию"
        fixtureMode={fixtureMode}
      />
    );
  }

  if (!state.sessionAccepted || (state.session?.role !== 'user' && state.session?.role !== 'admin')) {
    // Session was lost after node switch; try the same initData if still valid.
    return (
      <RecoveryScreen
        title="Сессия не принята текущим API Node"
        description={reauthNotice ?? 'Требуется повторная проверка Telegram initData на новом Node. VPN-подключение и профиль не меняются.'}
        startUrl={startUrl}
        fallbackUrl={fallbackUrl}
        busy={busy}
        error={authError}
        onRetry={() => { void authenticate(); }}
        retryLabel="Подтвердить Telegram-сессию"
        fixtureMode={fixtureMode}
      />
    );
  }

  if (state.session?.role === 'admin') {
    return <TmaAdminScreen client={client} fixtureMode={fixtureMode} onLogout={() => { void client.logout(); }} />;
  }

  const navigate = (next: TmaView) => {
    if (next === view) return;
    setView(next);
    try {
      history.replaceState(null, '', `#${next}`);
    } catch {
      // Hash updates are optional in embedded webviews.
    }
    window.scrollTo(0, 0);
  };

  const sessionDisplayName = state.session?.name?.trim() || state.session?.actorId || '';
  const userLabel = state.session?.name?.trim() || state.session?.actorId || 'пользователь';

  return (
    <div className="tma-shell" data-tma-shell>
      <div className="tma-top-stack">
        <header className="tma-topbar">
          <a
            className="av-brand tma-brand"
            href="#profiles"
            aria-label="Avari Keys, профили в Telegram"
            onClick={(event) => { event.preventDefault(); navigate('profiles'); }}
          >
            <span className="av-brand__mark" aria-hidden="true"><span className="av-brand__water" /></span>
            <span className="av-brand__text">
              <span className="av-brand__name">Avari<span className="av-brand__accent">.Keys</span></span>
              <small>{APP_VERSION_LABEL} · Mini App</small>
            </span>
          </a>
          <div className="tma-topbar__spacer" />
          {fixtureMode ? <span className="av-badge av-badge--warning" title="Синтетические данные">Fixtures</span> : null}
          <span className={`tma-api ${state.snapshot.state === 'connected' ? '' : 'is-offline'}`.trim()} title="Текущий API Node. Постоянный выбор узла в TMA отсутствует.">
            <span className="lk-api__dot" aria-hidden="true" />
            <span>API · {state.snapshot.selected?.id ?? 'нет'}</span>
          </span>
          <button className="tma-avatar-btn" type="button" aria-label="Профиль и настройки" onClick={() => setProfileSheetOpen(true)}>
            <span className="av-avatar" aria-hidden="true">{userLabel.slice(0, 1).toUpperCase()}</span>
          </button>
        </header>
        <div className="tma-banner-slot">
          <ConnectionBanner
            client={client}
            snapshot={state.snapshot}
            sessionAccepted={state.sessionAccepted}
            compact
            onLoginRequired={() => {
              setReauthNotice('Сессия не принята новым API Node. Выполняется повторная проверка Telegram initData; черновик и OperationID сохранены.');
              setOpsTick((value) => value + 1);
              void authenticate();
            }}
          />
        </div>
      </div>

      <main className="tma-main">
        {message ? (
          <Notice variant="info" role="status" title="Состояние" actions={<button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => setMessage(null)}>Скрыть</button>}>
            {message}
          </Notice>
        ) : null}
        {reauthNotice && state.sessionAccepted ? (
          <Notice variant="warning" role="status" title="Требуется повторная проверка сессии">
            {reauthNotice}
            <div className="av-row" style={{ marginTop: 8 }}>
              <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => { void authenticate(); }}>Подтвердить Telegram-сессию</button>
            </div>
          </Notice>
        ) : null}

        <div hidden={view !== 'profiles'}>
          <ProfilesScreen
            client={client}
            opsTick={opsTick}
            sessionName={sessionDisplayName}
            operations={state.operations}
            onOpenCreate={() => setCreateOpen(true)}
            onExport={setExportProfile}
            onSelectProfile={setSelectedProfile}
          />
        </div>
        <div hidden={view !== 'monitor'}>
          <MonitorScreen client={client} opsTick={opsTick} offline={state.snapshot.state !== 'connected'} />
        </div>
        <div hidden={view !== 'billing'}>
          <BillingScreen client={client} />
        </div>
      </main>

      <nav className="tma-tabbar" aria-label="Основная навигация">
        {TMA_TABS.map(([id, label, icon]) => (
          <a key={id} href={`#${id}`} aria-current={view === id ? 'page' : undefined} onClick={(event) => { event.preventDefault(); navigate(id); }}>
            <Icon name={icon} />
            <span>{label}</span>
          </a>
        ))}
      </nav>

      <ConfigExportSheet client={client} profile={exportProfile} open={!!exportProfile} onClose={() => setExportProfile(null)} />

      <Sheet
        open={!!selectedProfile}
        onClose={() => setSelectedProfile(null)}
        title="Подробности"
        subtitle={selectedProfile ? `${selectedProfile.name} · ${profileStatusLabel(selectedProfile.status)}` : undefined}
        testId="tma-profile-details"
      >
        {selectedProfile ? (
          <>
            <div className="av-detail-grid">
              <div><span>Название</span><strong>{selectedProfile.name}</strong></div>
              <div><span>Протокол</span><strong>{protocolDisplayName(selectedProfile.protocol)}</strong></div>
              <div><span>Тип подключения</span><strong>{routeLabel(selectedProfile.route)}</strong></div>
              <div><span>Статус</span><strong><StatusBadge status={selectedProfile.status} label={profileStatusLabel(selectedProfile.status)} /></strong></div>
              <div><span>Сервер</span><strong>{selectedProfile.server ?? selectedProfile.server_id ?? '—'}</strong></div>
              <div><span>Узел-владелец</span><strong>{selectedProfile.owner_id}</strong></div>
              <div><span>OperationID</span><strong className="av-mono">{selectedProfile.operation_id ?? '—'}</strong></div>
              <div><span>Трафик</span><strong>{selectedProfile.traffic ?? '—'}</strong></div>
              <div><span>Обновлено</span><strong>{formatDateTime(selectedProfile.updated_at)}</strong></div>
              <div><span>Активность</span><strong>{formatDateTime(selectedProfile.last_activity)}</strong></div>
            </div>
            {selectedProfile.status === 'Draft' ? (
              <Notice variant="info" title="На проверке у администратора">Ключ ожидает одобрения. Подключение станет доступно после подтверждения.</Notice>
            ) : null}
            {selectedProfile.status === 'Pending' || (selectedProfile.status as string) === 'Applying' ? (
              <Notice variant="warning" title="Настраивается">Команда принята локально. Статус обновится автоматически; отзыв или изменение не считается завершённым, пока Owner и runtime не подтвердят результат.</Notice>
            ) : null}
            <Notice title="Только метаданные">Секреты выдаются только напрямую с узла-владельца при получении конфигурации.</Notice>
            <div className="av-sheet__actions">
              {selectedProfile.status === 'Applied' ? (
                <button
                  type="button"
                  className="av-btn av-btn--primary"
                  onClick={() => { setSelectedProfile(null); setExportProfile(selectedProfile); }}
                >
                  Подключиться
                </button>
              ) : null}
              <button type="button" className="av-btn av-btn--ghost" onClick={() => setSelectedProfile(null)} data-autofocus>Закрыть</button>
            </div>
          </>
        ) : null}
      </Sheet>

      <CreateKeySheet
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        client={client}
        sessionName={sessionDisplayName}
        onCreated={(name) => {
          setCreateOpen(false);
          setMessage(`Ключ «${name}» создаётся. Статус обновится автоматически.`);
          setOpsTick((value) => value + 1);
        }}
      />

      <ProfileSheet
        open={profileSheetOpen}
        onClose={() => setProfileSheetOpen(false)}
        client={client}
        session={state.session}
        snapshot={state.snapshot}
        sessionAccepted={state.sessionAccepted}
        fixtureMode={fixtureMode}
        initData={initData}
        theme={theme}
        setTheme={setTheme}
        onOpenRecovery={() => { setProfileSheetOpen(false); setRecoverySheetOpen(true); }}
        onLogout={() => {
          void client.logout().catch(() => undefined).then(() => {
            state.refresh();
            setProfileSheetOpen(false);
            setPhase('need-telegram');
          });
        }}
        onMessage={(text) => setMessage(text)}
        onRefresh={state.refresh}
      />

      <Sheet open={recoverySheetOpen} onClose={() => setRecoverySheetOpen(false)} title="Восстановление стартового URL" wide>
        <div className="av-stack">
          <Notice title="Документированный порядок восстановления">
            <ol style={{ paddingLeft: 18, margin: '6px 0 0', display: 'grid', gap: 4 }}>
              <li>Откройте бота в Telegram и отправьте команду /start — бот выдаст актуальный стартовый URL доверенного bootstrap-хоста.</li>
              <li>Если основной bootstrap-хост недоступен, используйте резервный URL из сообщения бота или запросите у оператора обновление URL в BotFather.</li>
              <li>Откройте Mini App по актуальному URL: приложение проверит подписанный реестр и выберет доступный доверенный API Node.</li>
              <li>Если API Node недоступен, используйте подтверждаемое переключение на резервный Node; автоматической смены без подтверждения нет.</li>
            </ol>
          </Notice>
          <div className="ad-confirm-target"><span>Доверенный стартовый URL</span><strong className="av-mono">{startUrl}</strong></div>
          {fallbackUrl ? <div className="ad-confirm-target"><span>Резервный URL</span><strong className="av-mono">{fallbackUrl}</strong></div> : null}
          <div className="av-sheet__actions">
            <button type="button" className="av-btn av-btn--primary" onClick={async () => { try { await navigator.clipboard?.writeText(startUrl); setMessage('Стартовый URL скопирован.'); } catch { setMessage('Буфер обмена недоступен.'); } }}>Скопировать стартовый URL</button>
            <button type="button" className="av-btn av-btn--ghost" onClick={() => setRecoverySheetOpen(false)} data-autofocus>Закрыть</button>
          </div>
        </div>
      </Sheet>
    </div>
  );
}

function TmaAdminScreen({
  client,
  fixtureMode,
  onLogout,
}: {
  client: LoadedClient['client'];
  fixtureMode: boolean;
  onLogout: () => void;
}) {
  const [trust, setTrust] = useState<TrustState | null>(null);
  const [requests, setRequests] = useState<AccessRequest[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [rejectingId, setRejectingId] = useState<string | null>(null);
  const [rejectReason, setRejectReason] = useState('');

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [trustState, list] = await Promise.all([client.api.getTrust(), client.api.listRequests()]);
      setTrust(trustState);
      setRequests(list);
    } catch (cause) {
      setError(errorMessage(cause));
    } finally {
      setLoading(false);
    }
  }, [client]);

  useEffect(() => {
    void load();
  }, [load]);

  const decide = async (requestId: string, decision: 'approve' | 'reject') => {
    const reason = rejectReason.trim();
    if (decision === 'reject' && !reason) {
      setError('Укажите причину отклонения заявки.');
      return;
    }
    setBusyId(requestId);
    setError(null);
    setNotice(null);
    try {
      const request = requests.find((item) => item.id === requestId);
      if (!request) throw new Error('Заявка не найдена');
      await client.api.decideRequest(request, decision, decision === 'reject' ? { reason } : {});
      setNotice(decision === 'approve' ? `Заявка ${requestId} одобрена.` : `Заявка ${requestId} отклонена.`);
      setRejectingId(null);
      setRejectReason('');
      await load();
    } catch (cause) {
      setError(errorMessage(cause));
    } finally {
      setBusyId(null);
    }
  };

  const freshRequests = requests.filter((request) => request.status === 'New');
  const processed = requests.filter((request) => request.status !== 'New').slice(0, 5);

  return (
    <main className="tma-admin" data-testid="tma-admin-screen">
      <header className="tma-admin__head">
        <div>
          <p className="av-eyebrow" style={{ marginBottom: 4 }}>Avari Cluster · Admin TMA</p>
          <h1>Администрирование</h1>
          <p className="av-muted av-small">Telegram-сессия администратора. Доступ проверен Node по роли admin.</p>
        </div>
        <div className="av-row">
          {fixtureMode ? <span className="av-badge av-badge--warning">Fixtures</span> : null}
          <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={onLogout}>Выйти</button>
        </div>
      </header>

      {notice ? <Notice variant="success" role="status" title="Готово" testId="tma-admin-notice">{notice}</Notice> : null}
      {error ? <Notice variant="danger" role="alert" title="Ошибка" testId="tma-admin-error">{error}</Notice> : null}

      <section className="av-card av-stack" aria-labelledby="tma-admin-trust-title">
        <div className="av-row av-between">
          <h2 className="av-card__title" id="tma-admin-trust-title">Trust</h2>
          <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => { void load(); }} disabled={loading}>
            {loading ? 'Обновляем…' : 'Обновить'}
          </button>
        </div>
        {trust ? (
          <Notice variant={trust.fresh ? 'success' : 'danger'} role={trust.fresh ? 'status' : 'alert'} title={trust.fresh ? 'Доверие актуально' : 'Доверие устарело'} testId="tma-admin-trust">
            {trust.fresh
              ? `Действует до ${trust.valid_until ? new Date(trust.valid_until).toLocaleString('ru-RU') : '—'}.`
              : `${trust.stale_reason ?? 'Нужен свежий trust checkpoint.'} Критические действия будут отклонены Node.`}
          </Notice>
        ) : loading ? <Skeleton label="Проверяем trust" /> : null}
      </section>

      <section className="av-stack" aria-labelledby="tma-admin-requests-title">
        <div>
          <p className="av-eyebrow" style={{ marginBottom: 4 }}>Заявки</p>
          <h2 id="tma-admin-requests-title">Новые заявки на регистрацию и сброс пароля</h2>
        </div>
        {loading && requests.length === 0 ? <Skeleton label="Загружаем заявки" /> : null}
        {!loading && freshRequests.length === 0 ? <p className="av-muted av-small" data-testid="tma-admin-empty">Новых заявок нет.</p> : null}
        {freshRequests.map((request) => (
          <article key={request.id} className="av-card av-stack tma-admin-request" data-testid={`tma-admin-request-${request.id}`}>
            <div className="av-row av-between">
              <div>
                <strong>{request.name ?? request.subject}</strong>
                <div className="av-muted av-small">{request.username ?? request.subject} · {request.kind === 'password_reset' ? 'Сброс пароля' : 'Регистрация'}</div>
              </div>
              <StatusBadge status="New" />
            </div>
            <div className="av-muted av-small av-mono">{request.id}</div>
            {rejectingId === request.id ? (
              <div className="av-stack av-stack--sm">
                <label htmlFor={`tma-reject-${request.id}`}>Причина отклонения (обязательно)</label>
                <input
                  id={`tma-reject-${request.id}`}
                  className="av-input"
                  type="text"
                  maxLength={512}
                  value={rejectReason}
                  onChange={(event) => setRejectReason(event.target.value)}
                  placeholder="Например, не подтверждён аккаунт"
                />
                <div className="av-row">
                  <button type="button" className={`av-btn av-btn--danger av-btn--sm`} disabled={busyId === request.id} onClick={() => { void decide(request.id, 'reject'); }}>
                    {busyId === request.id ? 'Отправляем…' : 'Отклонить'}
                  </button>
                  <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => { setRejectingId(null); setRejectReason(''); }}>Отмена</button>
                </div>
              </div>
            ) : (
              <div className="av-row">
                <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={busyId === request.id || !trust?.fresh} onClick={() => { void decide(request.id, 'approve'); }}>
                  Одобрить
                </button>
                <button type="button" className="av-btn av-btn--secondary av-btn--sm" disabled={busyId === request.id} onClick={() => { setRejectingId(request.id); setRejectReason(''); }}>
                  Отклонить
                </button>
              </div>
            )}
          </article>
        ))}
        {processed.length > 0 ? (
          <div className="av-card av-stack av-stack--sm">
            <h2 className="av-card__title">Последние решения</h2>
            {processed.map((request) => (
              <div key={request.id} className="av-muted av-small">
                <strong>{request.name ?? request.username ?? request.subject}</strong> · {request.kind === 'password_reset' ? 'Сброс пароля' : 'Регистрация'} · {request.status === 'Approved' ? 'Одобрена' : 'Отклонена'}{request.reason ? ` · ${request.reason}` : ''}
              </div>
            ))}
          </div>
        ) : null}
        <Notice title="Критическое действие">
          Одобрение регистрации активирует роль user; одобрение сброса пароля меняет пароль и завершает сессии пользователя. Отклонение требует причину. Бан, роли, billing и управление узлами выполняются в полном Admin.
        </Notice>
      </section>
    </main>
  );
}
