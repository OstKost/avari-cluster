import { useState } from 'react';
import { EmptyState, Notice, Sheet, StatusBadge, useAsyncData } from '@avari/ui-react';
import { type NodeInfo } from '@avari/client-sdk';
import { AsyncContent, PageHead } from './shared';
import { noGrant } from './helpers';
import type { PageProps } from '../App';

export function NodesPage({ client, fixtureMode, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.listNodes(), [client, opsTick]);
  const [addOpen, setAddOpen] = useState(false);
  const [editNode, setEditNode] = useState<NodeInfo | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const canWrite = client.hasPermission('node:write');

  const openCreate = () => { setEditNode(null); setFormError(null); setAddOpen(true); };
  const openEdit = (node: NodeInfo) => { setEditNode(node); setFormError(null); setAddOpen(true); };

  const submitAdd = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const input = {
      id: String(form.get('id') ?? '').trim(),
      name: String(form.get('name') ?? '').trim(),
      country: String(form.get('country') ?? '').trim(),
      role: String(form.get('role') ?? 'Exit'),
      address: String(form.get('address') ?? '').trim(),
      access: String(form.get('access') ?? 'public') as 'public' | 'exclusive' | 'admin',
      protocols: String(form.get('protocols') ?? '').split(',').map((item) => item.trim()).filter(Boolean),
      expectedVersion: editNode?.version ?? 0,
    };
    if (!input.id || !input.address) { setFormError('Укажите ID и адрес узла'); return; }
    if (input.protocols.length === 0) { setFormError('Укажите хотя бы один протокол'); return; }
    setFormError(null);
    setAddOpen(false);
    const nodeLabel = input.name ? `${input.id} (${input.name})` : input.id;
    askConfirm({
      title: editNode ? 'Изменить узел?' : 'Добавить узел?',
      targetLabel: 'Узел',
      target: `${nodeLabel}${input.country ? ` · ${input.country}` : ''} · ${input.role} · ${input.address} · ${input.access}`,
      consequence: 'Изменение реестра узлов требует authority-подписи: без подписанного avari-node-record-v1 событие останется AcceptedLocally с handoff, после подписи metadata применится к реестру. Критическое действие требует свежего доверия и аудита.',
      confirmLabel: editNode ? 'Сохранить узел' : 'Добавить узел',
      requirePasskey: true,
      action: async () => {
        const operation = await client.api.addNode({
          ...input,
          name: input.name || undefined,
          country: input.country || undefined,
        });
        reportOperation(operation);
        setEditNode(null);
        return operation;
      },
    });
  };

  return (
    <section className="ad-panel" aria-labelledby="nodes-title">
      <PageHead
        id="nodes-title"
        eyebrow="Админка / Узлы"
        title="Узлы и серверы"
        description="API-узлы, Entry, Exit и эксклюзивные серверы. RTT отображается только до API-узла и не является задержкой VPN-трафика."
        actions={
          <>
            <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>{loading ? 'Обновляем…' : 'Обновить'}</button>
            <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={!canWrite} title={!canWrite ? noGrant('node:write') : undefined} onClick={openCreate}>Добавить узел</button>
          </>
        }
      />
      {!fixtureMode ? (
        <Notice variant="info" role="status" title="Authority-подпись метаданных узла" testId="nodes-authority-notice">
          Добавление и изменение узла сохраняют authority-подписанные metadata (роль Entry/Exit/Owner, адрес без userinfo/zone/URI-мусора, протоколы). Без подписи операция остаётся AcceptedLocally с handoff; identity enrollment (TLS/result keys) и discovery-публикация остаются отдельным authority-контуром.
        </Notice>
      ) : null}
      {!canWrite ? <Notice variant="warning" title="Только просмотр">{noGrant('node:write')}</Notice> : null}
      <AsyncContent loading={loading} error={error} data={data} reload={reload} empty={<EmptyState icon="nodes" title="Узлов пока нет" />}>
        {(nodes) => nodes.length === 0 ? <EmptyState icon="nodes" title="Узлов пока нет" /> : (
          <div className="ad-table-wrap">
            <table className="ad-table ad-table--stack">
              <thead><tr><th scope="col">Узел</th><th scope="col">Роль</th><th scope="col">Доступ</th><th scope="col">Протоколы</th><th scope="col">Профили</th><th scope="col">Статус</th><th scope="col" className="ad-num">API RTT</th><th scope="col">Действие</th></tr></thead>
              <tbody>
                {nodes.map((node) => (
                  <tr key={node.id}>
                    <td data-label="Узел"><div className="ad-table__user"><strong>{node.id}</strong>{node.name || node.country ? <span>{[node.name, node.country].filter(Boolean).join(' · ')}</span> : null}<span className="ad-mono">{node.address}</span></div></td>
                    <td data-label="Роль">{node.role}</td>
                    <td data-label="Доступ">{node.access}</td>
                    <td data-label="Протоколы">{node.protocols.join(', ') || '—'}</td>
                    <td data-label="Профили">{node.profiles}</td>
                    <td data-label="Статус"><StatusBadge status={node.online ? 'Active' : 'Unavailable'} label={node.status ?? (node.online ? 'Доступен' : 'Недоступен')} />{node.version ? <div className="ad-table__hint">v{node.version}</div> : null}{node.error ? <div className="ad-table__hint">{node.error}</div> : null}</td>
                    <td data-label="API RTT" className="ad-num">{node.api_rtt_ms != null ? `${node.api_rtt_ms} мс` : '—'}</td>
                    <td data-label="Действие" className="ad-cell-actions">
                      <button type="button" className="av-btn av-btn--ghost av-btn--sm" disabled={!canWrite} title={!canWrite ? noGrant('node:write') : undefined} onClick={() => openEdit(node)}>Изменить</button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </AsyncContent>
      <Sheet open={addOpen} onClose={() => setAddOpen(false)} title={editNode ? 'Изменить узел' : 'Добавить узел'} subtitle={editNode ? `Версия ${editNode.version ?? 1}; изменение требует authority-подписи` : 'Metadata узла применяется после authority-подписи'}>
        <form className="av-stack" key={editNode?.id ?? 'new-node'} onSubmit={submitAdd}>
          <div className="av-form-grid">
            <div className="av-field"><label htmlFor="node-id">ID</label><input id="node-id" name="id" className="av-input" required placeholder="node-e" defaultValue={editNode?.id ?? ''} readOnly={!!editNode} /></div>
            <div className="av-field"><label htmlFor="node-name">Название сервера</label><input id="node-name" name="name" className="av-input" maxLength={128} placeholder="Entry A" defaultValue={editNode?.name ?? ''} /></div>
            <div className="av-field"><label htmlFor="node-country">Страна</label><input id="node-country" name="country" className="av-input" maxLength={64} placeholder="Финляндия" defaultValue={editNode?.country ?? ''} /></div>
            <div className="av-field"><label htmlFor="node-role">Роль</label><select id="node-role" name="role" className="av-select" defaultValue={editNode?.role ?? 'Exit'}><option>Entry</option><option>Exit</option><option>Owner</option></select></div>
            <div className="av-field"><label htmlFor="node-address">Адрес</label><input id="node-address" name="address" className="av-input" required placeholder="exit-e.synthetic.invalid" defaultValue={editNode?.address ?? ''} /></div>
            <div className="av-field"><label htmlFor="node-access">Класс доступа</label><select id="node-access" name="access" className="av-select" defaultValue={editNode?.access ?? 'public'}><option value="public">public</option><option value="exclusive">exclusive</option><option value="admin">admin</option></select></div>
            <div className="av-field"><label htmlFor="node-protocols">Протоколы (через запятую)</label><input id="node-protocols" name="protocols" className="av-input" required defaultValue={editNode?.protocols?.join(', ') ?? 'AmneziaWG'} placeholder="AmneziaWG, Hysteria 2" /></div>
          </div>
          {formError ? <Notice variant="danger" role="alert" title="Ошибка">{formError}</Notice> : null}
          <div className="av-sheet__actions">
            <button type="submit" className="av-btn av-btn--primary">Продолжить</button>
            <button type="button" className="av-btn av-btn--ghost" onClick={() => setAddOpen(false)}>Отмена</button>
          </div>
        </form>
      </Sheet>
    </section>
  );
}

// ============================== Cascades ==============================
