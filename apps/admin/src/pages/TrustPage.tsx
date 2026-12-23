import { useState } from 'react';
import { EmptyState, Notice, Sheet, StatusBadge, useAsyncData } from '@avari/ui-react';
import { type MembershipRecord } from '@avari/client-sdk';
import { formatDate } from '../hooks';
import { READ_ONLY_REASON } from '../backend-limits';
import { AsyncContent, PageHead } from './shared';
import { noGrant } from './helpers';
import type { PageProps } from '../App';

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
  const canMembership = client.hasPermission('membership:write');
  const canCheckpoint = client.hasPermission('trust:checkpoint');
  const canGrant = client.hasPermission('grant:issue');
  const canRevoke = client.hasPermission('grant:revoke');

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
      role: String(form.get('role') ?? 'admin'),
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
              <select id="grant-role" name="role" className="av-select" defaultValue="admin">
                <option value="admin">admin</option>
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
                <option value="admin">admin</option>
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
