import { useMemo, useState } from 'react';
import {
  ConfigExportSheet,
  EmptyState,
  ErrorState,
  Notice,
  OperationList,
  Sheet,
  Skeleton,
  StatusBadge,
  ThemeSwitch,
  type ThemeName,
} from '@avari/ui-react';
import type {
  AccessRequest,
  BillingPayment,
  CascadeInfo,
  CascadePolicy,
  CascadePolicyRule,
  CatalogUser,
  LimitRecord,
  MembershipRecord,
  MonitoringCheck,
  NodeInfo,
  NodeSelectorSnapshot,
  OperationRecord,
  Profile,
  RoleAccount,
  RoutingProposal,
} from '@avari/client-sdk';
import { protocolDisplayName } from '@avari/client-sdk';
import { describeError, formatDate, formatTime, useAsyncData } from './hooks';
import { BILLING_ACTIONS_V7, OUT_OF_RELEASE_MUTATIONS, OUT_OF_RELEASE_SECTIONS, OWNER_SCOPE_DECISION, READ_ONLY_REASON, READ_ONLY_SECTIONS } from './backend-limits';
import type { PageProps } from './App';

function AsyncContent<T>({
  loading,
  error,
  data,
  reload,
  children,
  empty,
}: {
  loading: boolean;
  error?: unknown;
  data?: T;
  reload: () => void;
  children: (data: T) => React.ReactNode;
  empty?: React.ReactNode;
}) {
  if (loading && data === undefined) return <Skeleton />;
  if (error) {
    const described = describeError(error);
    if (described.forbidden) {
      return (
        <Notice
          variant="danger"
          role="alert"
          title="Отказ прав"
          actions={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload}>Повторить</button>}
        >
          {described.message}. Запрещённое действие не исполняется на сервере даже при прямом вызове API.
        </Notice>
      );
    }
    return <ErrorState title="Не удалось загрузить данные" error={described.message} retry={reload} />;
  }
  if (data === undefined) return <>{empty ?? <EmptyState title="Данных пока нет" />}</>;
  return <>{children(data)}</>;
}

function PageHead({
  id,
  eyebrow,
  title,
  description,
  actions,
}: {
  id?: string;
  eyebrow: string;
  title: string;
  description?: string;
  actions?: React.ReactNode;
}) {
  return (
    <div className="ad-page-head">
      <div>
        <p className="av-eyebrow">{eyebrow}</p>
        <h1 id={id}>{title}</h1>
        {description ? <p>{description}</p> : null}
      </div>
      {actions ? <div className="ad-page-head__actions">{actions}</div> : null}
    </div>
  );
}

function noGrant(actions: string | string[]): string {
  const action = Array.isArray(actions) ? actions[0] : actions;
  return `Нет выданного grant для действия ${action}.`;
}

// ============================== Monitoring (E07-S05) ==============================

export function MonitoringPage({ client, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.getMonitoring(), [client, opsTick]);
  const [selected, setSelected] = useState<MonitoringCheck | null>(null);
  const canWriteTrust = client.hasGrant('trust:checkpoint');
  return (
    <section className="ad-panel" aria-labelledby="monitoring-title">
      <PageHead
        id="monitoring-title"
        eyebrow="Админка / Мониторинг"
        title="Мониторинг кластера"
        description="Источник, время, путь и свежесть каждой проверки. Недоступность Collector видна отдельно и не скрывает локальные данные."
        actions={
          <>
            {canWriteTrust ? (
              <button
                type="button"
                className="av-btn av-btn--secondary av-btn--sm"
                onClick={() => askConfirm({
                  title: 'Обновить trust checkpoint?',
                  targetLabel: 'Критическое действие',
                  target: 'Trust checkpoint кластера',
                  consequence: 'Будет запрошен свежий подписанный снимок истории доверия. Без свежего доверия критические действия отклоняются.',
                  confirmLabel: 'Обновить checkpoint',
                  action: async () => {
                    const operation = await client.api.refreshTrustCheckpoint();
                    reportOperation(operation);
                    return operation;
                  },
                })}
              >
                Обновить доверие
              </button>
            ) : null}
            <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>
              {loading ? 'Обновляем…' : 'Обновить'}
            </button>
          </>
        }
      />
      <AsyncContent loading={loading} error={error} data={data} reload={reload}>
        {(overview) => (
          <>
            {overview.stale ? (
              <Notice variant="warning" role="status" title="Данные могут быть устаревшими">
                Последнее обновление {formatDate(overview.collected_at)}. Сохранённые данные не выдаются за актуальные.
              </Notice>
            ) : null}
            {!overview.collector_available ? (
              <Notice variant="danger" role="alert" title="Collector недоступен" testId="collector-unavailable">
                {overview.collector_error ?? 'Часть данных недоступна. Локальные наблюдения продолжают работать.'}
              </Notice>
            ) : null}
            {overview.partial && overview.collector_available ? (
              <Notice variant="warning" title="Часть данных недоступна">Доступные источники показаны ниже; недоступные блоки явно отмечены.</Notice>
            ) : null}
            <div className="av-card ad-card-list" aria-label="Источники наблюдений">
              <h2 className="av-card__title">Источники</h2>
              <div className="ad-table-wrap">
                <table className="ad-table ad-table--stack">
                  <thead>
                    <tr><th scope="col">Источник</th><th scope="col">Статус</th><th scope="col">Время</th><th scope="col">Ошибка</th></tr>
                  </thead>
                  <tbody>
                    {overview.sources.map((source) => (
                      <tr key={source.id}>
                        <td data-label="Источник"><strong>{source.name}</strong></td>
                        <td data-label="Статус"><StatusBadge status={source.status === 'ok' ? 'Active' : 'Unavailable'} label={source.status === 'ok' ? 'Доступен' : 'Недоступен'} /></td>
                        <td data-label="Время">{formatTime(source.at)}</td>
                        <td data-label="Ошибка">{source.error ?? '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
            {overview.zones.map((zone) => (
              <section key={zone.id} className="av-card ad-card-list" aria-labelledby={`zone-${zone.id}`}>
                <div className="av-row av-between">
                  <h2 className="av-card__title" id={`zone-${zone.id}`}>{zone.title}</h2>
                  <span className="av-badge av-badge--neutral">{zone.checks.length} проверок</span>
                </div>
                {zone.checks.length === 0 ? (
                  <p className="ad-empty-inline">Активных аварий нет.</p>
                ) : (
                  <div className="ad-table-wrap">
                    <table className="ad-table ad-table--stack">
                      <thead>
                        <tr><th scope="col">Проверка</th><th scope="col">Источник</th><th scope="col">Путь</th><th scope="col">Результат</th><th scope="col">Время и свежесть</th><th scope="col">Действие</th></tr>
                      </thead>
                      <tbody>
                        {zone.checks.map((check) => (
                          <tr key={check.id}>
                            <td data-label="Проверка"><strong>{check.kind}</strong><div className="ad-table__hint">{check.target}</div></td>
                            <td data-label="Источник">{check.source}</td>
                            <td data-label="Путь">{check.path ?? '—'} · {check.protocol ?? '—'}</td>
                            <td data-label="Результат"><StatusBadge status={check.result} /></td>
                            <td data-label="Время и свежесть">{formatTime(check.at)}<div className="ad-table__hint">{check.freshness_seconds != null ? `${check.freshness_seconds} с назад` : 'свежесть неизвестна'}</div></td>
                            <td data-label="Действие" className="ad-cell-actions">
                              <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => setSelected(check)}>Детальная проверка</button>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </section>
            ))}
            <Sheet open={!!selected} onClose={() => setSelected(null)} title="Детальная проверка" subtitle={selected ? `${selected.source} · ${formatTime(selected.at)}` : undefined} wide>
              {selected ? (
                <>
                  <div className="av-detail-grid">
                    <div><span>Источник</span><strong>{selected.source}</strong></div>
                    <div><span>Тип проверки</span><strong>{selected.kind}</strong></div>
                    <div><span>Объект</span><strong>{selected.target}</strong></div>
                    <div><span>Путь</span><strong>{selected.path ?? '—'}</strong></div>
                    <div><span>Протокол</span><strong>{selected.protocol ?? '—'}</strong></div>
                    <div><span>Свежесть</span><strong>{selected.freshness_seconds != null ? `${selected.freshness_seconds} с` : 'неизвестна'}</strong></div>
                    <div><span>Время</span><strong>{formatDate(selected.at)}</strong></div>
                    <div><span>Результат</span><strong><StatusBadge status={selected.result} /></strong></div>
                  </div>
                  <Notice variant={selected.result === 'ok' ? 'success' : 'warning'} title="Итог проверки">
                    {selected.detail ?? 'Дополнительных деталей нет.'}
                  </Notice>
                  <div className="av-sheet__actions">
                    <button type="button" className="av-btn av-btn--ghost" onClick={() => setSelected(null)} data-autofocus>Закрыть</button>
                  </div>
                </>
              ) : null}
            </Sheet>
          </>
        )}
      </AsyncContent>
    </section>
  );
}

// ============================== Requests ==============================

export function RequestsPage({ client, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.listRequests(), [client, opsTick]);
  const canDecide = client.hasGrant('request:decide');
  const decide = (request: AccessRequest, decision: 'approve' | 'reject') => {
    if (!canDecide) return;
    askConfirm({
      title: decision === 'approve' ? 'Одобрить регистрацию?' : 'Отклонить регистрацию?',
      subtitle: 'Критическое действие: нужен свежий trust checkpoint; решение записывается в аудит узла',
      targetLabel: 'Заявитель',
      target: `${request.name ?? request.subject} · ${request.username ?? request.id} · ${request.id}`,
      consequence: decision === 'approve'
        ? 'Аккаунт станет Active с ролью user и получит стартовые grants (self:profile:read/create/export, self:limit:read). После одобрения пользователь сможет войти в Web ЛК; административные роли автоматически не выдаются.'
        : 'Заявка будет отклонена, причина сохранится в истории решений. Вход для этого логина будет запрещён (403 registration_rejected).',
      confirmLabel: decision === 'approve' ? 'Одобрить' : 'Отклонить',
      danger: decision === 'reject',
      requirePasskey: true,
      extra: decision === 'approve' ? (
        <p className="av-help">Роль после одобрения: <strong>user</strong>. Административные роли при одобрении не назначаются.</p>
      ) : (
        <div className="av-field">
          <label htmlFor="reject-reason">Причина отклонения (обязательно)</label>
          <input id="reject-reason" className="av-input" type="text" maxLength={512} placeholder="Например, не подтверждён аккаунт" />
        </div>
      ),
      action: async () => {
        let reason: string | undefined;
        if (decision === 'reject') {
          reason = (document.getElementById('reject-reason') as HTMLInputElement | null)?.value?.trim();
          if (!reason) throw new Error('Укажите причину отклонения');
        }
        const operation = await client.api.decideRequest(request, decision, reason ? { reason } : {});
        reportOperation(operation);
        reload();
        return operation;
      },
    });
  };
  return (
    <section className="ad-panel" aria-labelledby="requests-title">
      <PageHead
        id="requests-title"
        eyebrow="Админка / Заявки"
        title="Заявки на регистрацию"
        description="Самостоятельные заявки пользователей Web ЛК. До одобрения вход запрещён; одобрение выдаёт роль user и стартовые grants."
        actions={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>{loading ? 'Обновляем…' : 'Обновить'}</button>}
      />
      {!canDecide ? <Notice variant="warning" title="Только просмотр">{noGrant('request:decide')}</Notice> : null}
      <Notice variant="info" title="Критическое действие" testId="requests-scope-notice">
        Для списка нужен grant request:read, для approve/reject — критический grant request:decide и свежий trust checkpoint. Причина отказа обязательна и сохраняется в истории.
      </Notice>
      <AsyncContent loading={loading} error={error} data={data} reload={reload} empty={<EmptyState icon="inbox" title="Заявок пока нет" />}>
        {(requests) => {
          const fresh = requests.filter((request) => request.status === 'New');
          const processed = requests.filter((request) => request.status !== 'New');
          return (
            <>
              <div className="ad-section-head" style={{ marginTop: 0 }}>
                <div><h2>Новые заявки</h2><p>Счётчик обновляется после каждого решения.</p></div>
              </div>
              {fresh.length === 0 ? (
                <EmptyState icon="inbox" title="Новых заявок нет" text="Когда появятся новые заявки на регистрацию, они отобразятся здесь." />
              ) : (
                <div className="ad-card-grid">
                  {fresh.map((request) => (
                    <article key={request.id} className="ad-request" data-testid={`request-${request.id}`}>
                      <div className="ad-request__head">
                        <div className="ad-request__user">
                          <span className="av-avatar av-avatar--sm" aria-hidden="true">{(request.name ?? request.username ?? request.subject).replace('@', '').slice(0, 1).toUpperCase()}</span>
                          <div>
                            <h2 className="ad-request__name">{request.name ?? request.subject}</h2>
                            <p className="ad-request__meta">{request.username ?? request.subject} · {request.kind === 'registration' ? 'Регистрация' : request.kind} · {formatDate(request.created_at)}</p>
                          </div>
                        </div>
                        <StatusBadge status="New" />
                      </div>
                      <dl className="ad-request__info">
                        <div><dt>Запрошена роль:</dt><dd>{request.requested_role ?? 'user'}</dd></div>
                        <div><dt>ID заявки:</dt><dd className="av-mono">{request.id}</dd></div>
                      </dl>
                      <div className="ad-request__actions">
                        <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={!canDecide} title={!canDecide ? noGrant('request:decide') : undefined} onClick={() => decide(request, 'approve')}>Одобрить</button>
                        <button type="button" className="av-btn av-btn--secondary av-btn--sm" disabled={!canDecide} title={!canDecide ? noGrant('request:decide') : undefined} onClick={() => decide(request, 'reject')}>Отклонить</button>
                      </div>
                    </article>
                  ))}
                </div>
              )}
              <div className="ad-section-head">
                <div><h2>Обработанные заявки</h2><p>История решений с ролью или причиной отказа.</p></div>
              </div>
              {processed.length === 0 ? (
                <p className="ad-empty-inline">Обработанных заявок пока нет.</p>
              ) : (
                <div className="av-card">
                  <div className="ad-history-list">
                    {processed.map((request) => (
                      <div key={request.id} className="ad-history-row" data-testid={`request-processed-${request.id}`}>
                        <div className="ad-history-row__main">
                          <span className={`ad-history-row__dot ${request.status === 'Approved' ? 'ad-history-row__dot--success' : 'ad-history-row__dot--neutral'}`} aria-hidden="true" />
                          <div><strong>{request.name ?? request.username ?? request.subject}</strong> · {request.username ? `${request.username} · ` : ''}{request.status === 'Approved' ? 'Одобрена' : 'Отклонена'}{request.reason ? ` · ${request.reason}` : ''} · {request.decided_by ?? '—'} · <span className="av-mono">{request.id}</span></div>
                        </div>
                        <span className="ad-history-row__meta">{formatDate(request.decided_at)}</span>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </>
          );
        }}
      </AsyncContent>
    </section>
  );
}

// ============================== Users / Catalog ==============================

export function UsersPage({ client, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.listUsers(undefined, 100), [client, opsTick]);
  const [search, setSearch] = useState('');
  const [createOpen, setCreateOpen] = useState(false);
  const [createName, setCreateName] = useState('');
  const [formError, setFormError] = useState<string | null>(null);
  const [editUser, setEditUser] = useState<CatalogUser | null>(null);
  const [editName, setEditName] = useState('');
  const canWrite = client.hasGrant('user:write');
  const ownerId = data?.owner_id ?? 'owner';
  const epoch = data?.catalog_epoch ?? 1;

  const filtered = useMemo(() => {
    const items = data?.users ?? [];
    const query = search.trim().toLowerCase();
    if (!query) return items;
    return items.filter((user) => `${user.name} ${user.username ?? ''} ${user.id} ${user.role ?? ''}`.toLowerCase().includes(query));
  }, [data, search]);

  const submitCreate = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!createName.trim()) { setFormError('Укажите имя пользователя'); return; }
    setFormError(null);
    try {
      const operation = await client.api.createUser(createName.trim(), ownerId, epoch);
      reportOperation(operation);
      setCreateOpen(false);
      setCreateName('');
    } catch (cause) {
      setFormError(describeError(cause).message);
    }
  };

  const submitRename = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!editUser) return;
    if (!editName.trim()) { setFormError('Укажите имя'); return; }
    setFormError(null);
    try {
      const operation = await client.api.renameUser(editUser, editName.trim(), ownerId, epoch);
      reportOperation(operation);
      setEditUser(null);
    } catch (cause) {
      setFormError(describeError(cause).message);
    }
  };

  return (
    <section className="ad-panel" aria-labelledby="users-title">
      <PageHead
        id="users-title"
        eyebrow="Админка / Пользователи"
        title="Пользователи"
        description="Каталог пользователей: список, просмотр, создание, переименование и удаление в пределах отдельных grants. Изменение карточки не выдаёт права VPN."
        actions={
          <>
            <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>{loading ? 'Обновляем…' : 'Обновить'}</button>
            <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={!canWrite} title={!canWrite ? noGrant('user:write') : undefined} onClick={() => { setFormError(null); setCreateOpen(true); }}>Создать пользователя</button>
          </>
        }
      />
      {!canWrite ? <Notice variant="warning" title="Только просмотр">{noGrant('user:write')}</Notice> : null}
      {data?.stale ? <Notice variant="warning" role="status" title="Локальная реплика каталога устарела">Показаны последние подтверждённые записи; синхронизация с Owner ещё не подтверждена.</Notice> : null}
      <div className="ad-toolbar-row">
        <div className="av-field av-filter-field">
          <label htmlFor="users-search">Поиск</label>
          <input id="users-search" className="av-input" type="search" placeholder="Имя, @username или ID" value={search} onChange={(event) => setSearch(event.target.value)} />
        </div>
        <span className="ad-muted av-small">Всего: {data?.users.length ?? 0} · epoch {data?.catalog_epoch ?? '—'}</span>
      </div>
      <AsyncContent loading={loading} error={error} data={data} reload={reload} empty={<EmptyState icon="users" title="Пользователей пока нет" />}>
        {() => filtered.length === 0 ? (
          <EmptyState icon="users" title="Ничего не найдено" text="Измените поисковый запрос." action={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => setSearch('')}>Показать всех</button>} />
        ) : (
          <div className="ad-table-wrap">
            <table className="ad-table ad-table--stack">
              <thead>
                <tr><th scope="col">Пользователь</th><th scope="col">Роль</th><th scope="col">Статус</th><th scope="col">Профили</th><th scope="col">Версия</th><th scope="col">Действие</th></tr>
              </thead>
              <tbody>
                {filtered.map((user) => (
                  <tr key={user.id} data-testid={`user-row-${user.id}`}>
                    <td data-label="Пользователь"><div className="ad-table__user"><strong>{user.name}</strong><span className="ad-mono">{user.username ?? user.id}</span></div></td>
                    <td data-label="Роль"><span className="av-badge av-badge--info">{user.role ?? '—'}</span></td>
                    <td data-label="Статус"><span className="av-badge av-badge--neutral">{user.status ?? '—'}</span></td>
                    <td data-label="Профили">{user.profiles_count ?? 0}</td>
                    <td data-label="Версия" className="av-mono">{user.version}</td>
                    <td data-label="Действие" className="ad-cell-actions">
                      <button type="button" className="av-btn av-btn--secondary av-btn--sm" disabled={!canWrite} title={!canWrite ? noGrant('user:write') : undefined} onClick={() => { setEditUser(user); setEditName(user.name); setFormError(null); }}>Переименовать</button>
                      <button
                        type="button"
                        className="av-btn av-btn--ghost av-btn--sm"
                        disabled={!canWrite}
                        title={!canWrite ? noGrant('user:write') : undefined}
                        onClick={() => askConfirm({
                          title: 'Удалить пользователя?',
                          targetLabel: 'Пользователь',
                          target: `${user.name} (${user.username ?? user.id})`,
                          consequence: 'Карточка пользователя будет удалена из каталога после подтверждения Owner. Права VPN и существующие профили определяются отдельно.',
                          confirmLabel: 'Удалить',
                          danger: true,
                          action: async () => {
                            const operation = await client.api.deleteUser(user, ownerId, epoch);
                            reportOperation(operation);
                            return operation;
                          },
                        })}
                      >
                        Удалить
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </AsyncContent>

      <Sheet open={createOpen} onClose={() => setCreateOpen(false)} title="Создать пользователя" subtitle="Запись попадёт в каталог Owner">
        <form className="av-stack" onSubmit={submitCreate}>
          <div className="av-field">
            <label htmlFor="create-user-name">Имя</label>
            <input id="create-user-name" className="av-input" value={createName} onChange={(event) => setCreateName(event.target.value)} required />
          </div>
          {formError ? <Notice variant="danger" role="alert" title="Ошибка">{formError}</Notice> : null}
          <div className="av-sheet__actions">
            <button type="submit" className="av-btn av-btn--primary">Создать</button>
            <button type="button" className="av-btn av-btn--ghost" onClick={() => setCreateOpen(false)}>Отмена</button>
          </div>
        </form>
      </Sheet>
      <Sheet open={!!editUser} onClose={() => setEditUser(null)} title="Переименовать пользователя" subtitle={editUser?.username ?? editUser?.id}>
        <form className="av-stack" onSubmit={submitRename}>
          <div className="av-field">
            <label htmlFor="edit-user-name">Новое имя</label>
            <input id="edit-user-name" className="av-input" value={editName} onChange={(event) => setEditName(event.target.value)} required />
          </div>
          {formError ? <Notice variant="danger" role="alert" title="Ошибка">{formError}</Notice> : null}
          <div className="av-sheet__actions">
            <button type="submit" className="av-btn av-btn--primary">Сохранить</button>
            <button type="button" className="av-btn av-btn--ghost" onClick={() => setEditUser(null)}>Отмена</button>
          </div>
        </form>
      </Sheet>
    </section>
  );
}

// ============================== Membership / Trust / Grants ==============================

export function TrustPage({ client, fixtureMode, opsTick, askConfirm, reportOperation }: PageProps) {
  const readOnly = false;
  const { loading, data, error, reload } = useAsyncData(
    async () => {
      const [membership, trust, grants] = await Promise.all([client.api.getMembership(), client.api.getTrust(), client.api.listGrants()]);
      return { membership, trust, grants: grants.grants };
    },
    [client, opsTick],
  );
  const [issueOpen, setIssueOpen] = useState(false);
  const [memberOpen, setMemberOpen] = useState(false);
  const [editMember, setEditMember] = useState<MembershipRecord | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const [membershipError, setMembershipError] = useState<string | null>(null);
  const [checkpointToken, setCheckpointToken] = useState('');
  const canMembership = client.hasGrant('membership:write');
  const canCheckpoint = client.hasGrant('trust:checkpoint');
  const canGrant = client.hasGrant('grant:issue');
  const canRevoke = client.hasGrant('grant:revoke');

  const openMembership = (member: MembershipRecord | null = null) => {
    setEditMember(member);
    setMembershipError(null);
    setMemberOpen(true);
  };

  const submitMembership = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const subject = String(editMember?.subject ?? form.get('subject') ?? '').trim();
    const role = String(form.get('role') ?? 'operator');
    const status = String(form.get('status') ?? 'Pending') as MembershipRecord['status'];
    const note = String(form.get('note') ?? '').trim();
    const nodeIdRaw = String(form.get('node_id') ?? '').trim();
    const nodeRole = ['node', 'Entry', 'Exit', 'Owner'].includes(role);
    const nodeId = nodeRole ? (nodeIdRaw || subject) : undefined;
    if (!subject) { setMembershipError('Укажите subject (actor_id или node_id)'); return; }
    if (nodeId && nodeId !== subject) { setMembershipError('node_id должен совпадать с subject'); return; }
    setMembershipError(null);
    setMemberOpen(false);
    askConfirm({
      title: editMember ? 'Изменить membership?' : 'Добавить участника?',
      targetLabel: 'Участник',
      target: `${subject} · ${role} · ${status}${note ? ` · ${note}` : ''}`,
      consequence: 'Изменение membership критическое: сервер проверит роль, grant и свежесть доверия. Без authority-подписанного avari-membership-record-v1 операция останется AcceptedLocally с handoff; после подписи запись применится, результат попадёт в аудит.',
      confirmLabel: editMember ? 'Сохранить membership' : 'Добавить участника',
      requirePasskey: true,
      action: async () => {
        const operation = await client.api.changeMembership({
          subject, role, status,
          ...(note ? { note } : {}),
          ...(nodeId ? { nodeId } : {}),
          expectedVersion: editMember?.version ?? 0,
        });
        reportOperation(operation);
        setEditMember(null);
        return operation;
      },
    });
  };

  const changeMembership = (member: MembershipRecord, status: MembershipRecord['status']) => {
    if (!canMembership) return;
    const subject = member.actor_id ?? member.node_id ?? member.subject;
    askConfirm({
      title: status === 'Active' ? 'Активировать участника?' : status === 'Revoked' ? 'Отозвать доверие?' : 'Изменить membership?',
      targetLabel: 'Участник',
      target: `${subject} · ${member.role ?? '—'}`,
      consequence: status === 'Revoked'
        ? 'Новые команды от участника будут отклонены; ожидающие операции проверяются повторно. Действие критическое и требует свежего доверия.'
        : 'Изменение membership критическое: сервер проверит роль, grant и свежесть доверия, результат попадёт в аудит.',
      confirmLabel: status === 'Revoked' ? 'Отозвать' : 'Подтвердить',
      danger: status === 'Revoked',
      requirePasskey: true,
      action: async () => {
        const operation = await client.api.changeMembership({ subject, role: member.role, status, expectedVersion: member.version ?? 0 });
        reportOperation(operation);
        return operation;
      },
    });
  };

  const submitGrant = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const input = {
      actor_id: String(form.get('actor_id') ?? '').trim(),
      action: String(form.get('action') ?? ''),
      role: String(form.get('role') ?? 'web-admin'),
      owner_id: String(form.get('owner_id') ?? '').trim() || undefined,
      profile_id: String(form.get('profile_id') ?? '').trim() || undefined,
    };
    setIssueOpen(false);
    askConfirm({
      title: 'Выдать grant?',
      targetLabel: 'Grant',
      target: `${input.action} · ${input.actor_id} · роль ${input.role}`,
      consequence: 'Выдача полномочия критическая. Authority-подписанный grant/event проверяется Node; без подписи операция останется AcceptedLocally с signing request/handoff. Отзыв действует на новые команды и ожидающие операции.',
      confirmLabel: 'Выдать grant',
      requirePasskey: true,
      action: async () => {
        const operation = await client.api.issueGrant(input);
        reportOperation(operation);
        return operation;
      },
    });
  };

  return (
    <section className="ad-panel" aria-labelledby="trust-title">
      <PageHead
        id="trust-title"
        eyebrow="Админка / Доступ и доверие"
        title="Membership и доверие"
        description="Состав участников, свежесть доверия и выданные grants. Критические изменения требуют подтверждения в UI, свежего доверия и аудита на сервере."
        actions={
          <>
            <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>{loading ? 'Обновляем…' : 'Обновить'}</button>
            {canGrant ? <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={readOnly} title={readOnly ? READ_ONLY_REASON : undefined} onClick={() => { setFormError(null); setIssueOpen(true); }}>Выдать grant</button> : null}
          </>
        }
      />
      {!fixtureMode ? (
        <Notice variant="info" role="status" title="Authority-подпись handoff" testId="authority-handoff-notice">
          Изменения membership, grants и trust checkpoint требуют authority-подписанного события. После подтверждения операция получает handoff (подписываемый payload/challenge) и остаётся AcceptedLocally, пока оператор не доставит подпись; статус и handoff показаны в карточке операции. Приватный authority-ключ на Node не хранится.
        </Notice>
      ) : null}
      <AsyncContent loading={loading} error={error} data={data} reload={reload}>
        {({ membership, trust, grants }) => (
          <>
            {!trust.fresh ? (
              <Notice variant="danger" role="alert" title="Требуется актуальное доверие" testId="stale-trust-banner">
                {trust.stale_reason ?? 'Свежесть доверия истекла.'} Критические действия будут отклонены сервером независимо от UI.
              </Notice>
            ) : (
              <Notice variant="success" title="Доверие актуально">Проверено {formatDate(trust.checked_at)} · действует до {formatDate(trust.valid_until)}.</Notice>
            )}
            <div className="av-card ad-card-list">
              <div className="av-row av-between">
                <div>
                  <h2 className="av-card__title">Trust checkpoint</h2>
                  <p className="av-card__sub">Кластер {trust.cluster} · версия {trust.checkpoint_version ?? '—'} · authority {trust.authority ?? '—'}</p>
                </div>
                <button
                  type="button"
                  className="av-btn av-btn--secondary av-btn--sm"
                  disabled={!canCheckpoint || readOnly}
                  title={readOnly ? READ_ONLY_REASON : !canCheckpoint ? noGrant('trust:checkpoint') : undefined}
                  onClick={() => askConfirm({
                    title: 'Обновить trust checkpoint?',
                    targetLabel: 'Кластер',
                    target: trust.cluster,
                    consequence: 'Сервер запросит challenge и свежий подписанный authority снимок истории. При устаревшем доверии критическое действие будет отклонено; при отсутствии подписи операция останется AcceptedLocally с handoff.',
                    confirmLabel: 'Обновить checkpoint',
                    requirePasskey: true,
                    action: async () => {
                      const operation = await client.api.refreshTrustCheckpoint();
                      reportOperation(operation);
                      return operation;
                    },
                  })}
                >
                  Обновить checkpoint
                </button>
              </div>
              <div className="av-field" style={{ marginTop: 12 }}>
                <label htmlFor="trust-checkpoint-token">Подписанный checkpoint (compact JWS)</label>
                <textarea
                  id="trust-checkpoint-token"
                  className="av-input"
                  rows={2}
                  value={checkpointToken}
                  onChange={(event) => setCheckpointToken(event.target.value)}
                  placeholder="Вставьте checkpoint, подписанный offline authority"
                />
                <p className="av-help">Challenge handoff можно подписать offline (`avari-membership checkpoint`) и доставить подписанный JWS сюда или через operator mTLS. Приватный ключ authority в UI и Node не передаётся.</p>
              </div>
              <div className="ad-inline-actions">
                <button
                  type="button"
                  className="av-btn av-btn--primary av-btn--sm"
                  disabled={!canCheckpoint || readOnly || !checkpointToken.trim()}
                  title={readOnly ? READ_ONLY_REASON : !canCheckpoint ? noGrant('trust:checkpoint') : undefined}
                  onClick={() => askConfirm({
                    title: 'Применить подписанный trust checkpoint?',
                    targetLabel: 'Кластер',
                    target: trust.cluster,
                    consequence: 'Node проверит подпись authority, кластер, узел, challenge, TTL и монотонность истории. Неподписанный, чужой, просроченный или replay checkpoint будет отклонён; токен не пишется в аудит.',
                    confirmLabel: 'Применить checkpoint',
                    requirePasskey: true,
                    action: async () => {
                      const operation = await client.api.refreshTrustCheckpoint({ checkpoint: checkpointToken.trim() });
                      reportOperation(operation);
                      setCheckpointToken('');
                      return operation;
                    },
                  })}
                >
                  Применить checkpoint
                </button>
                <button type="button" className="av-btn av-btn--ghost av-btn--sm" disabled={!checkpointToken} onClick={() => setCheckpointToken('')}>Очистить</button>
              </div>
              {!canCheckpoint ? <p className="ad-muted av-small">{noGrant('trust:checkpoint')}</p> : null}
            </div>

            <section className="av-card ad-card-list" aria-labelledby="membership-title">
              <div className="ad-section-head" style={{ marginTop: 0 }}>
                <div><h2 id="membership-title">Membership</h2><p>Регистрация Node и учётные записи администраторов. Изменения — критический scope с authority-подписью.</p></div>
                <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={!canMembership || readOnly} title={readOnly ? READ_ONLY_REASON : !canMembership ? noGrant('membership:write') : undefined} onClick={() => openMembership(null)}>Добавить участника</button>
              </div>
              {!canMembership ? <Notice variant="warning" title="Только просмотр">{noGrant('membership:write')}</Notice> : null}
              <div className="ad-table-wrap">
                <table className="ad-table ad-table--stack">
                  <thead><tr><th scope="col">Участник</th><th scope="col">Роль</th><th scope="col">Статус</th><th scope="col">Ключ</th><th scope="col">Обновлено</th><th scope="col">Действие</th></tr></thead>
                  <tbody>
                    {membership.memberships.map((member) => {
                      const subject = member.actor_id ?? member.node_id ?? member.subject;
                      return (
                        <tr key={`${subject}-${member.role ?? ''}`}>
                          <td data-label="Участник"><div className="ad-table__user"><strong>{subject}</strong><span className="ad-mono">{member.expires_at ? `до ${formatDate(member.expires_at)}` : 'без срока'}</span></div></td>
                          <td data-label="Роль">{member.role ?? '—'}</td>
                          <td data-label="Статус"><StatusBadge status={member.status} /></td>
                          <td data-label="Ключ" className="av-mono">{member.key_fingerprint ?? '—'}</td>
                          <td data-label="Обновлено">{formatDate(member.updated_at)}</td>
                          <td data-label="Действие" className="ad-cell-actions">
                            {member.status !== 'Active' ? (
                              <button type="button" className="av-btn av-btn--secondary av-btn--sm" disabled={!canMembership || readOnly} title={readOnly ? READ_ONLY_REASON : !canMembership ? noGrant('membership:write') : undefined} onClick={() => changeMembership(member, 'Active')}>Активировать</button>
                            ) : (
                              <button type="button" className="av-btn av-btn--ghost av-btn--sm" disabled={!canMembership || readOnly} title={readOnly ? READ_ONLY_REASON : !canMembership ? noGrant('membership:write') : undefined} onClick={() => changeMembership(member, 'Revoked')}>Отозвать</button>
                            )}
                            <button type="button" className="av-btn av-btn--ghost av-btn--sm" disabled={!canMembership || readOnly} title={readOnly ? READ_ONLY_REASON : !canMembership ? noGrant('membership:write') : undefined} onClick={() => openMembership(member)}>Изменить</button>
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            </section>

            <section className="av-card ad-card-list" aria-labelledby="grants-title">
              <div className="ad-section-head" style={{ marginTop: 0 }}>
                <div><h2 id="grants-title">Grants</h2><p>Ограниченные полномочия. Права не выводятся из типа интерфейса или заголовка запроса.</p></div>
              </div>
              {grants.length === 0 ? (
                <EmptyState icon="shield" title="Выданных grants нет" />
              ) : (
                <div className="ad-table-wrap">
                  <table className="ad-table ad-table--stack">
                    <thead><tr><th scope="col">Grant</th><th scope="col">Действие</th><th scope="col">Роль</th><th scope="col">Область</th><th scope="col">Срок</th><th scope="col">Статус</th><th scope="col">Действие</th></tr></thead>
                    <tbody>
                      {grants.map((grant) => (
                        <tr key={grant.grant_id}>
                          <td data-label="Grant" className="av-mono">{grant.grant_id}</td>
                          <td data-label="Действие" className="av-mono">{grant.action}</td>
                          <td data-label="Роль">{grant.role}</td>
                          <td data-label="Область">{grant.owner_id ?? '—'}{grant.profile_id ? ` / ${grant.profile_id}` : ''}</td>
                          <td data-label="Срок">{grant.not_after ? formatDate(new Date(grant.not_after * 1000).toISOString()) : '—'}</td>
                          <td data-label="Статус"><StatusBadge status={grant.revoked ? 'Revoked' : grant.trust_fresh === false ? 'StaleTrust' : 'Active'} /></td>
                          <td data-label="Действие" className="ad-cell-actions">
                            <button
                              type="button"
                              className="av-btn av-btn--ghost av-btn--sm"
                              disabled={!canRevoke || !!grant.revoked || readOnly}
                              title={readOnly ? READ_ONLY_REASON : !canRevoke ? noGrant('grant:revoke') : undefined}
                              onClick={() => askConfirm({
                                title: 'Отозвать grant?',
                                targetLabel: 'Grant',
                                target: `${grant.grant_id} · ${grant.action} · ${grant.role}`,
                                consequence: 'Отзыв действует на новые команды и ожидающие операции. Критическое действие требует свежего доверия.',
                                confirmLabel: 'Отозвать grant',
                                danger: true,
                                action: async () => {
                                  const operation = await client.api.revokeGrant(grant);
                                  reportOperation(operation);
                                  return operation;
                                },
                              })}
                            >
                              Отозвать
                            </button>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </section>
          </>
        )}
      </AsyncContent>

      <Sheet open={issueOpen} onClose={() => setIssueOpen(false)} title="Выдать grant" subtitle="Действие критическое — подтверждение и аудит обязательны">
        <form className="av-stack" onSubmit={submitGrant}>
          <div className="av-form-grid">
            <div className="av-field">
              <label htmlFor="grant-actor">Учётная запись (actor_id)</label>
              <input id="grant-actor" name="actor_id" className="av-input" required placeholder="admin-main" />
            </div>
            <div className="av-field">
              <label htmlFor="grant-action">Действие</label>
              <select id="grant-action" name="action" className="av-select" defaultValue="profile:read">
                {['create', 'revoke', 'block', 'unblock', 'rotate', 'export', 'critical:create', 'critical:rotate', 'critical:export', 'profile:read', 'profile:update', 'node:read', 'node:write', 'cascade:read', 'cascade:write', 'user:read', 'user:write', 'request:read', 'request:decide', 'membership:read', 'membership:write', 'trust:read', 'trust:checkpoint', 'grant:read', 'grant:issue', 'grant:revoke', 'role:assign', 'audit:read', 'operation:read', 'billing:read', 'billing:adjust', 'billing:review', 'billing:configure', 'limit:read', 'limit:write', 'self:profile:read', 'self:profile:create', 'self:profile:export', 'self:limit:read', 'self:balance:read', 'self:billing:pay', 'self:billing:snooze', 'self:request:create', 'self:request:read'].map((action) => (
                  <option key={action} value={action}>{action}</option>
                ))}
              </select>
            </div>
            <div className="av-field">
              <label htmlFor="grant-role">Роль</label>
              <select id="grant-role" name="role" className="av-select" defaultValue="web-admin">
                <option value="web-admin">web-admin</option>
                <option value="user">user</option>
              </select>
            </div>
            <div className="av-field">
              <label htmlFor="grant-owner">Owner (необязательно)</label>
              <input id="grant-owner" name="owner_id" className="av-input" placeholder="node-a" />
            </div>
            <div className="av-field">
              <label htmlFor="grant-profile">Profile/ресурс (необязательно)</label>
              <input id="grant-profile" name="profile_id" className="av-input" placeholder="p-laptop" />
            </div>
          </div>
          {formError ? <Notice variant="danger" role="alert" title="Ошибка">{formError}</Notice> : null}
          <div className="av-sheet__actions">
            <button type="submit" className="av-btn av-btn--primary">Продолжить</button>
            <button type="button" className="av-btn av-btn--ghost" onClick={() => setIssueOpen(false)}>Отмена</button>
          </div>
        </form>
      </Sheet>

      <Sheet
        open={memberOpen}
        onClose={() => setMemberOpen(false)}
        title={editMember ? 'Изменить membership' : 'Добавить участника'}
        subtitle={`Критическое действие: authority-подпись и свежий trust${editMember ? ` · ожидаемая версия ${editMember.version ?? 0}` : ''}`}
      >
        <form className="av-stack" onSubmit={submitMembership} key={editMember?.subject ?? 'new-member'}>
          <div className="av-form-grid">
            <div className="av-field">
              <label htmlFor="membership-subject">Subject (actor_id или node_id)</label>
              <input id="membership-subject" name="subject" className="av-input" required defaultValue={editMember?.subject ?? ''} readOnly={!!editMember} placeholder="operator-1" />
            </div>
            <div className="av-field">
              <label htmlFor="membership-role">Роль</label>
              <select id="membership-role" name="role" className="av-select" defaultValue={editMember?.role ?? 'operator'}>
                <option value="operator">operator</option>
                <option value="user">user</option>
                <option value="web-admin">web-admin</option>
                <option value="desktop-admin">desktop-admin</option>
                <option value="node">node</option>
                <option value="Entry">Entry</option>
                <option value="Exit">Exit</option>
                <option value="Owner">Owner</option>
              </select>
            </div>
            <div className="av-field">
              <label htmlFor="membership-status">Статус</label>
              <select id="membership-status" name="status" className="av-select" defaultValue={editMember?.status ?? 'Pending'}>
                <option value="Pending">Pending</option>
                <option value="Active">Active</option>
                <option value="Revoked">Revoked</option>
                <option value="Expired">Expired</option>
              </select>
            </div>
            <div className="av-field">
              <label htmlFor="membership-node-id">Node ID (для node-ролей)</label>
              <input id="membership-node-id" name="node_id" className="av-input" defaultValue={editMember?.node_id ?? ''} placeholder="совпадает с subject" />
            </div>
            <div className="av-field">
              <label htmlFor="membership-note">Примечание (необязательно)</label>
              <input id="membership-note" name="note" className="av-input" defaultValue={editMember?.note ?? ''} placeholder="Например, доступ оператора" maxLength={256} />
            </div>
          </div>
          {membershipError ? <Notice variant="danger" role="alert" title="Ошибка">{membershipError}</Notice> : null}
          <Notice variant="info" title="Authority handoff">
            Без authority-подписанного события операция останется AcceptedLocally, а в карточке операции появится signing_payload для offline-подписи (`avari-membership sign-json`). Отзыв блокирует ожидающие admin-операции субъекта и новые session-команды.
          </Notice>
          <div className="av-sheet__actions">
            <button type="submit" className="av-btn av-btn--primary">Продолжить</button>
            <button type="button" className="av-btn av-btn--ghost" onClick={() => setMemberOpen(false)}>Отмена</button>
          </div>
        </form>
      </Sheet>
    </section>
  );
}

// ============================== Roles ==============================

export function RolesPage({ client, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.getRoleMatrix(), [client, opsTick]);
  const canAssign = client.hasGrant('role:assign');
  const [targetRoles, setTargetRoles] = useState<Record<string, 'user' | 'web-admin'>>({});
  const accounts = data?.accounts ?? [];
  const session = client.auth.session;
  const assignableRoles = (data?.roles ?? []).filter((role) => role.assignable !== false && (role.id === 'user' || role.id === 'web-admin'));
  const roleOptions = assignableRoles.length > 0
    ? assignableRoles
    : [
        { id: 'user', name: 'Пользователь', servers: [] },
        { id: 'web-admin', name: 'Web Admin', servers: [] },
      ];

  const changeRole = (account: RoleAccount) => {
    if (!canAssign) return;
    const selected = targetRoles[account.actor_id];
    const nextRole = selected ?? (account.role === 'user' ? 'web-admin' : 'user');
    if (nextRole === account.role) return;
    askConfirm({
      title: 'Сменить роль аккаунта?',
      subtitle: 'Критическое действие: нужен свежий trust checkpoint; решение записывается в аудит role_assign',
      targetLabel: 'Аккаунт',
      target: `${account.name ?? account.login} (${account.login}) · ${account.actor_id}`,
      consequence: `Роль будет изменена: ${account.role} → ${nextRole}. Сессии целевого аккаунта будут отозваны (потребуется повторный вход). Новые административные grants автоматически не выдаются; старые grants другой роли перестают действовать. Ожидаемая версия: ${account.version}.`,
      confirmLabel: 'Сменить роль',
      requirePasskey: true,
      extra: (
        <div className="av-field">
          <p className="av-help">Новая роль: <strong>{nextRole}</strong>. Optimistic concurrency: expected_version = <span className="av-mono">{account.version}</span>. При конфликте версии (409) обновите список и повторите.</p>
        </div>
      ),
      action: async () => {
        const operation = await client.api.assignRole(account, nextRole);
        reportOperation(operation);
        setTargetRoles((previous) => {
          const next = { ...previous };
          delete next[account.actor_id];
          return next;
        });
        reload();
        return operation;
      },
    });
  };

  return (
    <section className="ad-panel" aria-labelledby="roles-title">
      <PageHead
        id="roles-title"
        eyebrow="Админка / Роли"
        title="Роли и аккаунты"
        description="Назначение ролей существующим аккаунтам: user ↔ web-admin. desktop-admin вне первого релиза."
        actions={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>{loading ? 'Обновляем…' : 'Обновить'}</button>}
      />
      {!canAssign ? <Notice variant="warning" title="Только просмотр">{noGrant('role:assign')}</Notice> : null}
      <Notice variant="info" title="Scope ролей первого релиза" testId="roles-scope-notice">
        В contracts/e06-v6 доступны роли <strong>user</strong> и <strong>web-admin</strong> (grant role:assign + свежий trust). desktop-admin не назначается в первом релизе (400 invalid_role). Смена роли отзывает сессии целевого аккаунта и пишет аудит role_assign.
      </Notice>
      <AsyncContent loading={loading} error={error} data={data} reload={reload}>
        {(matrix) => (
          <>
            <section className="av-card ad-card-list" aria-labelledby="role-accounts-title">
              <div className="av-row av-between">
                <div>
                  <h2 className="av-card__title" id="role-accounts-title">Аккаунты и текущие роли</h2>
                  <p className="av-help">Список из GET /api/v1/roles (accounts[] с версией роли). Смена роли использует optimistic concurrency (expected_version).</p>
                </div>
                <span className="av-badge av-badge--neutral">{accounts.length} аккаунтов</span>
              </div>
              {accounts.length === 0 ? (
                <EmptyState icon="users" title="Аккаунтов нет" text="Список аккаунтов появится после загрузки данных ролей." />
              ) : (
                <div className="ad-table-wrap" data-testid="roles-accounts">
                  <table className="ad-table ad-table--stack">
                    <thead>
                      <tr>
                        <th scope="col">Аккаунт</th>
                        <th scope="col">Текущая роль</th>
                        <th scope="col">Статус</th>
                        <th scope="col">Версия</th>
                        <th scope="col">Новая роль</th>
                        <th scope="col">Действие</th>
                      </tr>
                    </thead>
                    <tbody>
                      {accounts.map((account) => {
                        const active = account.status === 'active' || account.status === 'Active';
                        const idSuffix = account.actor_id.replace(/[^A-Za-z0-9_-]/g, '-');
                        const selectedRole = targetRoles[account.actor_id] ?? (account.role === 'user' ? 'web-admin' : 'user');
                        const isSelf = session?.actorId === account.actor_id;
                        return (
                          <tr key={account.actor_id} data-testid={`role-account-${idSuffix}`}>
                            <td data-label="Аккаунт">
                              <strong>{account.name ?? account.login}</strong>
                              <div className="ad-table__hint">{account.login} · <span className="av-mono">{account.actor_id}</span>{account.self_registered ? ' · self-registered' : ''}{isSelf ? ' · это вы' : ''}</div>
                            </td>
                            <td data-label="Текущая роль"><span className="av-badge av-badge--info">{account.role}</span></td>
                            <td data-label="Статус"><span className="av-badge av-badge--neutral">{account.status}</span></td>
                            <td data-label="Версия"><span className="av-mono">{account.version}</span></td>
                            <td data-label="Новая роль">
                              <select
                                className="av-select"
                                id={`role-select-${idSuffix}`}
                                aria-label={`Новая роль для ${account.login}`}
                                value={selectedRole}
                                disabled={!canAssign || !active}
                                onChange={(event) => setTargetRoles((previous) => ({ ...previous, [account.actor_id]: event.target.value as 'user' | 'web-admin' }))}
                              >
                                {roleOptions.map((role) => (
                                  <option key={role.id} value={role.id}>{role.name ?? role.id} ({role.id})</option>
                                ))}
                              </select>
                              {account.role === 'desktop-admin' ? <div className="ad-table__hint">desktop-admin вне первого релиза; доступно назначение user/web-admin.</div> : null}
                            </td>
                            <td data-label="Действие" className="ad-cell-actions">
                              <button
                                type="button"
                                className="av-btn av-btn--primary av-btn--sm"
                                disabled={!canAssign || !active || selectedRole === account.role}
                                title={!canAssign ? noGrant('role:assign') : !active ? 'Аккаунт не активен' : selectedRole === account.role ? 'Выберите другую роль' : undefined}
                                onClick={() => changeRole(account)}
                                data-testid={`role-assign-${idSuffix}`}
                              >
                                Сменить роль
                              </button>
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}
              <p className="av-help">Смена собственной роли отклоняется сервером (403 self_role_change_forbidden); снятие последнего активного web-admin — 409 last_web_admin; устаревшая версия — 409 conflict. При отказе 403/stale_trust данные не меняются, автоматического повтора нет.</p>
            </section>
            <section className="av-card ad-card-list" aria-labelledby="role-matrix-title" data-testid="roles-matrix-readonly">
              <div className="av-row av-between">
                <div>
                  <h2 className="av-card__title" id="role-matrix-title">Матрица ролей и серверов</h2>
                  <p className="av-help">Справочно из GET /api/v1/roles. Редактирование матрицы/лимитов не входит в contracts/e06-v6 и ожидает отдельный слой.</p>
                </div>
                <span className="av-badge av-badge--warning">Только чтение</span>
              </div>
              <div className="ad-table-wrap">
                <table className="ad-table ad-table--stack">
                  <thead>
                    <tr><th scope="col">Роль</th><th scope="col">Описание</th><th scope="col">Назначаемая в v6</th><th scope="col">Серверы</th></tr>
                  </thead>
                  <tbody>
                    {matrix.roles.map((role) => (
                      <tr key={role.id}>
                        <td data-label="Роль"><strong>{role.name}</strong><div className="ad-table__hint av-mono">{role.id}</div></td>
                        <td data-label="Описание">{role.description ?? '—'}</td>
                        <td data-label="Назначаемая в v6">{role.assignable === false ? 'нет' : 'да'}</td>
                        <td data-label="Серверы">{role.servers.length > 0 ? role.servers.join(', ') : '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
          </>
        )}
      </AsyncContent>
    </section>
  );
}

// ============================== Profiles ==============================

function profileFilter(profile: Profile): 'active' | 'pending' | 'draft' | 'archived' {
  if (profile.status === 'Draft') return 'draft';
  if (profile.status === 'Pending') return 'pending';
  if (profile.status === 'Revoked' || profile.status === 'Blocked') return 'archived';
  return 'active';
}

export function ProfilesPage({ client, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.listProfiles(), [client, opsTick]);
  const [filter, setFilter] = useState<'all' | 'active' | 'pending' | 'draft' | 'archived'>('all');
  const [search, setSearch] = useState('');
  const [createOpen, setCreateOpen] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);
  const [exportProfile, setExportProfile] = useState<Profile | null>(null);
  const canCreate = client.hasGrant(['create', 'critical:create']);
  const canRotate = client.hasGrant(['critical:rotate', 'rotate']);
  const canRevoke = client.hasGrant(['revoke', 'critical:revoke']);
  const canBlock = client.hasGrant(['block', 'unblock']);

  const filtered = useMemo(() => {
    const list = data?.profiles ?? [];
    const query = search.trim().toLowerCase();
    return list.filter((profile) => {
      if (filter !== 'all' && profileFilter(profile) !== filter) return false;
      if (query && !`${profile.name} ${profile.user_name ?? ''} ${profile.owner_id} ${profile.protocol} ${profile.id}`.toLowerCase().includes(query)) return false;
      return true;
    });
  }, [data, filter, search]);

  const counts = useMemo(() => {
    const list = data?.profiles ?? [];
    return {
      all: list.length,
      active: list.filter((p) => profileFilter(p) === 'active').length,
      pending: list.filter((p) => profileFilter(p) === 'pending').length,
      draft: list.filter((p) => profileFilter(p) === 'draft').length,
      archived: list.filter((p) => profileFilter(p) === 'archived').length,
    };
  }, [data]);

  const submitCreate = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const name = String(form.get('name') ?? '').trim();
    const ownerId = String(form.get('owner_id') ?? client.snapshot.selected?.id ?? 'node-a');
    const protocol = String(form.get('protocol') ?? 'AmneziaWG');
    const route = String(form.get('route') ?? 'Direct') as 'Direct' | 'Double Hop';
    const userId = String(form.get('user_id') ?? '').trim() || undefined;
    if (!name) { setFormError('Укажите название профиля'); return; }
    setFormError(null);
    try {
      const operation = await client.api.createProfile({ name, ownerId, protocol, route, userId });
      reportOperation(operation);
      setCreateOpen(false);
    } catch (cause) {
      setFormError(describeError(cause).message);
    }
  };

  return (
    <section className="ad-panel" aria-labelledby="profiles-title">
      <PageHead
        id="profiles-title"
        eyebrow="Админка / Ключи и профили"
        title="Ключи и профили"
        description="Профили пользователей, Owner, статус применения и операции. Экспорт выполняется только напрямую с узла-владельца."
        actions={
          <>
            <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>{loading ? 'Обновляем…' : 'Обновить'}</button>
            <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={!canCreate} title={!canCreate ? noGrant(['create', 'critical:create']) : undefined} onClick={() => { setFormError(null); setCreateOpen(true); }}>Создать профиль</button>
          </>
        }
      />

      {data?.stale ? <Notice variant="warning" role="status" title="Данные устарели">Последняя синхронизация {formatDate(data.synced_at)}.</Notice> : null}
      <div className="ad-toolbar-row">
        <div className="av-tabs" role="tablist" aria-label="Фильтр профилей">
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
        <div className="av-field av-filter-field">
          <label htmlFor="profiles-search">Поиск по профилям</label>
          <input id="profiles-search" className="av-input" type="search" placeholder="Имя, пользователь, Owner" value={search} onChange={(event) => setSearch(event.target.value)} />
        </div>
      </div>
      <AsyncContent loading={loading} error={error} data={data} reload={reload} empty={<EmptyState icon="key" title="Профилей пока нет" />}>
        {() => filtered.length === 0 ? (
          <EmptyState
            icon="key"
            title={data?.profiles.length === 0 ? 'Профилей пока нет' : 'В этом фильтре пока нет профилей'}
            text={data?.profiles.length === 0 ? 'Создайте первый профиль.' : 'Измените фильтр или поисковый запрос.'}
            action={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => { setFilter('all'); setSearch(''); }}>Показать все</button>}
          />
        ) : (
          <div className="ad-table-wrap">
            <table className="ad-table ad-table--stack">
              <thead>
                <tr><th scope="col">Профиль</th><th scope="col">Пользователь</th><th scope="col">Owner</th><th scope="col">Протокол / маршрут</th><th scope="col">Статус</th><th scope="col">Операция</th><th scope="col">Действие</th></tr>
              </thead>
              <tbody>
                {filtered.map((profile) => (
                  <tr key={profile.id} data-testid={`profile-row-${profile.id}`}>
                    <td data-label="Профиль"><div className="ad-table__user"><strong>{profile.name}</strong><span className="ad-mono">{profile.id}</span></div></td>
                    <td data-label="Пользователь"><div className="ad-table__user"><strong>{profile.user_name ?? '—'}</strong><span className="ad-mono">{profile.user_id ?? '—'}</span></div></td>
                    <td data-label="Owner">{profile.owner_id}</td>
                    <td data-label="Протокол / маршрут">{protocolDisplayName(profile.protocol)}<div className="ad-table__hint">{profile.route}</div></td>
                    <td data-label="Статус"><StatusBadge status={profile.status} />{profile.stale ? <div className="ad-table__hint">устаревшие данные</div> : null}</td>
                    <td data-label="Операция" className="av-mono">{profile.operation_id ?? '—'}</td>
                    <td data-label="Действие" className="ad-cell-actions">
                      <button
                        type="button"
                        className="av-btn av-btn--secondary av-btn--sm"
                        disabled={profile.status === 'Revoked' || profile.status === 'Draft' || profile.status === 'Blocked'}
                        title={profile.status === 'Revoked' || profile.status === 'Blocked' || profile.status === 'Draft' ? 'Экспорт недоступен для этого статуса' : 'Получить конфигурацию напрямую с Owner'}
                        onClick={() => setExportProfile(profile)}
                      >
                        Экспорт
                      </button>
                      {canBlock ? (
                        <button
                          type="button"
                          className="av-btn av-btn--ghost av-btn--sm"
                          disabled={profile.status === 'Revoked'}
                          onClick={() => askConfirm({
                            title: profile.status === 'Blocked' ? 'Разблокировать профиль?' : 'Заблокировать профиль?',
                            targetLabel: 'Профиль',
                            target: `${profile.name} · ${profile.id} · Owner ${profile.owner_id}`,
                            consequence: profile.status === 'Blocked'
                              ? 'Профиль вернётся в активное состояние после подтверждения Owner и runtime.'
                              : 'Новые подключения по профилю будут запрещены после подтверждения Owner и runtime. Действие попадёт в аудит.',
                            confirmLabel: profile.status === 'Blocked' ? 'Разблокировать' : 'Заблокировать',
                            danger: profile.status !== 'Blocked',
                            requirePasskey: true,
                            action: async () => {
                              const operation = await client.api.blockProfile(profile, profile.status !== 'Blocked');
                              reportOperation(operation);
                              return operation;
                            },
                          })}
                        >
                          {profile.status === 'Blocked' ? 'Разблокировать' : 'Заблокировать'}
                        </button>
                      ) : (
                        <button type="button" className="av-btn av-btn--ghost av-btn--sm" disabled title={noGrant(['block', 'unblock'])}>Заблокировать</button>
                      )}
                      <button
                        type="button"
                        className="av-btn av-btn--secondary av-btn--sm"
                        disabled={!canRotate || profile.status === 'Revoked'}
                        title={!canRotate ? noGrant(['critical:rotate', 'rotate']) : undefined}
                        onClick={() => askConfirm({
                          title: 'Ротировать credentials профиля?',
                          targetLabel: 'Профиль',
                          target: `${profile.name} · ${profile.id} · версия ${profile.version}`,
                          consequence: 'Старые credentials перестанут действовать после подтверждения Owner и runtime. Критическое действие требует свежего доверия, подтверждения в UI и аудита.',
                          confirmLabel: 'Ротировать',
                          danger: true,
                          requirePasskey: true,
                          action: async () => {
                            const operation = await client.api.rotateProfile(profile);
                            reportOperation(operation);
                            return operation;
                          },
                        })}
                      >
                        Ротация
                      </button>
                      <button
                        type="button"
                        className="av-btn av-btn--ghost av-btn--sm"
                        disabled={!canRevoke || profile.status === 'Revoked'}
                        title={!canRevoke ? noGrant(['revoke', 'critical:revoke']) : undefined}
                        onClick={() => askConfirm({
                          title: 'Отозвать профиль?',
                          targetLabel: 'Профиль',
                          target: `${profile.name} · ${profile.id} · Owner ${profile.owner_id}`,
                          consequence: 'Отзыв остаётся Pending до подтверждения Owner и runtime. Revoked показывается только после подтверждения runtime. Повтор безопасен.',
                          confirmLabel: 'Отозвать',
                          danger: true,
                          requirePasskey: true,
                          action: async () => {
                            const operation = await client.api.revokeProfile(profile);
                            reportOperation(operation);
                            return operation;
                          },
                        })}
                      >
                        Отозвать
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </AsyncContent>

      <Sheet open={createOpen} onClose={() => setCreateOpen(false)} title="Создать профиль" subtitle="Команда примется локально и будет ждать подтверждения Owner">
        <form className="av-stack" onSubmit={submitCreate}>
          <div className="av-form-grid">
            <div className="av-field">
              <label htmlFor="profile-name">Название</label>
              <input id="profile-name" name="name" className="av-input" required placeholder="Например, Ноутбук" />
            </div>
            <div className="av-field">
              <label htmlFor="profile-owner">Owner</label>
              <select id="profile-owner" name="owner_id" className="av-select" defaultValue={client.snapshot.trustedNodes[0]?.id ?? 'node-a'}>
                {client.snapshot.trustedNodes.map((node) => <option key={node.id} value={node.id}>{node.id} · {node.url}</option>)}
              </select>
            </div>
            <div className="av-field">
              <label htmlFor="profile-protocol">Протокол</label>
              <select id="profile-protocol" name="protocol" className="av-select" defaultValue="AmneziaWG">
                <option>AmneziaWG</option>
                <option>Hysteria 2</option>
                <option>Mieru</option>
                <option>VLESS + REALITY</option>
              </select>
            </div>
            <div className="av-field">
              <label htmlFor="profile-route">Маршрут</label>
              <select id="profile-route" name="route" className="av-select" defaultValue="Direct">
                <option>Direct</option>
                <option>Double Hop</option>
              </select>
            </div>
            <div className="av-field">
              <label htmlFor="profile-user">Пользователь (ID, необязательно)</label>
              <input id="profile-user" name="user_id" className="av-input" placeholder="user-alexey" />
            </div>
          </div>
          {formError ? <Notice variant="danger" role="alert" title="Ошибка">{formError}</Notice> : null}
          <div className="av-sheet__actions">
            <button type="submit" className="av-btn av-btn--primary">Создать</button>
            <button type="button" className="av-btn av-btn--ghost" onClick={() => setCreateOpen(false)}>Отмена</button>
          </div>
        </form>
      </Sheet>
      <ConfigExportSheet client={client} profile={exportProfile} open={!!exportProfile} onClose={() => setExportProfile(null)} />
    </section>
  );
}

// ============================== Nodes ==============================

export function NodesPage({ client, fixtureMode, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.listNodes(), [client, opsTick]);
  const [addOpen, setAddOpen] = useState(false);
  const [editNode, setEditNode] = useState<NodeInfo | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const canWrite = client.hasGrant('node:write');

  const openCreate = () => { setEditNode(null); setFormError(null); setAddOpen(true); };
  const openEdit = (node: NodeInfo) => { setEditNode(node); setFormError(null); setAddOpen(true); };

  const submitAdd = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const input = {
      id: String(form.get('id') ?? '').trim(),
      role: String(form.get('role') ?? 'Exit'),
      address: String(form.get('address') ?? '').trim(),
      access: String(form.get('access') ?? 'public') as 'public' | 'exclusive' | 'admin',
      protocols: String(form.get('protocols') ?? '').split(',').map((item) => item.trim()).filter(Boolean),
      expectedVersion: editNode?.version ?? 0,
    };
    if (!input.id || !input.address) { setFormError('Укажите ID и адрес узла'); return; }
    if (input.protocols.length === 0) { setFormError('Укажите хотя бы один протокол'); return; }
    setFormError(null);
    setAddOpen(false);
    askConfirm({
      title: editNode ? 'Изменить узел?' : 'Добавить узел?',
      targetLabel: 'Узел',
      target: `${input.id} · ${input.role} · ${input.address} · ${input.access}`,
      consequence: 'Изменение реестра узлов требует authority-подписи: без подписанного avari-node-record-v1 событие останется AcceptedLocally с handoff, после подписи metadata применится к реестру. Критическое действие требует свежего доверия и аудита.',
      confirmLabel: editNode ? 'Сохранить узел' : 'Добавить узел',
      requirePasskey: true,
      action: async () => {
        const operation = await client.api.addNode(input);
        reportOperation(operation);
        setEditNode(null);
        return operation;
      },
    });
  };

  return (
    <section className="ad-panel" aria-labelledby="nodes-title">
      <PageHead
        id="nodes-title"
        eyebrow="Админка / Узлы"
        title="Узлы и серверы"
        description="API-узлы, Entry, Exit и эксклюзивные серверы. RTT отображается только до API-узла и не является задержкой VPN-трафика."
        actions={
          <>
            <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>{loading ? 'Обновляем…' : 'Обновить'}</button>
            <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={!canWrite} title={!canWrite ? noGrant('node:write') : undefined} onClick={openCreate}>Добавить узел</button>
          </>
        }
      />
      {!fixtureMode ? (
        <Notice variant="info" role="status" title="Authority-подпись метаданных узла" testId="nodes-authority-notice">
          Добавление и изменение узла сохраняют authority-подписанные metadata (роль Entry/Exit/Owner, адрес без userinfo/zone/URI-мусора, протоколы). Без подписи операция остаётся AcceptedLocally с handoff; identity enrollment (TLS/result keys) и discovery-публикация остаются отдельным authority-контуром.
        </Notice>
      ) : null}
      {!canWrite ? <Notice variant="warning" title="Только просмотр">{noGrant('node:write')}</Notice> : null}
      <AsyncContent loading={loading} error={error} data={data} reload={reload} empty={<EmptyState icon="nodes" title="Узлов пока нет" />}>
        {(nodes) => nodes.length === 0 ? <EmptyState icon="nodes" title="Узлов пока нет" /> : (
          <div className="ad-table-wrap">
            <table className="ad-table ad-table--stack">
              <thead><tr><th scope="col">Узел</th><th scope="col">Роль</th><th scope="col">Доступ</th><th scope="col">Протоколы</th><th scope="col">Профили</th><th scope="col">Статус</th><th scope="col" className="ad-num">API RTT</th><th scope="col">Действие</th></tr></thead>
              <tbody>
                {nodes.map((node) => (
                  <tr key={node.id}>
                    <td data-label="Узел"><div className="ad-table__user"><strong>{node.id}</strong><span className="ad-mono">{node.address}</span></div></td>
                    <td data-label="Роль">{node.role}</td>
                    <td data-label="Доступ">{node.access}</td>
                    <td data-label="Протоколы">{node.protocols.join(', ') || '—'}</td>
                    <td data-label="Профили">{node.profiles}</td>
                    <td data-label="Статус"><StatusBadge status={node.online ? 'Active' : 'Unavailable'} label={node.status ?? (node.online ? 'Доступен' : 'Недоступен')} />{node.version ? <div className="ad-table__hint">v{node.version}</div> : null}{node.error ? <div className="ad-table__hint">{node.error}</div> : null}</td>
                    <td data-label="API RTT" className="ad-num">{node.api_rtt_ms != null ? `${node.api_rtt_ms} мс` : '—'}</td>
                    <td data-label="Действие" className="ad-cell-actions">
                      <button type="button" className="av-btn av-btn--ghost av-btn--sm" disabled={!canWrite} title={!canWrite ? noGrant('node:write') : undefined} onClick={() => openEdit(node)}>Изменить</button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </AsyncContent>
      <Sheet open={addOpen} onClose={() => setAddOpen(false)} title={editNode ? 'Изменить узел' : 'Добавить узел'} subtitle={editNode ? `Версия ${editNode.version ?? 1}; изменение требует authority-подписи` : 'Metadata узла применяется после authority-подписи'}>
        <form className="av-stack" key={editNode?.id ?? 'new-node'} onSubmit={submitAdd}>
          <div className="av-form-grid">
            <div className="av-field"><label htmlFor="node-id">ID</label><input id="node-id" name="id" className="av-input" required placeholder="node-e" defaultValue={editNode?.id ?? ''} readOnly={!!editNode} /></div>
            <div className="av-field"><label htmlFor="node-role">Роль</label><select id="node-role" name="role" className="av-select" defaultValue={editNode?.role ?? 'Exit'}><option>Entry</option><option>Exit</option><option>Owner</option></select></div>
            <div className="av-field"><label htmlFor="node-address">Адрес</label><input id="node-address" name="address" className="av-input" required placeholder="exit-e.synthetic.invalid" defaultValue={editNode?.address ?? ''} /></div>
            <div className="av-field"><label htmlFor="node-access">Класс доступа</label><select id="node-access" name="access" className="av-select" defaultValue={editNode?.access ?? 'public'}><option value="public">public</option><option value="exclusive">exclusive</option><option value="admin">admin</option></select></div>
            <div className="av-field"><label htmlFor="node-protocols">Протоколы (через запятую)</label><input id="node-protocols" name="protocols" className="av-input" required defaultValue={editNode?.protocols?.join(', ') ?? 'AmneziaWG'} placeholder="AmneziaWG, Hysteria 2" /></div>
          </div>
          {formError ? <Notice variant="danger" role="alert" title="Ошибка">{formError}</Notice> : null}
          <div className="av-sheet__actions">
            <button type="submit" className="av-btn av-btn--primary">Продолжить</button>
            <button type="button" className="av-btn av-btn--ghost" onClick={() => setAddOpen(false)}>Отмена</button>
          </div>
        </form>
      </Sheet>
    </section>
  );
}

// ============================== Cascades ==============================

const RULE_KINDS: CascadePolicyRule['kind'][] = ['domain-suffix', 'domain', 'ip-cidr', 'port', 'transport'];

function PolicyRulesEditor({ rules, onChange, disabled }: { rules: CascadePolicyRule[]; onChange: (rules: CascadePolicyRule[]) => void; disabled?: boolean }) {
  const update = (index: number, patch: Partial<CascadePolicyRule>) => {
    onChange(rules.map((rule, i) => (i === index ? { ...rule, ...patch } : rule)));
  };
  return (
    <div className="av-stack av-stack--sm">
      {rules.length === 0 ? <span className="av-muted av-small">Правил пока нет: действует default Cascade и автоматический RU Direct-список.</span> : null}
      {rules.map((rule, index) => (
        <div key={`${index}-${rule.kind}`} className="av-row" style={{ alignItems: 'flex-end', gap: '8px', flexWrap: 'wrap' }}>
          <div className="av-field" style={{ minWidth: 150 }}>
            <label htmlFor={`rule-kind-${index}`}>Тип</label>
            <select id={`rule-kind-${index}`} className="av-select" value={rule.kind} disabled={disabled} onChange={(event) => update(index, { kind: event.target.value as CascadePolicyRule['kind'] })}>
              {RULE_KINDS.map((kind) => <option key={kind} value={kind}>{kind}</option>)}
            </select>
          </div>
          <div className="av-field" style={{ flex: '1 1 220px' }}>
            <label htmlFor={`rule-value-${index}`}>Значение</label>
            <input id={`rule-value-${index}`} className="av-input" value={rule.value} disabled={disabled} placeholder="example.com, 203.0.113.0/24, 443, udp" onChange={(event) => update(index, { value: event.target.value })} />
          </div>
          <div className="av-field" style={{ minWidth: 130 }}>
            <label htmlFor={`rule-action-${index}`}>Действие</label>
            <select id={`rule-action-${index}`} className="av-select" value={rule.action} disabled={disabled} onChange={(event) => update(index, { action: event.target.value as CascadePolicyRule['action'] })}>
              <option value="Direct">Direct</option>
              <option value="Cascade">Cascade</option>
            </select>
          </div>
          <button type="button" className="av-btn av-btn--ghost av-btn--sm" disabled={disabled} onClick={() => onChange(rules.filter((_, i) => i !== index))}>Удалить</button>
        </div>
      ))}
      <div>
        <button type="button" className="av-btn av-btn--secondary av-btn--sm" disabled={disabled} onClick={() => onChange([...rules, { kind: 'domain-suffix', value: '', action: 'Direct' }])}>Добавить правило</button>
      </div>
    </div>
  );
}

export function CascadesPage({ client, fixtureMode, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.listCascadesWithStatus(), [client, opsTick]);
  const proposalsState = useAsyncData<RoutingProposal[]>(() => client.hasGrant('cascade:read') ? client.api.listRoutingProposals() : Promise.resolve([]), [client, opsTick]);
  const canWrite = client.hasGrant('cascade:write');
  const [formOpen, setFormOpen] = useState(false);
  const [editCascade, setEditCascade] = useState<CascadeInfo | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const [policyRules, setPolicyRules] = useState<CascadePolicyRule[]>([]);
  const [policyVersion, setPolicyVersion] = useState(1);
  const [policyBaseline, setPolicyBaseline] = useState('[]');
  const [proposalError, setProposalError] = useState<string | null>(null);

  const openCreate = () => { setEditCascade(null); setPolicyRules([]); setPolicyVersion(1); setPolicyBaseline('[]'); setFormError(null); setFormOpen(true); };
  const openEdit = (cascade: CascadeInfo) => {
    const rules = cascade.policy?.rules ?? [];
    setEditCascade(cascade);
    setPolicyRules(rules);
    setPolicyVersion(cascade.policy?.version ?? cascade.policy_version ?? 1);
    setPolicyBaseline(JSON.stringify(rules));
    setFormError(null);
    setFormOpen(true);
  };

  const approveProposal = (proposal: RoutingProposal) => {
    const cascade = data?.cascades.find((item) => item.id === proposal.cascade_id);
    if (!cascade) { setProposalError(`Каскад ${proposal.cascade_id} не найден`); return; }
    const existing = cascade.policy?.rules ?? [];
    const rule: CascadePolicyRule = { kind: proposal.kind, value: proposal.value, action: proposal.action };
    if (existing.some((item) => item.kind === rule.kind && item.value === rule.value && item.action === rule.action)) {
      setProposalError('Это правило уже есть в политике каскада');
      return;
    }
    const nextPolicy: CascadePolicy = { version: Math.max(cascade.policy?.version ?? 1, cascade.policy_version ?? 0) + 1, rules: [...existing, rule] };
    setProposalError(null);
    askConfirm({
      title: 'Одобрить предложение?',
      targetLabel: 'Каскад',
      target: `${cascade.name} · ${rule.kind} ${rule.value} → ${rule.action}`,
      consequence: 'Правило будет добавлено в новую версию политики каскада и применено через ApplyCascade. После принятия команды предложение будет отмечено как одобренное.',
      confirmLabel: 'Одобрить и применить',
      danger: true,
      requirePasskey: true,
      action: async () => {
        const operation = await client.api.saveCascade({
          id: cascade.id, name: cascade.name, entry_id: cascade.entry_id, exit_id: cascade.exit_id, protocol: cascade.protocol, mode: cascade.mode,
          policy: nextPolicy,
          exits: (cascade.exits ?? []).map((exit, index) => ({ id: exit.id, priority: exit.priority ?? index + 1, enabled: exit.enabled ?? true })),
          expectedVersion: cascade.version ?? 0,
        });
        reportOperation(operation);
        await client.api.decideRoutingProposal(proposal.id, 'approved', 'Добавлено в политику каскада');
        reload();
        proposalsState.reload();
        return operation;
      },
    });
  };

  const decideProposal = async (proposal: RoutingProposal, decision: 'rejected') => {
    setProposalError(null);
    try {
      await client.api.decideRoutingProposal(proposal.id, decision, '');
      proposalsState.reload();
    } catch (err) {
      setProposalError(describeError(err).message);
    }
  };

  const deleteProposal = async (proposal: RoutingProposal) => {
    setProposalError(null);
    try {
      await client.api.deleteRoutingProposal(proposal.id);
      proposalsState.reload();
    } catch (err) {
      setProposalError(describeError(err).message);
    }
  };

  const submitForm = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const id = String(form.get('id') ?? '').trim();
    const name = String(form.get('name') ?? '').trim();
    const entry_id = String(form.get('entry_id') ?? '').trim();
    const exit_id = String(form.get('exit_id') ?? '').trim();
    const protocol = String(form.get('protocol') ?? 'AmneziaWG');
    const mode = 'Double Hop';
    if (!id || !name || !entry_id || !exit_id) { setFormError('Заполните ID, имя, Entry и Exit'); return; }
    let policy: CascadePolicy | undefined;
    if (editCascade || policyRules.length > 0) {
      const changed = JSON.stringify(policyRules) !== policyBaseline;
      const version = editCascade ? (changed ? Math.max(policyVersion, editCascade.policy_version ?? 0, editCascade.policy?.version ?? 0) + 1 : policyVersion) : 1;
      policy = { version, rules: policyRules.map((rule) => ({ ...rule, value: rule.value.trim() })) };
      if (policy.rules.some((rule) => !rule.value)) { setFormError('Заполните значение у всех правил политики'); return; }
    }
    let exits: { id: string; priority: number; enabled?: boolean }[] | undefined;
    const exitsText = String(form.get('exits') ?? '').trim();
    if (exitsText) {
      exits = [];
      let index = 1;
      for (const part of exitsText.split(',')) {
        const [exitIdRaw, priorityRaw] = part.split(':').map((item) => item.trim());
        if (!exitIdRaw) { setFormError('Некорректный список Exit'); return; }
        const priority = priorityRaw ? Number(priorityRaw) : index;
        if (!Number.isInteger(priority) || priority < 1) { setFormError('Приоритет Exit должен быть положительным целым'); return; }
        exits.push({ id: exitIdRaw, priority, enabled: true });
        index += 1;
      }
    }
    setFormError(null);
    setFormOpen(false);
    askConfirm({
      title: editCascade ? 'Сохранить каскад?' : 'Создать каскад?',
      targetLabel: 'Каскад',
      target: `${name} · ${entry_id} → ${exit_id} · ${protocol}`,
      consequence: 'Политика и пул Exit валидируются fail-closed (default Cascade; неизвестные правила/профили отклоняются). Изменение версионируется, runtime применяет через ApplyCascade и подтверждает только по ObserveCascade; при недоступности runtime операция остаётся Applying и сверяется reconciliation.',
      confirmLabel: editCascade ? 'Сохранить каскад' : 'Создать каскад',
      danger: true,
      requirePasskey: true,
      action: async () => {
        const operation = await client.api.saveCascade({ id, name, entry_id, exit_id, protocol, mode, policy, exits, expectedVersion: editCascade?.version ?? 0 });
        reportOperation(operation);
        setEditCascade(null);
        return operation;
      },
    });
  };

  const switchExit = (cascade: CascadeInfo) => {
    if (!canWrite) return;
    const alternatives = (cascade.exits ?? []).filter((exit) => exit.id !== cascade.exit_id);
    askConfirm({
      title: 'Переключить Exit каскада?',
      subtitle: 'Действие влияет на доступ пользователей',
      targetLabel: 'Каскад',
      target: `${cascade.name} · ${cascade.protocol}`,
      consequence: 'Каскад будет переведён на новый Exit после подтверждения Owner и runtime (только включённый и здоровый Exit; force — break-glass с подтверждением). Текущие подключения могут прерваться; автоматического возврата на прежний Exit нет.',
      confirmLabel: 'Переключить Exit',
      danger: true,
      requirePasskey: true,
      extra: (
        <div className="av-field">
          <label htmlFor={`switch-exit-${cascade.id}`}>Новый Exit</label>
          <select id={`switch-exit-${cascade.id}`} className="av-select" defaultValue={alternatives.find((exit) => exit.status !== 'Unavailable')?.id ?? alternatives[0]?.id ?? ''} disabled={alternatives.length === 0}>
            {alternatives.length === 0 ? <option value="">Нет доступного резервного Exit</option> : alternatives.map((exit) => <option key={exit.id} value={exit.id}>{exit.name} · {exit.status}</option>)}
          </select>
        </div>
      ),
      action: async () => {
        const exitId = (document.getElementById(`switch-exit-${cascade.id}`) as HTMLSelectElement | null)?.value;
        if (!exitId) throw new Error('Нет доступного Exit для переключения');
        const operation = await client.api.switchCascadeExit(cascade, exitId);
        reportOperation(operation);
        return operation;
      },
    });
  };

  return (
    <section className="ad-panel" aria-labelledby="cascades-title">
      <PageHead
        id="cascades-title"
        eyebrow="Админка / Каскады"
        title="Каскады"
        description="Маршруты Entry → Exit, пул Exit, политика split routing и переключение Exit. Применение подтверждается только наблюдением runtime."
        actions={
          <>
            <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>{loading ? 'Обновляем…' : 'Обновить'}</button>
            <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={!canWrite} title={!canWrite ? noGrant('cascade:write') : undefined} onClick={openCreate}>Создать каскад</button>
          </>
        }
      />
      {!canWrite ? <Notice variant="warning" title="Только просмотр">{noGrant('cascade:write')}</Notice> : null}
      {!fixtureMode ? (
        <Notice variant="info" role="status" title="Fail-closed и подтверждение runtime" testId="cascade-runtime-notice">
          Default-политика — Cascade; неизвестный профиль или невалидная политика отклоняются. Изменение фиксирует durable intent, применяется через RuntimePort.ApplyCascade и становится Applied только после подтверждения ObserveCascade; при недоступности runtime статус остаётся Applying и сверяется восстановлением.
        </Notice>
      ) : null}
      <AsyncContent loading={loading} error={error} data={data} reload={reload} empty={<EmptyState icon="route" title="Каскадов пока нет" />}>
        {({ cascades, stale, runtime_error }) => (
          <>
            {stale ? <Notice variant="warning" role="status" title="Данные runtime устарели">Runtime недоступен для живого наблюдения; показано последнее известное состояние. {runtime_error ?? ''}</Notice> : null}
            {cascades.length === 0 ? <EmptyState icon="route" title="Каскадов пока нет" /> : (
          <div className="ad-card-grid">
            {cascades.map((cascade) => {
              const alternatives = (cascade.exits ?? []).filter((exit) => exit.id !== cascade.exit_id);
              return (
                <article key={cascade.id} className="av-card av-stack">
                  <div className="av-card__head" style={{ marginBottom: 0 }}>
                    <div>
                      <h2 className="av-card__title">{cascade.name}</h2>
                      <p className="av-card__sub">{cascade.protocol} · {cascade.mode} · v{cascade.version ?? 1} · {cascade.profiles_count} профилей</p>
                    </div>
                    <StatusBadge status={cascade.status} />
                  </div>
                  <div className="av-detail-grid" style={{ margin: 0 }}>
                    <div><span>Entry</span><strong>{cascade.entry_id}</strong></div>
                    <div><span>Exit</span><strong>{cascade.exit_id}</strong></div>
                    <div><span>Профили</span><strong>{cascade.profiles_count}</strong></div>
                    <div><span>Последнее переключение</span><strong>{formatDate(cascade.last_switch_at)}</strong></div>
                  </div>
                  {cascade.exits?.length ? (
                    <div className="ad-inline-actions">
                      {cascade.exits.map((exit) => <span key={exit.id} className="av-badge av-badge--info">{exit.id} · {exit.status}</span>)}
                    </div>
                  ) : null}
                  <div className="ad-inline-actions">
                    <button
                      type="button"
                      className="av-btn av-btn--primary av-btn--sm"
                      disabled={!canWrite || alternatives.length === 0}
                      title={!canWrite ? noGrant('cascade:write') : alternatives.length === 0 ? 'Нет резервного Exit в пределах каскада' : undefined}
                      onClick={() => switchExit(cascade)}
                    >
                      Переключить Exit
                    </button>
                    <button type="button" className="av-btn av-btn--secondary av-btn--sm" disabled={!canWrite} title={!canWrite ? noGrant('cascade:write') : undefined} onClick={() => openEdit(cascade)}>Изменить</button>
                    {alternatives.length === 0 ? <span className="ad-muted av-small">Резервный Exit не назначен — переключение недоступно.</span> : null}
                  </div>
                </article>
              );
            })}
          </div>
            )}
          </>
        )}
      </AsyncContent>
      <Sheet open={formOpen} onClose={() => setFormOpen(false)} title={editCascade ? 'Изменить каскад' : 'Создать каскад'} subtitle="Версия каскада и policy версионируются; политика валидируется fail-closed">
        <form className="av-stack" key={editCascade?.id ?? 'new-cascade'} onSubmit={submitForm}>
          <div className="av-form-grid">
            <div className="av-field"><label htmlFor="cascade-id">ID</label><input id="cascade-id" name="id" className="av-input" required defaultValue={editCascade?.id ?? 'cascade-1'} readOnly={!!editCascade} /></div>
            <div className="av-field"><label htmlFor="cascade-name">Название</label><input id="cascade-name" name="name" className="av-input" required defaultValue={editCascade?.name ?? ''} placeholder="Entry A → Exit B" /></div>
            <div className="av-field"><label htmlFor="cascade-entry">Entry</label><input id="cascade-entry" name="entry_id" className="av-input" required defaultValue={editCascade?.entry_id ?? 'node-a'} /></div>
            <div className="av-field"><label htmlFor="cascade-exit">Активный Exit</label><input id="cascade-exit" name="exit_id" className="av-input" required defaultValue={editCascade?.exit_id ?? 'node-b'} /></div>
            <div className="av-field"><label htmlFor="cascade-protocol">Протокол</label><select id="cascade-protocol" name="protocol" className="av-select" defaultValue={editCascade?.protocol ?? 'AmneziaWG'}><option>AmneziaWG</option><option>Hysteria 2</option><option>Mieru</option></select></div>
            <div className="av-field"><label htmlFor="cascade-exits">Exit-пул (id:priority через запятую)</label><input id="cascade-exits" name="exits" className="av-input" defaultValue={(editCascade?.exits ?? []).map((exit, index) => `${exit.id}:${exit.priority ?? index + 1}`).join(', ')} placeholder="node-b:1, node-d:2" /></div>
          </div>
          <div className="av-field">
            <label>Правила split routing</label>
            <PolicyRulesEditor rules={policyRules} onChange={setPolicyRules} />
            <span className="av-help">Правила проверяются по порядку; первое совпадение выигрывает. Автоматический RU Direct-список применяется после явных правил. Domain-правила работают для AWG через DNS-прокси Entry.</span>
          </div>
          {formError ? <Notice variant="danger" role="alert" title="Ошибка">{formError}</Notice> : null}
          <div className="av-sheet__actions">
            <button type="submit" className="av-btn av-btn--primary">Продолжить</button>
            <button type="button" className="av-btn av-btn--ghost" onClick={() => setFormOpen(false)}>Отмена</button>
          </div>
        </form>
      </Sheet>
      <section className="av-card av-stack" aria-labelledby="routing-proposals-title">
        <div className="av-card__head" style={{ marginBottom: 0 }}>
          <div>
            <h2 className="av-card__title" id="routing-proposals-title">Предложения правил от пользователей</h2>
            <p className="av-card__sub">Домены и IP-адреса для исключений Double Hop. Предложение не меняет маршрутизацию до одобрения администратором.</p>
          </div>
          <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={proposalsState.reload} disabled={proposalsState.loading}>Обновить</button>
        </div>
        {proposalError ? <Notice variant="danger" role="alert" title="Ошибка предложения">{proposalError}</Notice> : null}
        {proposalsState.error ? <Notice variant="warning" title="Предложения недоступны">{describeError(proposalsState.error).message}</Notice> : null}
        {proposalsState.data && proposalsState.data.length > 0 ? (
          <div className="av-stack av-stack--sm">
            {proposalsState.data.map((proposal) => (
              <article key={proposal.id} className="av-card av-stack av-stack--sm">
                <div className="av-row" style={{ justifyContent: 'space-between' }}>
                  <div>
                    <strong>{proposal.kind} · {proposal.value}</strong>
                    <div className="av-muted av-small">→ {proposal.action} · {proposal.actor_id} · {proposal.cascade_id} · {formatDate(proposal.created_at)}</div>
                    {proposal.note ? <div className="av-small">{proposal.note}</div> : null}
                  </div>
                  <StatusBadge status={proposal.status === 'pending' ? 'Pending' : proposal.status === 'approved' ? 'Applied' : 'Revoked'} />
                </div>
                {proposal.status === 'pending' ? (
                  <div className="ad-inline-actions">
                    <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={!canWrite} onClick={() => approveProposal(proposal)}>Одобрить и добавить в политику</button>
                    <button type="button" className="av-btn av-btn--secondary av-btn--sm" disabled={!canWrite} onClick={() => { void decideProposal(proposal, 'rejected'); }}>Отклонить</button>
                    <button type="button" className="av-btn av-btn--ghost av-btn--sm" disabled={!canWrite} onClick={() => { void deleteProposal(proposal); }}>Удалить</button>
                  </div>
                ) : (
                  <div className="ad-inline-actions">
                    <span className="av-muted av-small">Рассмотрено: {proposal.decided_by ?? '—'} {proposal.reason ? `· ${proposal.reason}` : ''}</span>
                    <button type="button" className="av-btn av-btn--ghost av-btn--sm" disabled={!canWrite} onClick={() => { void deleteProposal(proposal); }}>Удалить</button>
                  </div>
                )}
              </article>
            ))}
          </div>
        ) : !proposalsState.loading ? <EmptyState icon="inbox" title="Предложений пока нет" /> : <Skeleton />}
      </section>
    </section>
  );
}

// ============================== Limits ==============================

export function LimitsPage({ client, fixtureMode, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.listLimits(), [client, opsTick]);
  const [formOpen, setFormOpen] = useState(false);
  const [editLimit, setEditLimit] = useState<LimitRecord | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const canWrite = client.hasGrant('limit:write');

  const openCreate = () => { setEditLimit(null); setFormError(null); setFormOpen(true); };
  const openEdit = (limit: LimitRecord) => { setEditLimit(limit); setFormError(null); setFormOpen(true); };

  const submitForm = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const subjectType = String(form.get('subject_type') ?? 'role') as 'role' | 'user';
    const subject = String(form.get('subject') ?? '').trim();
    const limit_key = String(form.get('limit_key') ?? 'profiles');
    const value = Number(form.get('value'));
    if (!subject) { setFormError('Укажите роль или user_id'); return; }
    if (!Number.isInteger(value) || value < 0) { setFormError('Значение лимита должно быть неотрицательным целым'); return; }
    const input = {
      ...(editLimit ? (editLimit.subject_type === 'user' ? { user_id: editLimit.subject } : { role: editLimit.subject }) : (subjectType === 'user' ? { user_id: subject } : { role: subject })),
      limit_key: editLimit?.limit_key ?? limit_key,
      value,
      expectedVersion: editLimit?.version ?? 0,
    };
    setFormError(null);
    setFormOpen(false);
    askConfirm({
      title: editLimit ? 'Изменить лимит?' : 'Добавить лимит?',
      targetLabel: 'Лимит',
      target: `${subjectType === 'role' ? editLimit?.role ?? subject : editLimit?.user_id ?? subject} · ${input.limit_key} = ${value}`,
      consequence: 'Лимит применяется при создании профилей (ключи profiles/keys; персональный лимит может только сузить ролевой). Изменение критическое: версия проверяется оптимистично, требуется свежее доверие и аудит.',
      confirmLabel: editLimit ? 'Сохранить лимит' : 'Добавить лимит',
      requirePasskey: true,
      action: async () => {
        const operation = await client.api.writeLimit(input);
        reportOperation(operation);
        setEditLimit(null);
        return operation;
      },
    });
  };

  return (
    <section className="ad-panel" aria-labelledby="limits-title">
      <PageHead
        id="limits-title"
        eyebrow="Админка / Лимиты"
        title="Лимиты ролей и пользователей"
        description="Версионированные лимиты (profiles/keys/requests) по ролям и пользователям. Применяются при создании профиля; фактические значения доступны пользователю через GET /api/v1/self/limits."
        actions={
          <>
            <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>{loading ? 'Обновляем…' : 'Обновить'}</button>
            <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={!canWrite} title={!canWrite ? noGrant('limit:write') : undefined} onClick={openCreate}>Добавить лимит</button>
          </>
        }
      />
      {!canWrite ? <Notice variant="warning" title="Только просмотр">{noGrant('limit:write')}</Notice> : null}
      {!fixtureMode ? (
        <Notice variant="info" role="status" title="Где применяется лимит" testId="limits-enforcement-notice">
          Ключи profiles и keys реально ограничивают число профилей пользователя (персональный лимит сужает ролевой, не расширяя его) при create/critical:create/self:profile:create; при превышении сервер отвечает 409 limit_exceeded и пишет аудит. requests зарезервирован под контракт заявок v6.
        </Notice>
      ) : null}
      <AsyncContent loading={loading} error={error} data={data} reload={reload} empty={<EmptyState icon="sliders" title="Лимитов пока нет" />}>
        {(limits) => limits.length === 0 ? <EmptyState icon="sliders" title="Лимитов пока нет" /> : (
          <div className="ad-table-wrap">
            <table className="ad-table ad-table--stack">
              <thead><tr><th scope="col">Субъект</th><th scope="col">Лимит</th><th scope="col">Значение</th><th scope="col">Использовано</th><th scope="col">Версия</th><th scope="col">Обновлено</th><th scope="col">Действие</th></tr></thead>
              <tbody>
                {limits.map((limit) => (
                  <tr key={`${limit.subject_type}-${limit.subject}-${limit.limit_key}`}>
                    <td data-label="Субъект"><strong>{limit.subject}</strong><div className="ad-table__hint">{limit.subject_type === 'role' ? 'роль' : 'пользователь'}</div></td>
                    <td data-label="Лимит" className="av-mono">{limit.limit_key}</td>
                    <td data-label="Значение">{limit.value}</td>
                    <td data-label="Использовано">{limit.used ?? '—'}</td>
                    <td data-label="Версия">{limit.version}</td>
                    <td data-label="Обновлено">{formatDate(limit.updated_at)}</td>
                    <td data-label="Действие" className="ad-cell-actions">
                      <button type="button" className="av-btn av-btn--ghost av-btn--sm" disabled={!canWrite} title={!canWrite ? noGrant('limit:write') : undefined} onClick={() => openEdit(limit)}>Изменить</button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </AsyncContent>
      <Sheet open={formOpen} onClose={() => setFormOpen(false)} title={editLimit ? 'Изменить лимит' : 'Добавить лимит'} subtitle="Изменение версионируется; ожидаемая версия должна совпадать">
        <form className="av-stack" key={editLimit ? `${editLimit.subject_type}-${editLimit.subject}-${editLimit.limit_key}` : 'new-limit'} onSubmit={submitForm}>
          <div className="av-form-grid">
            <div className="av-field">
              <label htmlFor="limit-subject-type">Тип субъекта</label>
              <select id="limit-subject-type" name="subject_type" className="av-select" defaultValue={editLimit?.subject_type ?? 'role'} disabled={!!editLimit}>
                <option value="role">Роль</option>
                <option value="user">Пользователь (user_id)</option>
              </select>
            </div>
            <div className="av-field">
              <label htmlFor="limit-subject">Субъект</label>
              <input id="limit-subject" name="subject" className="av-input" required defaultValue={editLimit?.subject ?? ''} readOnly={!!editLimit} placeholder="user или user-1" />
            </div>
            <div className="av-field">
              <label htmlFor="limit-key">Ключ лимита</label>
              <select id="limit-key" name="limit_key" className="av-select" defaultValue={editLimit?.limit_key ?? 'profiles'} disabled={!!editLimit}>
                <option value="profiles">profiles</option>
                <option value="keys">keys</option>
                <option value="requests">requests</option>
              </select>
            </div>
            <div className="av-field">
              <label htmlFor="limit-value">Значение</label>
              <input id="limit-value" name="value" type="number" min={0} step={1} className="av-input" required defaultValue={editLimit?.value ?? 1} />
            </div>
          </div>
          {formError ? <Notice variant="danger" role="alert" title="Ошибка">{formError}</Notice> : null}
          <div className="av-sheet__actions">
            <button type="submit" className="av-btn av-btn--primary">Продолжить</button>
            <button type="button" className="av-btn av-btn--ghost" onClick={() => setFormOpen(false)}>Отмена</button>
          </div>
        </form>
      </Sheet>
    </section>
  );
}

// ============================== Billing ==============================

function formatKopecks(kopecks: number, currency = 'RUB'): string {
  const value = Number.isFinite(kopecks) ? Math.trunc(kopecks) : 0;
  const sign = value < 0 ? '−' : '';
  const abs = Math.abs(value);
  const whole = Math.floor(abs / 100);
  const fraction = String(abs % 100).padStart(2, '0');
  const grouped = String(whole).replace(/\B(?=(\d{3})+(?!\d))/g, ' ');
  return `${sign}${grouped},${fraction} ${currency === 'RUB' ? '₽' : currency}`;
}

function plainRubles(kopecks: number): string {
  const abs = Math.abs(Math.trunc(kopecks));
  const whole = Math.floor(abs / 100);
  const fraction = abs % 100;
  return fraction === 0 ? String(whole) : `${whole},${String(fraction).padStart(2, '0')}`;
}

function parseRublesToKopecks(raw: string): number | null {
  const value = raw.trim().replace(/\s+/g, '').replace(',', '.');
  if (!/^\d{1,9}(\.\d{1,2})?$/.test(value)) return null;
  const [whole, fraction = ''] = value.split('.');
  const kopecks = Number.parseInt(whole!, 10) * 100 + Number.parseInt((fraction + '00').slice(0, 2), 10);
  if (!Number.isSafeInteger(kopecks) || kopecks <= 0 || kopecks > 100_000_000) return null;
  return kopecks;
}

export function BillingPage({ client, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(
    () => Promise.all([client.api.getBilling(), client.api.getBillingAudit().catch(() => [])]),
    [client, opsTick],
  );
  const [pageError, setPageError] = useState<string | null>(null);
  const [manualActor, setManualActor] = useState('');
  const [manualAmount, setManualAmount] = useState('');
  const [manualPeriodDays, setManualPeriodDays] = useState('');
  const [manualNote, setManualNote] = useState('');
  const canReview = client.hasGrant('billing:review');
  const canAdjust = client.hasGrant('billing:adjust');
  const canConfigure = client.hasGrant('billing:configure');

  const review = (payment: BillingPayment, decision: 'confirm' | 'reject') => {
    if (!canReview) return;
    const reasonId = `billing-reject-reason-${payment.id}`;
    askConfirm({
      title: decision === 'confirm' ? 'Подтвердить оплату?' : 'Отклонить оплату?',
      targetLabel: 'Платёж',
      target: `${payment.actor_id} · ${formatKopecks(payment.amount_kopecks, payment.currency)} · #${payment.id}`,
      consequence: decision === 'confirm'
        ? 'Платёж станет подтверждённым, оплаченный период пользователя продлится на период заявки. Критическое действие требует grant billing:review и свежего доверия.'
        : 'Заявка будет отклонена, причина сохранится в истории пользователя. Оплаченный период не изменится.',
      confirmLabel: decision === 'confirm' ? 'Подтвердить' : 'Отклонить',
      danger: decision === 'reject',
      requirePasskey: true,
      extra: decision === 'reject' ? (
        <div className="av-field">
          <label htmlFor={reasonId}>Причина отклонения</label>
          <input id={reasonId} className="av-input" type="text" maxLength={500} required placeholder="Например: перевод не найден" />
        </div>
      ) : undefined,
      action: async () => {
        let reason = '';
        if (decision === 'reject') {
          const element = document.getElementById(reasonId) as HTMLInputElement | null;
          reason = element?.value.trim() ?? '';
          if (!reason) throw new Error('Укажите причину отклонения');
        }
        const operation = await client.api.reviewBillingPayment(payment, decision, reason);
        if (operation.status !== 'Applied') {
          reportOperation(operation);
          throw new Error(operation.error ?? 'Сервер отклонил решение по платежу');
        }
        reportOperation(operation);
        reload();
        return operation;
      },
    });
  };

  const handleManualSubmit = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!canAdjust) return;
    const actorId = manualActor.trim();
    const kopecks = parseRublesToKopecks(manualAmount);
    const periodDays = manualPeriodDays.trim() === '' ? 0 : Number(manualPeriodDays.trim());
    if (!actorId) {
      setPageError('Укажите Actor ID пользователя');
      return;
    }
    if (kopecks === null) {
      setPageError('Укажите положительную сумму в рублях максимум с двумя знаками после запятой');
      return;
    }
    if (!Number.isInteger(periodDays) || periodDays < 0 || periodDays > 365) {
      setPageError('Период должен быть целым числом от 0 до 365 дней (0 — период по настройкам)');
      return;
    }
    setPageError(null);
    askConfirm({
      title: 'Записать платёж вручную?',
      targetLabel: 'Пользователь',
      target: `${actorId} · ${formatKopecks(kopecks)}`,
      consequence: 'Платёж будет сразу подтверждён и продлит оплаченный период. Критическое действие требует grant billing:adjust и свежего доверия.',
      confirmLabel: 'Записать платёж',
      requirePasskey: true,
      action: async () => {
        const operation = await client.api.recordBillingPayment({
          actorId,
          amountKopecks: kopecks,
          note: manualNote.trim(),
          periodDays,
        });
        if (operation.status !== 'Applied') {
          reportOperation(operation);
          throw new Error(operation.error ?? 'Сервер отклонил запись платежа');
        }
        reportOperation(operation);
        reload();
        return operation;
      },
      onSuccess: () => {
        setManualActor('');
        setManualAmount('');
        setManualPeriodDays('');
        setManualNote('');
      },
    });
  };

  const handleConfigureSubmit = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!canConfigure) return;
    const form = new FormData(event.currentTarget);
    const currency = String(form.get('currency') ?? 'RUB');
    const sbpPhone = String(form.get('sbp_phone') ?? '').trim();
    const sbpBank = String(form.get('sbp_bank') ?? '').trim();
    const paymentNote = String(form.get('payment_note') ?? '').trim();
    const recommendedAmount = parseRublesToKopecks(String(form.get('recommended_amount') ?? ''));
    const periodDays = Number(String(form.get('period_days') ?? ''));
    if (recommendedAmount === null) {
      setPageError('Укажите положительную рекомендуемую сумму в рублях максимум с двумя знаками после запятой');
      return;
    }
    if (!Number.isInteger(periodDays) || periodDays < 1 || periodDays > 365) {
      setPageError('Период взноса должен быть целым числом от 1 до 365 дней');
      return;
    }
    setPageError(null);
    askConfirm({
      title: 'Сохранить настройки биллинга?',
      targetLabel: 'Настройки',
      target: 'Реквизиты, рекомендуемая сумма и период',
      consequence: 'Новые реквизиты и стоимость сразу появятся в Web ЛК. Критическое действие требует grant billing:configure и свежего доверия.',
      confirmLabel: 'Сохранить настройки',
      requirePasskey: true,
      action: async () => {
        const operation = await client.api.updateBillingSettings({
          currency: currency || 'RUB',
          recommendedAmountKopecks: recommendedAmount,
          periodDays,
          sbpPhone,
          sbpBank,
          paymentNote,
        });
        if (operation.status !== 'Applied') {
          reportOperation(operation);
          throw new Error(operation.error ?? 'Сервер отклонил сохранение настроек');
        }
        reportOperation(operation);
        reload();
        return operation;
      },
    });
  };

  return (
    <section className="ad-panel" aria-labelledby="billing-title">
      <PageHead
        id="billing-title"
        eyebrow="Админка / Биллинг"
        title="Биллинг и оплата"
        description="Ручная проверка заявок на оплату, запись платежей и настройка реквизитов. Суммы хранятся в целых копейках; действует Node-локальный журнал текущего API Node."
        actions={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>{loading ? 'Обновляем…' : 'Обновить'}</button>}
      />
      {pageError ? <Notice variant="danger" role="alert" title="Проверьте форму">{pageError}</Notice> : null}
      {(!canReview || !canAdjust || !canConfigure) ? (
        <Notice variant="warning" title="Часть действий недоступна">
          {!canReview ? `${noGrant('billing:review')} ` : ''}
          {!canAdjust ? `${noGrant('billing:adjust')} ` : ''}
          {!canConfigure ? noGrant('billing:configure') : ''}
        </Notice>
      ) : null}
      <AsyncContent loading={loading} error={error} data={data} reload={reload}>
        {([overview, audit]) => {
          const pending = overview.payments.filter((payment) => payment.status === 'pending');
          const history = overview.payments.filter((payment) => payment.status !== 'pending');
          return (
            <>
              <div className="ad-grid-3">
                <div className="av-card ad-stat">
                  <span className="ad-stat__label">Заявки на проверке</span>
                  <span className="ad-stat__value">{overview.summary.pending_count}</span>
                  <span className="ad-stat__meta">Пользователей с заявкой: {overview.summary.users_with_pending}</span>
                </div>
                <div className="av-card ad-stat">
                  <span className="ad-stat__label">Подтверждено</span>
                  <span className="ad-stat__value">{formatKopecks(overview.summary.collected_kopecks, overview.summary.currency)}</span>
                  <span className="ad-stat__meta">Платежей: {overview.summary.confirmed_count} · отклонено: {overview.summary.rejected_count}</span>
                </div>
                <div className="av-card ad-stat">
                  <span className="ad-stat__label">Рекомендуемый взнос</span>
                  <span className="ad-stat__value">{formatKopecks(overview.summary.recommended_amount_kopecks, overview.summary.currency)}</span>
                  <span className="ad-stat__meta">за {overview.summary.period_days} дней · Node {overview.owner_id}</span>
                </div>
              </div>

              <section className="av-card av-card-list" aria-labelledby="billing-pending-title">
                <div className="av-card__head" style={{ marginBottom: 0 }}>
                  <div>
                    <h2 className="av-card__title" id="billing-pending-title">Заявки на проверке</h2>
                    <p className="av-card__sub">Подтверждение или отклонение с причиной · grant billing:review + свежий trust</p>
                  </div>
                  <span className="av-badge av-badge--warning">{pending.length}</span>
                </div>
                {pending.length === 0 ? <p className="ad-empty-inline">Заявок на проверке нет.</p> : pending.map((payment) => (
                  <div key={payment.id} className="ad-payment" data-testid={`billing-payment-${payment.id}`}>
                    <div className="ad-payment__main">
                      <span className="av-avatar av-avatar--sm" aria-hidden="true">{payment.actor_id.slice(0, 1).toUpperCase()}</span>
                      <div className="ad-payment__text">
                        <span className="ad-payment__name">{payment.actor_id}</span>
                        <span className="ad-payment__meta">
                          {formatKopecks(payment.amount_kopecks, payment.currency)} · {formatDate(payment.created_at)} · заявка #{payment.id}
                          {payment.note ? ` · «${payment.note}»` : ''}
                        </span>
                      </div>
                    </div>
                    <div className="ad-payment__side">
                      <StatusBadge status="pending" />
                      <div className="ad-request__actions">
                        <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={!canReview} title={!canReview ? noGrant('billing:review') : undefined} onClick={() => review(payment, 'confirm')}>Подтвердить</button>
                        <button type="button" className="av-btn av-btn--secondary av-btn--sm" disabled={!canReview} title={!canReview ? noGrant('billing:review') : undefined} onClick={() => review(payment, 'reject')}>Отклонить</button>
                      </div>
                    </div>
                  </div>
                ))}
              </section>

              <div className="ad-grid-2">
                <section className="av-card av-card-list" aria-labelledby="billing-manual-title">
                  <h2 className="av-card__title" id="billing-manual-title">Ручная запись платежа</h2>
                  <p className="av-card__sub">Сразу подтверждённый платёж для пользователя · grant billing:adjust</p>
                  {!canAdjust ? <Notice variant="warning" title="Только просмотр">{noGrant('billing:adjust')}</Notice> : null}
                  <form className="av-stack" onSubmit={handleManualSubmit}>
                    <div className="av-field">
                      <label htmlFor="billing-manual-actor">Actor ID пользователя</label>
                      <input id="billing-manual-actor" className="av-input" type="text" value={manualActor} onChange={(event) => setManualActor(event.target.value)} maxLength={128} placeholder="user-main" disabled={!canAdjust} />
                    </div>
                    <div className="av-field">
                      <label htmlFor="billing-manual-amount">Сумма, ₽</label>
                      <input id="billing-manual-amount" className="av-input" type="text" inputMode="decimal" value={manualAmount} onChange={(event) => setManualAmount(event.target.value)} placeholder={plainRubles(overview.settings.recommended_amount_kopecks)} disabled={!canAdjust} />
                    </div>
                    <div className="av-field">
                      <label htmlFor="billing-manual-period">Период, дней (0 — по настройкам)</label>
                      <input id="billing-manual-period" className="av-input" type="number" min={0} max={365} value={manualPeriodDays} onChange={(event) => setManualPeriodDays(event.target.value)} placeholder={String(overview.settings.period_days)} disabled={!canAdjust} />
                    </div>
                    <div className="av-field">
                      <label htmlFor="billing-manual-note">Комментарий</label>
                      <input id="billing-manual-note" className="av-input" type="text" maxLength={1000} value={manualNote} onChange={(event) => setManualNote(event.target.value)} placeholder="Например: наличные" disabled={!canAdjust} />
                    </div>
                    <div className="av-row">
                      <button type="submit" className="av-btn av-btn--primary av-btn--sm" disabled={!canAdjust}>Записать платёж</button>
                    </div>
                  </form>
                </section>

                <section className="av-card av-card-list" aria-labelledby="billing-settings-title">
                  <h2 className="av-card__title" id="billing-settings-title">Реквизиты и стоимость взноса</h2>
                  <p className="av-card__sub">Конфигурация Node {overview.owner_id} · обновлено {formatDate(overview.settings.updated_at)} ({overview.settings.updated_by})</p>
                  {!canConfigure ? <Notice variant="warning" title="Только просмотр">{noGrant('billing:configure')}</Notice> : null}
                  <form key={overview.settings.updated_at} className="av-stack" onSubmit={handleConfigureSubmit}>
                    <input type="hidden" name="currency" value={overview.settings.currency} />
                    <div className="av-field">
                      <label htmlFor="billing-config-phone">СБП — телефон</label>
                      <input id="billing-config-phone" name="sbp_phone" className="av-input" type="text" maxLength={200} defaultValue={overview.settings.requisites.sbp_phone} disabled={!canConfigure} />
                    </div>
                    <div className="av-field">
                      <label htmlFor="billing-config-bank">СБП — банк</label>
                      <input id="billing-config-bank" name="sbp_bank" className="av-input" type="text" maxLength={200} defaultValue={overview.settings.requisites.sbp_bank} disabled={!canConfigure} />
                    </div>
                    <div className="av-field">
                      <label htmlFor="billing-config-amount">Рекомендуемая сумма, ₽</label>
                      <input id="billing-config-amount" name="recommended_amount" className="av-input" type="text" inputMode="decimal" defaultValue={plainRubles(overview.settings.recommended_amount_kopecks)} disabled={!canConfigure} />
                    </div>
                    <div className="av-field">
                      <label htmlFor="billing-config-period">Период взноса, дней</label>
                      <input id="billing-config-period" name="period_days" className="av-input" type="number" min={1} max={365} defaultValue={overview.settings.period_days} disabled={!canConfigure} />
                    </div>
                    <div className="av-field">
                      <label htmlFor="billing-config-note">Комментарий для пользователя</label>
                      <textarea id="billing-config-note" name="payment_note" className="av-input" rows={2} maxLength={500} defaultValue={overview.settings.requisites.payment_note} disabled={!canConfigure} />
                    </div>
                    <div className="av-row">
                      <button type="submit" className="av-btn av-btn--primary av-btn--sm" disabled={!canConfigure}>Сохранить настройки</button>
                    </div>
                  </form>
                </section>
              </div>

              <div className="ad-grid-2">
                <section className="av-card av-card-list" aria-labelledby="billing-history-title">
                  <div className="av-card__head" style={{ marginBottom: 0 }}>
                    <div>
                      <h2 className="av-card__title" id="billing-history-title">История платежей</h2>
                      <p className="av-card__sub">Подтверждённые и отклонённые записи</p>
                    </div>
                    <span className="av-badge av-badge--neutral">{history.length}</span>
                  </div>
                  {history.length === 0 ? <p className="ad-empty-inline">История пуста.</p> : (
                    <div className="ad-table-wrap">
                      <table className="ad-table ad-table--stack">
                        <thead>
                          <tr><th scope="col">Пользователь</th><th scope="col">Сумма</th><th scope="col">Статус</th><th scope="col">Создан / рассмотрен</th><th scope="col">Комментарий / причина</th></tr>
                        </thead>
                        <tbody>
                          {history.map((payment) => (
                            <tr key={payment.id} data-testid={`billing-history-${payment.id}`}>
                              <td data-label="Пользователь">{payment.actor_id}<div className="ad-table__hint">#{payment.id} · {payment.source === 'admin' ? 'вручную' : 'заявка'}</div></td>
                              <td data-label="Сумма">{formatKopecks(payment.amount_kopecks, payment.currency)}</td>
                              <td data-label="Статус"><StatusBadge status={payment.status} /></td>
                              <td data-label="Создан / рассмотрен">{formatDate(payment.created_at)}<div className="ad-table__hint">{formatDate(payment.reviewed_at)} · {payment.reviewed_by || '—'}</div></td>
                              <td data-label="Комментарий / причина">{payment.status === 'rejected' && payment.rejection_reason ? `Причина: ${payment.rejection_reason}` : (payment.note || '—')}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                </section>

                <section className="av-card av-card-list" aria-labelledby="billing-audit-title">
                  <div className="av-card__head" style={{ marginBottom: 0 }}>
                    <div>
                      <h2 className="av-card__title" id="billing-audit-title">Аудит биллинга</h2>
                      <p className="av-card__sub">Последние события без секретов</p>
                    </div>
                    <span className="av-badge av-badge--neutral">{audit.length}</span>
                  </div>
                  {audit.length === 0 ? <p className="ad-empty-inline">Событий пока нет.</p> : (
                    <ul className="av-stack av-stack--sm">
                      {audit.slice(-10).reverse().map((entry) => (
                        <li key={entry.id} className="ad-history-row">
                          <span>{entry.actor_id} · {entry.action}{entry.payment_id ? ` · платёж #${entry.payment_id}` : ''} · {entry.outcome}</span>
                          <span className="ad-history-row__meta">{formatDate(entry.at)}</span>
                        </li>
                      ))}
                    </ul>
                  )}
                </section>
              </div>
            </>
          );
        }}
      </AsyncContent>
    </section>
  );
}

// ============================== Operations & Audit ==============================

export function OperationsPage({ client, operations, drafts, opsTick }: PageProps & { operations: OperationRecord[]; drafts: Array<{ id: string; action: string; updatedAt: string; payload: Record<string, unknown> }> }) {
  const [filter, setFilter] = useState<'all' | 'pending' | 'conflict' | 'applied'>('all');
  void opsTick;
  const filtered = operations.filter((operation) => {
    if (filter === 'pending') return ['AcceptedLocally', 'Applying', 'AuthRequired', 'Unknown', 'StaleTrust', 'NotFound'].includes(operation.status);
    if (filter === 'conflict') return ['Conflict', 'Forbidden', 'Rejected'].includes(operation.status);
    if (filter === 'applied') return operation.status === 'Applied';
    return true;
  });
  return (
    <section className="ad-panel" aria-labelledby="operations-title">
      <PageHead
        id="operations-title"
        eyebrow="Админка / Операции"
        title="Операции и аудит"
        description="Pending, Conflict, отказ прав и аудит по стабильному OperationID. Черновики хранятся без секретов и переживают смену API Node."
        actions={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => { client.tracker.clearTerminal(); }}>Очистить завершённые</button>}
      />
      <div className="av-tabs" role="tablist" aria-label="Фильтр операций">
        {([
          ['all', 'Все', operations.length],
          ['pending', 'Ожидают', operations.filter((o) => ['AcceptedLocally', 'Applying', 'AuthRequired', 'Unknown', 'NotFound'].includes(o.status)).length],
          ['conflict', 'Конфликт / отказ', operations.filter((o) => ['Conflict', 'Forbidden', 'Rejected'].includes(o.status)).length],
          ['applied', 'Применено', operations.filter((o) => o.status === 'Applied').length],
        ] as const).map(([id, label, count]) => (
          <button key={id} type="button" role="tab" aria-selected={filter === id} className={`av-tab ${filter === id ? 'is-active' : ''}`.trim()} onClick={() => setFilter(id)}>
            {label}<span className="av-tab__count">{count}</span>
          </button>
        ))}
      </div>
      <OperationList client={client} operations={filtered} emptyText="Операций по фильтру нет" />
      <section className="av-card av-card-list" aria-labelledby="drafts-title">
        <h2 className="av-card__title" id="drafts-title">Черновики</h2>
        <p className="ad-muted av-small">Данные черновика не содержат паролей, session token, initData и VPN credentials.</p>
        {drafts.length === 0 ? <p className="ad-empty-inline">Черновиков нет.</p> : (
          <ul className="av-stack av-stack--sm">
            {drafts.map((draft) => (
              <li key={draft.id} className="av-row av-between">
                <span><strong>{draft.id}</strong> · {draft.action} · {formatDate(draft.updatedAt)}</span>
                <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => client.tracker.deleteDraft(draft.id)}>Удалить черновик</button>
              </li>
            ))}
          </ul>
        )}
      </section>
    </section>
  );
}

// ============================== Settings ==============================

export function SettingsPage({
  client,
  fixtureMode,
  passkeyEnabled,
  theme,
  setTheme,
  onLogout,
  snapshot,
  refresh,
}: PageProps & {
  theme: ThemeName;
  setTheme: (theme: ThemeName) => void;
  onLogout: () => Promise<void>;
  snapshot?: NodeSelectorSnapshot;
  refresh?: () => void;
}) {
  const state = snapshot ?? client.snapshot;
  const session = client.auth.session;
  const [message, setMessage] = useState<string | null>(null);
  const [passkeyBusy, setPasskeyBusy] = useState(false);
  const grants = session?.grants ?? [];
  return (
    <section className="ad-panel" aria-labelledby="settings-title">
      <PageHead id="settings-title"
        eyebrow="Админка / Настройки" title="Настройки Web Admin" description="Оформление, профиль администратора, права, API Node и доверенный реестр." />
      {message ? <Notice variant="info" role="status" title="Состояние">{message}</Notice> : null}
      <div className="ad-settings-grid">
        <section className="av-card av-stack">
          <h2 className="av-card__title">Профиль администратора</h2>
          <div className="av-detail-grid">
            <div><span>Учётная запись</span><strong>{session?.actorId ?? '—'}</strong></div>
            <div><span>Роль</span><strong>{session?.role ?? '—'}</strong></div>
            <div><span>API Node</span><strong>{state.selected?.id ?? '—'}</strong></div>
            <div><span>Cluster</span><strong>{session?.cluster ?? '—'}</strong></div>
            <div><span>Сессия принята Node</span><strong>{client.isSessionAccepted() ? 'да' : 'нет'}</strong></div>
            <div><span>Последняя синхронизация</span><strong>{formatDate(state.lastSyncAt)}</strong></div>
          </div>
          <div className="ad-inline-actions">
            <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => { void onLogout(); }}>Выйти</button>
            <button
              type="button"
              className="av-btn av-btn--secondary av-btn--sm"
              onClick={() => {
                void client.refreshRegistry().then((next) => { setMessage(`Реестр обновлён: версия ${client.registry.current?.version ?? '—'}, доверенных Node ${next.trustedNodes.length}.`); refresh?.(); }).catch((cause) => setMessage(describeError(cause).message));
              }}
            >
              Обновить доверенный реестр
            </button>
            {state.pinnedNodeId ? (
              <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => { client.unpinNode(); setMessage('Ручное закрепление снято. При следующем запуске выбор — по минимальному RTT.'); refresh?.(); }}>Снять закрепление {state.pinnedNodeId}</button>
            ) : null}
            <button
              type="button"
              className="av-btn av-btn--secondary av-btn--sm"
              onClick={() => { void client.retryConnection().then((result) => { setMessage(result.ok ? `Связь с ${result.nodeId} подтверждена.` : result.error ?? 'Проверка не удалась'); refresh?.(); }); }}
            >
              Проверить связь
            </button>
          </div>
        </section>
        <section className="av-card av-stack">
          <h2 className="av-card__title">Оформление</h2>
          <div className="av-field">
            <span className="av-field__label">Тема оформления</span>
            <ThemeSwitch theme={theme} onChange={setTheme} />
            <span className="av-help">Выбор сохраняется в браузере. Статусы остаются текстовыми и не зависят только от цвета.</span>
          </div>
        </section>
        <section className="av-card av-stack">
          <h2 className="av-card__title">Доверенные API Node</h2>
          <div className="ad-table-wrap">
            <table className="ad-table ad-table--stack">
              <thead><tr><th scope="col">Node</th><th scope="col">Origin</th><th scope="col">RTT</th><th scope="col">Статус</th></tr></thead>
              <tbody>
                {state.probes.map((probe) => (
                  <tr key={probe.id}>
                    <td data-label="Node"><strong>{probe.id}</strong></td>
                    <td data-label="Origin" className="av-mono">{probe.url}</td>
                    <td data-label="RTT">{probe.rttMs != null ? `${Math.round(probe.rttMs)} мс` : '—'}</td>
                    <td data-label="Статус"><StatusBadge status={probe.ok ? 'Active' : 'Unavailable'} label={probe.ok ? 'Доступен' : probe.error ?? 'Недоступен'} /></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p className="av-help">RTT измеряется только среди узлов из подписанного реестра после проверки identity. Ручной выбор закрепляет узел.</p>
        </section>
        <section className="av-card av-stack">
          <h2 className="av-card__title">Права (grants)</h2>
          {grants.length === 0 ? <p className="ad-empty-inline">Сервер не вернул список grants.</p> : (
            <div className="ad-table-wrap">
              <table className="ad-table ad-table--stack">
                <thead><tr><th scope="col">Действие</th><th scope="col">Grant ID</th><th scope="col">Роль</th><th scope="col">Срок</th></tr></thead>
                <tbody>
                  {grants.slice(0, 80).map((grant) => (
                    <tr key={grant.grant_id}>
                      <td data-label="Действие" className="av-mono">{grant.action}</td>
                      <td data-label="Grant ID" className="av-mono">{grant.grant_id}</td>
                      <td data-label="Роль">{grant.role}</td>
                      <td data-label="Срок">{grant.not_after ? formatDate(new Date(grant.not_after * 1000).toISOString()) : '—'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <p className="av-help">Passkey — дополнительный способ входа и step-up подтверждения критических действий. Обязательный клиентский ключ в первом релизе не требуется.</p>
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
                  setMessage(describeError(cause).message);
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
        <section className="av-card av-stack" data-testid="backend-limitations" style={{ gridColumn: '1 / -1' }}>
          <h2 className="av-card__title">Admin-мутации и состав релиза (contracts/e06-v8 поверх v7/v6)</h2>
          <p className="av-help">
            {OWNER_SCOPE_DECISION} В этом срезе реализованы membership, trust checkpoint (authority-signed handoff), grant issue/revoke, метаданные узлов, каскады с ApplyCascade/ObserveCascade и лимиты (с реальным применением при создании профиля); v6 и v7 backend/UI сохранены. Потоком B добавлены UI публичной регистрации Web ЛК и назначения ролей user ↔ web-admin (desktop-admin вне первого релиза).
            {fixtureMode ? ' В режиме fixtures разделы доступны только для демонстрации UI и не являются свидетельством готовности backend.' : ''}
          </p>
          <ul className="av-stack av-stack--sm av-small">
            <li><strong>Реализовано в v6:</strong> регистрация/одобрение/reject заявок; роли user ↔ web-admin (desktop-admin вне 1-го релиза).</li>
            <li><strong>Биллинг v7 (доступно в первом релизе):</strong> <span className="av-mono">{BILLING_ACTIONS_V7.join(', ')}</span>; admin-действия критические (grant + свежий trust), self-действия только для роли user.</li>
            {READ_ONLY_SECTIONS.map((item) => (
              <li key={item.id}><strong>Только чтение · {item.title}:</strong> {item.detail}</li>
            ))}
            {OUT_OF_RELEASE_SECTIONS.map((item) => (
              <li key={item.id}><strong>Ожидает смежный контракт · {item.title}:</strong> {item.detail}</li>
            ))}
            {OUT_OF_RELEASE_MUTATIONS.length ? <li><strong>Смежные мутации (v6/v7):</strong> <span className="av-mono">{OUT_OF_RELEASE_MUTATIONS.join(', ')}</span></li> : null}
            <li><strong>Вне scope:</strong> <span className="av-mono">expires_at / длительная изоляция, Desktop Admin, Mobile Client, v0.8 M19–M23</span></li>
          </ul>
        </section>
      </div>
    </section>
  );
}

export function AuthStepPlaceholder() {
  return null;
}
