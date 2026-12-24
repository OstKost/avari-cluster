import { useRef, useState } from 'react';
import {
  EmptyState,
  ErrorState,
  Notice,
  Skeleton,
  StatusBadge,
  type LoadedClient,
  errorMessage,
  useAsyncData,
} from '@avari/ui-react';
import type { BillingPayment, BillingStatus } from '@avari/client-sdk';

export function formatKopecks(kopecks: number, currency = 'RUB'): string {
  const value = Number.isFinite(kopecks) ? Math.trunc(kopecks) : 0;
  const sign = value < 0 ? '−' : '';
  const abs = Math.abs(value);
  const whole = Math.floor(abs / 100);
  const fraction = String(abs % 100).padStart(2, '0');
  const grouped = String(whole).replace(/\B(?=(\d{3})+(?!\d))/g, ' ');
  const symbol = currency === 'RUB' ? '₽' : currency;
  return `${sign}${grouped},${fraction} ${symbol}`;
}

export function plainRubles(kopecks: number): string {
  const abs = Math.abs(Math.trunc(kopecks));
  const whole = Math.floor(abs / 100);
  const fraction = abs % 100;
  return fraction === 0 ? String(whole) : `${whole},${String(fraction).padStart(2, '0')}`;
}

export function parseRublesToKopecks(raw: string): number | null {
  const value = raw.trim().replace(/\s+/g, '').replace(',', '.');
  if (!/^\d{1,9}(\.\d{1,2})?$/.test(value)) return null;
  const [whole, fraction = ''] = value.split('.');
  const kopecks = Number.parseInt(whole!, 10) * 100 + Number.parseInt((fraction + '00').slice(0, 2), 10);
  if (!Number.isSafeInteger(kopecks) || kopecks <= 0 || kopecks > 100_000_000) return null;
  return kopecks;
}

function dateTime(value?: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString('ru-RU', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' });
}

function dateOnly(value?: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleDateString('ru-RU', { day: '2-digit', month: '2-digit', year: 'numeric' });
}

function PaymentHistoryItem({ payment }: { payment: BillingPayment }) {
  return (
    <article className="av-card" style={{ padding: 16 }} data-testid={`lk-payment-${payment.id}`}>
      <div className="av-row av-between av-row--nowrap">
        <div>
          <strong>{formatKopecks(payment.amount_kopecks, payment.currency)}</strong>
          <div className="av-muted av-small">
            {dateTime(payment.created_at)} · #{payment.id} · {payment.source === 'admin' ? 'запись администратора' : 'подтверждение пользователя'}
          </div>
        </div>
        <StatusBadge status={payment.status} />
      </div>
      {payment.note ? <p className="av-small" style={{ marginTop: 8 }}>Комментарий: {payment.note}</p> : null}
      {payment.status === 'rejected' && payment.rejection_reason ? (
        <Notice variant="danger" title="Причина отклонения" testId={`lk-payment-reason-${payment.id}`}>
          {payment.rejection_reason}
        </Notice>
      ) : null}
      {payment.status === 'confirmed' ? (
        <p className="av-muted av-small" style={{ marginTop: 8 }}>
          Подтверждён {dateTime(payment.reviewed_at)} · период {dateOnly(payment.period_start)} — {dateOnly(payment.period_end)}
        </p>
      ) : null}
    </article>
  );
}

function balanceHeadline(data: BillingStatus, pendingPayment: BillingPayment | null): { title: string; hint?: string } {
  switch (data.status) {
    case 'due':
      return {
        title: `К оплате ${formatKopecks(data.recommended_amount_kopecks, data.currency)}`,
        hint: `за ${data.period_days} дней · следующий срок ${dateOnly(data.next_due_at)}`,
      };
    case 'paid':
      return {
        title: `Оплачено до ${dateOnly(data.next_due_at)}`,
        hint: data.days_remaining > 0 ? `осталось ${data.days_remaining} дн.` : undefined,
      };
    case 'pending':
      return {
        title: 'Платёж на проверке',
        hint: pendingPayment
          ? `${formatKopecks(pendingPayment.amount_kopecks, pendingPayment.currency)} · заявка #${pendingPayment.id}`
          : 'Заявка отправлена администратору',
      };
    case 'snoozed':
      return {
        title: `Напоминание отложено до ${dateTime(data.snoozed_until)}`,
      };
    default:
      return { title: 'Статус оплаты' };
  }
}

export function BillingSection({ client }: { client: LoadedClient['client'] }) {
  const { loading, data, error, reload } = useAsyncData<BillingStatus>(() => client.api.getOwnBilling(), [client]);
  const formRef = useRef<HTMLFormElement>(null);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<{ variant: 'success' | 'danger' | 'warning' | 'info'; title: string; text: string } | null>(null);
  const pendingPayment = data?.history.find((payment) => payment.status === 'pending') ?? null;
  const canPay = client.hasPermission('self:billing:pay');
  const canSnooze = client.hasPermission('self:billing:snooze');

  const submitPayment = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!canPay) return;
    const form = new FormData(event.currentTarget);
    const kopecks = parseRublesToKopecks(String(form.get('amount') ?? ''));
    if (kopecks === null) {
      setNotice({ variant: 'danger', title: 'Проверьте сумму', text: 'Укажите положительную сумму в рублях максимум с двумя знаками после запятой.' });
      return;
    }
    const note = String(form.get('note') ?? '').trim();
    if (note.length > 1000) {
      setNotice({ variant: 'danger', title: 'Слишком длинный комментарий', text: 'Комментарий должен быть не длиннее 1000 символов.' });
      return;
    }
    setBusy(true);
    setNotice(null);
    try {
      const operation = await client.api.submitOwnPayment({ amountKopecks: kopecks, note });
      if (operation.status !== 'Applied') {
        setNotice({ variant: 'danger', title: 'Заявка не отправлена', text: operation.error ?? 'Сервер отклонил действие. Повторите после проверки данных.' });
        return;
      }
      formRef.current?.reset();
      setNotice({ variant: 'success', title: 'Заявка отправлена', text: 'Платёж находится на проверке администратора. Статус обновится в истории.' });
      reload();
    } catch (cause) {
      setNotice({ variant: 'danger', title: 'Не удалось отправить заявку', text: errorMessage(cause) });
    } finally {
      setBusy(false);
    }
  };

  const snooze = async () => {
    if (!canSnooze) return;
    setBusy(true);
    setNotice(null);
    try {
      const operation = await client.api.snoozeOwnReminder({ days: 3 });
      if (operation.status !== 'Applied') {
        setNotice({ variant: 'danger', title: 'Не удалось отложить напоминание', text: operation.error ?? 'Сервер отклонил действие.' });
        return;
      }
      setNotice({ variant: 'info', title: 'Напоминание отложено', text: 'Напоминание о взносе отложено на 3 дня.' });
      reload();
    } catch (cause) {
      setNotice({ variant: 'danger', title: 'Не удалось отложить напоминание', text: errorMessage(cause) });
    } finally {
      setBusy(false);
    }
  };

  const headline = data ? balanceHeadline(data, pendingPayment) : null;

  return (
    <div className="lk-page-stack" aria-labelledby="lk-billing-title">
      <div className="lk-section-head">
        <div>
          <h1 id="lk-billing-title">Оплата</h1>
          <p className="av-muted">Взнос, реквизиты и история платежей.</p>
        </div>
        <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>
          {loading ? 'Обновляем…' : 'Обновить'}
        </button>
      </div>

      {error ? (
        <ErrorState title="Не удалось загрузить оплату" error={errorMessage(error)} retry={reload} />
      ) : null}
      {loading && !data ? <Skeleton label="Загрузка данных об оплате" /> : null}

      {data && headline ? (
        <>
          {notice ? <Notice variant={notice.variant} role={notice.variant === 'danger' ? 'alert' : 'status'} title={notice.title} testId="lk-billing-notice">{notice.text}</Notice> : null}

          <section className="av-card lk-balance-card" aria-labelledby="lk-billing-balance-title" data-testid="lk-billing-balance">
            <div className="av-card__head" style={{ marginBottom: 0 }}>
              <div>
                <p className="av-eyebrow">Баланс</p>
                <h2 className="lk-balance-card__value" id="lk-billing-balance-title">{headline.title}</h2>
                {headline.hint ? <p className="av-muted av-small">{headline.hint}</p> : null}
              </div>
              <StatusBadge status={data.status} />
            </div>
            {data.status === 'due' && canSnooze ? (
              <div className="av-row">
                <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => { void snooze(); }} disabled={busy}>
                  Отложить напоминание на 3 дня
                </button>
              </div>
            ) : null}
          </section>

          {data.status === 'due' ? (
            <Notice variant="warning" role="status" title="Взнос ожидает оплаты" testId="lk-billing-due">
              Оплатите взнос по реквизитам и отправьте подтверждение.
            </Notice>
          ) : null}
          {data.status === 'pending' ? (
            <Notice variant="info" role="status" title="Платёж на проверке" testId="lk-billing-pending">
              Заявка отправлена администратору. После подтверждения период продлится на {pendingPayment?.period_days ?? data.period_days} дней.
            </Notice>
          ) : null}
          {data.status === 'snoozed' ? (
            <Notice variant="info" role="status" title="Напоминание отложено" testId="lk-billing-snoozed">
              Напоминание о взносе отложено до {dateTime(data.snoozed_until)}.
            </Notice>
          ) : null}
          {data.status === 'paid' ? (
            <Notice variant="success" role="status" title="Взнос оплачен" testId="lk-billing-paid">
              Оплаченный период действует до {dateOnly(data.next_due_at)} (осталось дней: {data.days_remaining}).
            </Notice>
          ) : null}

          <section className="av-card lk-card-list" aria-labelledby="lk-billing-submit-title">
            <h2 className="av-card__title" id="lk-billing-submit-title">Подтверждение оплаты</h2>
            {pendingPayment ? (
              <Notice variant="info" role="status" title="Заявка уже на проверке">
                {formatKopecks(pendingPayment.amount_kopecks, pendingPayment.currency)} от {dateTime(pendingPayment.created_at)} · заявка #{pendingPayment.id}. Дождитесь решения администратора; при отклонении можно отправить новую заявку.
              </Notice>
            ) : (
              <form ref={formRef} className="av-stack" onSubmit={(event) => { void submitPayment(event); }}>
                <div className="av-field">
                  <label htmlFor="lk-billing-amount">Сумма перевода, {data.currency === 'RUB' ? '₽' : data.currency}</label>
                  <input
                    id="lk-billing-amount"
                    name="amount"
                    className="av-input"
                    type="text"
                    inputMode="decimal"
                    autoComplete="off"
                    required
                    key={`amount-${data.recommended_amount_kopecks}`}
                    defaultValue={plainRubles(data.recommended_amount_kopecks)}
                    aria-describedby="lk-billing-amount-hint"
                  />
                  <p id="lk-billing-amount-hint" className="av-help">Целая сумма или до двух знаков после запятой.</p>
                </div>
                <div className="av-field">
                  <label htmlFor="lk-billing-note">Комментарий к переводу</label>
                  <textarea
                    id="lk-billing-note"
                    name="note"
                    className="av-input"
                    rows={3}
                    maxLength={1000}
                    placeholder="Например: перевод по СБП в 12:30"
                  />
                </div>
                {!canPay ? <Notice variant="warning" title="Отправка недоступна">Недостаточно прав для отправки подтверждения оплаты в текущей роли.</Notice> : null}
                <div className="av-row">
                  <button type="submit" className="av-btn av-btn--primary av-btn--sm" disabled={!canPay || busy} data-testid="lk-billing-submit">
                    {busy ? 'Отправляем…' : 'Отправить подтверждение оплаты'}
                  </button>
                </div>
              </form>
            )}
          </section>

          <details className="lk-details" data-testid="lk-billing-details">
            <summary>Подробнее / История платежей</summary>
            <div className="lk-details__body av-stack">
              <section className="av-card lk-card-list" aria-labelledby="lk-billing-terms-title">
                <h2 className="av-card__title" id="lk-billing-terms-title">Условия взноса</h2>
                <div className="av-detail-grid">
                  <div><span>Рекомендуемая сумма</span><strong>{formatKopecks(data.recommended_amount_kopecks, data.currency)}</strong></div>
                  <div><span>Период</span><strong>{data.period_days} дней</strong></div>
                  <div><span>Следующий срок</span><strong>{dateOnly(data.next_due_at)}</strong></div>
                  <div><span>Осталось дней</span><strong>{data.days_remaining}</strong></div>
                  <div><span>Последняя оплата</span><strong>{dateTime(data.last_paid_at)}</strong></div>
                  <div><span>Отложено до</span><strong>{dateTime(data.snoozed_until)}</strong></div>
                </div>
              </section>

              <section className="av-card lk-card-list" aria-labelledby="lk-billing-requisites-title">
                <h2 className="av-card__title" id="lk-billing-requisites-title">Реквизиты для оплаты</h2>
                {data.requisites.sbp_phone || data.requisites.sbp_bank || data.requisites.payment_note ? (
                  <div className="av-detail-grid">
                    <div><span>СБП — телефон</span><strong>{data.requisites.sbp_phone || '—'}</strong></div>
                    <div><span>СБП — банк</span><strong>{data.requisites.sbp_bank || '—'}</strong></div>
                    {data.requisites.payment_note ? <div><span>Комментарий</span><strong>{data.requisites.payment_note}</strong></div> : null}
                  </div>
                ) : (
                  <Notice variant="warning" title="Реквизиты не настроены">Администратор ещё не указал реквизиты для перевода. Повторите позже.</Notice>
                )}
                <p className="av-help">Переведите сумму по реквизитам и отправьте подтверждение.</p>
              </section>

              <section className="av-card lk-card-list" aria-labelledby="lk-billing-history-title">
                <div className="av-card__head" style={{ marginBottom: 0 }}>
                  <div>
                    <h2 className="av-card__title" id="lk-billing-history-title">История платежей</h2>
                    <p className="av-card__sub">Ваши заявки и подтверждения</p>
                  </div>
                  <span className="av-badge av-badge--neutral">{data.history.length}</span>
                </div>
                {data.history.length === 0 ? (
                  <EmptyState icon="card" title="Платежей пока нет" text="После отправки подтверждения заявка появится здесь." />
                ) : (
                  <div className="av-stack av-stack--sm">
                    {data.history.map((payment) => <PaymentHistoryItem key={payment.id} payment={payment} />)}
                  </div>
                )}
              </section>
            </div>
          </details>
        </>
      ) : null}
    </div>
  );
}
