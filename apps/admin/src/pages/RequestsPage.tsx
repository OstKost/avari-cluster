import { EmptyState, Notice, StatusBadge, useAsyncData } from '@avari/ui-react';
import { type AccessRequest } from '@avari/client-sdk';
import { formatDate } from '../hooks';
import { AsyncContent, PageHead } from './shared';
import { noGrant } from './helpers';
import type { PageProps } from '../App';

function requestKindLabel(kind: string): string {
  if (kind === 'registration') return 'Регистрация';
  if (kind === 'password_reset') return 'Сброс пароля';
  return kind;
}

export function RequestsPage({ client, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.listRequests(), [client, opsTick]);
  const canDecide = client.hasPermission('request:decide');
  const decide = (request: AccessRequest, decision: 'approve' | 'reject') => {
    if (!canDecide) return;
    const isReset = request.kind === 'password_reset';
    askConfirm({
      title: decision === 'approve' ? `Одобрить ${isReset ? 'сброс пароля' : 'регистрацию'}?` : `Отклонить ${isReset ? 'сброс пароля' : 'регистрацию'}?`,
      subtitle: 'Критическое действие: нужен свежий trust checkpoint; решение записывается в аудит узла',
      targetLabel: isReset ? 'Пользователь' : 'Заявитель',
      target: `${request.name ?? request.subject} · ${request.username ?? request.id} · ${request.id}`,
      consequence: isReset
        ? (decision === 'approve'
          ? 'Новый пароль вступит в силу, все активные сессии пользователя будут завершены. Старый пароль перестанет действовать.'
          : 'Заявка на сброс пароля будет отклонена, причина сохранится в истории решений. Текущий пароль останется без изменений.')
        : (decision === 'approve'
          ? 'Аккаунт станет Active с ролью user; права роли действуют автоматически. После одобрения пользователь сможет войти в Web ЛК; административные роли автоматически не выдаются.'
          : 'Заявка будет отклонена, причина сохранится в истории решений. Вход для этого логина будет запрещён (403 registration_rejected).'),
      confirmLabel: decision === 'approve' ? 'Одобрить' : 'Отклонить',
      danger: decision === 'reject',
      requirePasskey: true,
      extra: decision === 'approve' ? (
        isReset ? (
          <p className="av-help">После одобрения пользователь войдёт с новым паролем; все его активные сессии будут отозваны.</p>
        ) : (
          <p className="av-help">Роль после одобрения: <strong>user</strong>. Административные роли при одобрении не назначаются.</p>
        )
      ) : (
        <div className="av-field">
          <label htmlFor="reject-reason">Причина отклонения (обязательно)</label>
          <input id="reject-reason" className="av-input" type="text" maxLength={512} placeholder={isReset ? 'Например, заявка не подтверждена' : 'Например, не подтверждён аккаунт'} />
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
        title="Заявки на регистрацию и сброс пароля"
        description="Самостоятельные заявки пользователей Web ЛК на регистрацию и сброс пароля. До одобрения регистрация не даёт входа; одобрение сброса пароля меняет пароль и завершает сессии пользователя."
        actions={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>{loading ? 'Обновляем…' : 'Обновить'}</button>}
      />
      {!canDecide ? <Notice variant="warning" title="Только просмотр">{noGrant('request:decide')}</Notice> : null}
      <Notice variant="info" title="Критическое действие" testId="requests-scope-notice">
        Для списка нужен grant request:read, для approve/reject — критический grant request:decide и свежий trust checkpoint. Причина отказа обязательна и сохраняется в истории. Одобрение регистрации активирует роль user, одобрение сброса пароля меняет пароль и завершает сессии пользователя.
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
                <EmptyState icon="inbox" title="Новых заявок нет" text="Когда появятся новые заявки на регистрацию или сброс пароля, они отобразятся здесь." />
              ) : (
                <div className="ad-card-grid">
                  {fresh.map((request) => (
                    <article key={request.id} className="ad-request" data-testid={`request-${request.id}`}>
                      <div className="ad-request__head">
                        <div className="ad-request__user">
                          <span className="av-avatar av-avatar--sm" aria-hidden="true">{(request.name ?? request.username ?? request.subject).replace('@', '').slice(0, 1).toUpperCase()}</span>
                          <div>
                            <h2 className="ad-request__name">{request.name ?? request.subject}</h2>
                            <p className="ad-request__meta">{request.username ?? request.subject} · {requestKindLabel(request.kind)} · {formatDate(request.created_at)}</p>
                          </div>
                        </div>
                        <StatusBadge status="New" />
                      </div>
                      <dl className="ad-request__info">
                        {request.kind === 'password_reset' ? (
                          <div><dt>Тип:</dt><dd>Сброс пароля</dd></div>
                        ) : (
                          <div><dt>Запрошена роль:</dt><dd>{request.requested_role ?? 'user'}</dd></div>
                        )}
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
                          <div><strong>{request.name ?? request.username ?? request.subject}</strong> · {request.username ? `${request.username} · ` : ''}{requestKindLabel(request.kind)} · {request.status === 'Approved' ? 'Одобрена' : 'Отклонена'}{request.reason ? ` · ${request.reason}` : ''} · {request.decided_by ?? '—'} · <span className="av-mono">{request.id}</span></div>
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
