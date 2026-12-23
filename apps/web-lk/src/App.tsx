import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  AppShellError,
  ClusterArchitecture,
  ConfigExportSheet,
  ConnectionBanner,
  EmptyState,
  ErrorState,
  Icon,
  LoginScreen,
  McpTokensCard,
  Notice,
  OperationCard,
  Sheet,
  Skeleton,
  StatusBadge,
  ThemeSwitch,
  operationLabel,
  loadClient,
  useClientState,
  useTheme,
  errorMessage,
  profileState,
  useAsyncData,
  type ArchitectureNode,
  type LoadedClient,
  type ThemeName,
} from '@avari/ui-react';
import { PROTOCOL_CHOICES, isAvariError, isProtocolEnabled, protocolDisplayName, type NodeSelectorSnapshot, type OperationRecord, type OwnAvailability, type Profile } from '@avari/client-sdk';
import { BillingSection } from './BillingSection';
import { TelegramLinkCard } from './TelegramLinkCard';

type LkSection = 'overview' | 'keys' | 'routing' | 'billing' | 'availability' | 'operations' | 'settings';

const SECTIONS: { id: LkSection; label: string; icon: 'home' | 'key' | 'route' | 'wallet' | 'server' | 'archive' | 'sliders' }[] = [
  { id: 'overview', label: 'Обзор', icon: 'home' },
  { id: 'keys', label: 'Мои ключи', icon: 'key' },
  { id: 'routing', label: 'Маршрутизация', icon: 'route' },
  { id: 'billing', label: 'Оплата', icon: 'wallet' },
  { id: 'availability', label: 'Доступность', icon: 'server' },
  { id: 'operations', label: 'Операции', icon: 'archive' },
  { id: 'settings', label: 'Профиль', icon: 'sliders' },
];

function readSection(): LkSection {
  const hash = (typeof location !== 'undefined' ? location.hash : '').replace(/^#\/?/, '');
  return SECTIONS.some((item) => item.id === hash) ? (hash as LkSection) : 'overview';
}

function RoutingProposalSection({ client }: { client: LoadedClient['client'] }) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.listMyRoutingProposals(), [client]);
  const [kind, setKind] = useState<'domain-suffix' | 'domain' | 'ip-cidr'>('domain-suffix');
  const [value, setValue] = useState('');
  const [action, setAction] = useState<'Direct' | 'Cascade'>('Direct');
  const [note, setNote] = useState('');
  const [message, setMessage] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!value.trim()) { setFormError('Укажите домен или IP/CIDR'); return; }
    setBusy(true); setFormError(null); setMessage(null);
    try {
      await client.api.proposeRoutingRule({ kind, value: value.trim(), action, note: note.trim() });
      setValue(''); setNote('');
      setMessage('Предложение отправлено администратору. Оно не меняет маршрутизацию до одобрения.');
      reload();
    } catch (err) {
      setFormError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const cancel = async (id: string) => {
    setFormError(null);
    try { await client.api.deleteRoutingProposal(id); reload(); } catch (err) { setFormError(errorMessage(err)); }
  };

  return (
    <section className="av-card av-stack" aria-labelledby="lk-routing-title">
      <div className="av-card__head" style={{ marginBottom: 0 }}>
        <div>
          <h2 className="av-card__title" id="lk-routing-title">Особые домены и IP для Double Hop</h2>
          <p className="av-card__sub">Предложите сайт или подсеть, которым нужен Direct или Cascade. Администратор проверит и добавит правило в политику.</p>
        </div>
      </div>
      <form className="av-stack av-stack--sm" onSubmit={submit}>
        <div className="av-row" style={{ alignItems: 'flex-end', gap: '8px', flexWrap: 'wrap' }}>
          <div className="av-field" style={{ minWidth: 160 }}>
            <label htmlFor="lk-proposal-kind">Тип</label>
            <select id="lk-proposal-kind" className="av-select" value={kind} onChange={(event) => setKind(event.target.value as typeof kind)}>
              <option value="domain-suffix">Домен и поддомены</option>
              <option value="domain">Точный домен</option>
              <option value="ip-cidr">IP / CIDR</option>
            </select>
          </div>
          <div className="av-field" style={{ flex: '1 1 220px' }}>
            <label htmlFor="lk-proposal-value">Домен или IP/CIDR</label>
            <input id="lk-proposal-value" className="av-input" value={value} onChange={(event) => setValue(event.target.value)} placeholder="example.com или 203.0.113.0/24" required />
          </div>
          <div className="av-field" style={{ minWidth: 130 }}>
            <label htmlFor="lk-proposal-action">Маршрут</label>
            <select id="lk-proposal-action" className="av-select" value={action} onChange={(event) => setAction(event.target.value as typeof action)}>
              <option value="Direct">Direct</option>
              <option value="Cascade">Cascade</option>
            </select>
          </div>
        </div>
        <div className="av-field">
          <label htmlFor="lk-proposal-note">Комментарий (необязательно)</label>
          <input id="lk-proposal-note" className="av-input" value={note} onChange={(event) => setNote(event.target.value)} maxLength={500} placeholder="Почему нужен особый маршрут" />
        </div>
        {message ? <Notice variant="info" role="status" title="Отправлено">{message}</Notice> : null}
        {formError ? <Notice variant="danger" role="alert" title="Ошибка">{formError}</Notice> : null}
        <div><button type="submit" className="av-btn av-btn--primary av-btn--sm" disabled={busy || !client.hasPermission('self:profile:read')}>{busy ? 'Отправляем…' : 'Предложить правило'}</button></div>
      </form>
      <div className="av-stack av-stack--sm">
        <h3 className="av-card__title">Мои предложения</h3>
        {error ? <Notice variant="warning" title="Не удалось загрузить предложения">{errorMessage(error)}</Notice> : null}
        {loading && !data ? <Skeleton /> : null}
        {data && data.length === 0 ? <p className="av-muted av-small">Предложений пока нет.</p> : null}
        {(data ?? []).map((proposal) => (
          <article key={proposal.id} className="av-card av-stack av-stack--sm">
            <div className="av-row" style={{ justifyContent: 'space-between' }}>
              <div>
                <strong>{proposal.kind} · {proposal.value}</strong>
                <div className="av-muted av-small">→ {proposal.action} · {proposal.cascade_id}</div>
                {proposal.note ? <div className="av-small">{proposal.note}</div> : null}
                {proposal.reason ? <div className="av-muted av-small">Причина: {proposal.reason}</div> : null}
              </div>
              <StatusBadge status={proposal.status === 'pending' ? 'Pending' : proposal.status === 'approved' ? 'Applied' : 'Revoked'} />
            </div>
            {proposal.status === 'pending' ? <div><button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => { void cancel(proposal.id); }}>Отменить</button></div> : null}
          </article>
        ))}
      </div>
    </section>
  );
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
  const [opsTick, setOpsTick] = useState(0);
  const [message, setMessage] = useState<string | null>(null);
  const [exportProfile, setExportProfile] = useState<Profile | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [selectedProfile, setSelectedProfile] = useState<Profile | null>(null);
  const [filter, setFilter] = useState<'all' | 'active' | 'pending' | 'draft' | 'archived'>('all');
  const [search, setSearch] = useState('');
  const [createDraftName, setCreateDraftName] = useState('');
  const [createDraftProtocol, setCreateDraftProtocol] = useState('AmneziaWG');
  const [createDraftRoute, setCreateDraftRoute] = useState<'Direct' | 'Double Hop'>('Direct');
  const [createDraftServer, setCreateDraftServer] = useState('');
  const [formError, setFormError] = useState<string | null>(null);
  const [createBusy, setCreateBusy] = useState(false);
  const [telegramPromptOpen, setTelegramPromptOpen] = useState(false);

  const session = state.session;
  const profileName = session?.name?.trim() || session?.actorId || 'U';
  const isUser = session?.role === 'user';
  const authenticated = state.sessionAccepted && isUser;

  useEffect(() => client.subscribeOperations(() => setOpsTick((value) => value + 1)), [client]);

  useEffect(() => {
    const onHash = () => setSection(readSection());
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  useEffect(() => {
    if (section !== 'operations' && section !== 'overview' && section !== 'keys') return;
    const now = Date.now();
    for (const operation of state.operations) {
      if (operation.status !== 'AcceptedLocally' && operation.status !== 'Applying') continue;
      const updated = new Date(operation.updatedAt).getTime();
      if (now - updated < 1200) continue;
      void client.tracker.poll(operation.operationId).catch(() => undefined);
    }
  }, [client, state.operations, section]);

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
      setMessage(`Операции продолжены с прежним OperationID: ${resumed.length}.`);
      setOpsTick((value) => value + 1);
    }
    setTelegramPromptOpen(client.auth.session?.telegram_bound === false);
  }, [client, state]);

  if (!authenticated) {
    const pending = state.operations.filter((operation) => !['Applied', 'Rejected'].includes(operation.status));
    const hasContext = state.drafts.length > 0 || pending.length > 0;
    const notice = loginNotice ?? (hasContext
      ? `Сохранён контекст: черновиков ${state.drafts.length}, незавершённых операций ${pending.length}. После входа они продолжатся с тем же OperationID.`
      : undefined);
    return (
      <>
        {authError ? <div className="login-shell"><Notice variant="danger" role="alert" title="Доступ ограничен">{authError}</Notice></div> : null}
        <LoginScreen client={client} audience="web-lk" fixtureMode={fixtureMode} notice={notice} allowRegistration telegramBotUsername={loaded.runtimeConfig?.telegramBotUsername} onSuccess={() => { void handleLoginSuccess(); }} />
      </>
    );
  }

  const trustedServerIds = client.snapshot.trustedNodes.map((node) => node.id);
  const fallbackServerId = trustedServerIds[0] ?? '';
  const selectedServerId = trustedServerIds.includes(createDraftServer) ? createDraftServer : fallbackServerId;

  const openCreate = () => {
    const draft = client.tracker.getDraft('lk-create-profile');
    if (draft) {
      const draftProtocol = String(draft.payload.protocol ?? 'AmneziaWG');
      const draftServer = String(draft.payload.serverId ?? '');
      setCreateDraftName(String(draft.payload.name ?? ''));
      setCreateDraftProtocol(isProtocolEnabled(draftProtocol) ? draftProtocol : 'AmneziaWG');
      setCreateDraftRoute(draft.payload.route === 'Double Hop' ? 'Double Hop' : 'Direct');
      setCreateDraftServer(trustedServerIds.includes(draftServer) ? draftServer : fallbackServerId);
    } else {
      setCreateDraftName('');
      setCreateDraftProtocol('AmneziaWG');
      setCreateDraftRoute('Direct');
      setCreateDraftServer(fallbackServerId);
    }
    setFormError(null);
    setCreateOpen(true);
  };

  const saveCreateDraft = (patch: { name?: string; protocol?: string; route?: 'Direct' | 'Double Hop'; serverId?: string }) => {
    const next = {
      name: patch.name ?? createDraftName,
      protocol: patch.protocol ?? createDraftProtocol,
      route: patch.route ?? createDraftRoute,
      serverId: patch.serverId ?? createDraftServer,
    };
    client.tracker.saveDraft({
      id: 'lk-create-profile',
      kind: 'self',
      action: 'self:profile:create',
      payload: next,
    });
  };

  const submitCreate = async (event: React.FormEvent) => {
    event.preventDefault();
    if (createBusy) return;
    if (!createDraftName.trim()) { setFormError('Укажите название ключа'); return; }
    if (!selectedServerId) { setFormError('Нет доступного доверенного сервера для создания ключа'); return; }
    setFormError(null);
    setCreateBusy(true);
    try {
      const operation = await client.api.createOwnProfile({
        name: createDraftName.trim(),
        protocol: createDraftProtocol,
        route: createDraftRoute,
        ownerId: selectedServerId,
        serverId: selectedServerId,
      });
      client.tracker.deleteDraft('lk-create-profile');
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

  const profileProps = { client, opsTick, offline: state.snapshot.state !== 'connected', setExportProfile, setSelectedProfile, navigate, openCreate, refreshSession };
  return (
    <div className="lk-shell" data-lk-shell>
      <div className="lk-ambient" aria-hidden="true" />
      <aside className="lk-sidebar" aria-label="Личный кабинет">
        <div className="lk-sidebar__top">
          <a className="av-brand" href="#overview" aria-label="Avari Keys v2.0, личный кабинет" onClick={(event) => { event.preventDefault(); navigate('overview'); }}>
            <span className="av-brand__mark" aria-hidden="true"><span className="av-brand__water" /></span>
            <span className="av-brand__text">
              <span className="av-brand__name">Avari<span className="av-brand__accent">.Keys</span></span>
              <small>v2.0 · Личный кабинет</small>
            </span>
          </a>
        </div>
        <div className="lk-profile">
          <span className="av-avatar" aria-hidden="true">{profileName.slice(0, 1).toUpperCase()}</span>
          <div className="lk-profile__info">
            <div className="lk-profile__name" title={session.actorId} data-testid="lk-profile-name">{profileName}</div>
            <div className="lk-profile__meta">
              <span className="lk-profile__handle">роль: {session.role}</span>
              <span className="av-badge av-badge--info">Стандарт</span>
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
              {item.id === 'keys' ? <span className="av-nav__badge">{state.operations.length}</span> : null}
            </a>
          ))}
        </nav>
        <div className="lk-sidebar__spacer" />
        <div className="lk-sidebar__footer">
          <ThemeSwitch theme={theme} onChange={setTheme} />
          <p className="av-note">{fixtureMode ? 'Fixtures · синтетические данные' : 'Реальный API'}</p>
        </div>
      </aside>

      <div className="lk-content">
        <header className="lk-topbar">
          <div className="lk-topbar__brand av-brand" aria-hidden="true">
            <span className="av-brand__mark"><span className="av-brand__water" /></span>
            <span className="av-brand__name">Avari<span className="av-brand__accent">.Keys</span></span>
          </div>
          <div className="lk-topbar__title">Личный кабинет <span className="av-muted">/ {SECTIONS.find((item) => item.id === section)?.label}</span></div>
          <div className="lk-topbar__actions">
            {fixtureMode ? <span className="av-badge av-badge--warning">Fixtures</span> : null}
            <span className={`lk-api ${state.snapshot.state === 'connected' ? '' : 'is-offline'}`.trim()} title="Текущий API Node">
              <span className="lk-api__dot" aria-hidden="true" />
              <span>API · {state.snapshot.selected?.id ?? 'нет'}</span>
            </span>
            <span className="av-avatar av-avatar--sm" aria-hidden="true">{profileName.slice(0, 1).toUpperCase()}</span>
          </div>
        </header>

        <div className="lk-banner-slot">
          <ConnectionBanner
            client={client}
            snapshot={state.snapshot}
            sessionAccepted={state.sessionAccepted}
            onLoginRequired={() => { setLoginNotice('Сессия не принята новым API Node. Черновик и операции сохранены.'); state.refresh(); }}
          />
        </div>
        {message ? (
          <div role="status" className="lk-draft-banner">
            <Notice variant="info" title="Состояние" actions={<button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => setMessage(null)}>Скрыть</button>}>{message}</Notice>
          </div>
        ) : null}

        <main className="lk-grid">
          <div className="lk-feed">
            {section === 'overview' ? <OverviewSection {...profileProps} availabilityTick={opsTick} /> : null}
            {section === 'keys' ? (
              <KeysSection
                {...profileProps}
                filter={filter}
                setFilter={setFilter}
                search={search}
                setSearch={setSearch}
              />
            ) : null}
            {section === 'routing' ? <RoutingProposalSection client={client} /> : null}
            {section === 'billing' ? <BillingSection client={client} /> : null}
            {section === 'availability' ? <AvailabilitySection client={client} opsTick={opsTick} offline={state.snapshot.state !== 'connected'} /> : null}
            {section === 'operations' ? (
              <OperationsSection client={client} operations={state.operations} drafts={state.drafts} />
            ) : null}
            {section === 'settings' ? (
              <SettingsSection
                client={client}
                theme={theme}
                setTheme={setTheme}
                snapshot={state.snapshot}
                refresh={state.refresh}
                onLogout={async () => { await client.logout().catch(() => undefined); setTelegramPromptOpen(false); state.refresh(); }}
                fixtureMode={fixtureMode}
                passkeyEnabled={passkeyEnabled}
                telegramBotUsername={loaded.runtimeConfig?.telegramBotUsername}
              />
            ) : null}
          </div>
          <aside className="lk-rail">
            <section className="av-card av-card--glass lk-hero">
              <div className="lk-hero__body" style={{ paddingInline: 0 }}>
                <span className="av-eyebrow">Связь и API Node</span>
                <h2 className="lk-hero__title">API · {state.snapshot.selected?.id ?? 'нет'}</h2>
                <p className="av-muted av-small">Owner и VPN-профиль отображаются отдельно и не меняются при смене API Node.</p>
                <div className="lk-hero__meta">
                  <span><Icon name="clock" className="av-icon--sm" /> синхронизация {state.snapshot.lastSyncAt ? new Date(state.snapshot.lastSyncAt).toLocaleTimeString('ru-RU') : '—'}</span>
                  <span><Icon name="server" className="av-icon--sm" /> доверенных Node: {state.snapshot.trustedNodes.length}</span>
                </div>
                <div className="av-row">
                  <span className="av-badge av-badge--info">Owner сохраняется</span>
                  <span className="av-badge av-badge--info">VPN-профиль не меняется</span>
                </div>
              </div>
            </section>
            <section className="av-card">
              <div className="av-card__head"><h2 className="av-card__title">Последние операции</h2></div>
              {state.operations.length === 0 ? (
                <p className="av-muted av-small">Операций пока нет.</p>
              ) : (
                <ul className="av-stack av-stack--sm">
                  {state.operations.slice(0, 3).map((operation) => (
                    <li key={operation.operationId} className="lk-meta-row">
                      <span>{operation.title}</span>
                      <StatusBadge status={operation.status} />
                    </li>
                  ))}
                </ul>
              )}
            </section>
          </aside>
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
      <Sheet
        open={telegramPromptOpen && session.telegram_bound === false}
        onClose={() => setTelegramPromptOpen(false)}
        title="Привяжите Telegram-аккаунт"
        subtitle="Необязательно, но открывает быстрый вход, уведомления и TMA"
        testId="telegram-link-prompt"
        footer={(
          <>
            <button
              type="button"
              className="av-btn av-btn--primary"
              onClick={() => { setTelegramPromptOpen(false); navigate('settings'); }}
              data-testid="telegram-go-settings"
            >
              Перейти в настройки
            </button>
            <button
              type="button"
              className="av-btn av-btn--ghost"
              onClick={() => setTelegramPromptOpen(false)}
              data-autofocus
              data-testid="telegram-later"
            >
              Позже
            </button>
          </>
        )}
      >
        <div className="av-stack av-stack--sm">
          <Notice variant="info" title="Telegram ещё не привязан" testId="telegram-link-prompt-notice">
            Telegram-аккаунт не привязан к вашей учётной записи. Привяжите его в настройках профиля, чтобы получить:
          </Notice>
          <ul className="av-stack av-stack--sm av-small" style={{ paddingLeft: 18, margin: 0 }}>
            <li><strong>Быстрый вход через Telegram</strong> — вход в личный кабинет без пароля.</li>
            <li><strong>Уведомления о серверах</strong> — доступность и статусы ваших серверов.</li>
            <li><strong>TMA для минимального управления ключами</strong> — управление ключами с телефона через Telegram.</li>
          </ul>
        </div>
      </Sheet>
      <Sheet open={!!selectedProfile} onClose={() => setSelectedProfile(null)} title={selectedProfile?.name ?? 'Профиль'} subtitle={selectedProfile ? `${protocolDisplayName(selectedProfile.protocol)} · ${selectedProfile.route} · Owner ${selectedProfile.owner_id}` : undefined}>
        {selectedProfile ? (
          <>
            <div className="av-detail-grid">
              <div><span>Протокол</span><strong>{protocolDisplayName(selectedProfile.protocol)}</strong></div>
              <div><span>Маршрут</span><strong>{selectedProfile.route}</strong></div>
              <div><span>Узел-владелец</span><strong>{selectedProfile.owner_id}</strong></div>
              <div><span>Статус</span><strong><StatusBadge status={selectedProfile.status} /></strong></div>
              <div><span>Сервер</span><strong>{selectedProfile.server ?? '—'}</strong></div>
              <div><span>Трафик</span><strong>{selectedProfile.traffic ?? '—'}</strong></div>
              <div><span>Обновлено</span><strong>{selectedProfile.updated_at ? new Date(selectedProfile.updated_at).toLocaleString('ru-RU') : '—'}</strong></div>
              <div><span>OperationID</span><strong className="av-mono">{selectedProfile.operation_id ?? '—'}</strong></div>
            </div>
            <Notice title="Только метаданные">Секреты не показываются здесь. Конфигурация запрашивается напрямую с узла-владельца.</Notice>
            <div className="av-sheet__actions">
              <button type="button" className="av-btn av-btn--ghost" onClick={() => setSelectedProfile(null)} data-autofocus>Закрыть</button>
            </div>
          </>
        ) : null}
      </Sheet>
      <Sheet open={createOpen} onClose={closeCreate} title="Создать ключ" subtitle="Черновик формы сохраняется без секретов и переживает смену API Node" testId="create-key-sheet">
        <form className="av-stack" onSubmit={submitCreate}>
          <div className="av-field">
            <label htmlFor="lk-create-name">Название</label>
            <input
              id="lk-create-name"
              className="av-input"
              value={createDraftName}
              onChange={(event) => { setCreateDraftName(event.target.value); saveCreateDraft({ name: event.target.value }); }}
              data-autofocus
              data-testid="create-key-name"
              required
            />
          </div>
          <div className="av-field">
            <label htmlFor="lk-create-protocol">Протокол</label>
            <select id="lk-create-protocol" className="av-select" value={createDraftProtocol} onChange={(event) => { setCreateDraftProtocol(event.target.value); saveCreateDraft({ protocol: event.target.value }); }}>
              {PROTOCOL_CHOICES.map((protocol) => <option key={protocol}>{protocol}</option>)}
            </select>
          </div>
          <div className="av-field">
            <label htmlFor="lk-create-route">Маршрут</label>
            <select id="lk-create-route" className="av-select" value={createDraftRoute} onChange={(event) => { const route = event.target.value as 'Direct' | 'Double Hop'; setCreateDraftRoute(route); saveCreateDraft({ route }); }}>
              <option value="Direct">Direct</option>
              <option value="Double Hop">Double Hop</option>
            </select>
          </div>
          <div className="av-field">
            <label htmlFor="lk-create-server">Сервер (Owner)</label>
            <select id="lk-create-server" className="av-select" value={selectedServerId} onChange={(event) => { setCreateDraftServer(event.target.value); saveCreateDraft({ serverId: event.target.value }); }}>
              {client.snapshot.trustedNodes.map((node) => <option key={node.id} value={node.id}>{node.id}</option>)}
            </select>
          </div>
          {!client.hasPermission('self:profile:create') ? <Notice variant="warning" title="Создание недоступно">Недостаточно прав для создания ключа в текущей роли.</Notice> : null}
          {formError ? (
            <Notice
              variant="danger"
              role="alert"
              title="Не удалось создать"
              actions={client.hasPermission('self:profile:create') ? undefined : (
                <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => { void refreshSession(); }}>
                  Проверить сессию
                </button>
              )}
            >
              {formError}
            </Notice>
          ) : null}
          <div className="av-sheet__actions">
            <button type="submit" className="av-btn av-btn--primary" disabled={createBusy || !client.hasPermission('self:profile:create') || !selectedServerId} data-testid="create-key-submit">
              {createBusy ? 'Создаём…' : 'Создать ключ'}
            </button>
            <button type="button" className="av-btn av-btn--ghost" onClick={closeCreate}>Отмена</button>
          </div>
        </form>
      </Sheet>
    </div>
  );
}

interface ProfileSectionProps {
  client: LoadedClient['client'];
  opsTick: number;
  offline: boolean;
  setExportProfile: (profile: Profile | null) => void;
  setSelectedProfile: (profile: Profile | null) => void;
  navigate: (section: LkSection) => void;
  openCreate: () => void;
  refreshSession: () => Promise<void>;
}

function useOwnProfiles(client: LoadedClient['client'], opsTick: number) {
  return useAsyncData(() => client.api.listOwnProfiles(), [client, opsTick]);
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

function ownArchitectureNodes(servers: OwnAvailability['servers']): ArchitectureNode[] {
  return servers.map((server) => ({
    id: server.id,
    name: server.name || server.id,
    role: server.role,
    address: server.address,
    status: server.status === 'Available' ? 'available' : server.status === 'Checking' ? 'checking' : 'unavailable',
    statusLabel: server.status === 'Available' ? 'Доступен' : server.status === 'Checking' ? 'Проверка' : 'Недоступен',
    installed: server.protocols ?? [],
    source: server.source,
    meta: [server.country, server.exit].filter(Boolean).join(' · ') || undefined,
    error: server.reason,
  }));
}

function OverviewSection({ client, opsTick, offline, setExportProfile, setSelectedProfile, navigate, openCreate, refreshSession }: ProfileSectionProps & { availabilityTick?: number }) {
  const { loading, data, error, reload } = useOwnProfiles(client, opsTick);
  const availabilityState = useAsyncData(() => client.api.getOwnAvailability(), [client, opsTick]);
  const active = (data?.profiles ?? []).filter((profile) => profile.status === 'Applied');
  const pending = (data?.profiles ?? []).filter((profile) => profile.status === 'Pending');
  const heroProfiles = active.slice(0, 3);
  return (
    <div className="lk-page-stack" aria-labelledby="lk-overview-title">
      <div className="lk-greeting">
        <div>
          <p className="av-eyebrow" style={{ marginBottom: 8 }}>Обзор</p>
          <h1 id="lk-overview-title">Личный кабинет</h1>
          <p>Собственные профили, выдача конфигурации с узла-владельца и доступность серверов. Административные разделы доступны только в Admin.</p>
        </div>
        <span className="av-badge av-badge--success"><span className="av-badge__dot" aria-hidden="true" />Доступ активен</span>
      </div>
      {offline ? (
        <Notice variant="warning" role="status" title="Данные могут быть устаревшими" testId="lk-stale-banner">
          Связь с API Node потеряна. Показаны сохранённые данные{data?.synced_at ? ` на ${new Date(data.synced_at).toLocaleTimeString('ru-RU')}` : ''}; они не выдаются за актуальные. VPN-подключение не прерывается.
        </Notice>
      ) : null}
      {error ? <ProfilesLoadNotice error={error} reload={reload} refreshSession={refreshSession} title="Не удалось загрузить профили" /> : null}
      {loading && !data ? <Skeleton label="Загрузка профилей" /> : null}
      {heroProfiles.length > 0 ? (
        heroProfiles.map((profile, index) => (
          <article key={profile.id} className="av-card av-card--glass lk-hero" data-testid={`lk-hero-${profile.id}`}>
            <div className="lk-hero__body">
              <div className="av-row av-between av-row--nowrap">
                <span className="av-eyebrow">Активное подключение {index + 1}</span>
                <StatusBadge status={profile.status} />
              </div>
              <div>
                <h2 className="lk-hero__title">{profile.name} · {protocolDisplayName(profile.protocol)} · {profile.route}</h2>
                <p className="av-muted av-small">Узел-владелец {profile.owner_id} · {profile.server ?? '—'} · обновлено {profile.updated_at ? new Date(profile.updated_at).toLocaleString('ru-RU') : '—'}</p>
              </div>
              <div className="lk-hero__actions">
                <button type="button" className="av-btn av-btn--primary" onClick={() => setExportProfile(profile)}>Получить конфигурацию</button>
                <button type="button" className="av-btn av-btn--secondary" onClick={openCreate}>Создать ещё ключ</button>
              </div>
            </div>
          </article>
        ))
      ) : !loading && !error ? (
        <EmptyState icon="key" title="Активных подключений пока нет" text="Создайте ключ, чтобы получить конфигурацию с узла-владельца." action={<button type="button" className="av-btn av-btn--primary av-btn--sm" onClick={openCreate}>Создать ключ</button>} />
      ) : null}
      {availabilityState.loading && availabilityState.data === undefined ? <Skeleton label="Загрузка архитектуры кластера" /> : null}
      {availabilityState.error && availabilityState.data === undefined ? (
        <Notice variant="warning" role="status" title="Архитектура недоступна">{errorMessage(availabilityState.error)}</Notice>
      ) : null}
      {availabilityState.data ? (
        <ClusterArchitecture
          title="Архитектура"
          subtitle="Текущий кластер с серверами, их доступностью и установленными протоколами. Наведите на ноду, чтобы открыть подсказку."
          clusterName={client.auth.session?.cluster}
          nodes={ownArchitectureNodes(availabilityState.data.servers)}
          testId="lk-architecture"
        />
      ) : null}
      <div className="lk-grid-2">
        <section className="av-card lk-card-list">
          <div className="av-card__head" style={{ marginBottom: 0 }}>
            <div><h2 className="av-card__title">Мои ключи</h2><p className="av-card__sub">Всего {data?.profiles.length ?? 0} · активных {active.length} · ожидают {pending.length}</p></div>
            <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => navigate('keys')}>Открыть</button>
          </div>
          <div className="av-row">
            <span className="av-badge av-badge--success">Применено: {active.length}</span>
            <span className="av-badge av-badge--warning">Ожидает: {pending.length}</span>
            <span className="av-badge av-badge--neutral">Архив: {(data?.profiles ?? []).filter((profile) => profileState(profile) === 'archived').length}</span>
          </div>
        </section>
        <section className="av-card lk-card-list">
          <div className="av-card__head" style={{ marginBottom: 0 }}>
            <div><h2 className="av-card__title">Доступность серверов</h2><p className="av-card__sub">Базовый статус и время проверки</p></div>
            <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => navigate('availability')}>Открыть</button>
          </div>
          <p className="av-muted av-small">Полная диагностика доступна в Admin. При потере связи сохранённые данные помечаются как устаревшие.</p>
        </section>
      </div>
      {pending.length > 0 ? (
        <section className="av-card lk-card-list">
          <h2 className="av-card__title">Ожидают узел-владелец</h2>
          {pending.map((profile) => (
            <div key={profile.id} className="av-row av-between">
              <div><strong>{profile.name}</strong><div className="av-muted av-small">Команда принята локально · {profile.operation_id ?? '—'}</div></div>
              <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => setSelectedProfile(profile)}>Проверить статус</button>
            </div>
          ))}
        </section>
      ) : null}
    </div>
  );
}

function KeysSection({
  client,
  opsTick,
  offline,
  setExportProfile,
  setSelectedProfile,
  openCreate,
  refreshSession,
  filter,
  setFilter,
  search,
  setSearch,
}: ProfileSectionProps & {
  filter: 'all' | 'active' | 'pending' | 'draft' | 'archived';
  setFilter: (filter: 'all' | 'active' | 'pending' | 'draft' | 'archived') => void;
  search: string;
  setSearch: (value: string) => void;
}) {
  const { loading, data, error, reload } = useOwnProfiles(client, opsTick);
  const [checkingId, setCheckingId] = useState<string | null>(null);
  const [checkNotice, setCheckNotice] = useState<{ variant: 'info' | 'success' | 'danger'; text: string } | null>(null);
  const profiles = data?.profiles ?? [];
  const checkStatus = async (profile: Profile) => {
    if (!profile.operation_id) {
      setSelectedProfile(profile);
      return;
    }
    setCheckingId(profile.id);
    setCheckNotice(null);
    try {
      const operation = await client.tracker.pollUntilTerminal(profile.operation_id, { intervalMs: 200, timeoutMs: 5000 });
      if (operation.status === 'Applied') {
        setCheckNotice({ variant: 'success', text: `Ключ «${profile.name}» применён.` });
      } else if (['Rejected', 'Conflict', 'Forbidden', 'StaleTrust'].includes(operation.status)) {
        setCheckNotice({ variant: 'danger', text: `Операция завершилась: ${operationLabel(operation.status)}${operation.error ? ` — ${operation.error}` : ''}` });
      } else {
        setCheckNotice({ variant: 'info', text: `Статус операции: ${operationLabel(operation.status)}. Проверьте ещё раз чуть позже.` });
      }
      reload();
    } catch (cause) {
      setCheckNotice({ variant: 'danger', text: errorMessage(cause) });
    } finally {
      setCheckingId(null);
    }
  };
  const filtered = useMemo(() => {
    const query = search.trim().toLowerCase();
    return profiles.filter((profile) => {
      if (filter !== 'all' && profileState(profile) !== filter) return false;
      if (query && !`${profile.name} ${profile.protocol} ${profile.owner_id} ${profile.server ?? ''}`.toLowerCase().includes(query)) return false;
      return true;
    });
  }, [profiles, filter, search, ]);
  const counts = {
    all: profiles.length,
    active: profiles.filter((p) => profileState(p) === 'active').length,
    pending: profiles.filter((p) => profileState(p) === 'pending').length,
    draft: profiles.filter((p) => profileState(p) === 'draft').length,
    archived: profiles.filter((p) => profileState(p) === 'archived').length,
  };
  return (
    <div className="lk-page-stack" aria-labelledby="lk-keys-title">
      <div className="lk-section-head">
        <div>
          <p className="av-eyebrow">Личный кабинет / Ключи</p>
          <h1 id="lk-keys-title">Мои ключи</h1>
          <p className="av-muted">Только ваши профили. Чужие профили недоступны и отклоняются сервером.</p>
        </div>
        <div className="av-row">
          <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>{loading ? 'Обновляем…' : 'Обновить'}</button>
          <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={!client.hasPermission('self:profile:create')} onClick={openCreate}>
            <Icon name="plus" className="av-icon--sm" /> Создать ключ
          </button>
        </div>
      </div>
      {offline || data?.stale ? (
        <Notice variant="warning" role="status" title="Данные могут быть устаревшими">Последняя синхронизация {data?.synced_at ? new Date(data.synced_at).toLocaleTimeString('ru-RU') : '—'}. Кэш не выдаётся за актуальные данные.</Notice>
      ) : null}
      <div className="lk-toolbar">
        <div className="av-tabs" role="tablist" aria-label="Фильтр ключей">
          {([
            ['all', 'Все', counts.all],
            ['active', 'Активные', counts.active],
            ['pending', 'Ожидают', counts.pending],
            ['draft', 'Черновик', counts.draft],
            ['archived', 'Архив', counts.archived],
          ] as const).map(([id, label, count]) => (
            <button key={id} type="button" role="tab" aria-selected={filter === id} className={`av-tab ${filter === id ? 'is-active' : ''}`.trim()} onClick={() => setFilter(id)}>
              {label}<span className="av-tab__count">{data ? count : '—'}</span>
            </button>
          ))}
        </div>
        <div className="av-field lk-filter">
          <label htmlFor="lk-search">Поиск</label>
          <input id="lk-search" className="av-input" type="search" placeholder="Название, протокол, сервер" value={search} onChange={(event) => setSearch(event.target.value)} />
        </div>
      </div>
      {error ? <ProfilesLoadNotice error={error} reload={reload} refreshSession={refreshSession} title="Не удалось загрузить ключи" /> : null}
      {checkNotice ? (
        <Notice
          variant={checkNotice.variant}
          role={checkNotice.variant === 'danger' ? 'alert' : 'status'}
          title="Проверка статуса ключа"
          testId="key-check-status"
        >
          {checkNotice.text}
        </Notice>
      ) : null}
      {loading && !data ? <Skeleton label="Загрузка ключей" /> : null}
      {data && filtered.length === 0 ? (
        <EmptyState
          icon="key"
          title={profiles.length === 0 ? 'В этом разделе пока нет ключей' : 'По выбранному фильтру ключей нет'}
          text={profiles.length === 0 ? 'Создайте ключ — он появится здесь.' : 'Сбросьте фильтр или измените поиск.'}
          action={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => { setFilter('all'); setSearch(''); }}>Показать все</button>}
        />
      ) : null}
      <div className="lk-keys-list">
        {filtered.map((profile) => {
          const stateName = profileState(profile);
          return (
            <article key={profile.id} className="av-key-card" data-key-state={stateName === 'active' ? 'active' : stateName === 'pending' ? 'pending' : stateName === 'draft' ? 'draft' : 'archived'} data-testid={`lk-profile-${profile.id}`}>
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
              {profile.status === 'Pending' ? (
                <Notice variant="warning" title="Ожидает узел-владелец">Команда принята локально. Профиль будет применён после подтверждения Owner и runtime; отзыв или изменение до подтверждения не считается завершённым.</Notice>
              ) : null}
              {profile.status === 'Draft' ? (
                <Notice variant="info" title="Черновик · ожидает одобрения">Профиль сверх лимита не выдаёт конфигурацию до одобрения администратора.</Notice>
              ) : null}
              {profile.status === 'Revoked' || profile.status === 'Blocked' ? (
                <p className="av-key-card__note"><Icon name="archive" className="av-icon--sm" /><span>Архив · отключён {profile.updated_at ? new Date(profile.updated_at).toLocaleDateString('ru-RU') : '—'}. Восстановление и получение конфигурации недоступны.</span></p>
              ) : null}
              <div className="av-key-card__actions">
                {stateName === 'active' ? (
                  <button type="button" className="av-btn av-btn--primary av-btn--sm" onClick={() => setExportProfile(profile)}>Получить конфигурацию</button>
                ) : null}
                {stateName === 'pending' ? (
                  <button type="button" className="av-btn av-btn--secondary av-btn--sm" disabled={checkingId === profile.id} onClick={() => { void checkStatus(profile); }}>
                    {checkingId === profile.id ? 'Проверяем…' : 'Проверить статус'}
                  </button>
                ) : null}
                <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => setSelectedProfile(profile)}>Открыть</button>
              </div>
            </article>
          );
        })}
      </div>
    </div>
  );
}

function AvailabilitySection({ client, opsTick, offline }: { client: LoadedClient['client']; opsTick: number; offline: boolean }) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.getOwnAvailability(), [client, opsTick]);
  return (
    <div className="lk-page-stack" aria-labelledby="lk-availability-title">
      <div className="lk-section-head">
        <div>
          <p className="av-eyebrow">Личный кабинет / Доступность</p>
          <h1 id="lk-availability-title">Доступность серверов</h1>
          <p className="av-muted">Базовый статус ваших серверов и время проверки. Полная диагностика — в Admin.</p>
        </div>
        <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>{loading ? 'Проверяю…' : 'Обновить'}</button>
      </div>
      {offline || data?.stale ? (
        <Notice variant="warning" role="status" title="Данные могут быть устаревшими" testId="lk-availability-stale">
          Нет связи с API. Показаны последние сохранённые данные{data?.checked_at ? ` · ${data.checked_at}` : ''}; время помечено как устаревшее.
        </Notice>
      ) : null}
      {error ? <ErrorState title="Не удалось загрузить доступность" error={errorMessage(error)} retry={reload} /> : null}
      {loading && !data ? <Skeleton label="Загрузка доступности" /> : null}
      {data ? (
        <section className="av-card lk-card-list">
          <div className="av-card__head" style={{ marginBottom: 0 }}>
            <div><h2 className="av-card__title">Ваши серверы</h2><p className="av-card__sub">Проверено {new Date(data.checked_at).toLocaleString('ru-RU')}</p></div>
            <span className="av-badge av-badge--info">{data.servers.filter((server) => server.status === 'Available').length} из {data.servers.length}</span>
          </div>
          {data.servers.length === 0 ? <EmptyState icon="server" title="Серверов пока нет" /> : data.servers.map((server) => (
            <div key={server.id} className="lk-server-row av-row av-between">
              <div>
                <strong>{server.name} · {server.country ?? '—'}</strong>
                <div className="av-muted av-small">{server.exit ?? server.id} · источник {server.source ?? '—'} · {server.at ? new Date(server.at).toLocaleTimeString('ru-RU') : '—'}</div>
                {server.reason ? <div className="av-muted av-small">{server.reason}</div> : null}
              </div>
              <StatusBadge status={server.status} />
            </div>
          ))}
        </section>
      ) : null}
    </div>
  );
}

function OperationsSection({ client, operations, drafts }: { client: LoadedClient['client']; operations: OperationRecord[]; drafts: Array<{ id: string; action: string; updatedAt: string }> }) {
  return (
    <div className="lk-page-stack" aria-labelledby="lk-operations-title">
      <div className="lk-section-head">
        <div>
          <p className="av-eyebrow">Личный кабинет / Операции</p>
          <h1 id="lk-operations-title">Мои операции</h1>
          <p className="av-muted">Pending, Conflict и статус отправленной операции сохраняются при смене API Node и перезагрузке страницы.</p>
        </div>
      </div>
      <section className="av-card lk-card-list">
        <h2 className="av-card__title">Черновики</h2>
        {drafts.length === 0 ? <p className="av-muted av-small">Черновиков нет. Черновик формы создания ключа сохраняется автоматически без секретов.</p> : (
          <ul className="av-stack av-stack--sm">
            {drafts.map((draft) => (
              <li key={draft.id} className="av-row av-between">
                <span><strong>{draft.action}</strong> · обновлён {new Date(draft.updatedAt).toLocaleString('ru-RU')}</span>
                <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => client.tracker.deleteDraft(draft.id)}>Удалить</button>
              </li>
            ))}
          </ul>
        )}
      </section>
      {operations.length === 0 ? (
        <EmptyState icon="archive" title="Операций пока нет" text="Здесь появятся отправленные команды и их статус." />
      ) : (
        <div className="lk-op-list" data-testid="lk-operation-list">
          {operations.map((operation) => <OperationCard key={operation.operationId} client={client} operation={operation} />)}
        </div>
      )}
    </div>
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
          <p className="av-eyebrow">Личный кабинет / Профиль</p>
          <h1 id="lk-settings-title">Профиль и настройки</h1>
        </div>
      </div>
      {message ? <Notice variant="info" role="status" title="Состояние">{message}</Notice> : null}
      <TelegramLinkCard
        client={client}
        telegramBound={session?.telegram_bound}
        telegramBotUsername={telegramBotUsername}
        fixtureMode={fixtureMode}
      />
      <McpTokensCard client={client} fixtureMode={fixtureMode} />
      <section className="av-card lk-card-list">
        <h2 className="av-card__title">Учётная запись</h2>
        <form className="av-stack av-stack--sm" onSubmit={saveDisplayName}>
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
            <p className="av-help">Меняется только имя вашей учётной записи; логин, роль и ключи остаются прежними. Пустое значение покажет идентификатор учётной записи.</p>
          </div>
          {nameError ? <Notice variant="danger" role="alert" title="Не удалось сохранить имя" testId="account-name-error">{nameError}</Notice> : null}
          <div className="av-row">
            <button type="submit" className="av-btn av-btn--primary av-btn--sm" disabled={nameBusy} data-testid="account-name-save">
              {nameBusy ? 'Сохраняем…' : 'Сохранить имя'}
            </button>
          </div>
        </form>
        <div className="av-detail-grid">
          <div><span>Имя</span><strong data-testid="account-name-value">{session?.name?.trim() || '—'}</strong></div>
          <div><span>Учётная запись</span><strong>{session?.actorId ?? '—'}</strong></div>
          <div><span>Роль</span><strong>{session?.role ?? '—'}</strong></div>
          <div><span>API Node</span><strong>{state.selected?.id ?? '—'}</strong></div>
          <div><span>Сессия принята Node</span><strong>{client.isSessionAccepted() ? 'да' : 'нет'}</strong></div>
          <div><span>Режим</span><strong>{fixtureMode ? 'fixtures (синтетические данные)' : 'реальный API'}</strong></div>
          <div><span>Синхронизация</span><strong>{state.lastSyncAt ? new Date(state.lastSyncAt).toLocaleString('ru-RU') : '—'}</strong></div>
        </div>
        <p className="av-help">Passkey — дополнительный способ входа. Сессия Node-локальна; после смены API Node требуется подтвердить вход, черновик и OperationID сохраняются.</p>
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
                const result = await client.registerPasskey(session?.actorId);
                setMessage(`Passkey зарегистрирован: ${result.credential_id.slice(0, 12)}…`);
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
      {canReadLimits ? (
        <section className="av-card lk-card-list" aria-labelledby="lk-limits-title">
          <h2 className="av-card__title" id="lk-limits-title">Мои лимиты</h2>
          <p className="av-help">Лимиты, применимые к учётной записи и роли (GET /api/v1/self/limits). Создание профиля сверяется с минимальным из ролевого и персонального лимита.</p>
          {limitsState.error ? (
            <Notice variant="warning" role="status" title="Лимиты недоступны">{errorMessage(limitsState.error)}</Notice>
          ) : limitsState.loading && limitsState.data === undefined ? (
            <Skeleton label="Загрузка лимитов" />
          ) : (limitsState.data ?? []).length === 0 ? (
            <p className="av-muted av-small">Для роли и учётной записи лимиты не заданы.</p>
          ) : (
            <div className="ad-table-wrap">
              <table className="ad-table ad-table--stack">
                <thead><tr><th scope="col">Лимит</th><th scope="col">Область</th><th scope="col">Значение</th><th scope="col">Использовано</th></tr></thead>
                <tbody>
                  {(limitsState.data ?? []).map((limit) => (
                    <tr key={`${limit.subject_type}-${limit.subject}-${limit.limit_key}`}>
                      <td data-label="Лимит" className="av-mono">{limit.limit_key}</td>
                      <td data-label="Область">{limit.subject_type === 'role' ? `роль ${limit.subject}` : 'персональный'}</td>
                      <td data-label="Значение">{limit.value}</td>
                      <td data-label="Использовано">{limit.used ?? '—'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      ) : null}
      <section className="av-card lk-card-list">
        <h2 className="av-card__title">Оформление</h2>
        <ThemeSwitch theme={theme} onChange={setTheme} />
      </section>
      <section className="av-card lk-card-list">
        <h2 className="av-card__title">Связь с API</h2>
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
          <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => { void onLogout(); }}>Выйти</button>
        </div>
      </section>
    </div>
  );
}
