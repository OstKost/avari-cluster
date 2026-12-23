import { useState } from 'react';
import { ClusterArchitecture, Notice, Sheet, Skeleton, StatusBadge, type ArchitectureNode, useAsyncData } from '@avari/ui-react';
import { type MonitoringCheck, type NodeInfo } from '@avari/client-sdk';
import { describeError, formatDate, formatTime } from '../hooks';
import { AsyncContent, PageHead } from './shared';
import type { PageProps } from '../App';

function monitorArchitectureNodes(nodes: NodeInfo[]): ArchitectureNode[] {
  return nodes.map((node) => ({
    id: node.id,
    name: node.id,
    role: node.role,
    address: node.address,
    status: node.online ? 'available' : 'unavailable',
    statusLabel: node.online ? 'Доступен' : 'Недоступен',
    installed: node.protocols,
    profiles: node.profiles,
    rttMs: node.api_rtt_ms,
    error: node.error ?? (node.status && node.status !== 'Applied' ? node.status : undefined),
  }));
}

export function MonitoringPage({ client, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.getMonitoring(), [client, opsTick]);
  const nodesState = useAsyncData(() => client.api.listNodes(), [client, opsTick]);
  const [selected, setSelected] = useState<MonitoringCheck | null>(null);
  const canWriteTrust = client.hasPermission('trust:checkpoint');
  const refreshAll = () => {
    reload();
    nodesState.reload();
  };
  return (
    <section className="ad-panel" aria-labelledby="monitoring-title">
      <PageHead
        id="monitoring-title"
        eyebrow="Админка / Мониторинг"
        title="Мониторинг кластера"
        description="Источник, время, путь и свежесть каждой проверки. Недоступность Collector видна отдельно и не скрывает локальные данные."
        actions={
          <>
            {canWriteTrust ? (
              <button
                type="button"
                className="av-btn av-btn--secondary av-btn--sm"
                onClick={() => askConfirm({
                  title: 'Обновить trust checkpoint?',
                  targetLabel: 'Критическое действие',
                  target: 'Trust checkpoint кластера',
                  consequence: 'Будет запрошен свежий подписанный снимок истории доверия. Без свежего доверия критические действия отклоняются.',
                  confirmLabel: 'Обновить checkpoint',
                  action: async () => {
                    const operation = await client.api.refreshTrustCheckpoint();
                    reportOperation(operation);
                    return operation;
                  },
                })}
              >
                Обновить доверие
              </button>
            ) : null}
            <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={refreshAll} disabled={loading || nodesState.loading}>
              {loading || nodesState.loading ? 'Обновляем…' : 'Обновить'}
            </button>
          </>
        }
      />
      <AsyncContent loading={loading} error={error} data={data} reload={reload}>
        {(overview) => (
          <>
            {overview.stale ? (
              <Notice variant="warning" role="status" title="Данные могут быть устаревшими">
                Последнее обновление {formatDate(overview.collected_at)}. Сохранённые данные не выдаются за актуальные.
              </Notice>
            ) : null}
            {!overview.collector_available ? (
              <Notice variant="danger" role="alert" title="Collector недоступен" testId="collector-unavailable">
                {overview.collector_error ?? 'Часть данных недоступна. Локальные наблюдения продолжают работать.'}
              </Notice>
            ) : null}
            {overview.partial && overview.collector_available ? (
              <Notice variant="warning" title="Часть данных недоступна">Доступные источники показаны ниже; недоступные блоки явно отмечены.</Notice>
            ) : null}
            {nodesState.loading && nodesState.data === undefined ? <Skeleton label="Загрузка архитектуры кластера" /> : null}
            {nodesState.error && nodesState.data === undefined ? (
              <Notice variant="warning" role="status" title="Архитектура недоступна">
                {describeError(nodesState.error).message}
              </Notice>
            ) : null}
            {nodesState.data ? (
              <ClusterArchitecture
                title="Архитектура"
                subtitle="Текущий кластер с нодами: имя сервера, доступность и установленные на нём протоколы. Наведите на ноду, чтобы открыть подсказку."
                clusterName={client.auth.session?.cluster}
                nodes={monitorArchitectureNodes(nodesState.data)}
                testId="admin-architecture"
              />
            ) : null}
            <div className="av-card ad-card-list" aria-label="Источники наблюдений">
              <h2 className="av-card__title">Источники</h2>
              <div className="ad-table-wrap">
                <table className="ad-table ad-table--stack">
                  <thead>
                    <tr><th scope="col">Источник</th><th scope="col">Статус</th><th scope="col">Время</th><th scope="col">Ошибка</th></tr>
                  </thead>
                  <tbody>
                    {overview.sources.map((source) => (
                      <tr key={source.id}>
                        <td data-label="Источник"><strong>{source.name}</strong></td>
                        <td data-label="Статус"><StatusBadge status={source.status === 'ok' ? 'Active' : 'Unavailable'} label={source.status === 'ok' ? 'Доступен' : 'Недоступен'} /></td>
                        <td data-label="Время">{formatTime(source.at)}</td>
                        <td data-label="Ошибка">{source.error ?? '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
            {overview.zones.map((zone) => (
              <section key={zone.id} className="av-card ad-card-list" aria-labelledby={`zone-${zone.id}`}>
                <div className="av-row av-between">
                  <h2 className="av-card__title" id={`zone-${zone.id}`}>{zone.title}</h2>
                  <span className="av-badge av-badge--neutral">{zone.checks.length} проверок</span>
                </div>
                {zone.checks.length === 0 ? (
                  <p className="ad-empty-inline">Активных аварий нет.</p>
                ) : (
                  <div className="ad-table-wrap">
                    <table className="ad-table ad-table--stack">
                      <thead>
                        <tr><th scope="col">Проверка</th><th scope="col">Источник</th><th scope="col">Путь</th><th scope="col">Результат</th><th scope="col">Время и свежесть</th><th scope="col">Действие</th></tr>
                      </thead>
                      <tbody>
                        {zone.checks.map((check) => (
                          <tr key={check.id}>
                            <td data-label="Проверка"><strong>{check.kind}</strong><div className="ad-table__hint">{check.target}</div></td>
                            <td data-label="Источник">{check.source}</td>
                            <td data-label="Путь">{check.path ?? '—'} · {check.protocol ?? '—'}</td>
                            <td data-label="Результат"><StatusBadge status={check.result} /></td>
                            <td data-label="Время и свежесть">{formatTime(check.at)}<div className="ad-table__hint">{check.freshness_seconds != null ? `${check.freshness_seconds} с назад` : 'свежесть неизвестна'}</div></td>
                            <td data-label="Действие" className="ad-cell-actions">
                              <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => setSelected(check)}>Детальная проверка</button>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </section>
            ))}
            <Sheet open={!!selected} onClose={() => setSelected(null)} title="Детальная проверка" subtitle={selected ? `${selected.source} · ${formatTime(selected.at)}` : undefined} wide>
              {selected ? (
                <>
                  <div className="av-detail-grid">
                    <div><span>Источник</span><strong>{selected.source}</strong></div>
                    <div><span>Тип проверки</span><strong>{selected.kind}</strong></div>
                    <div><span>Объект</span><strong>{selected.target}</strong></div>
                    <div><span>Путь</span><strong>{selected.path ?? '—'}</strong></div>
                    <div><span>Протокол</span><strong>{selected.protocol ?? '—'}</strong></div>
                    <div><span>Свежесть</span><strong>{selected.freshness_seconds != null ? `${selected.freshness_seconds} с` : 'неизвестна'}</strong></div>
                    <div><span>Время</span><strong>{formatDate(selected.at)}</strong></div>
                    <div><span>Результат</span><strong><StatusBadge status={selected.result} /></strong></div>
                  </div>
                  <Notice variant={selected.result === 'ok' ? 'success' : 'warning'} title="Итог проверки">
                    {selected.detail ?? 'Дополнительных деталей нет.'}
                  </Notice>
                  <div className="av-sheet__actions">
                    <button type="button" className="av-btn av-btn--ghost" onClick={() => setSelected(null)} data-autofocus>Закрыть</button>
                  </div>
                </>
              ) : null}
            </Sheet>
          </>
        )}
      </AsyncContent>
    </section>
  );
}

// ============================== Requests ==============================
