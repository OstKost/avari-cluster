import { useState } from 'react';
import { EmptyState, Notice, useAsyncData } from '@avari/ui-react';
import { type RoleAccount } from '@avari/client-sdk';
import { AsyncContent, PageHead } from './shared';
import { noGrant } from './helpers';
import type { PageProps } from '../App';

export function RolesPage({ client, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.getRoleMatrix(), [client, opsTick]);
  const canAssign = client.hasPermission('role:assign');
  const [targetRoles, setTargetRoles] = useState<Record<string, 'user' | 'admin'>>({});
  const accounts = data?.accounts ?? [];
  const session = client.auth.session;
  const assignableRoles = (data?.roles ?? []).filter((role) => role.assignable !== false && (role.id === 'user' || role.id === 'admin'));
  const roleOptions = assignableRoles.length > 0
    ? assignableRoles
    : [
        { id: 'user', name: 'Пользователь', servers: [] },
        { id: 'admin', name: 'Admin', servers: [] },
      ];

  const changeRole = (account: RoleAccount) => {
    if (!canAssign) return;
    const selected = targetRoles[account.actor_id];
    const nextRole = selected ?? (account.role === 'user' ? 'admin' : 'user');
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
        description="Назначение ролей аккаунтам: user ↔ admin. В матрице также исходные тарифные роли Стандарт/Премиум/Эксклюзив/Тест."
        actions={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>{loading ? 'Обновляем…' : 'Обновить'}</button>}
      />
      {!canAssign ? <Notice variant="warning" title="Только просмотр">{noGrant('role:assign')}</Notice> : null}
      <Notice variant="info" title="Scope ролей первого релиза" testId="roles-scope-notice">
        Для назначения аккаунтам доступны роли <strong>user</strong> и <strong>admin</strong> (grant role:assign + свежий trust). В матрице ниже сохранены исходные тарифные роли <strong>standard</strong> (Стандарт), <strong>premium</strong> (Премиум), <strong>exclusive</strong> (Эксклюзив) и <strong>test</strong> (Тест) с серверами и лимитами; они не назначаются аккаунтам. Смена роли отзывает сессии целевого аккаунта и пишет аудит role_assign.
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
                        const selectedRole = targetRoles[account.actor_id] ?? (account.role === 'user' ? 'admin' : 'user');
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
                                onChange={(event) => setTargetRoles((previous) => ({ ...previous, [account.actor_id]: event.target.value as 'user' | 'admin' }))}
                              >
                                {roleOptions.map((role) => (
                                  <option key={role.id} value={role.id}>{role.name ?? role.id} ({role.id})</option>
                                ))}
                              </select>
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
              <p className="av-help">Смена собственной роли отклоняется сервером (403 self_role_change_forbidden); снятие последнего активного admin — 409 last_admin; устаревшая версия — 409 conflict. При отказе 403/stale_trust данные не меняются, автоматического повтора нет.</p>
            </section>
            <section className="av-card ad-card-list" aria-labelledby="role-matrix-title" data-testid="roles-matrix-readonly">
              <div className="av-row av-between">
                <div>
                  <h2 className="av-card__title" id="role-matrix-title">Матрица ролей и серверов</h2>
                  <p className="av-help">Справочно из GET /api/v1/roles: роли доступа аккаунтов (admin, user) и исходные тарифные роли (standard, premium, exclusive, test) с лимитами и серверами. Редактирование матрицы не входит в contracts/e06-v6 и ожидает отдельный слой.</p>
                </div>
                <span className="av-badge av-badge--warning">Только чтение</span>
              </div>
              <div className="ad-table-wrap">
                <table className="ad-table ad-table--stack">
                  <thead>
                    <tr><th scope="col">Роль</th><th scope="col">Тип</th><th scope="col">Описание</th><th scope="col">Лимиты</th><th scope="col">Назначаемая в v6</th><th scope="col">Серверы</th></tr>
                  </thead>
                  <tbody>
                    {matrix.roles.map((role) => (
                      <tr key={role.id}>
                        <td data-label="Роль"><strong>{role.name}</strong><div className="ad-table__hint av-mono">{role.id}</div></td>
                        <td data-label="Тип"><span className="av-badge av-badge--neutral">{role.kind === 'tariff' ? 'Тариф' : 'Доступ'}</span></td>
                        <td data-label="Описание">{role.description ?? '—'}</td>
                        <td data-label="Лимиты" className="av-mono">
                          {Object.keys(role.limits ?? {}).length > 0
                            ? Object.entries(role.limits ?? {}).map(([key, value]) => `${key}: ${String(value)}`).join(', ')
                            : '—'}
                        </td>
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
