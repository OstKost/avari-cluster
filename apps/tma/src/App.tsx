import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AppShellError,
  ConfigExportSheet,
  ConnectionBanner,
  EmptyState,
  ErrorState,
  Icon,
  McpTokensCard,
  Notice,
  OperationCard,
  Sheet,
  Skeleton,
  StatusBadge,
  ThemeSwitch,
  loadClient,
  loadRuntimeConfig,
  operationLabel,
  useClientState,
  useTheme,
  errorMessage,
  profileState,
  useAsyncData,
  type LoadedClient,
  type RuntimeClientConfig,
  type ThemeName,
} from '@avari/ui-react';
import { PROTOCOL_CHOICES, isAvariError, isProtocolEnabled, protocolDisplayName, type AccessRequest, type Profile, type TrustState } from '@avari/client-sdk';
import { HeroSlider } from './HeroSlider';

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

type TmaView = 'home' | 'keys' | 'monitor';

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
      <div className="av-card av-card--glass tma-recovery-card">
        <div className="av-row av-between">
          <span className="av-brand">
            <span className="av-brand__mark" aria-hidden="true"><span className="av-brand__water" /></span>
            <span className="av-brand__text">
              <span className="av-brand__name">Avari<span className="av-brand__accent">.Keys</span></span>
              <small>Telegram Mini App</small>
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
  const [view, setView] = useState<TmaView>('home');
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
  const [filter, setFilter] = useState<'all' | 'active' | 'pending' | 'draft' | 'archived'>('all');
  const [heroIndex, setHeroIndex] = useState(0);
  const [formError, setFormError] = useState<string | null>(null);
  const [draftName, setDraftName] = useState('');
  const [draftProtocol, setDraftProtocol] = useState('AmneziaWG');
  const [draftRoute, setDraftRoute] = useState<'Direct' | 'Double Hop'>('Direct');
  const [draftServer, setDraftServer] = useState('');
  const [busy, setBusy] = useState(false);
  const [createBusy, setCreateBusy] = useState(false);
  const [displayName, setDisplayName] = useState(state.session?.name ?? '');
  const [nameBusy, setNameBusy] = useState(false);
  const [nameError, setNameError] = useState<string | null>(null);

  useEffect(() => {
    setDisplayName(state.session?.name ?? '');
  }, [state.session?.name]);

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
    const now = Date.now();
    for (const operation of state.operations) {
      if (operation.status !== 'AcceptedLocally' && operation.status !== 'Applying') continue;
      if (now - new Date(operation.updatedAt).getTime() < 1200) continue;
      void client.tracker.poll(operation.operationId).catch(() => undefined);
    }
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

  const trustedServerIds = client.snapshot.trustedNodes.map((node) => node.id);
  const fallbackServerId = trustedServerIds[0] ?? '';
  const selectedServerId = trustedServerIds.includes(draftServer) ? draftServer : fallbackServerId;
  const closeCreate = () => setCreateOpen(false);

  const openCreate = () => {
    const draft = client.tracker.getDraft('tma-create-profile');
    if (draft) {
      const draftProtocol = String(draft.payload.protocol ?? 'AmneziaWG');
      const draftServerId = String(draft.payload.serverId ?? '');
      setDraftName(String(draft.payload.name ?? ''));
      setDraftProtocol(isProtocolEnabled(draftProtocol) ? draftProtocol : 'AmneziaWG');
      setDraftRoute(draft.payload.route === 'Double Hop' ? 'Double Hop' : 'Direct');
      setDraftServer(trustedServerIds.includes(draftServerId) ? draftServerId : fallbackServerId);
    } else {
      setDraftName('');
      setDraftProtocol('AmneziaWG');
      setDraftRoute('Direct');
      setDraftServer(fallbackServerId);
    }
    setFormError(null);
    setCreateOpen(true);
  };

  const saveDraft = (patch: { name?: string; protocol?: string; route?: 'Direct' | 'Double Hop'; serverId?: string }) => {
    client.tracker.saveDraft({
      id: 'tma-create-profile',
      kind: 'self',
      action: 'self:profile:create',
      payload: {
        name: patch.name ?? draftName,
        protocol: patch.protocol ?? draftProtocol,
        route: patch.route ?? draftRoute,
        serverId: patch.serverId ?? draftServer,
      },
    });
  };

  const submitCreate = async (event: React.FormEvent) => {
    event.preventDefault();
    if (createBusy) return;
    if (!draftName.trim()) { setFormError('Укажите название ключа'); return; }
    if (!selectedServerId) { setFormError('Нет доступного доверенного сервера для создания ключа'); return; }
    setFormError(null);
    setCreateBusy(true);
    try {
      const operation = await client.api.createOwnProfile({
        name: draftName.trim(),
        protocol: draftProtocol,
        route: draftRoute,
        ownerId: selectedServerId,
        serverId: selectedServerId,
      });
      client.tracker.deleteDraft('tma-create-profile');
      closeCreate();
      setMessage(`Команда принята локально: ${operationLabel(operation.status)}. OperationID ${operation.operationId}.`);
      setOpsTick((value) => value + 1);
    } catch (error) {
      if (isAvariError(error) && error.kind === 'forbidden') {
        setFormError('Недостаточно прав для создания ключа в текущей роли.');
      } else if (isAvariError(error) && error.kind === 'unauthorized') {
        setFormError('Сессия истекла. Войдите заново — черновик формы сохранён.');
      } else {
        setFormError(errorMessage(error));
      }
    } finally {
      setCreateBusy(false);
    }
  };

  const saveDisplayName = async (event: React.FormEvent) => {
    event.preventDefault();
    if (nameBusy) return;
    setNameBusy(true);
    setNameError(null);
    setMessage(null);
    try {
      const result = await client.updateAccountName(displayName);
      setDisplayName(result.name);
      setMessage(result.name ? `Имя профиля сохранено: ${result.name}.` : 'Имя профиля очищено: показывается идентификатор учётной записи.');
    } catch (error) {
      setNameError(errorMessage(error));
    } finally {
      setNameBusy(false);
    }
  };

  const navigate = (next: TmaView) => {
    if (next === view) return;
    setView(next);
    window.scrollTo(0, 0);
  };

  const userLabel = state.session?.name?.trim() || state.session?.actorId || 'пользователь';
  return (
    <div className="tma-shell" data-tma-shell>
      <div className="tma-top-stack">
        <header className="tma-topbar">
          <a
            className="av-brand tma-brand"
            href="#home"
            aria-label="Avari Keys v2.0, личный кабинет в Telegram"
            onClick={(event) => { event.preventDefault(); navigate('home'); }}
          >
            <span className="av-brand__mark" aria-hidden="true"><span className="av-brand__water" /></span>
            <span className="av-brand__text">
              <span className="av-brand__name">Avari<span className="av-brand__accent">.Keys</span></span>
              <small>v2.0 · Mini App</small>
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

        <div hidden={view !== 'home'}>
          <HomeView
            client={client}
            state={state}
            opsTick={opsTick}
            heroIndex={heroIndex}
            setHeroIndex={setHeroIndex}
            setExportProfile={setExportProfile}
            openCreate={openCreate}
            navigate={navigate}
            setSelectedProfile={setSelectedProfile}
          />
        </div>
        <div hidden={view !== 'keys'}>
          <KeysView
            client={client}
            opsTick={opsTick}
            filter={filter}
            setFilter={setFilter}
            setExportProfile={setExportProfile}
            setSelectedProfile={setSelectedProfile}
            openCreate={openCreate}
          />
        </div>
        <div hidden={view !== 'monitor'}>
          <MonitorView client={client} opsTick={opsTick} offline={state.snapshot.state !== 'connected'} />
        </div>
      </main>

      <nav className="tma-tabbar" aria-label="Основная навигация">
        {([
          ['home', 'Обзор', 'home'],
          ['keys', 'Ключи', 'key'],
          ['monitor', 'Мониторинг', 'monitor'],
        ] as const).map(([id, label, icon]) => (
          <a key={id} href={`#${id}`} aria-current={view === id ? 'page' : undefined} onClick={(event) => { event.preventDefault(); navigate(id); }}>
            <Icon name={icon} />
            <span>{label}</span>
          </a>
        ))}
      </nav>

      <ConfigExportSheet client={client} profile={exportProfile} open={!!exportProfile} onClose={() => setExportProfile(null)} />

      <Sheet open={!!selectedProfile} onClose={() => setSelectedProfile(null)} title={selectedProfile?.name ?? 'Ключ'} subtitle={selectedProfile ? `${protocolDisplayName(selectedProfile.protocol)} · ${selectedProfile.route} · Owner ${selectedProfile.owner_id}` : undefined}>
        {selectedProfile ? (
          <>
            <div className="av-detail-grid">
              <div><span>Протокол</span><strong>{protocolDisplayName(selectedProfile.protocol)}</strong></div>
              <div><span>Маршрут</span><strong>{selectedProfile.route}</strong></div>
              <div><span>Узел-владелец</span><strong>{selectedProfile.owner_id}</strong></div>
              <div><span>Статус</span><strong><StatusBadge status={selectedProfile.status} /></strong></div>
              <div><span>Сервер</span><strong>{selectedProfile.server ?? '—'}</strong></div>
              <div><span>Трафик</span><strong>{selectedProfile.traffic ?? '—'}</strong></div>
              <div><span>Activity</span><strong>{selectedProfile.last_activity ? new Date(selectedProfile.last_activity).toLocaleString('ru-RU') : '—'}</strong></div>
              <div><span>OperationID</span><strong className="av-mono">{selectedProfile.operation_id ?? '—'}</strong></div>
            </div>
            {selectedProfile.status === 'Pending' ? (
              <Notice variant="warning" title="Ожидает узел-владелец">Команда принята локально. Отзыв или изменение профиля не считается завершённым, пока Owner и runtime не подтвердят результат.</Notice>
            ) : null}
            <Notice title="Только метаданные">Секреты выдаются только напрямую с узла-владельца при получении конфигурации.</Notice>
            <div className="av-sheet__actions">
              {selectedProfile.status === 'Applied' ? (
                <button type="button" className="av-btn av-btn--primary" onClick={() => { setSelectedProfile(null); setExportProfile(selectedProfile); }}>Получить конфигурацию</button>
              ) : null}
              <button type="button" className="av-btn av-btn--ghost" onClick={() => setSelectedProfile(null)} data-autofocus>Закрыть</button>
            </div>
          </>
        ) : null}
      </Sheet>

      <Sheet open={createOpen} onClose={closeCreate} title="Создать ключ" subtitle="Черновик сохраняется без секретов и переживает смену API Node">
        <form className="av-stack" onSubmit={submitCreate}>
          <div className="av-field">
            <label htmlFor="tma-create-name">Название</label>
            <input id="tma-create-name" className="av-input" value={draftName} onChange={(event) => { setDraftName(event.target.value); saveDraft({ name: event.target.value }); }} required data-autofocus />
          </div>
          <div className="av-field">
            <label htmlFor="tma-create-protocol">Протокол</label>
            <select id="tma-create-protocol" className="av-select" value={draftProtocol} onChange={(event) => { setDraftProtocol(event.target.value); saveDraft({ protocol: event.target.value }); }}>
              {PROTOCOL_CHOICES.map((protocol) => <option key={protocol}>{protocol}</option>)}
            </select>
          </div>
          <div className="av-field">
            <label htmlFor="tma-create-route">Маршрут</label>
            <select id="tma-create-route" className="av-select" value={draftRoute} onChange={(event) => { const route = event.target.value as 'Direct' | 'Double Hop'; setDraftRoute(route); saveDraft({ route }); }}>
              <option value="Direct">Direct</option>
              <option value="Double Hop">Double Hop</option>
            </select>
          </div>
          <div className="av-field">
            <label htmlFor="tma-create-server">Сервер (Owner)</label>
            <select id="tma-create-server" className="av-select" value={selectedServerId} onChange={(event) => { setDraftServer(event.target.value); saveDraft({ serverId: event.target.value }); }}>
              {client.snapshot.trustedNodes.map((node) => <option key={node.id} value={node.id}>{node.id}</option>)}
            </select>
          </div>
          {formError ? <Notice variant="danger" role="alert" title="Не удалось создать">{formError}</Notice> : null}
          <div className="av-sheet__actions">
            <button type="submit" className="av-btn av-btn--primary" disabled={createBusy || !client.hasPermission('self:profile:create') || !selectedServerId}>{createBusy ? 'Создаём…' : 'Создать ключ'}</button>
            <button type="button" className="av-btn av-btn--ghost" onClick={closeCreate}>Отмена</button>
          </div>
        </form>
      </Sheet>

      <Sheet open={profileSheetOpen} onClose={() => setProfileSheetOpen(false)} title="Профиль и настройки" subtitle="Только собственные ресурсы и базовый статус серверов">
        <div className="av-stack">
          <form className="av-stack av-stack--sm" onSubmit={saveDisplayName}>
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
          <div className="av-detail-grid">
            <div><span>Имя</span><strong data-testid="tma-account-name-value">{state.session?.name?.trim() || '—'}</strong></div>
            <div><span>Учётная запись</span><strong>{state.session?.actorId ?? '—'}</strong></div>
            <div><span>Роль</span><strong>{state.session?.role ?? '—'}</strong></div>
            <div><span>API Node</span><strong>{state.snapshot.selected?.id ?? '—'}</strong></div>
            <div><span>Сессия принята</span><strong>{state.sessionAccepted ? 'да' : 'нет'}</strong></div>
            <div><span>Режим</span><strong>{fixtureMode ? 'fixtures' : 'Telegram initData'}</strong></div>
            <div><span>initData signature</span><strong>{fixtureMode ? 'fixtures' : new URLSearchParams(initData).has('signature') ? 'присутствует' : 'отсутствует (fallback auth-сервис)'}</strong></div>
          </div>
          <McpTokensCard client={client} fixtureMode={fixtureMode} />
          <Notice title="Восстановление стартового URL">
            Если стартовый URL недоступен, откройте бота и отправьте /start либо используйте резервный URL из сообщения бота/оператора.
            <div className="av-row" style={{ marginTop: 8 }}>
              <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => { setProfileSheetOpen(false); setRecoverySheetOpen(true); }}>Показать инструкцию</button>
            </div>
          </Notice>
          <div className="av-field">
            <span className="av-field__label">Тема оформления</span>
            <ThemeSwitch theme={theme} onChange={setTheme} />
          </div>
          <div className="av-row">
            <button
              type="button"
              className="av-btn av-btn--secondary av-btn--sm"
              onClick={() => { void client.retryConnection().then((result) => { setMessage(result.ok ? `Связь с ${result.nodeId} подтверждена.` : result.error ?? 'Проверка не удалась'); state.refresh(); }); }}
            >
              Проверить связь
            </button>
            <button
              type="button"
              className="av-btn av-btn--secondary av-btn--sm"
              onClick={() => { void client.logout().catch(() => undefined).then(() => { state.refresh(); setProfileSheetOpen(false); setPhase('need-telegram'); }); }}
            >
              Завершить сессию
            </button>
            <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => setProfileSheetOpen(false)}>Закрыть</button>
          </div>
          <p className="av-help">Административные разделы в TMA отсутствуют. VPN-подключение не меняется при переключении API Node; переключение выполняется только после подтверждения.</p>
        </div>
      </Sheet>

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

function HomeView({
  client,
  state,
  opsTick,
  heroIndex,
  setHeroIndex,
  setExportProfile,
  openCreate,
  navigate,
  setSelectedProfile,
}: {
  client: LoadedClient['client'];
  state: ReturnType<typeof useClientState>;
  opsTick: number;
  heroIndex: number;
  setHeroIndex: (index: number) => void;
  setExportProfile: (profile: Profile | null) => void;
  openCreate: () => void;
  navigate: (view: TmaView) => void;
  setSelectedProfile: (profile: Profile | null) => void;
}) {
  const profiles = useAsyncData(() => client.api.listOwnProfiles(), [client, opsTick]);
  const availability = useAsyncData(() => client.api.getOwnAvailability(), [client, opsTick]);
  const active = useMemo(() => (profiles.data?.profiles ?? []).filter((profile) => profile.status === 'Applied'), [profiles.data]);
  const pending = (profiles.data?.profiles ?? []).filter((profile) => profile.status === 'Pending');
  const current = active.length > 0 ? active[Math.min(heroIndex, active.length - 1)]! : null;
  const recentOps = state.operations.slice(0, 3);
  return (
    <section className="tma-view" aria-labelledby="tma-home-title" data-testid="tma-home">
      <div className="tma-view-head">
        <div>
          <p className="av-eyebrow" style={{ marginBottom: 6 }}>Обзор</p>
          <h1 id="tma-home-title">Собственные ключи</h1>
          <p>Ключи, конфигурация с узла-владельца и базовый мониторинг. Управление кластером остаётся в Admin.</p>
        </div>
        <span className="av-badge av-badge--success" style={{ marginTop: 4 }}><span className="av-badge__dot" aria-hidden="true" />Доступ активен</span>
      </div>
      {state.snapshot.state !== 'connected' ? (
        <Notice variant="warning" role="status" title="Данные могут быть устаревшими">
          Связь с API Node потеряна. Сохранённые данные не выдаются за актуальные; VPN-подключение не прерывается.
        </Notice>
      ) : null}
      {profiles.loading && !profiles.data ? <Skeleton label="Загрузка ключей" /> : null}
      {profiles.error ? <ErrorState title="Не удалось загрузить ключи" error={errorMessage(profiles.error)} retry={profiles.reload} /> : null}
      {current ? (
        <HeroSlider
          profiles={active}
          index={heroIndex}
          onIndexChange={setHeroIndex}
          onExport={setExportProfile}
          onCreate={openCreate}
        />
      ) : !profiles.loading && !profiles.error ? (
        <EmptyState icon="key" title="В этом разделе пока нет ключей" text="Создайте собственный ключ, чтобы получить конфигурацию с узла-владельца." action={<button type="button" className="av-btn av-btn--primary av-btn--sm" onClick={openCreate}>Создать ключ</button>} />
      ) : null}

      {recentOps.length > 0 ? (
        <section className="tma-card-list">
          <div className="av-row av-between">
            <h2 className="av-card__title">Операции</h2>
            <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => navigate('keys')}>К ключам</button>
          </div>
          {recentOps.map((operation) => <OperationCard key={operation.operationId} client={client} operation={operation} />)}
        </section>
      ) : null}

      {pending.length > 0 ? (
        <section className="av-card tma-card tma-card-list">
          <h2 className="av-card__title">Ожидают узел-владелец</h2>
          {pending.map((profile) => (
            <div key={profile.id} className="tma-meta-row">
              <div><strong>{profile.name}</strong><div className="av-muted av-small">Команда принята локально · {profile.operation_id ?? '—'}</div></div>
              <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => setSelectedProfile(profile)}>Проверить</button>
            </div>
          ))}
        </section>
      ) : null}

      <section className="av-card tma-card tma-monitor-card" aria-labelledby="tma-monitor-preview-title">
        <div className="av-card__head" style={{ marginBottom: 0 }}>
          <div><h2 className="av-card__title" id="tma-monitor-preview-title">Ваши серверы</h2><p className="av-card__sub">Базовый статус доступности</p></div>
          <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => navigate('monitor')}>Открыть</button>
        </div>
        {availability.data ? (
          <>
            <div className="tma-meta-row"><span>Доступно {availability.data.servers.filter((server) => server.status === 'Available').length} из {availability.data.servers.length}</span><span className="av-badge av-badge--info">{availability.data.stale || state.snapshot.state !== 'connected' ? 'устаревшие данные' : 'актуально'}</span></div>
            <p className="av-muted av-small">Проверено {new Date(availability.data.checked_at).toLocaleTimeString('ru-RU')} · источник {availability.data.servers[0]?.source ?? '—'}</p>
          </>
        ) : <Skeleton label="Загрузка доступности" />}
      </section>
    </section>
  );
}

function KeysView({
  client,
  opsTick,
  filter,
  setFilter,
  setExportProfile,
  setSelectedProfile,
  openCreate,
}: {
  client: LoadedClient['client'];
  opsTick: number;
  filter: 'all' | 'active' | 'pending' | 'draft' | 'archived';
  setFilter: (filter: 'all' | 'active' | 'pending' | 'draft' | 'archived') => void;
  setExportProfile: (profile: Profile | null) => void;
  setSelectedProfile: (profile: Profile | null) => void;
  openCreate: () => void;
}) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.listOwnProfiles(), [client, opsTick]);
  const profiles = data?.profiles ?? [];
  const filtered = profiles.filter((profile) => filter === 'all' || profileState(profile) === filter);
  const counts = {
    all: profiles.length,
    active: profiles.filter((p) => profileState(p) === 'active').length,
    pending: profiles.filter((p) => profileState(p) === 'pending').length,
    draft: profiles.filter((p) => profileState(p) === 'draft').length,
    archived: profiles.filter((p) => profileState(p) === 'archived').length,
  };
  return (
    <section className="tma-view" aria-labelledby="tma-keys-title" data-testid="tma-keys">
      <div className="tma-view-head">
        <div>
          <p className="av-eyebrow" style={{ marginBottom: 6 }}>Ключи</p>
          <h1 id="tma-keys-title">Мои ключи</h1>
          <p>Только собственные профили. Чужие профили отклоняются сервером.</p>
        </div>
        <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={!client.hasPermission('self:profile:create')} onClick={openCreate}>
          <Icon name="plus" className="av-icon--sm" /> Создать ключ
        </button>
      </div>
      <div className="av-tabs tma-tabs" role="tablist" aria-label="Фильтр ключей">
        {([
          ['all', 'Все', counts.all],
          ['active', 'Активные', counts.active],
          ['pending', 'Ожидают', counts.pending],
          ['draft', 'Черновик', counts.draft],
          ['archived', 'Архив', counts.archived],
        ] as const).map(([id, label, count]) => (
          <button key={id} type="button" role="tab" aria-selected={filter === id} className={`av-tab ${filter === id ? 'is-active' : ''}`.trim()} onClick={() => setFilter(id)}>
            {label}<span className="av-tab__count">{count}</span>
          </button>
        ))}
      </div>
      {error ? <ErrorState title="Не удалось загрузить ключи" error={errorMessage(error)} retry={reload} /> : null}
      {loading && !data ? <Skeleton label="Загрузка ключей" /> : null}
      {data && filtered.length === 0 ? (
        <EmptyState
          icon="key"
          title={profiles.length === 0 ? 'В этом разделе пока нет ключей' : 'По выбранному фильтру ключей нет'}
          action={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => setFilter('all')}>Показать все</button>}
        />
      ) : null}
      <div className="tma-card-list">
        {filtered.map((profile) => {
          const stateName = profileState(profile);
          return (
            <article key={profile.id} className="av-key-card" data-key-state={stateName} data-testid={`tma-profile-${profile.id}`}>
              <div className="av-key-card__head">
                <div className="av-key-card__device">
                  <span className="av-key-card__icon" aria-hidden="true"><Icon name="laptop" /></span>
                  <div>
                    <h3>{profile.name}</h3>
                    <p>{protocolDisplayName(profile.protocol)} · {profile.route} · Owner {profile.owner_id}</p>
                  </div>
                </div>
                <StatusBadge status={profile.status} />
              </div>
              <div className="av-key-card__meta">
                <div><span>Сервер</span><strong>{profile.server ?? '—'}</strong></div>
                <div><span>Трафик</span><strong>{profile.traffic ?? '—'}</strong></div>
                <div><span>Обновлено</span><strong>{profile.updated_at ? new Date(profile.updated_at).toLocaleDateString('ru-RU') : '—'}</strong></div>
              </div>
              {profile.status === 'Draft' ? <Notice variant="info" title="Черновик · ожидает одобрения">Конфигурация недоступна до одобрения.</Notice> : null}
              {profile.status === 'Pending' ? <Notice variant="warning" title="Ожидает узел-владелец">Команда принята локально. Проверьте статус после подтверждения Owner.</Notice> : null}
              {stateName === 'archived' ? <p className="av-key-card__note"><Icon name="archive" className="av-icon--sm" /><span>Архив · восстановление и конфигурация недоступны.</span></p> : null}
              <div className="av-key-card__actions tma-key-actions">
                {stateName === 'active' ? <button type="button" className="av-btn av-btn--primary av-btn--sm" onClick={() => setExportProfile(profile)}>Конфигурация</button> : null}
                <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => setSelectedProfile(profile)}>{stateName === 'pending' ? 'Проверить статус' : 'Открыть'}</button>
              </div>
            </article>
          );
        })}
      </div>
    </section>
  );
}

function MonitorView({ client, opsTick, offline }: { client: LoadedClient['client']; opsTick: number; offline: boolean }) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.getOwnAvailability(), [client, opsTick]);
  return (
    <section className="tma-view" aria-labelledby="tma-monitor-title" data-testid="tma-monitor">
      <div className="tma-view-head">
        <div>
          <p className="av-eyebrow" style={{ marginBottom: 6 }}>Мониторинг</p>
          <h1 id="tma-monitor-title">Доступность серверов</h1>
          <p>Базовый статус и время проверки. Полная диагностика — в Admin.</p>
        </div>
        <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>
          {loading ? 'Проверяю…' : 'Обновить'}
        </button>
      </div>
      {offline || data?.stale ? (
        <Notice variant="warning" role="status" title="Данные могут быть устаревшими" testId="tma-monitor-stale">
          Нет связи с API. Показаны последние сохранённые данные{data?.checked_at ? ` · ${new Date(data.checked_at).toLocaleString('ru-RU')}` : ''}; обновление не выдаёт их за актуальные.
        </Notice>
      ) : null}
      {error ? <ErrorState title="Не удалось получить доступность" error={errorMessage(error)} retry={reload} /> : null}
      {loading && !data ? <Skeleton label="Загрузка доступности" /> : null}
      {data ? (
        <section className="av-card tma-card tma-monitor-card">
          <div className="av-card__head" style={{ marginBottom: 0 }}>
            <div><h2 className="av-card__title">Ваши серверы</h2><p className="av-card__sub">Проверено {new Date(data.checked_at).toLocaleTimeString('ru-RU')}</p></div>
            <span className="av-badge av-badge--info">{data.servers.filter((server) => server.status === 'Available').length} из {data.servers.length}</span>
          </div>
          <div className="tma-monitor-list">
            {data.servers.map((server) => (
              <div key={server.id} className="tma-meta-row">
                <div>
                  <strong>{server.name} · {server.country ?? '—'}</strong>
                  <div className="av-muted av-small">{server.exit ?? server.id} · {server.source ?? '—'} · {server.at ? new Date(server.at).toLocaleTimeString('ru-RU') : '—'}</div>
                  {server.reason ? <div className="av-muted av-small">{server.reason}</div> : null}
                </div>
                <StatusBadge status={server.status} />
              </div>
            ))}
          </div>
        </section>
      ) : null}
      <Notice title="Без административных действий">В TMA нет управления каскадами, ролями или чужими профилями. При недоступности API Node переключение выполняется только после подтверждения.</Notice>
    </section>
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
