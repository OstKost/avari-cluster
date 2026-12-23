import { useState } from 'react';
import { EmptyState, Notice, Sheet, useAsyncData } from '@avari/ui-react';
import { type LimitRecord } from '@avari/client-sdk';
import { formatDate } from '../hooks';
import { AsyncContent, PageHead } from './shared';
import { noGrant } from './helpers';
import type { PageProps } from '../App';

export function LimitsPage({ client, fixtureMode, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.listLimits(), [client, opsTick]);
  const [formOpen, setFormOpen] = useState(false);
  const [editLimit, setEditLimit] = useState<LimitRecord | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const canWrite = client.hasPermission('limit:write');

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
              <input id="limit-subject" name="subject" className="av-input" required defaultValue={editLimit?.subject ?? ''} readOnly={!!editLimit} list="limit-role-options" placeholder="standard, premium, exclusive, test, user или user-1" />
              <datalist id="limit-role-options">
                <option value="standard">Стандарт · 6 ключей</option>
                <option value="premium">Премиум · 20 ключей</option>
                <option value="exclusive">Эксклюзив · назначенные серверы</option>
                <option value="test">Тест · 1 профиль на 7 дней</option>
                <option value="admin">admin · администратор</option>
                <option value="user" />
                <option value="operator" />
              </datalist>
              <p className="av-help">Для типа «Роль» доступны исходные тарифные роли standard, premium, exclusive, test и роли доступа admin, user, operator.</p>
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
