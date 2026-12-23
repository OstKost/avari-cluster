import { useMemo, useState } from 'react';
import { ConfigExportSheet, EmptyState, Notice, Sheet, StatusBadge, profileState, useAsyncData } from '@avari/ui-react';
import { type Profile } from '@avari/client-sdk';
import { PROTOCOL_CHOICES, protocolDisplayName } from '@avari/client-sdk';
import { describeError, formatDate } from '../hooks';
import { AsyncContent, PageHead } from './shared';
import { noGrant } from './helpers';
import type { PageProps } from '../App';

export function ProfilesPage({ client, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.listProfiles(), [client, opsTick]);
  const [filter, setFilter] = useState<'all' | 'active' | 'pending' | 'draft' | 'archived'>('all');
  const [search, setSearch] = useState('');
  const [createOpen, setCreateOpen] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);
  const [exportProfile, setExportProfile] = useState<Profile | null>(null);
  const canCreate = client.hasPermission(['create', 'critical:create']);
  const canRotate = client.hasPermission(['critical:rotate', 'rotate']);
  const canRevoke = client.hasPermission(['revoke', 'critical:revoke']);
  const canBlock = client.hasPermission(['block', 'unblock']);

  const filtered = useMemo(() => {
    const list = data?.profiles ?? [];
    const query = search.trim().toLowerCase();
    return list.filter((profile) => {
      if (filter !== 'all' && profileState(profile) !== filter) return false;
      if (query && !`${profile.name} ${profile.user_name ?? ''} ${profile.owner_id} ${profile.protocol} ${profile.id}`.toLowerCase().includes(query)) return false;
      return true;
    });
  }, [data, filter, search]);

  const counts = useMemo(() => {
    const list = data?.profiles ?? [];
    return {
      all: list.length,
      active: list.filter((p) => profileState(p) === 'active').length,
      pending: list.filter((p) => profileState(p) === 'pending').length,
      draft: list.filter((p) => profileState(p) === 'draft').length,
      archived: list.filter((p) => profileState(p) === 'archived').length,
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
                {PROTOCOL_CHOICES.map((protocol) => <option key={protocol}>{protocol}</option>)}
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
