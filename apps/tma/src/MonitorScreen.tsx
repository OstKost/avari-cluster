import {
  EmptyState,
  ErrorState,
  Notice,
  Skeleton,
  StatusBadge,
  errorMessage,
  useAsyncData,
  type LoadedClient,
} from '@avari/ui-react';
import type { OwnAvailabilityServer } from '@avari/client-sdk';
import {
  availabilityStatusLabel,
  formatDateTime,
  protocolDisplayList,
} from './format';

interface MonitorScreenProps {
  client: LoadedClient['client'];
  opsTick: number;
  offline: boolean;
}

function ServerRow({ server }: { server: OwnAvailabilityServer }) {
  const statusText = availabilityStatusLabel(server.status);
  return (
    <article className="tma-monitor-item" data-testid={`tma-monitor-server-${server.id}`}>
      <div className="tma-monitor-item__head">
        <div>
          <strong>
            {server.country?.trim() ? `${server.country.trim()} · ` : ''}
            {server.name}
          </strong>
          <div className="av-muted av-small">Роль: {server.role ?? '—'}</div>
        </div>
        <StatusBadge status={server.status} label={statusText} />
      </div>
      <dl className="tma-monitor-item__meta">
        <div>
          <dt>Протоколы</dt>
          <dd>{protocolDisplayList(server.protocols)}</dd>
        </div>
        <div>
          <dt>Источник</dt>
          <dd>{server.source ?? '—'}</dd>
        </div>
        <div>
          <dt>Проверено</dt>
          <dd>{formatDateTime(server.at)}</dd>
        </div>
      </dl>
      {server.reason ? <p className="tma-monitor-reason">Причина: {server.reason}</p> : null}
    </article>
  );
}

export function MonitorScreen({ client, opsTick, offline }: MonitorScreenProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.getOwnAvailability(), [client, opsTick]);
  const servers = data?.servers ?? [];
  const availableCount = servers.filter((server) => server.status === 'Available').length;

  return (
    <section className="tma-view" aria-labelledby="tma-monitor-title" data-testid="tma-monitor">
      <div className="tma-view-head">
        <div>
          <p className="av-eyebrow">Мониторинг</p>
          <h1 id="tma-monitor-title">Доступность серверов</h1>
          <p>Все серверы кластера: статус, страна и название, роль, протоколы и время проверки.</p>
        </div>
        <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>
          {loading ? 'Проверяю…' : 'Обновить'}
        </button>
      </div>

      {offline || data?.stale ? (
        <Notice variant="warning" role="status" title="Данные могут быть устаревшими" testId="tma-monitor-stale">
          Нет связи с API или часть источников недоступна. Показаны последние сохранённые данные
          {data?.checked_at ? ` · ${formatDateTime(data.checked_at)}` : ''}; обновление не выдаёт их за актуальные.
        </Notice>
      ) : null}

      {error ? <ErrorState title="Не удалось получить доступность" error={errorMessage(error)} retry={reload} /> : null}
      {loading && !data ? <Skeleton label="Загрузка доступности" /> : null}

      {data ? (
        <>
          <p className="av-help" data-testid="tma-monitor-summary">
            Доступно {availableCount} из {servers.length} · проверено {formatDateTime(data.checked_at)}
          </p>
          {servers.length === 0 ? (
            <EmptyState icon="server" title="Серверы не найдены" text="API Node не вернул серверы кластера. Обновите проверку позже." />
          ) : (
            <div className="tma-monitor-list">
              {servers.map((server) => <ServerRow key={server.id} server={server} />)}
            </div>
          )}
        </>
      ) : null}

      <p className="av-help">
        В TMA нет управления каскадами, ролями или чужими профилями. Адреса и внутренние детали серверов не показываются.
      </p>
    </section>
  );
}
