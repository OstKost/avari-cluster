import { useMemo, useState } from 'react';
import { EmptyState, Notice, Sheet, useAsyncData } from '@avari/ui-react';
import { type CatalogUser } from '@avari/client-sdk';
import { describeError } from '../hooks';
import { AsyncContent, PageHead } from './shared';
import { noGrant } from './helpers';
import type { PageProps } from '../App';

export function UsersPage({ client, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.listUsers(undefined, 100), [client, opsTick]);
  const [search, setSearch] = useState('');
  const [createOpen, setCreateOpen] = useState(false);
  const [createName, setCreateName] = useState('');
  const [formError, setFormError] = useState<string | null>(null);
  const [editUser, setEditUser] = useState<CatalogUser | null>(null);
  const [editName, setEditName] = useState('');
  const canWrite = client.hasPermission('user:write');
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
