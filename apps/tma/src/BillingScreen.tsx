import { useState } from 'react';
import {
  ErrorState,
  Notice,
  Sheet,
  Skeleton,
  StatusBadge,
  errorMessage,
  useAsyncData,
  type LoadedClient,
} from '@avari/ui-react';
import {
  isAvariError,
  type BillingPayment,
  type BillingStatus,
  type OperationRecord,
} from '@avari/client-sdk';
import {
  formatDate,
  formatDateTime,
  formatRubles,
  parseRublesToKopecks,
  paymentStatusLabel,
  plainRubles,
} from './format';

interface BillingScreenProps {
  client: LoadedClient['client'];
}

function balanceHeadline(data: BillingStatus): string {
  switch (data.status) {
    case 'due':
      return `К оплате ${formatRubles(data.recommended_amount_kopecks, data.currency)}`;
    case 'paid':
      return `Оплачено до ${formatDate(data.next_due_at)}`;
    case 'pending':
      return 'Платёж на проверке';
    case 'snoozed':
      return `Напоминание отложено до ${formatDate(data.snoozed_until)}`;
    default:
      return 'Баланс';
  }
}

function operationFailure(operation: OperationRecord): string | null {
  if (operation.status === 'AcceptedLocally' || operation.status === 'Applying' || operation.status === 'Applied') {
    return null;
  }
  if (operation.error) return operation.error;
  switch (operation.status) {
    case 'Forbidden':
      return 'Недостаточно прав для отправки подтверждения оплаты.';
    case 'AuthRequired':
      return 'Сессия истекла. Переоткройте Mini App из Telegram.';
    case 'Conflict':
      return 'Заявка на оплату уже на проверке или операция конфликтует. Обновите статус.';
    case 'Rejected':
      return 'Сервер отклонил заявку. Проверьте сумму и комментарий.';
    case 'StaleTrust':
      return 'Требуется актуальное доверие узла. Повторите позже.';
    default:
      return 'Ответ API Node не получен. Повторите попытку позже.';
  }
}

function paymentFailureMessage(error: unknown): string {
  if (isAvariError(error)) {
    switch (error.kind) {
      case 'forbidden':
        return 'Недостаточно прав для оплаты или подтверждения (self:billing:pay).';
      case 'unauthorized':
        return 'Сессия истекла. Переоткройте Mini App из Telegram.';
      case 'conflict':
        return 'Заявка на оплату уже на проверке или операция конфликтует. Обновите статус.';
      case 'rate-limited':
        return 'Слишком много попыток. Повторите позже.';
      case 'stale-trust':
        return 'Требуется актуальное доверие узла. Повторите позже.';
      case 'network':
      case 'unavailable':
        return 'Нет связи с API Node. Проверьте соединение и повторите.';
      default:
        return error.message || errorMessage(error);
    }
  }
  return errorMessage(error);
}

function PaymentHistoryItem({ payment }: { payment: BillingPayment }) {
  return (
    <article className="tma-payment-item" data-testid={`tma-payment-${payment.id}`}>
      <div className="av-row av-between">
        <div>
          <strong>{formatRubles(payment.amount_kopecks, payment.currency)}</strong>
          <div className="av-muted av-small">
            {formatDateTime(payment.created_at)} · #{payment.id}
            {payment.source === 'admin' ? ' · запись администратора' : ''}
          </div>
        </div>
        <StatusBadge status={payment.status} label={paymentStatusLabel(payment.status)} />
      </div>
      {payment.note ? <p className="av-small tma-payment-note">Комментарий: {payment.note}</p> : null}
      {payment.status === 'rejected' && payment.rejection_reason ? (
        <Notice variant="danger" title="Причина отклонения" testId={`tma-payment-reason-${payment.id}`}>
          {payment.rejection_reason}
        </Notice>
      ) : null}
      {payment.status === 'confirmed' ? (
        <p className="av-muted av-small tma-payment-note">
          Подтверждён {formatDateTime(payment.reviewed_at)} · период {formatDate(payment.period_start)} — {formatDate(payment.period_end)}
        </p>
      ) : null}
    </article>
  );
}

export function BillingScreen({ client }: BillingScreenProps) {
  const canRead = client.hasPermission('self:balance:read');
  const canPay = client.hasPermission('self:billing:pay');
  const canSnooze = client.hasPermission('self:billing:snooze');
  const billing = useAsyncData<BillingStatus | null>(
    () => (canRead ? client.api.getOwnBilling() : Promise.resolve(null)),
    [client, canRead],
  );
  const data = billing.data ?? null;

  const [payOpen, setPayOpen] = useState(false);
  const [payAmount, setPayAmount] = useState('');
  const [payNote, setPayNote] = useState('');
  const [payError, setPayError] = useState<string | null>(null);
  const [payBusy, setPayBusy] = useState(false);
  const [snoozeBusy, setSnoozeBusy] = useState(false);
  const [notice, setNotice] = useState<{ variant: 'success' | 'danger' | 'warning' | 'info'; title: string; text: string } | null>(null);

  const openPay = () => {
    if (!data || !canPay) return;
    setPayAmount(plainRubles(data.recommended_amount_kopecks));
    setPayNote('');
    setPayError(null);
    setPayOpen(true);
  };

  const submitPayment = async (event: React.FormEvent) => {
    event.preventDefault();
    if (payBusy || !data) return;
    if (!canPay) {
      setPayError('Недостаточно прав для отправки подтверждения оплаты (self:billing:pay).');
      return;
    }
    const kopecks = parseRublesToKopecks(payAmount);
    if (kopecks === null) {
      setPayError('Укажите положительную сумму в рублях максимум с двумя знаками после запятой.');
      return;
    }
    const note = payNote.trim();
    if (note.length > 1000) {
      setPayError('Комментарий должен быть не длиннее 1000 символов.');
      return;
    }
    setPayBusy(true);
    setPayError(null);
    setNotice(null);
    try {
      const operation = await client.api.submitOwnPayment({ amountKopecks: kopecks, note });
      const failure = operationFailure(operation);
      if (failure) {
        setPayError(failure);
        return;
      }
      setPayOpen(false);
      setNotice({
        variant: 'success',
        title: 'Заявка отправлена',
        text: 'Платёж находится на проверке администратора. Статус обновится автоматически.',
      });
      billing.reload();
    } catch (error) {
      setPayError(paymentFailureMessage(error));
    } finally {
      setPayBusy(false);
    }
  };

  const snooze = async () => {
    if (snoozeBusy || !canSnooze) return;
    setSnoozeBusy(true);
    setNotice(null);
    try {
      const operation = await client.api.snoozeOwnReminder({ days: 3 });
      const failure = operationFailure(operation);
      if (failure) {
        setNotice({ variant: 'danger', title: 'Не удалось отложить напоминание', text: failure });
        return;
      }
      setNotice({ variant: 'info', title: 'Напоминание отложено', text: 'Напоминание о взносе отложено на 3 дня.' });
      billing.reload();
    } catch (error) {
      setNotice({ variant: 'danger', title: 'Не удалось отложить напоминание', text: paymentFailureMessage(error) });
    } finally {
      setSnoozeBusy(false);
    }
  };

  const error = billing.error;
  const forbidden = !canRead || (isAvariError(error) && (error.kind === 'forbidden' || error.kind === 'unauthorized'));

  return (
    <section className="tma-view" aria-labelledby="tma-billing-title" data-testid="tma-billing">
      <div className="tma-view-head">
        <div>
          <p className="av-eyebrow">Оплата</p>
          <h1 id="tma-billing-title">Взнос и оплата</h1>
          <p>Статус взноса, реквизиты и история подтверждений только вашей учётной записи.</p>
        </div>
        {canRead ? (
          <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={billing.reload} disabled={billing.loading}>
            {billing.loading ? 'Обновляем…' : 'Обновить'}
          </button>
        ) : null}
      </div>

      {!canRead ? (
        <Notice variant="warning" role="status" title="Оплата недоступна" testId="tma-billing-forbidden">
          Недостаточно прав self:balance:read для просмотра статуса взноса. Раздел скрыт для текущей роли.
        </Notice>
      ) : null}
      {canRead && error && forbidden ? (
        <Notice
          variant="warning"
          role="alert"
          title="Доступ к оплате ограничен"
          testId="tma-billing-forbidden"
          actions={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={billing.reload}>Повторить</button>}
        >
          Недостаточно прав self:balance:read или сессия не подтверждена. Если доступ не вернулся, откройте Mini App из Telegram заново.
        </Notice>
      ) : null}
      {canRead && error && !forbidden ? (
        <ErrorState title="Не удалось загрузить оплату" error={errorMessage(error)} retry={billing.reload} />
      ) : null}
      {canRead && billing.loading && !billing.data ? <Skeleton label="Загрузка данных оплаты" /> : null}

      {notice ? (
        <Notice
          variant={notice.variant}
          role={notice.variant === 'danger' ? 'alert' : 'status'}
          title={notice.title}
          testId="tma-billing-notice"
        >
          {notice.text}
        </Notice>
      ) : null}

      {canRead && data ? (
        <>
          <section className="av-card tma-billing-card" aria-labelledby="tma-billing-balance-title">
            <div className="av-row av-between">
              <h2 className="av-card__title" id="tma-billing-balance-title">Баланс</h2>
              <StatusBadge status={data.status} />
            </div>
            <p className="tma-balance-headline" data-testid="tma-billing-headline">{balanceHeadline(data)}</p>
            <p className="tma-balance-meta" data-testid="tma-billing-meta">
              Осталось дней: {data.days_remaining} · следующий срок {formatDate(data.next_due_at)} · период {data.period_days} дн.
            </p>

            {data.status !== 'pending' ? (
              <div className="tma-billing-actions">
                <button
                  type="button"
                  className="av-btn av-btn--primary"
                  onClick={openPay}
                  disabled={!canPay}
                  data-testid="tma-billing-pay-open"
                >
                  {data.status === 'due' ? 'Оплатить' : 'Подтвердить оплату'}
                </button>
                {data.status === 'due' && canSnooze ? (
                  <button
                    type="button"
                    className="av-btn av-btn--secondary"
                    onClick={() => { void snooze(); }}
                    disabled={snoozeBusy}
                    data-testid="tma-billing-snooze"
                  >
                    {snoozeBusy ? 'Откладываем…' : 'Отложить на 3 дня'}
                  </button>
                ) : null}
              </div>
            ) : (
              <p className="av-help">Заявка уже отправлена администратору. Новая оплата станет доступна после решения по текущей.</p>
            )}
            {!canPay ? (
              <Notice variant="warning" role="status" title="Отправка оплаты недоступна">
                Недостаточно прав self:billing:pay для отправки подтверждения в текущей роли.
              </Notice>
            ) : null}
          </section>

          <details className="av-card tma-details" data-testid="tma-billing-requisites">
            <summary>Реквизиты для оплаты</summary>
            <div className="tma-details__body">
              {data.requisites.sbp_phone || data.requisites.sbp_bank || data.requisites.payment_note ? (
                <div className="av-detail-grid">
                  <div><span>СБП — телефон</span><strong>{data.requisites.sbp_phone || '—'}</strong></div>
                  <div><span>СБП — банк</span><strong>{data.requisites.sbp_bank || '—'}</strong></div>
                  {data.requisites.payment_note ? <div><span>Комментарий</span><strong>{data.requisites.payment_note}</strong></div> : null}
                </div>
              ) : (
                <Notice variant="warning" title="Реквизиты не настроены">Администратор ещё не указал реквизиты для перевода. Повторите позже.</Notice>
              )}
              <p className="av-help">Переведите сумму по реквизитам и отправьте подтверждение. Платёжные данные и номера карт здесь не хранятся.</p>
            </div>
          </details>

          <details className="av-card tma-details" data-testid="tma-billing-history">
            <summary>История платежей ({data.history.length})</summary>
            <div className="tma-details__body">
              {data.history.length === 0 ? (
                <p className="av-help">Платежей пока нет. После отправки подтверждения заявка появится здесь со статусом «На проверке».</p>
              ) : (
                <div className="av-stack av-stack--sm">
                  {data.history.map((payment) => <PaymentHistoryItem key={payment.id} payment={payment} />)}
                </div>
              )}
            </div>
          </details>

          <p className="av-help">
            Данные Node-локальные: история хранится на текущем API Node {data.owner_id}; после смены Node потребуется повторный вход.
          </p>
        </>
      ) : null}

      <Sheet
        open={payOpen && !!data}
        onClose={() => { if (!payBusy) setPayOpen(false); }}
        title="Оплата"
        subtitle={data ? `Рекомендуемая сумма: ${formatRubles(data.recommended_amount_kopecks, data.currency)} за ${data.period_days} дней` : undefined}
        testId="tma-pay-sheet"
      >
        {data ? (
          <form className="av-stack" onSubmit={(event) => { void submitPayment(event); }} noValidate>
            <div className="av-field">
              <label htmlFor="tma-pay-amount">Сумма, {data.currency === 'RUB' ? '₽' : data.currency}</label>
              <input
                id="tma-pay-amount"
                className="av-input"
                name="amount"
                type="text"
                inputMode="decimal"
                autoComplete="off"
                value={payAmount}
                onChange={(event) => { setPayAmount(event.target.value); setPayError(null); }}
                required
                aria-describedby="tma-pay-amount-help"
                data-testid="tma-pay-amount"
                data-autofocus
              />
              <p id="tma-pay-amount-help" className="av-help">Целая сумма или до двух знаков после запятой. Деньги передаются на сервер в копейках.</p>
            </div>
            <div className="av-field">
              <label htmlFor="tma-pay-note">Комментарий (необязательно)</label>
              <textarea
                id="tma-pay-note"
                className="av-input"
                name="note"
                rows={3}
                maxLength={1000}
                value={payNote}
                onChange={(event) => { setPayNote(event.target.value); setPayError(null); }}
                placeholder="Например: перевод по СБП в 12:30"
                data-testid="tma-pay-note"
              />
            </div>
            {payError ? (
              <Notice variant="danger" role="alert" title="Не удалось отправить оплату" testId="tma-pay-error">
                {payError}
              </Notice>
            ) : null}
            <div className="av-sheet__actions">
              <button
                type="submit"
                className="av-btn av-btn--primary"
                disabled={payBusy || !canPay}
                data-testid="tma-pay-submit"
              >
                {payBusy ? 'Отправляем…' : 'Отправить подтверждение'}
              </button>
              <button type="button" className="av-btn av-btn--ghost" onClick={() => setPayOpen(false)} disabled={payBusy}>
                Отмена
              </button>
            </div>
          </form>
        ) : null}
      </Sheet>
    </section>
  );
}
