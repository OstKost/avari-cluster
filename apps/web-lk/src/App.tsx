import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  APP_VERSION_LABEL,
  AppShellError,
  ConfigExportSheet,
  ConnectionBanner,
  EmptyState,
  ErrorState,
  Icon,
  LoginScreen,
  McpTokensCard,
  Notice,
  Sheet,
  Skeleton,
  StatusBadge,
  ThemeSwitch,
  loadClient,
  useClientState,
  useTheme,
  errorMessage,
  useAsyncData,
  type LoadedClient,
  type ThemeName,
} from '@avari/ui-react';
import {
  generateClientKeyName,
  isAvariError,
  isProtocolEnabled,
  protocolDisplayName,
  type NodeSelectorSnapshot,
  type OwnAvailabilityServer,
  type Profile,
} from '@avari/client-sdk';
import { BillingSection } from './BillingSection';
import { TelegramLinkCard } from './TelegramLinkCard';

type LkSection = 'keys' | 'architecture' | 'billing' | 'settings';
type Route = 'Direct' | 'Double Hop';

const SECTIONS: { id: LkSection; label: string; icon: 'key' | 'server' | 'wallet' | 'sliders' }[] = [
  { id: 'keys', label: 'Ключи', icon: 'key' },
  { id: 'architecture', label: 'Архитектура', icon: 'server' },
  { id: 'billing', label: 'Оплата', icon: 'wallet' },
  { id: 'settings', label: 'Профиль', icon: 'sliders' },
];

function readSection(): LkSection {
  const hash = (typeof location !== 'undefined' ? location.hash : '').replace(/^#\/?/, '');
  return SECTIONS.some((item) => item.id === hash) ? (hash as LkSection) : 'keys';
}

function formatDateTime(value?: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString('ru-RU');
}

function keyStatusLabel(status: string): string | undefined {
  switch (status) {
    case 'Applied':
      return 'Работает';
    case 'Pending':
    case 'Applying':
      return 'Настраивается';
    case 'Draft':
      return 'На проверке у администратора';
    case 'Revoked':
    case 'Blocked':
      return 'Отключён';
    default:
      return undefined;
  }
}

function keyState(profile: Profile): 'active' | 'pending' | 'draft' | 'archived' {
  const status = profile.status as string;
  if (status === 'Draft') return 'draft';
  if (status === 'Pending' || status === 'Applying') return 'pending';
  if (status === 'Revoked' || status === 'Blocked') return 'archived';
  return 'active';
}

function routeLabel(route: string): string {
  return route === 'Double Hop' ? 'Каскад' : 'Прямой';
}

function routeExplanation(route: Route): string {
  return route === 'Double Hop'
    ? 'Трафик проходит цепочкой через два сервера.'
    : 'Трафик идёт напрямую через выбранный сервер.';
}

function availabilityStatusLabel(status: string): string {
  switch (status) {
    case 'Available':
      return 'Доступен';
    case 'Checking':
      return 'Проверка';
    case 'Unavailable':
      return 'Недоступен';
    default:
      return status;
  }
}

function displayProtocols(protocols: readonly string[] | undefined): string[] {
  const labels: string[] = [];
  for (const raw of protocols ?? []) {
    if (typeof raw !== 'string' || !raw.trim()) continue;
    const label = protocolDisplayName(raw);
    if (label && !labels.includes(label)) labels.push(label);
  }
  return labels;
}

function enabledServerProtocols(server: OwnAvailabilityServer): string[] {
  return displayProtocols(server.protocols).filter((label) => isProtocolEnabled(label));
}

function pickPreferredProtocol(protocols: readonly string[]): string {
  if (protocols.includes('AmneziaWG')) return 'AmneziaWG';
  return protocols[0] ?? '';
}

function serverSupportsRoute(server: OwnAvailabilityServer, route: Route): boolean {
  if (route === 'Double Hop') return server.supports_double_hop === true;
  return server.supports_direct !== false;
}

function isServerSelectable(server: OwnAvailabilityServer, route: Route): boolean {
  if (server.status !== 'Available') return false;
  if (!serverSupportsRoute(server, route)) return false;
  return enabledServerProtocols(server).length > 0;
}

function selectableServersFor(servers: OwnAvailabilityServer[], route: Route): OwnAvailabilityServer[] {
  return servers.filter((server) => isServerSelectable(server, route));
}

function serverDisabledReason(server: OwnAvailabilityServer, route: Route): string {
  if (server.status === 'Checking') return 'Проверка';
  if (server.status !== 'Available') return server.reason?.trim() || 'Недоступен';
  if (!serverSupportsRoute(server, route)) {
    return route === 'Double Hop' ? 'Не поддерживает каскад' : 'Не поддерживает прямое подключение';
  }
  if (enabledServerProtocols(server).length === 0) return 'Нет доступных протоколов';
  return '';
}

function groupServersByCountry(servers: OwnAvailabilityServer[]): { country: string; servers: OwnAvailabilityServer[] }[] {
  const grouped = new Map<string, OwnAvailabilityServer[]>();
  for (const server of servers) {
    const country = server.country?.trim() || 'Другие серверы';
    const list = grouped.get(country) ?? [];
    list.push(server);
    grouped.set(country, list);
  }
  return [...grouped.entries()].map(([country, list]) => ({ country, servers: list }));
}

function resolveProfileServer(profile: Profile, servers: OwnAvailabilityServer[]): OwnAvailabilityServer | undefined {
  if (profile.server_id) return servers.find((server) => server.id === profile.server_id);
  const label = profile.server;
  if (!label) return undefined;
  return servers.find((server) => (
    label === server.name
    || label === `${server.name} · ${server.country ?? ''}`
    || (server.country ? label === `${server.name} · ${server.country}` : false)
    || label.startsWith(`${server.name} · `)
  ));
}

function profileServerLabel(profile: Profile, servers: OwnAvailabilityServer[]): string {
  const resolved = resolveProfileServer(profile, servers);
  if (resolved) return [resolved.name || resolved.id, resolved.country].filter(Boolean).join(' · ');
  return profile.server || profile.server_id || '—';
}

function generatedNameForProfile(profile: Profile, servers: OwnAvailabilityServer[], userName: string): string {
  const resolved = resolveProfileServer(profile, servers);
  const serverName = resolved?.name || profile.server_id || '';
  const serverCountry = resolved?.country ?? '';
  return generateClientKeyName({
    userName,
    route: profile.route === 'Double Hop' ? 'Double Hop' : 'Direct',
    protocol: profile.protocol,
    serverName,
    serverCountry,
  });
}

export function App() {
  const [loaded, setLoaded] = useState<LoadedClient | null>(null);
  const [theme, setTheme] = useTheme();
  useEffect(() => {
    let active = true;
    loadClient().then((result) => { if (active) setLoaded(result); });
    return () => { active = false; };
  }, []);
  if (!loaded) return <div className="lk-loading"><Skeleton label="Загрузка личного кабинета" /></div>;
  if (loaded.configError) return <AppShellError message={loaded.configError} onRetry={() => location.reload()} />;
  return <LkWorkspace loaded={loaded} theme={theme} setTheme={setTheme} />;
}

function LkWorkspace({ loaded, theme, setTheme }: { loaded: LoadedClient; theme: ThemeName; setTheme: (theme: ThemeName) => void }) {
  const { client, fixtureMode } = loaded;
  const passkeyEnabled = !!loaded.runtimeConfig?.passkeyEnabled;
  const state = useClientState(client);
  const [section, setSection] = useState<LkSection>(readSection);
  const [authError, setAuthError] = useState<string | null>(null);
  const [loginNotice, setLoginNotice] = useState<string | null>(null);
  const [keysTick, setKeysTick] = useState(0);
  const [message, setMessage] = useState<string | null>(null);
  const [exportProfile, setExportProfile] = useState<Profile | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [selectedProfile, setSelectedProfile] = useState<Profile | null>(null);

  const session = state.session;
  const profileName = session?.name?.trim() || session?.actorId || 'U';
  const isUser = session?.role === 'user';
  const authenticated = state.sessionAccepted && isUser;

  useEffect(() => {
    const onHash = () => setSection(readSection());
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  const navigate = useCallback((next: LkSection) => {
    setSection(next);
    if (location.hash !== `#${next}`) history.replaceState(null, '', `#${next}`);
  }, []);

  const closeCreate = useCallback(() => setCreateOpen(false), []);
  const { refresh: refreshClientState } = state;
  const refreshSession = useCallback(async () => {
    const selected = client.snapshot.selected;
    if (!selected) return;
    await client.auth.loadSessionInfo(selected.id).catch(() => null);
    refreshClientState();
  }, [client, refreshClientState]);

  const handleLoginSuccess = useCallback(async () => {
    setAuthError(null);
    setLoginNotice(null);
    const next = client.auth.session;
    if (!next || next.role !== 'user') {
      await client.logout().catch(() => undefined);
      setAuthError('Для личного кабинета требуется пользовательская роль user. Административный контур доступен в Admin.');
      state.refresh();
      return;
    }
    state.refresh();
    const resumed = await client.resumePendingOperations().catch(() => []);
    if (resumed.length > 0) {
      setMessage(`Незавершённые действия продолжены: ${resumed.length}.`);
      setKeysTick((value) => value + 1);
    }
  }, [client, state]);

  if (!authenticated || !session) {
    const notice = loginNotice ?? undefined;
    return (
      <>
        {authError ? <div className="login-shell"><Notice variant="danger" role="alert" title="Доступ ограничен">{authError}</Notice></div> : null}
        <LoginScreen client={client} audience="web-lk" fixtureMode={fixtureMode} notice={notice} allowRegistration telegramBotUsername={loaded.runtimeConfig?.telegramBotUsername} onSuccess={() => { void handleLoginSuccess(); }} />
      </>
    );
  }

  const currentSection = SECTIONS.find((item) => item.id === section) ?? SECTIONS[0]!;
  const offline = state.snapshot.state !== 'connected';

  return (
    <div className="lk-shell" data-lk-shell>
      <aside className="lk-sidebar" aria-label="Личный кабинет">
        <div className="lk-sidebar__top">
          <a className="av-brand" href="#keys" aria-label="Avari Keys, личный кабинет" onClick={(event) => { event.preventDefault(); navigate('keys'); }}>
            <span className="av-brand__mark" aria-hidden="true"><span className="av-brand__water" /></span>
            <span className="av-brand__text">
              <span className="av-brand__name">Avari<span className="av-brand__accent">.Keys</span></span>
              <small>{APP_VERSION_LABEL} · Личный кабинет</small>
            </span>
          </a>
        </div>
        <div className="lk-profile">
          <span className="av-avatar" aria-hidden="true">{profileName.slice(0, 1).toUpperCase()}</span>
          <div className="lk-profile__info">
            <div className="lk-profile__name" title={session.actorId} data-testid="lk-profile-name">{profileName}</div>
            <div className="lk-profile__meta">
              <span className="lk-profile__handle">Личный кабинет</span>
            </div>
          </div>
        </div>
        <nav className="av-nav" aria-label="Разделы личного кабинета">
          {SECTIONS.map((item) => (
            <a
              key={item.id}
              className="av-nav__item"
              href={`#${item.id}`}
              aria-current={section === item.id ? 'page' : undefined}
              onClick={(event) => { event.preventDefault(); navigate(item.id); }}
            >
              <span className="av-nav-icon" aria-hidden="true"><Icon name={item.icon} /></span>
              <span>{item.label}</span>
            </a>
          ))}
        </nav>
        <div className="lk-sidebar__spacer" />
        <div className="lk-sidebar__footer">
          <ThemeSwitch theme={theme} onChange={setTheme} />
          {fixtureMode ? <p className="av-note">Демо-данные</p> : null}
        </div>
      </aside>

      <div className="lk-content">
        <header className="lk-topbar">
          <div className="lk-topbar__brand av-brand" aria-hidden="true">
            <span className="av-brand__mark"><span className="av-brand__water" /></span>
            <span className="av-brand__text">
              <span className="av-brand__name">Avari<span className="av-brand__accent">.Keys</span></span>
              <small>{APP_VERSION_LABEL} · Личный кабинет</small>
            </span>
          </div>
          <div className="lk-topbar__title">Личный кабинет <span className="av-muted">/ {currentSection.label}</span></div>
          <div className="lk-topbar__actions">
            {fixtureMode ? <span className="av-badge av-badge--warning">Демо</span> : null}
            <span className="av-avatar av-avatar--sm" aria-hidden="true">{profileName.slice(0, 1).toUpperCase()}</span>
          </div>
        </header>

        <div className="lk-banner-slot">
          <ConnectionBanner
            client={client}
            snapshot={state.snapshot}
            sessionAccepted={state.sessionAccepted}
            onLoginRequired={() => { setLoginNotice('Сессия не принята. Черновик и операции сохранены.'); state.refresh(); }}
          />
        </div>
        {message ? (
          <div role="status" className="lk-draft-banner">
            <Notice variant="info" title="Готово" actions={<button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => setMessage(null)}>Скрыть</button>}>{message}</Notice>
          </div>
        ) : null}

        <main className="lk-grid">
          <div className="lk-feed">
            {section === 'keys' ? (
              <KeysSection
                client={client}
                refreshTick={keysTick}
                offline={offline}
                userName={profileName}
                setExportProfile={setExportProfile}
                setSelectedProfile={setSelectedProfile}
                openCreate={() => setCreateOpen(true)}
                refreshSession={refreshSession}
              />
            ) : null}
            {section === 'architecture' ? <ArchitectureSection client={client} offline={offline} /> : null}
            {section === 'billing' ? <BillingSection client={client} /> : null}
            {section === 'settings' ? (
              <SettingsSection
                client={client}
                theme={theme}
                setTheme={setTheme}
                snapshot={state.snapshot}
                refresh={state.refresh}
                onLogout={async () => { await client.logout().catch(() => undefined); state.refresh(); }}
                fixtureMode={fixtureMode}
                passkeyEnabled={passkeyEnabled}
                telegramBotUsername={loaded.runtimeConfig?.telegramBotUsername}
              />
            ) : null}
          </div>
        </main>
      </div>

      <nav className="lk-bottom-nav lk-mobile-nav" aria-label="Нижняя навигация">
        {SECTIONS.map((item) => (
          <a key={item.id} href={`#${item.id}`} aria-current={section === item.id ? 'page' : undefined} onClick={(event) => { event.preventDefault(); navigate(item.id); }}>
            <Icon name={item.icon} />
            <span>{item.label}</span>
          </a>
        ))}
      </nav>

      <ConfigExportSheet client={client} profile={exportProfile} open={!!exportProfile} onClose={() => setExportProfile(null)} />

      {createOpen ? (
        <CreateKeySheet
          client={client}
          userName={profileName}
          refreshSession={refreshSession}
          onClose={closeCreate}
          onCreated={() => {
            closeCreate();
            setKeysTick((value) => value + 1);
            setMessage('Ключ создан. Настраивается…');
          }}
        />
      ) : null}

      <Sheet
        open={!!selectedProfile}
        onClose={() => setSelectedProfile(null)}
        title="Подробности"
        subtitle={selectedProfile?.name}
      >
        {selectedProfile ? (
          <>
            <div className="av-detail-grid">
              <div><span>Протокол</span><strong>{protocolDisplayName(selectedProfile.protocol)}</strong></div>
              <div><span>Тип подключения</span><strong>{routeLabel(selectedProfile.route)}</strong></div>
              <div><span>Статус</span><strong><StatusBadge status={selectedProfile.status} label={keyStatusLabel(selectedProfile.status)} /></strong></div>
              <div><span>Сервер</span><strong>{selectedProfile.server || selectedProfile.server_id || '—'}</strong></div>
              <div><span>Трафик</span><strong>{selectedProfile.traffic ?? '—'}</strong></div>
              <div><span>Обновлено</span><strong>{formatDateTime(selectedProfile.updated_at)}</strong></div>
              <div><span>Owner</span><strong>{selectedProfile.owner_id}</strong></div>
              <div><span>OperationID</span><strong className="av-mono">{selectedProfile.operation_id ?? '—'}</strong></div>
              <div><span>API Node</span><strong>{session.nodeId}</strong></div>
            </div>
            <Notice title="Только метаданные">Секреты не показываются здесь. Конфигурация запрашивается напрямую с узла-владельца.</Notice>
            <div className="av-sheet__actions">
              <button type="button" className="av-btn av-btn--ghost" onClick={() => setSelectedProfile(null)} data-autofocus>Закрыть</button>
            </div>
          </>
        ) : null}
      </Sheet>
    </div>
  );
}

function useOwnProfiles(client: LoadedClient['client'], refreshTick: number) {
  return useAsyncData(() => client.api.listOwnProfiles(), [client, refreshTick]);
}

function ProfilesLoadNotice({
  error,
  reload,
  refreshSession,
  title,
}: {
  error: unknown;
  reload: () => void;
  refreshSession: () => Promise<void>;
  title: string;
}) {
  if (isAvariError(error) && (error.kind === 'forbidden' || error.kind === 'unauthorized')) {
    const expired = error.kind === 'unauthorized';
    return (
      <Notice
        variant="danger"
        role="alert"
        title={expired ? 'Сессия истекла' : 'Нет доступа к списку ключей'}
        testId="profiles-access-error"
        actions={(
          <>
            <button
              type="button"
              className="av-btn av-btn--secondary av-btn--sm"
              onClick={() => { void refreshSession().then(reload); }}
            >
              Проверить сессию
            </button>
            <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={reload}>Повторить</button>
          </>
        )}
      >
        {expired
          ? 'Требуется повторный вход. Черновик формы и незавершённые операции сохранены.'
          : 'У текущей роли нет права self:profile:read или сессия не обновилась. Проверьте сессию; если доступ не вернулся, войдите заново.'}
      </Notice>
    );
  }
  return <ErrorState title={title} error={errorMessage(error)} retry={reload} />;
}

interface KeysSectionProps {
  client: LoadedClient['client'];
  refreshTick: number;
  offline: boolean;
  userName: string;
  setExportProfile: (profile: Profile | null) => void;
  setSelectedProfile: (profile: Profile | null) => void;
  openCreate: () => void;
  refreshSession: () => Promise<void>;
}

function KeysSection({
  client,
  refreshTick,
  offline,
  userName,
  setExportProfile,
  setSelectedProfile,
  openCreate,
  refreshSession,
}: KeysSectionProps) {
  const { loading, data, error, reload } = useOwnProfiles(client, refreshTick);
  const availabilityState = useAsyncData(() => client.api.getOwnAvailability(), [client, refreshTick]);
  const [search, setSearch] = useState('');
  const [archiveOpen, setArchiveOpen] = useState(false);
  const profiles = data?.profiles ?? [];
  const servers = availabilityState.data?.servers ?? [];
  const pendingKey = profiles
    .filter((profile) => keyState(profile) === 'pending' && profile.operation_id)
    .map((profile) => `${profile.id}:${profile.operation_id}`)
    .join('|');

  useEffect(() => {
    if (!pendingKey) return;
    let active = true;
    const poll = async () => {
      const entries = pendingKey.split('|').filter(Boolean);
      await Promise.all(entries.map((entry) => {
        const operationId = entry.slice(entry.indexOf(':') + 1);
        return operationId ? client.tracker.poll(operationId).catch(() => undefined) : Promise.resolve();
      }));
      if (active) reload();
    };
    void poll();
    const timer = window.setInterval(() => { void poll(); }, 2000);
    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, [client, pendingKey, reload]);

  const query = search.trim().toLowerCase();
  const matchesSearch = (profile: Profile): boolean => {
    if (!query) return true;
    const haystack = [
      profile.name,
      generatedNameForProfile(profile, servers, userName),
      protocolDisplayName(profile.protocol),
      routeLabel(profile.route),
      profileServerLabel(profile, servers),
    ].join(' ').toLowerCase();
    return haystack.includes(query);
  };
  const archived = profiles.filter((profile) => keyState(profile) === 'archived');
  const mainProfiles = profiles.filter((profile) => keyState(profile) !== 'archived');
  const visibleMain = mainProfiles.filter(matchesSearch);
  const visibleArchived = archived.filter(matchesSearch);
  const showSearch = profiles.length > 5;

  const renderCard = (profile: Profile) => {
    const status = profile.status as string;
    const stateName = keyState(profile);
    const generatedName = generatedNameForProfile(profile, servers, userName);
    const serverLabel = profileServerLabel(profile, servers);
    return (
      <article key={profile.id} className="av-key-card" data-key-state={stateName} data-testid={`lk-profile-${profile.id}`}>
        <div className="av-key-card__head">
          <div className="av-key-card__device">
            <span className="av-key-card__icon" aria-hidden="true"><Icon name="key" /></span>
            <div>
              <h3>{profile.name}</h3>
              {generatedName ? <p className="lk-key-card__keyname" data-testid={`lk-key-name-${profile.id}`}>{generatedName}</p> : null}
            </div>
          </div>
          <StatusBadge status={profile.status} label={keyStatusLabel(profile.status)} />
        </div>
        <div className="av-key-card__meta">
          <div><span>Протокол</span><strong>{protocolDisplayName(profile.protocol)}</strong></div>
          <div><span>Тип подключения</span><strong>{routeLabel(profile.route)}</strong></div>
          <div><span>Сервер</span><strong>{serverLabel}</strong></div>
        </div>
        {stateName === 'pending' ? (
          <p className="av-key-card__note" role="status"><Icon name="clock" className="av-icon--sm" /><span>Настраивается… Статус обновится автоматически.</span></p>
        ) : null}
        {stateName === 'draft' ? (
          <p className="av-key-card__note"><Icon name="clock" className="av-icon--sm" /><span>На проверке у администратора. Ключ станет доступен после одобрения.</span></p>
        ) : null}
        {stateName === 'archived' ? (
          <p className="av-key-card__note">
            <Icon name="archive" className="av-icon--sm" />
            <span>Отключён{profile.updated_at ? ` ${new Date(profile.updated_at).toLocaleDateString('ru-RU')}` : ''}. Восстановление и подключение недоступны.</span>
          </p>
        ) : null}
        <div className="av-key-card__actions">
          {status === 'Applied' ? (
            <button type="button" className="av-btn av-btn--primary av-btn--sm" onClick={() => setExportProfile(profile)}>Подключиться</button>
          ) : null}
          <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => setSelectedProfile(profile)}>Открыть</button>
        </div>
      </article>
    );
  };

  return (
    <div className="lk-page-stack" aria-labelledby="lk-keys-title">
      <div className="lk-section-head">
        <div>
          <h1 id="lk-keys-title">Ключи</h1>
          <p className="av-muted">Ваши ключи и подключения.</p>
        </div>
        <div className="av-row">
          <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={reload} disabled={loading}>
            {loading ? 'Обновляем…' : 'Обновить'}
          </button>
          <button
            type="button"
            className="av-btn av-btn--primary av-btn--sm"
            disabled={!client.hasPermission('self:profile:create')}
            onClick={openCreate}
          >
            <Icon name="plus" className="av-icon--sm" /> Создать ключ
          </button>
        </div>
      </div>

      {offline || data?.stale ? (
        <Notice variant="warning" role="status" title="Данные могут быть устаревшими">
          Нет связи с сервером. Показаны последние сохранённые данные{data?.synced_at ? ` на ${new Date(data.synced_at).toLocaleTimeString('ru-RU')}` : ''}.
        </Notice>
      ) : null}

      {error ? <ProfilesLoadNotice error={error} reload={reload} refreshSession={refreshSession} title="Не удалось загрузить ключи" /> : null}
      {loading && !data ? <Skeleton label="Загрузка ключей" /> : null}

      {showSearch ? (
        <div className="lk-toolbar">
          <div className="av-field lk-filter">
            <label htmlFor="lk-search">Поиск</label>
            <input
              id="lk-search"
              className="av-input"
              type="search"
              placeholder="Название, протокол или сервер"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
            />
          </div>
        </div>
      ) : null}

      {data && profiles.length === 0 ? (
        <EmptyState
          icon="key"
          title="Ключей пока нет"
          text="Нажмите «Создать ключ», чтобы добавить первый ключ."
        />
      ) : null}

      {data && profiles.length > 0 && visibleMain.length === 0 ? (
        <EmptyState
          icon="key"
          title={query ? 'Ничего не найдено' : 'Активных ключей нет'}
          text={query ? 'Измените запрос или сбросьте поиск.' : 'Все ключи находятся в архиве.'}
          action={query ? <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => setSearch('')}>Сбросить поиск</button> : undefined}
        />
      ) : null}

      {visibleMain.length > 0 ? <div className="lk-keys-list">{visibleMain.map(renderCard)}</div> : null}

      {archived.length > 0 ? (
        <div className="lk-archive">
          <button
            type="button"
            className="av-btn av-btn--ghost av-btn--sm lk-archive__toggle"
            aria-expanded={archiveOpen}
            aria-controls="lk-archive-list"
            onClick={() => setArchiveOpen((open) => !open)}
            data-testid="lk-archive-toggle"
          >
            <Icon name="archive" className="av-icon--sm" />
            {archiveOpen ? 'Скрыть архив' : 'Показать архив'} ({archived.length})
          </button>
          {archiveOpen ? (
            <div className="lk-keys-list" id="lk-archive-list" data-testid="lk-archive-list">
              {visibleArchived.length > 0 ? visibleArchived.map(renderCard) : (
                <p className="av-muted av-small">В архиве ничего не найдено.</p>
              )}
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}

function ArchitectureSection({ client, offline }: { client: LoadedClient['client']; offline: boolean }) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.getOwnAvailability(), [client]);
  const servers = useMemo(() => data?.servers ?? [], [data]);
  const groups = useMemo(() => groupServersByCountry(servers), [servers]);
  const availableCount = servers.filter((server) => server.status === 'Available').length;

  return (
    <div className="lk-page-stack" aria-labelledby="lk-architecture-title">
      <div className="lk-section-head">
        <div>
          <h1 id="lk-architecture-title">Архитектура</h1>
          <p className="av-muted">Серверы кластера, доступность и протоколы.</p>
        </div>
        <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>
          {loading ? 'Обновляем…' : 'Обновить'}
        </button>
      </div>

      {offline || data?.stale ? (
        <Notice variant="warning" role="status" title="Данные могут быть устаревшими" testId="lk-availability-stale">
          Нет связи с сервером. Показаны последние сохранённые данные{data?.checked_at ? ` · проверено ${formatDateTime(data.checked_at)}` : ''}.
        </Notice>
      ) : null}
      {error ? <ErrorState title="Не удалось загрузить серверы" error={errorMessage(error)} retry={reload} /> : null}
      {loading && !data ? <Skeleton label="Загрузка серверов" /> : null}

      {data ? (
        servers.length === 0 ? (
          <EmptyState icon="server" title="Серверов пока нет" text="Список серверов появится после синхронизации." />
        ) : (
          <section className="lk-architecture" data-testid="lk-architecture" aria-label="Серверы кластера">
            <p className="av-muted av-small">Доступно {availableCount} из {servers.length} · проверено {formatDateTime(data.checked_at)}</p>
            {groups.map((group) => (
              <div key={group.country} className="lk-server-group">
                <h2 className="lk-server-group__title">{group.country}</h2>
                <div className="lk-server-list">
                  {group.servers.map((server) => {
                    const protocols = displayProtocols(server.protocols);
                    return (
                      <article key={server.id} className="av-card lk-server-card" data-testid={`lk-server-${server.id}`}>
                        <div className="lk-server-card__head">
                          <div>
                            <h3>{server.name || server.id}</h3>
                            <p className="av-muted av-small">
                              {server.role || 'Сервер'}
                              {server.source ? ` · ${server.source}` : ''}
                              {server.at ? ` · проверено ${formatDateTime(server.at)}` : ''}
                            </p>
                          </div>
                          <StatusBadge status={server.status} label={availabilityStatusLabel(server.status)} />
                        </div>
                        <div className="lk-server-card__protocols">
                          {protocols.length > 0
                            ? protocols.map((label) => <span key={label} className="av-badge av-badge--neutral">{label}</span>)
                            : <span className="av-muted av-small">Протоколы не указаны</span>}
                        </div>
                        {server.status !== 'Available' ? (
                          <p className="av-key-card__note">
                            <Icon name="alert" className="av-icon--sm" />
                            <span>{server.reason?.trim() || 'Причина не указана'}</span>
                          </p>
                        ) : null}
                      </article>
                    );
                  })}
                </div>
              </div>
            ))}
          </section>
        )
      ) : null}
    </div>
  );
}

interface CreateDraftState {
  name: string;
  route: Route;
  protocol: string;
  serverId: string;
}

function readCreateDraft(client: LoadedClient['client']): CreateDraftState {
  const draft = client.tracker.getDraft('lk-create-profile');
  const payload = (draft?.payload ?? {}) as Record<string, unknown>;
  const rawName = typeof payload.name === 'string' ? payload.name : '';
  const rawRoute = payload.route === 'Double Hop' ? 'Double Hop' : 'Direct';
  const rawProtocol = typeof payload.protocol === 'string' ? payload.protocol : '';
  const protocol = isProtocolEnabled(rawProtocol) ? protocolDisplayName(rawProtocol) : '';
  const serverId = typeof payload.serverId === 'string' ? payload.serverId : '';
  return {
    name: rawName.slice(0, 64),
    route: rawRoute,
    protocol,
    serverId,
  };
}

function CreateKeySheet({
  client,
  userName,
  refreshSession,
  onClose,
  onCreated,
}: {
  client: LoadedClient['client'];
  userName: string;
  refreshSession: () => Promise<void>;
  onClose: () => void;
  onCreated: () => void;
}) {
  const availability = useAsyncData(() => client.api.getOwnAvailability(), [client]);
  const [initialDraft] = useState(() => readCreateDraft(client));
  const [name, setName] = useState(initialDraft.name);
  const [route, setRoute] = useState<Route>(initialDraft.route);
  const [protocolChoice, setProtocolChoice] = useState(initialDraft.protocol);
  const [serverId, setServerId] = useState(initialDraft.serverId);
  const [nameError, setNameError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const servers = useMemo(() => availability.data?.servers ?? [], [availability.data]);
  const groups = useMemo(() => groupServersByCountry(servers), [servers]);
  const selectable = selectableServersFor(servers, route);
  const selectedServer = selectable.find((server) => server.id === serverId) ?? selectable[0];
  const supportedProtocols = selectedServer ? enabledServerProtocols(selectedServer) : [];
  const selectedProtocol = supportedProtocols.includes(protocolChoice)
    ? protocolChoice
    : pickPreferredProtocol(supportedProtocols);
  const effectiveServerId = selectedServer?.id ?? '';
  const autoName = selectedServer && selectedProtocol
    ? generateClientKeyName({
      userName,
      route,
      protocol: selectedProtocol,
      serverName: selectedServer.name || selectedServer.id,
      serverCountry: selectedServer.country,
    })
    : '';
  const canCreate = client.hasPermission('self:profile:create');
  const ownerId = client.snapshot.selected?.id ?? client.snapshot.trustedNodes[0]?.id ?? client.auth.session?.nodeId ?? '';

  useEffect(() => {
    if (!availability.data) return;
    const selectableNow = selectableServersFor(availability.data.servers, route);
    if (serverId && selectableNow.some((server) => server.id === serverId)) return;
    const nextServer = selectableNow[0];
    const nextId = nextServer?.id ?? '';
    const nextProtocols = nextServer ? enabledServerProtocols(nextServer) : [];
    const nextProtocol = nextProtocols.includes(protocolChoice)
      ? protocolChoice
      : pickPreferredProtocol(nextProtocols);
    if (nextId !== serverId) setServerId(nextId);
    client.tracker.saveDraft({
      id: 'lk-create-profile',
      kind: 'self',
      action: 'self:profile:create',
      payload: {
        name,
        route,
        protocol: nextProtocol,
        serverId: nextId,
      },
    });
  }, [availability.data, client, name, protocolChoice, route, serverId]);

  const saveDraft = (patch: Partial<CreateDraftState>) => {
    client.tracker.saveDraft({
      id: 'lk-create-profile',
      kind: 'self',
      action: 'self:profile:create',
      payload: {
        name: patch.name ?? name,
        route: patch.route ?? route,
        protocol: patch.protocol ?? (selectedProtocol || protocolChoice),
        serverId: patch.serverId ?? effectiveServerId,
      },
    });
  };

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    if (busy) return;
    const trimmedName = name.trim();
    if (!trimmedName) {
      setNameError('Укажите название ключа');
      return;
    }
    if (trimmedName.length > 64) {
      setNameError('Название должно быть не длиннее 64 символов');
      return;
    }
    setNameError(null);
    if (!selectedServer) {
      setFormError('Выберите доступный сервер');
      return;
    }
    if (!selectedProtocol) {
      setFormError('Для выбранного сервера нет доступного протокола');
      return;
    }
    if (!ownerId) {
      setFormError('Нет доступного узла для создания ключа');
      return;
    }
    setFormError(null);
    setBusy(true);
    try {
      await client.api.createOwnProfile({
        name: trimmedName,
        protocol: selectedProtocol,
        route,
        ownerId,
        serverId: selectedServer.id,
      });
      client.tracker.deleteDraft('lk-create-profile');
      onCreated();
    } catch (error) {
      if (isAvariError(error) && error.kind === 'forbidden') {
        setFormError('Недостаточно прав для создания ключа в текущей роли.');
      } else if (isAvariError(error) && error.kind === 'unauthorized') {
        setFormError('Сессия истекла. Войдите заново — черновик формы сохранён.');
      } else {
        setFormError(errorMessage(error));
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <Sheet
      open
      onClose={onClose}
      title="Создать ключ"
      subtitle="Название, тип подключения и сервер. Черновик сохраняется."
      testId="create-key-sheet"
    >
      <form className="av-stack" onSubmit={(event) => { void submit(event); }}>
        <div className="av-field">
          <label htmlFor="lk-create-name">Название</label>
          <input
            id="lk-create-name"
            className="av-input"
            value={name}
            maxLength={64}
            onChange={(event) => {
              const next = event.target.value.slice(0, 64);
              setName(next);
              if (nameError) setNameError(null);
              if (formError) setFormError(null);
              saveDraft({ name: next });
            }}
            placeholder="Например: Домашний ноутбук"
            autoComplete="off"
            data-autofocus
            aria-required="true"
            aria-invalid={nameError ? 'true' : undefined}
            aria-describedby={nameError ? 'lk-create-name-error' : undefined}
            data-testid="create-key-name"
          />
          {nameError ? <p id="lk-create-name-error" className="av-help lk-field-error" role="alert" data-testid="create-key-name-error">{nameError}</p> : null}
        </div>

        <div className="av-field">
          <label htmlFor="lk-create-route">Тип подключения</label>
          <select
            id="lk-create-route"
            className="av-select"
            value={route}
            aria-describedby="lk-create-route-help"
            data-testid="create-key-route"
            onChange={(event) => {
              const nextRoute = event.target.value === 'Double Hop' ? 'Double Hop' : 'Direct';
              const selectableNow = selectableServersFor(servers, nextRoute);
              const nextServer = selectableNow.find((server) => server.id === effectiveServerId) ?? selectableNow[0];
              const nextProtocols = nextServer ? enabledServerProtocols(nextServer) : [];
              const nextProtocol = nextProtocols.includes(protocolChoice)
                ? protocolChoice
                : pickPreferredProtocol(nextProtocols);
              setRoute(nextRoute);
              setServerId(nextServer?.id ?? '');
              if (formError) setFormError(null);
              saveDraft({
                route: nextRoute,
                serverId: nextServer?.id ?? '',
                protocol: nextProtocol,
              });
            }}
          >
            <option value="Direct">Прямой</option>
            <option value="Double Hop">Каскад</option>
          </select>
          <p id="lk-create-route-help" className="av-help">{routeExplanation(route)}</p>
        </div>

        <div className="av-field">
          <label htmlFor="lk-create-server">Страна / сервер</label>
          {availability.error ? (
            <Notice
              variant="warning"
              role="status"
              title="Не удалось загрузить серверы"
              actions={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={availability.reload}>Повторить</button>}
            >
              {errorMessage(availability.error)}
            </Notice>
          ) : null}
          <select
            id="lk-create-server"
            className="av-select"
            value={effectiveServerId}
            disabled={availability.loading || !!availability.error || servers.length === 0}
            data-testid="create-key-server"
            onChange={(event) => {
              const nextServerId = event.target.value;
              const nextServer = servers.find((server) => server.id === nextServerId);
              const nextProtocols = nextServer ? enabledServerProtocols(nextServer) : [];
              const nextProtocol = nextProtocols.includes(protocolChoice)
                ? protocolChoice
                : pickPreferredProtocol(nextProtocols);
              setServerId(nextServerId);
              if (formError) setFormError(null);
              saveDraft({ serverId: nextServerId, protocol: nextProtocol });
            }}
          >
            {availability.loading && servers.length === 0 ? <option value="">Загружаем серверы…</option> : null}
            {!availability.loading && servers.length === 0 ? <option value="">Нет доступных серверов</option> : null}
            {groups.map((group) => (
              <optgroup key={group.country} label={group.country}>
                {group.servers.map((server) => {
                  const selectableServer = isServerSelectable(server, route);
                  const statusLabel = availabilityStatusLabel(server.status);
                  const reason = selectableServer ? '' : serverDisabledReason(server, route);
                  const optionStatus = selectableServer || server.status !== 'Available' ? statusLabel : 'Недоступен';
                  const suffix = selectableServer
                    ? ` · ${statusLabel}`
                    : ` · ${optionStatus}${reason && reason !== optionStatus && reason !== statusLabel ? ` — ${reason}` : ''}`;
                  return (
                    <option key={server.id} value={server.id} disabled={!selectableServer}>
                      {server.name || server.id}{suffix}
                    </option>
                  );
                })}
              </optgroup>
            ))}
          </select>
          {availability.data && selectable.length === 0 ? (
            <p className="av-help lk-field-error" role="status">Нет доступных серверов для выбранного типа подключения.</p>
          ) : null}
        </div>

        <div className="lk-summary-line" data-testid="create-key-protocol-summary">
          <span className="av-muted av-small">Протокол</span>
          <strong>{selectedProtocol || '—'}</strong>
        </div>

        <details className="lk-details" data-testid="create-key-advanced">
          <summary>Дополнительно</summary>
          <div className="lk-details__body">
            <div className="av-field">
              <label htmlFor="lk-create-protocol">Протокол</label>
              <select
                id="lk-create-protocol"
                className="av-select"
                value={selectedProtocol}
                disabled={!selectedServer || supportedProtocols.length === 0}
                data-testid="create-key-protocol"
                onChange={(event) => {
                  const nextProtocol = event.target.value;
                  setProtocolChoice(nextProtocol);
                  saveDraft({ protocol: nextProtocol });
                }}
              >
                {supportedProtocols.length === 0 ? <option value="">Нет доступных протоколов</option> : null}
                {supportedProtocols.map((protocol) => <option key={protocol} value={protocol}>{protocol}</option>)}
              </select>
              <p className="av-help">Обычно подходит AmneziaWG. Можно выбрать другой протокол, поддерживаемый сервером.</p>
            </div>
          </div>
        </details>

        <div className="av-field">
          <label htmlFor="lk-create-auto-name">Название ключа</label>
          <input
            id="lk-create-auto-name"
            className="av-input"
            value={autoName}
            readOnly
            placeholder="Появится после выбора типа, протокола и сервера"
            aria-describedby="lk-create-auto-name-help"
            data-testid="create-key-auto-name"
          />
          <p id="lk-create-auto-name-help" className="av-help">Сформируется автоматически после выбора типа, протокола и сервера.</p>
        </div>

        {!canCreate ? (
          <Notice variant="warning" title="Создание недоступно">Недостаточно прав для создания ключа в текущей роли.</Notice>
        ) : null}
        {formError ? (
          <Notice
            variant="danger"
            role="alert"
            title="Не удалось создать"
            actions={canCreate ? undefined : (
              <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => { void refreshSession(); }}>
                Проверить сессию
              </button>
            )}
          >
            {formError}
          </Notice>
        ) : null}

        <div className="av-sheet__actions">
          <button type="submit" className="av-btn av-btn--primary" disabled={busy || !canCreate} data-testid="create-key-submit">
            {busy ? 'Создаём…' : 'Создать ключ'}
          </button>
          <button type="button" className="av-btn av-btn--ghost" onClick={onClose}>Отмена</button>
        </div>
      </form>
    </Sheet>
  );
}

function SettingsSection({
  client,
  theme,
  setTheme,
  snapshot,
  refresh,
  onLogout,
  fixtureMode,
  passkeyEnabled,
  telegramBotUsername,
}: {
  client: LoadedClient['client'];
  theme: ThemeName;
  setTheme: (theme: ThemeName) => void;
  snapshot: NodeSelectorSnapshot;
  refresh: () => void;
  onLogout: () => Promise<void>;
  fixtureMode: boolean;
  passkeyEnabled: boolean;
  telegramBotUsername?: string;
}) {
  const session = client.auth.session;
  const state = snapshot;
  const [message, setMessage] = useState<string | null>(null);
  const [passkeyBusy, setPasskeyBusy] = useState(false);
  const [displayName, setDisplayName] = useState(session?.name ?? '');
  const [nameBusy, setNameBusy] = useState(false);
  const [nameError, setNameError] = useState<string | null>(null);
  const canReadLimits = client.hasPermission('self:limit:read');
  const limitsState = useAsyncData(() => (canReadLimits ? client.api.listOwnLimits() : Promise.resolve([])), [client, canReadLimits]);

  useEffect(() => {
    setDisplayName(session?.name ?? '');
  }, [session?.name]);

  const saveDisplayName = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setNameBusy(true);
    setNameError(null);
    setMessage(null);
    try {
      const result = await client.updateAccountName(displayName);
      setDisplayName(result.name);
      setMessage(result.name ? `Имя профиля сохранено: ${result.name}.` : 'Имя профиля очищено: показывается идентификатор учётной записи.');
    } catch (cause) {
      setNameError(errorMessage(cause));
    } finally {
      setNameBusy(false);
    }
  };

  return (
    <div className="lk-page-stack" aria-labelledby="lk-settings-title">
      <div className="lk-section-head">
        <div>
          <h1 id="lk-settings-title">Профиль</h1>
          <p className="av-muted">Имя, Telegram и оформление.</p>
        </div>
        <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => { void onLogout(); }} data-testid="lk-logout">
          Выйти
        </button>
      </div>

      {message ? <Notice variant="info" role="status" title="Сохранено">{message}</Notice> : null}

      <TelegramLinkCard
        client={client}
        telegramBound={session?.telegram_bound}
        telegramBotUsername={telegramBotUsername}
        fixtureMode={fixtureMode}
      />

      <section className="av-card lk-card-list" aria-labelledby="lk-account-title">
        <h2 className="av-card__title" id="lk-account-title">Учётная запись</h2>
        <form className="av-stack av-stack--sm" onSubmit={(event) => { void saveDisplayName(event); }}>
          <div className="av-field">
            <label htmlFor="lk-account-name">Отображаемое имя</label>
            <input
              id="lk-account-name"
              className="av-input"
              name="name"
              autoComplete="name"
              value={displayName}
              maxLength={128}
              onChange={(event) => setDisplayName(event.target.value)}
              placeholder="Как вас показывать в личном кабинете"
              aria-invalid={nameError ? 'true' : undefined}
              data-testid="account-name-input"
            />
            <p className="av-help">Имя показывается в кабинете и в названиях ключей. Пустое поле вернёт идентификатор учётной записи.</p>
          </div>
          {nameError ? <Notice variant="danger" role="alert" title="Не удалось сохранить имя" testId="account-name-error">{nameError}</Notice> : null}
          <div className="av-row">
            <button type="submit" className="av-btn av-btn--primary av-btn--sm" disabled={nameBusy} data-testid="account-name-save">
              {nameBusy ? 'Сохраняем…' : 'Сохранить имя'}
            </button>
          </div>
        </form>
        <div className="av-detail-grid">
          <div><span>Текущее имя</span><strong data-testid="account-name-value">{session?.name?.trim() || '—'}</strong></div>
        </div>
      </section>

      {canReadLimits ? (
        <section className="av-card lk-card-list" aria-labelledby="lk-limits-title">
          <h2 className="av-card__title" id="lk-limits-title">Лимиты</h2>
          {limitsState.error ? (
            <Notice variant="warning" role="status" title="Лимиты недоступны">{errorMessage(limitsState.error)}</Notice>
          ) : limitsState.loading && limitsState.data === undefined ? (
            <Skeleton label="Загрузка лимитов" />
          ) : (limitsState.data ?? []).length === 0 ? (
            <p className="av-muted av-small">Для роли и учётной записи лимиты не заданы.</p>
          ) : (
            <ul className="lk-limit-list">
              {(limitsState.data ?? []).map((limit) => {
                const label = limit.limit_key === 'profiles' || limit.limit_key === 'keys' ? 'Ключи' : limit.limit_key;
                const used = limit.used;
                return (
                  <li key={`${limit.subject_type}-${limit.subject}-${limit.limit_key}`}>
                    <span>{label}{limit.subject_type === 'role' ? ' · роль' : ''}</span>
                    <strong>{used !== undefined && used !== null ? `${used} из ${limit.value}` : String(limit.value)}</strong>
                  </li>
                );
              })}
            </ul>
          )}
        </section>
      ) : null}

      <section className="av-card lk-card-list" aria-labelledby="lk-theme-title">
        <h2 className="av-card__title" id="lk-theme-title">Оформление</h2>
        <ThemeSwitch theme={theme} onChange={setTheme} />
      </section>

      <details className="lk-details" data-testid="lk-profile-advanced">
        <summary>Дополнительно</summary>
        <div className="lk-details__body av-stack">
          <section className="av-card lk-card-list" aria-labelledby="lk-passkey-title">
            <h2 className="av-card__title" id="lk-passkey-title">Passkey</h2>
            <p className="av-help">Дополнительный способ входа без пароля.</p>
            <div className="av-row">
              <button
                type="button"
                className="av-btn av-btn--secondary av-btn--sm"
                disabled={!passkeyEnabled || passkeyBusy}
                title={!passkeyEnabled ? 'Passkey не настроен на сервере' : undefined}
                onClick={async () => {
                  setPasskeyBusy(true);
                  setMessage(null);
                  try {
                    await client.registerPasskey(session?.actorId);
                    setMessage('Passkey зарегистрирован.');
                  } catch (cause) {
                    setMessage(errorMessage(cause));
                  } finally {
                    setPasskeyBusy(false);
                  }
                }}
                data-testid="register-passkey"
              >
                {passkeyBusy ? 'Регистрируем passkey…' : client.auth.hasPasskeyCredential ? 'Добавить ещё passkey' : 'Зарегистрировать passkey'}
              </button>
              <span className="av-badge av-badge--info">{client.auth.hasPasskeyCredential ? 'Passkey зарегистрирован' : passkeyEnabled ? 'Passkey доступен' : 'Passkey недоступен'}</span>
            </div>
          </section>

          <McpTokensCard client={client} fixtureMode={fixtureMode} />

          <section className="av-card lk-card-list" aria-labelledby="lk-diagnostics-title">
            <h2 className="av-card__title" id="lk-diagnostics-title">Диагностика</h2>
            <div className="av-detail-grid">
              <div><span>Учётная запись</span><strong>{session?.actorId ?? '—'}</strong></div>
              <div><span>Роль</span><strong>{session?.role ?? '—'}</strong></div>
              <div><span>API Node</span><strong>{state.selected?.id ?? '—'}</strong></div>
              <div><span>Сессия принята</span><strong>{client.isSessionAccepted() ? 'да' : 'нет'}</strong></div>
              <div><span>Режим</span><strong>{fixtureMode ? 'демо-данные' : 'обычный'}</strong></div>
              <div><span>Синхронизация</span><strong>{formatDateTime(state.lastSyncAt)}</strong></div>
            </div>
            {state.pinnedNodeId ? <p className="av-small">Закреплённый узел: <strong>{state.pinnedNodeId}</strong></p> : null}
            <div className="av-row">
              <button
                type="button"
                className="av-btn av-btn--secondary av-btn--sm"
                onClick={() => { void client.retryConnection().then((result) => { setMessage(result.ok ? `Связь с ${result.nodeId} подтверждена.` : result.error ?? 'Проверка не удалась'); refresh(); }); }}
              >
                Проверить связь
              </button>
              <button
                type="button"
                className="av-btn av-btn--secondary av-btn--sm"
                onClick={() => { void client.refreshRegistry().then((next) => { setMessage(`Доверенных Node: ${next.trustedNodes.length}.`); refresh(); }).catch((error) => setMessage(errorMessage(error))); }}
              >
                Обновить доверенный реестр
              </button>
              {state.pinnedNodeId ? <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => { client.unpinNode(); refresh(); }}>Снять закрепление</button> : null}
            </div>
          </section>
        </div>
      </details>
    </div>
  );
}
