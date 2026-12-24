import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  APP_VERSION_LABEL,
  AppShellError,
  Brand,
  ConfirmDialog,
  ConnectionBanner,
  Icon,
  IconSprite,
  LoginScreen,
  Notice,
  OperationCard,
  Skeleton,
  StatusBadge,
  ThemeSwitch,
  loadClient,
  operationLabel,
  useClientState,
  useTheme,
  type IconName,
  type LoadedClient,
} from '@avari/ui-react';
import type { AvariClient, OperationRecord } from '@avari/client-sdk';
import { describeError } from './hooks';
import { OUT_OF_RELEASE_SECTION_BY_ID, type OutOfReleaseSection as OutOfReleaseSectionInfo } from './backend-limits';
import {
  BillingPage,
  CascadesPage,
  LimitsPage,
  MonitoringPage,
  NodesPage,
  OperationsPage,
  ProfilesPage,
  RequestsPage,
  RolesPage,
  SettingsPage,
  TrustPage,
  UsersPage,
} from './pages';

type SectionId =
  | 'monitoring'
  | 'requests'
  | 'users'
  | 'trust'
  | 'roles'
  | 'profiles'
  | 'nodes'
  | 'cascades'
  | 'limits'
  | 'billing'
  | 'operations'
  | 'settings';

interface NavItem {
  id: SectionId;
  label: string;
  icon: IconName;
  permissions?: string[];
}

const NAV_ITEMS: NavItem[] = [
  { id: 'monitoring', label: 'Мониторинг', icon: 'monitor', permissions: ['node:read', 'audit:read'] },
  { id: 'requests', label: 'Заявки', icon: 'inbox', permissions: ['request:read'] },
  { id: 'users', label: 'Пользователи', icon: 'users', permissions: ['user:read', 'user:write'] },
  { id: 'trust', label: 'Доступ и доверие', icon: 'shield', permissions: ['membership:read', 'trust:read', 'grant:read', 'membership:write'] },
  { id: 'roles', label: 'Роли', icon: 'roles', permissions: ['role:assign', 'user:read', 'user:write'] },
  { id: 'profiles', label: 'Ключи и профили', icon: 'key', permissions: ['profile:read', 'create', 'revoke', 'user:read'] },
  { id: 'nodes', label: 'Узлы', icon: 'nodes', permissions: ['node:read', 'node:write'] },
  { id: 'cascades', label: 'Каскады', icon: 'route', permissions: ['cascade:read', 'cascade:write'] },
  { id: 'limits', label: 'Лимиты', icon: 'sliders', permissions: ['limit:read', 'limit:write'] },
  { id: 'billing', label: 'Биллинг', icon: 'wallet', permissions: ['billing:read', 'billing:review', 'billing:adjust', 'billing:configure'] },
  { id: 'operations', label: 'Операции и аудит', icon: 'archive', permissions: ['operation:read', 'audit:read'] },
  { id: 'settings', label: 'Настройки', icon: 'sliders' },
];

const SECTION_TITLES: Record<SectionId, string> = {
  monitoring: 'Мониторинг',
  requests: 'Заявки',
  users: 'Пользователи',
  trust: 'Доступ и доверие',
  roles: 'Роли',
  profiles: 'Ключи и профили',
  nodes: 'Узлы',
  cascades: 'Каскады',
  limits: 'Лимиты',
  billing: 'Биллинг',
  operations: 'Операции и аудит',
  settings: 'Настройки',
};

export interface PageProps {
  client: AvariClient;
  fixtureMode: boolean;
  passkeyEnabled: boolean;
  opsTick: number;
  askConfirm: (input: ConfirmRequest) => void;
  reportOperation: (operation: OperationRecord) => void;
  onCompleted: () => void;
  navigate: (section: SectionId) => void;
}

export interface ConfirmRequest {
  title: string;
  subtitle?: string;
  targetLabel: string;
  target: string;
  consequence: string;
  confirmLabel: string;
  danger?: boolean;
  requirePasskey?: boolean;
  extra?: React.ReactNode;
  action: () => Promise<OperationRecord | void>;
  onSuccess?: () => void;
}

function readInitialSection(): SectionId {
  const hash = (typeof location !== 'undefined' ? location.hash : '').replace(/^#\/?/, '');
  return NAV_ITEMS.some((item) => item.id === hash) ? (hash as SectionId) : 'monitoring';
}

export function App() {
  const [loaded, setLoaded] = useState<LoadedClient | null>(null);
  const [theme, setTheme] = useTheme();

  useEffect(() => {
    let active = true;
    loadClient().then((result) => {
      if (active) setLoaded(result);
    });
    return () => {
      active = false;
    };
  }, []);

  if (!loaded) {
    return (
      <div className="admin-loading">
        <Skeleton label="Загрузка Admin" />
      </div>
    );
  }
  if (loaded.configError) return <AppShellError message={loaded.configError} onRetry={() => location.reload()} />;
  return <AdminWorkspace loaded={loaded} theme={theme} setTheme={setTheme} />;
}

function AdminWorkspace({
  loaded,
  theme,
  setTheme,
}: {
  loaded: LoadedClient;
  theme: 'dark' | 'light' | 'fantasy';
  setTheme: (theme: 'dark' | 'light' | 'fantasy') => void;
}) {
  const { client, fixtureMode } = loaded;
  const passkeyEnabled = !!loaded.runtimeConfig?.passkeyEnabled;
  const state = useClientState(client);
  const [section, setSection] = useState<SectionId>(readInitialSection);
  const [navOpen, setNavOpen] = useState(false);
  const [authError, setAuthError] = useState<string | null>(null);
  const [loginNotice, setLoginNotice] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<ConfirmRequest | null>(null);
  const [confirmBusy, setConfirmBusy] = useState(false);
  const [confirmError, setConfirmError] = useState<string | null>(null);
  const [result, setResult] = useState<{ variant: 'success' | 'warning' | 'danger' | 'info'; title: string; text: string } | null>(null);
  const [recentOperationId, setRecentOperationId] = useState<string | null>(null);
  const [opsTick, setOpsTick] = useState(0);
  const resultRef = useRef<HTMLDivElement | null>(null);
  const lastOperationStates = useRef(new Map<string, string>());

  const session = state.session;
  const isAdmin = session?.role === 'admin';
  const authenticated = state.sessionAccepted && isAdmin;

  useEffect(() => {
    return client.subscribeOperations(() => setOpsTick((value) => value + 1));
  }, [client]);

  useEffect(() => {
    const known = lastOperationStates.current;
    let changed = false;
    for (const operation of state.operations) {
      const previous = known.get(operation.operationId);
      if (previous && previous !== operation.status && ['Applied', 'Rejected', 'Conflict'].includes(operation.status)) changed = true;
      known.set(operation.operationId, operation.status);
    }
    if (changed) setOpsTick((value) => value + 1);
  }, [state.operations]);

  useEffect(() => {
    if (result) resultRef.current?.focus?.({ preventScroll: false });
  }, [result]);

  useEffect(() => {
    const onHash = () => {
      const next = readInitialSection();
      setSection(next);
    };
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  const navigate = useCallback((next: SectionId) => {
    setSection(next);
    setNavOpen(false);
    if (location.hash !== `#${next}`) history.replaceState(null, '', `#${next}`);
    document.querySelector<HTMLElement>('.ad-content')?.scrollTo({ top: 0 });
  }, []);

  const visibleNav = useMemo(() => {
    return NAV_ITEMS.filter((item) => !item.permissions || !session || client.hasPermission(item.permissions));
  }, [session, state.tick, client]);

  useEffect(() => {
    if (authenticated && !visibleNav.some((item) => item.id === section) && visibleNav.length > 0) {
      navigate(visibleNav[0]!.id);
    }
  }, [authenticated, visibleNav, section, navigate]);

  const handleLoginSuccess = useCallback(async () => {
    setAuthError(null);
    setLoginNotice(null);
    const nextSession = client.auth.session;
    if (!nextSession || nextSession.role !== 'admin') {
      await client.logout().catch(() => undefined);
      setAuthError('Учётная запись не имеет роли admin для этого приложения.');
      state.refresh();
      return;
    }
    state.refresh();
    const resumed = await client.resumePendingOperations().catch(() => []);
    if (resumed.length > 0) {
      setResult({ variant: 'info', title: 'Операции продолжены', text: `Продолжено операций: ${resumed.length}. OperationID сохранены.` });
    }
  }, [client, state]);

  const askConfirm = useCallback((input: ConfirmRequest) => {
    setConfirmError(null);
    setConfirm(input);
  }, []);

  const executeConfirm = useCallback(async () => {
    if (!confirm) return;
    setConfirmBusy(true);
    setConfirmError(null);
    try {
      const passkeyEnabled = !!loaded.runtimeConfig?.passkeyEnabled;
      if (confirm.requirePasskey && passkeyEnabled && client.auth.hasPasskeyCredential) {
        await client.stepUpWithPasskey();
      }
      const operation = await confirm.action();
      setConfirm(null);
      confirm.onSuccess?.();
      if (operation) {
        setRecentOperationId(operation.operationId);
        const summary: Record<string, { variant: 'success' | 'warning' | 'danger' | 'info'; title: string; text: string }> = {
          Applied: { variant: 'success', title: 'Операция применена', text: `OperationID ${operation.operationId}. Audit ID: ${operation.auditId ?? '—'}.${operation.result?.role ? ` Роль: ${operation.result.role}, версия: ${operation.result.version ?? '—'}.` : ''}` },
          AcceptedLocally: { variant: 'warning', title: 'Команда принята локально', text: `Ожидает подтверждение (authority/Owner/runtime). OperationID ${operation.operationId} сохранён; статус и handoff доступны в карточке операции.` },
          Applying: { variant: 'warning', title: 'Операция применяется', text: `OperationID ${operation.operationId}. Ожидается подтверждение runtime.` },
          Conflict: { variant: 'danger', title: 'Конфликт версии или решения', text: `${operation.error ?? 'Данные изменены.'} Обновите данные перед повтором. OperationID ${operation.operationId}.` },
          Forbidden: { variant: 'danger', title: 'Недостаточно прав', text: `${operation.error ?? 'Сервер отклонил действие.'} Автоматический повтор не выполняется.` },
          StaleTrust: { variant: 'danger', title: 'Требуется свежий trust checkpoint', text: `${operation.error ?? 'Критическое действие отклонено сервером: доверие устарело.'} Получите новый checkpoint и повторите.` },
          Rejected: { variant: 'danger', title: 'Операция отклонена', text: operation.error ?? 'Узел-владелец отклонил операцию.' },
          AuthRequired: { variant: 'warning', title: 'Требуется повторный вход', text: 'Войдите повторно — операция продолжится с тем же OperationID.' },
        };
        setResult(summary[operation.status] ?? {
          variant: 'warning',
          title: `Статус операции: ${operationLabel(operation.status)}`,
          text: `OperationID ${operation.operationId}. ${operation.error ?? ''}`,
        });
      }
      setOpsTick((value) => value + 1);
    } catch (error) {
      const described = describeError(error);
      setConfirmError(described.message);
    } finally {
      setConfirmBusy(false);
    }
  }, [confirm, client, loaded.runtimeConfig?.passkeyEnabled]);

  const reportOperation = useCallback((operation: OperationRecord) => {
    setRecentOperationId(operation.operationId);
    setResult({
      variant: operation.status === 'Forbidden' || operation.status === 'StaleTrust' || operation.status === 'Conflict' ? 'danger' : 'warning',
      title: operation.status === 'AcceptedLocally' ? 'Команда принята локально' : `Операция: ${operationLabel(operation.status)}`,
      text: `OperationID ${operation.operationId}. ${operation.error ?? 'Ожидает подтверждения Owner; статус доступен на странице операций.'}`,
    });
  }, []);

  if (!authenticated) {
    const pendingOps = state.operations.filter((operation) => !['Applied', 'Rejected'].includes(operation.status));
    const hasContext = state.drafts.length > 0 || pendingOps.length > 0;
    const notice = loginNotice ?? (hasContext
      ? `Сохранён контекст: черновиков ${state.drafts.length}, незавершённых операций ${pendingOps.length}. После входа операции продолжатся с тем же OperationID.`
      : undefined);
    return (
      <>
        {authError ? (
          <div className="login-shell">
            <Notice variant="danger" role="alert" title="Доступ ограничен">{authError}</Notice>
          </div>
        ) : null}
        <LoginScreen
          client={client}
          audience="admin"
          fixtureMode={fixtureMode}
          notice={notice}
          telegramBotUsername={loaded.runtimeConfig?.telegramBotUsername}
          onSuccess={() => { void handleLoginSuccess(); }}
        />
      </>
    );
  }

  const recentOperation = recentOperationId ? client.tracker.get(recentOperationId) : null;
  const pageProps: PageProps = {
    client,
    fixtureMode,
    passkeyEnabled,
    opsTick,
    askConfirm,
    reportOperation,
    onCompleted: () => state.refresh(),
    navigate,
  };

  const renderSection = () => {
    if (!session) return null;
    const limitation = fixtureMode ? undefined : OUT_OF_RELEASE_SECTION_BY_ID[section];
    if (limitation) return <OutOfReleaseSection limitation={limitation} />;
    switch (section) {
      case 'monitoring': return <MonitoringPage {...pageProps} />;
      case 'requests': return <RequestsPage {...pageProps} />;
      case 'users': return <UsersPage {...pageProps} />;
      case 'trust': return <TrustPage {...pageProps} />;
      case 'roles': return <RolesPage {...pageProps} />;
      case 'profiles': return <ProfilesPage {...pageProps} />;
      case 'nodes': return <NodesPage {...pageProps} />;
      case 'cascades': return <CascadesPage {...pageProps} />;
      case 'limits': return <LimitsPage {...pageProps} />;
      case 'billing': return <BillingPage {...pageProps} />;
      case 'operations': return <OperationsPage {...pageProps} operations={state.operations} drafts={state.drafts} />;
      case 'settings': return <SettingsPage {...pageProps} theme={theme} setTheme={setTheme} snapshot={state.snapshot} refresh={state.refresh} onLogout={async () => { await client.logout().catch(() => undefined); state.refresh(); }} />;
      default: return null;
    }
  };

  const semanticsFor = (item: NavItem) => {
    if (!item.permissions) return true;
    return client.hasPermission(item.permissions);
  };

  return (
    <div className="ad-shell" data-admin-shell>
      <div className={`ad-sidebar-backdrop ${navOpen ? 'is-open' : ''}`.trim()} aria-hidden="true" onClick={() => setNavOpen(false)} />
      <aside className={`ad-sidebar ${navOpen ? 'is-open' : ''}`.trim()} id="admin-sidebar" aria-label="Admin Avari Cluster">
        <a className="av-brand ad-sidebar__brand" href="#monitoring" aria-label="Avari Cluster, Admin" onClick={(event) => { event.preventDefault(); navigate('monitoring'); }}>
          <span className="av-brand__mark" aria-hidden="true"><span className="av-brand__water" /></span>
          <span className="av-brand__text">
            <span className="av-brand__name">Avari<span className="av-brand__accent">.Keys</span></span>
            <small>{APP_VERSION_LABEL} · Admin</small>
          </span>
        </a>
        <div className="ad-sidebar__group">
          <p className="ad-nav-group__label">Разделы</p>
          <nav className="av-nav ad-nav" aria-label="Разделы админки">
            {visibleNav.map((item) => {
              const allowed = semanticsFor(item);
              const limitation = !fixtureMode ? OUT_OF_RELEASE_SECTION_BY_ID[item.id] : undefined;
              const disabled = !allowed || !!limitation;
              return (
                <a
                  key={item.id}
                  className="av-nav__item"
                  href={`#${item.id}`}
                  aria-current={section === item.id ? 'page' : undefined}
                  aria-disabled={disabled || undefined}
                  title={limitation ? `${item.label}: ${limitation.detail}` : !allowed ? `Недостаточно прав для раздела ${item.label}` : undefined}
                  onClick={(event) => {
                    if (!allowed) {
                      event.preventDefault();
                      setResult({ variant: 'warning', title: 'Раздел недоступен', text: `Недостаточно прав для раздела ${item.label}.` });
                      return;
                    }
                    if (limitation) {
                      event.preventDefault();
                      setResult({ variant: 'warning', title: 'Раздел недоступен', text: `${item.label}: ${limitation.detail}` });
                      return;
                    }
                    event.preventDefault();
                    navigate(item.id);
                  }}
                >
                  <span className="av-nav-icon" aria-hidden="true"><Icon name={item.icon} /></span>
                  <span className="ad-nav__label">{item.label}</span>
                  {limitation ? <span className="av-badge av-badge--warning" style={{ marginLeft: 'auto', fontSize: 10 }}>Вне 1-го релиза</span> : null}
                </a>
              );
            })}
          </nav>
        </div>
        <div className="ad-sidebar__spacer" />
        <div className="ad-sidebar__footer">
          <ThemeSwitch theme={theme} onChange={setTheme} />
          <p className="ad-sidebar__meta">{fixtureMode ? 'Fixtures · синтетические данные' : 'Реальный API'}</p>
        </div>
      </aside>

      <div className="ad-main">
        <header className="ad-topbar">
          <div className="ad-topbar__inner">
            <button
              className="av-btn av-btn--icon ad-menu-btn"
              type="button"
              aria-label={navOpen ? 'Закрыть меню' : 'Открыть меню'}
              aria-controls="admin-sidebar"
              aria-expanded={navOpen}
              onClick={() => setNavOpen((open) => !open)}
            >
              <Icon name="menu" />
            </button>
            <div className="ad-topbar__title admin-topbar-title">
              Админка <span className="av-muted">/</span> <strong>{SECTION_TITLES[section]}</strong>
            </div>
            <div className="ad-topbar__spacer" />
            <div className="ad-topbar__actions">
              {fixtureMode ? <span className="av-badge av-badge--warning" title="Fixtures не являются свидетельством готовности">Fixtures</span> : null}
              {state.snapshot.pinnedNodeId ? <span className="av-badge av-badge--info" title="Ручной выбор закреплён">Закреплён {state.snapshot.pinnedNodeId}</span> : null}
              <span className="ad-api" title={`Текущий API Node: ${state.snapshot.selected?.id ?? '—'}. ${state.snapshot.selected?.url ?? ''}`}>
                <span className="ad-api__dot" aria-hidden="true" />
                <span className="av-small">API · {state.snapshot.selected?.id ?? 'нет'}</span>
              </span>
              <span className="ad-admin admin-topbar-user">
                <span className="av-avatar av-avatar--sm" aria-hidden="true">{(session.actorId || 'A').slice(0, 1).toUpperCase()}</span>
                <span className="ad-admin__name">{session.actorId}</span>
                <span className="av-badge av-badge--info">{session.role}</span>
              </span>
            </div>
          </div>
        </header>

        <main className="ad-content">
          <div className="ad-content__inner">
            <div className="lk-banner-slot">
              <ConnectionBanner
                client={client}
                snapshot={state.snapshot}
                sessionAccepted={state.sessionAccepted}
                onLoginRequired={() => {
                  setLoginNotice('Сессия не принята новым API Node. Черновик и статус операции сохранены.');
                  state.refresh();
                }}
              />
            </div>
            {result ? (
              <div ref={resultRef} tabIndex={-1} role={result.variant === 'danger' ? 'alert' : 'status'} data-testid="result-notice">
                <Notice
                  variant={result.variant}
                  title={result.title}
                  actions={<button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => setResult(null)}>Скрыть</button>}
                >
                  {result.text}
                </Notice>
              </div>
            ) : null}
            {recentOperation && section !== 'operations' ? (
              <div className="av-page-stack" style={{ marginBottom: 18 }}>
                <OperationCard client={client} operation={recentOperation} />
              </div>
            ) : null}
            {renderSection()}
          </div>
        </main>
      </div>

      <ConfirmDialog
        open={!!confirm}
        title={confirm?.title ?? ''}
        subtitle={confirm?.subtitle}
        targetLabel={confirm?.targetLabel ?? ''}
        target={confirm?.target ?? ''}
        consequence={confirm?.consequence ?? ''}
        confirmLabel={confirm?.confirmLabel ?? 'Подтвердить'}
        danger={confirm?.danger}
        busy={confirmBusy}
        error={confirmError}
        extra={confirm?.extra}
        onConfirm={() => { void executeConfirm(); }}
        onCancel={() => { if (!confirmBusy) { setConfirm(null); setConfirmError(null); } }}
      />
    </div>
  );
}

function OutOfReleaseSection({ limitation }: { limitation: OutOfReleaseSectionInfo }) {
  return (
    <section className="ad-panel" aria-labelledby="out-of-release-title" data-testid="out-of-release-section">
      <div className="ad-page-head">
        <div>
          <p className="av-eyebrow">Админка / {limitation.title}</p>
          <h1 id="out-of-release-title">{limitation.title}: ожидает смежный контракт</h1>
          <p className="av-secondary">{limitation.detail}</p>
        </div>
      </div>
      <Notice variant="warning" title="Раздел недоступен в текущем контракте" testId="out-of-release-notice">
        Полные contracts/e06-v6/v7/v8 и клиентские разделы первого релиза интегрированы; скрытых разделов вне релиза нет. Сводка состава релиза доступна в «Настройках».
      </Notice>
    </section>
  );
}

export function forbidNotice(title = 'Недостаточно прав'): React.ReactNode {
  return <Notice variant="danger" role="alert" title={title}>У текущей роли нет права на это действие. Запрещённое действие не исполняется даже при прямом вызове API.</Notice>;
}

export { IconSprite, Brand, StatusBadge };
