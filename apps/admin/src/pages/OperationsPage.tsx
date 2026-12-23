import { useState } from 'react';
import { OperationList } from '@avari/ui-react';
import { type OperationRecord } from '@avari/client-sdk';
import { formatDate } from '../hooks';
import { PageHead } from './shared';
import type { PageProps } from '../App';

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
