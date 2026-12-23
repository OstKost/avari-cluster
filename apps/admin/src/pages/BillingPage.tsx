import { useState } from 'react';
import { Notice, StatusBadge, useAsyncData } from '@avari/ui-react';
import { type BillingPayment } from '@avari/client-sdk';
import { formatDate } from '../hooks';
import { AsyncContent, PageHead } from './shared';
import { noGrant } from './helpers';
import type { PageProps } from '../App';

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
  const canReview = client.hasPermission('billing:review');
  const canAdjust = client.hasPermission('billing:adjust');
  const canConfigure = client.hasPermission('billing:configure');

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
