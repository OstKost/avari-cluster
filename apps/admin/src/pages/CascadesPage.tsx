import { useState } from 'react';
import { EmptyState, Notice, Sheet, Skeleton, StatusBadge, useAsyncData } from '@avari/ui-react';
import { type CascadeInfo, type CascadePolicy, type CascadePolicyRule, type RoutingProposal } from '@avari/client-sdk';
import { describeError, formatDate } from '../hooks';
import { AsyncContent, PageHead } from './shared';
import { noGrant } from './helpers';
import type { PageProps } from '../App';

const RULE_KINDS: CascadePolicyRule['kind'][] = ['domain-suffix', 'domain', 'ip-cidr', 'port', 'transport'];

function PolicyRulesEditor({ rules, onChange, disabled }: { rules: CascadePolicyRule[]; onChange: (rules: CascadePolicyRule[]) => void; disabled?: boolean }) {
  const update = (index: number, patch: Partial<CascadePolicyRule>) => {
    onChange(rules.map((rule, i) => (i === index ? { ...rule, ...patch } : rule)));
  };
  return (
    <div className="av-stack av-stack--sm">
      {rules.length === 0 ? <span className="av-muted av-small">Правил пока нет: действует default Cascade и автоматический RU Direct-список.</span> : null}
      {rules.map((rule, index) => (
        <div key={`${index}-${rule.kind}`} className="av-row" style={{ alignItems: 'flex-end', gap: '8px', flexWrap: 'wrap' }}>
          <div className="av-field" style={{ minWidth: 150 }}>
            <label htmlFor={`rule-kind-${index}`}>Тип</label>
            <select id={`rule-kind-${index}`} className="av-select" value={rule.kind} disabled={disabled} onChange={(event) => update(index, { kind: event.target.value as CascadePolicyRule['kind'] })}>
              {RULE_KINDS.map((kind) => <option key={kind} value={kind}>{kind}</option>)}
            </select>
          </div>
          <div className="av-field" style={{ flex: '1 1 220px' }}>
            <label htmlFor={`rule-value-${index}`}>Значение</label>
            <input id={`rule-value-${index}`} className="av-input" value={rule.value} disabled={disabled} placeholder="example.com, 203.0.113.0/24, 443, udp" onChange={(event) => update(index, { value: event.target.value })} />
          </div>
          <div className="av-field" style={{ minWidth: 130 }}>
            <label htmlFor={`rule-action-${index}`}>Действие</label>
            <select id={`rule-action-${index}`} className="av-select" value={rule.action} disabled={disabled} onChange={(event) => update(index, { action: event.target.value as CascadePolicyRule['action'] })}>
              <option value="Direct">Direct</option>
              <option value="Cascade">Cascade</option>
            </select>
          </div>
          <button type="button" className="av-btn av-btn--ghost av-btn--sm" disabled={disabled} onClick={() => onChange(rules.filter((_, i) => i !== index))}>Удалить</button>
        </div>
      ))}
      <div>
        <button type="button" className="av-btn av-btn--secondary av-btn--sm" disabled={disabled} onClick={() => onChange([...rules, { kind: 'domain-suffix', value: '', action: 'Direct' }])}>Добавить правило</button>
      </div>
    </div>
  );
}

export function CascadesPage({ client, fixtureMode, opsTick, askConfirm, reportOperation }: PageProps) {
  const { loading, data, error, reload } = useAsyncData(() => client.api.listCascadesWithStatus(), [client, opsTick]);
  const proposalsState = useAsyncData<RoutingProposal[]>(() => client.hasPermission('cascade:read') ? client.api.listRoutingProposals() : Promise.resolve([]), [client, opsTick]);
  const canWrite = client.hasPermission('cascade:write');
  const [formOpen, setFormOpen] = useState(false);
  const [editCascade, setEditCascade] = useState<CascadeInfo | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const [policyRules, setPolicyRules] = useState<CascadePolicyRule[]>([]);
  const [policyVersion, setPolicyVersion] = useState(1);
  const [policyBaseline, setPolicyBaseline] = useState('[]');
  const [proposalError, setProposalError] = useState<string | null>(null);

  const openCreate = () => { setEditCascade(null); setPolicyRules([]); setPolicyVersion(1); setPolicyBaseline('[]'); setFormError(null); setFormOpen(true); };
  const openEdit = (cascade: CascadeInfo) => {
    const rules = cascade.policy?.rules ?? [];
    setEditCascade(cascade);
    setPolicyRules(rules);
    setPolicyVersion(cascade.policy?.version ?? cascade.policy_version ?? 1);
    setPolicyBaseline(JSON.stringify(rules));
    setFormError(null);
    setFormOpen(true);
  };

  const approveProposal = (proposal: RoutingProposal) => {
    const cascade = data?.cascades.find((item) => item.id === proposal.cascade_id);
    if (!cascade) { setProposalError(`Каскад ${proposal.cascade_id} не найден`); return; }
    const existing = cascade.policy?.rules ?? [];
    const rule: CascadePolicyRule = { kind: proposal.kind, value: proposal.value, action: proposal.action };
    if (existing.some((item) => item.kind === rule.kind && item.value === rule.value && item.action === rule.action)) {
      setProposalError('Это правило уже есть в политике каскада');
      return;
    }
    const nextPolicy: CascadePolicy = { version: Math.max(cascade.policy?.version ?? 1, cascade.policy_version ?? 0) + 1, rules: [...existing, rule] };
    setProposalError(null);
    askConfirm({
      title: 'Одобрить предложение?',
      targetLabel: 'Каскад',
      target: `${cascade.name} · ${rule.kind} ${rule.value} → ${rule.action}`,
      consequence: 'Правило будет добавлено в новую версию политики каскада и применено через ApplyCascade. После принятия команды предложение будет отмечено как одобренное.',
      confirmLabel: 'Одобрить и применить',
      danger: true,
      requirePasskey: true,
      action: async () => {
        const operation = await client.api.saveCascade({
          id: cascade.id, name: cascade.name, entry_id: cascade.entry_id, exit_id: cascade.exit_id, protocol: cascade.protocol, mode: cascade.mode,
          policy: nextPolicy,
          exits: (cascade.exits ?? []).map((exit, index) => ({ id: exit.id, priority: exit.priority ?? index + 1, enabled: exit.enabled ?? true })),
          expectedVersion: cascade.version ?? 0,
        });
        reportOperation(operation);
        await client.api.decideRoutingProposal(proposal.id, 'approved', 'Добавлено в политику каскада');
        reload();
        proposalsState.reload();
        return operation;
      },
    });
  };

  const decideProposal = async (proposal: RoutingProposal, decision: 'rejected') => {
    setProposalError(null);
    try {
      await client.api.decideRoutingProposal(proposal.id, decision, '');
      proposalsState.reload();
    } catch (err) {
      setProposalError(describeError(err).message);
    }
  };

  const deleteProposal = async (proposal: RoutingProposal) => {
    setProposalError(null);
    try {
      await client.api.deleteRoutingProposal(proposal.id);
      proposalsState.reload();
    } catch (err) {
      setProposalError(describeError(err).message);
    }
  };

  const submitForm = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const id = String(form.get('id') ?? '').trim();
    const name = String(form.get('name') ?? '').trim();
    const entry_id = String(form.get('entry_id') ?? '').trim();
    const exit_id = String(form.get('exit_id') ?? '').trim();
    const protocol = String(form.get('protocol') ?? 'AmneziaWG');
    const mode = 'Double Hop';
    if (!id || !name || !entry_id || !exit_id) { setFormError('Заполните ID, имя, Entry и Exit'); return; }
    let policy: CascadePolicy | undefined;
    if (editCascade || policyRules.length > 0) {
      const changed = JSON.stringify(policyRules) !== policyBaseline;
      const version = editCascade ? (changed ? Math.max(policyVersion, editCascade.policy_version ?? 0, editCascade.policy?.version ?? 0) + 1 : policyVersion) : 1;
      policy = { version, rules: policyRules.map((rule) => ({ ...rule, value: rule.value.trim() })) };
      if (policy.rules.some((rule) => !rule.value)) { setFormError('Заполните значение у всех правил политики'); return; }
    }
    let exits: { id: string; priority: number; enabled?: boolean }[] | undefined;
    const exitsText = String(form.get('exits') ?? '').trim();
    if (exitsText) {
      exits = [];
      let index = 1;
      for (const part of exitsText.split(',')) {
        const [exitIdRaw, priorityRaw] = part.split(':').map((item) => item.trim());
        if (!exitIdRaw) { setFormError('Некорректный список Exit'); return; }
        const priority = priorityRaw ? Number(priorityRaw) : index;
        if (!Number.isInteger(priority) || priority < 1) { setFormError('Приоритет Exit должен быть положительным целым'); return; }
        exits.push({ id: exitIdRaw, priority, enabled: true });
        index += 1;
      }
    }
    setFormError(null);
    setFormOpen(false);
    askConfirm({
      title: editCascade ? 'Сохранить каскад?' : 'Создать каскад?',
      targetLabel: 'Каскад',
      target: `${name} · ${entry_id} → ${exit_id} · ${protocol}`,
      consequence: 'Политика и пул Exit валидируются fail-closed (default Cascade; неизвестные правила/профили отклоняются). Изменение версионируется, runtime применяет через ApplyCascade и подтверждает только по ObserveCascade; при недоступности runtime операция остаётся Applying и сверяется reconciliation.',
      confirmLabel: editCascade ? 'Сохранить каскад' : 'Создать каскад',
      danger: true,
      requirePasskey: true,
      action: async () => {
        const operation = await client.api.saveCascade({ id, name, entry_id, exit_id, protocol, mode, policy, exits, expectedVersion: editCascade?.version ?? 0 });
        reportOperation(operation);
        setEditCascade(null);
        return operation;
      },
    });
  };

  const switchExit = (cascade: CascadeInfo) => {
    if (!canWrite) return;
    const alternatives = (cascade.exits ?? []).filter((exit) => exit.id !== cascade.exit_id);
    askConfirm({
      title: 'Переключить Exit каскада?',
      subtitle: 'Действие влияет на доступ пользователей',
      targetLabel: 'Каскад',
      target: `${cascade.name} · ${cascade.protocol}`,
      consequence: 'Каскад будет переведён на новый Exit после подтверждения Owner и runtime (только включённый и здоровый Exit; force — break-glass с подтверждением). Текущие подключения могут прерваться; автоматического возврата на прежний Exit нет.',
      confirmLabel: 'Переключить Exit',
      danger: true,
      requirePasskey: true,
      extra: (
        <div className="av-field">
          <label htmlFor={`switch-exit-${cascade.id}`}>Новый Exit</label>
          <select id={`switch-exit-${cascade.id}`} className="av-select" defaultValue={alternatives.find((exit) => exit.status !== 'Unavailable')?.id ?? alternatives[0]?.id ?? ''} disabled={alternatives.length === 0}>
            {alternatives.length === 0 ? <option value="">Нет доступного резервного Exit</option> : alternatives.map((exit) => <option key={exit.id} value={exit.id}>{exit.name} · {exit.status}</option>)}
          </select>
        </div>
      ),
      action: async () => {
        const exitId = (document.getElementById(`switch-exit-${cascade.id}`) as HTMLSelectElement | null)?.value;
        if (!exitId) throw new Error('Нет доступного Exit для переключения');
        const operation = await client.api.switchCascadeExit(cascade, exitId);
        reportOperation(operation);
        return operation;
      },
    });
  };

  return (
    <section className="ad-panel" aria-labelledby="cascades-title">
      <PageHead
        id="cascades-title"
        eyebrow="Админка / Каскады"
        title="Каскады"
        description="Маршруты Entry → Exit, пул Exit, политика split routing и переключение Exit. Применение подтверждается только наблюдением runtime."
        actions={
          <>
            <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload} disabled={loading}>{loading ? 'Обновляем…' : 'Обновить'}</button>
            <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={!canWrite} title={!canWrite ? noGrant('cascade:write') : undefined} onClick={openCreate}>Создать каскад</button>
          </>
        }
      />
      {!canWrite ? <Notice variant="warning" title="Только просмотр">{noGrant('cascade:write')}</Notice> : null}
      {!fixtureMode ? (
        <Notice variant="info" role="status" title="Fail-closed и подтверждение runtime" testId="cascade-runtime-notice">
          Default-политика — Cascade; неизвестный профиль или невалидная политика отклоняются. Изменение фиксирует durable intent, применяется через RuntimePort.ApplyCascade и становится Applied только после подтверждения ObserveCascade; при недоступности runtime статус остаётся Applying и сверяется восстановлением.
        </Notice>
      ) : null}
      <AsyncContent loading={loading} error={error} data={data} reload={reload} empty={<EmptyState icon="route" title="Каскадов пока нет" />}>
        {({ cascades, stale, runtime_error }) => (
          <>
            {stale ? <Notice variant="warning" role="status" title="Данные runtime устарели">Runtime недоступен для живого наблюдения; показано последнее известное состояние. {runtime_error ?? ''}</Notice> : null}
            {cascades.length === 0 ? <EmptyState icon="route" title="Каскадов пока нет" /> : (
          <div className="ad-card-grid">
            {cascades.map((cascade) => {
              const alternatives = (cascade.exits ?? []).filter((exit) => exit.id !== cascade.exit_id);
              return (
                <article key={cascade.id} className="av-card av-stack">
                  <div className="av-card__head" style={{ marginBottom: 0 }}>
                    <div>
                      <h2 className="av-card__title">{cascade.name}</h2>
                      <p className="av-card__sub">{cascade.protocol} · {cascade.mode} · v{cascade.version ?? 1} · {cascade.profiles_count} профилей</p>
                    </div>
                    <StatusBadge status={cascade.status} />
                  </div>
                  <div className="av-detail-grid" style={{ margin: 0 }}>
                    <div><span>Entry</span><strong>{cascade.entry_id}</strong></div>
                    <div><span>Exit</span><strong>{cascade.exit_id}</strong></div>
                    <div><span>Профили</span><strong>{cascade.profiles_count}</strong></div>
                    <div><span>Последнее переключение</span><strong>{formatDate(cascade.last_switch_at)}</strong></div>
                  </div>
                  {cascade.exits?.length ? (
                    <div className="ad-inline-actions">
                      {cascade.exits.map((exit) => <span key={exit.id} className="av-badge av-badge--info">{exit.id} · {exit.status}</span>)}
                    </div>
                  ) : null}
                  <div className="ad-inline-actions">
                    <button
                      type="button"
                      className="av-btn av-btn--primary av-btn--sm"
                      disabled={!canWrite || alternatives.length === 0}
                      title={!canWrite ? noGrant('cascade:write') : alternatives.length === 0 ? 'Нет резервного Exit в пределах каскада' : undefined}
                      onClick={() => switchExit(cascade)}
                    >
                      Переключить Exit
                    </button>
                    <button type="button" className="av-btn av-btn--secondary av-btn--sm" disabled={!canWrite} title={!canWrite ? noGrant('cascade:write') : undefined} onClick={() => openEdit(cascade)}>Изменить</button>
                    {alternatives.length === 0 ? <span className="ad-muted av-small">Резервный Exit не назначен — переключение недоступно.</span> : null}
                  </div>
                </article>
              );
            })}
          </div>
            )}
          </>
        )}
      </AsyncContent>
      <Sheet open={formOpen} onClose={() => setFormOpen(false)} title={editCascade ? 'Изменить каскад' : 'Создать каскад'} subtitle="Версия каскада и policy версионируются; политика валидируется fail-closed">
        <form className="av-stack" key={editCascade?.id ?? 'new-cascade'} onSubmit={submitForm}>
          <div className="av-form-grid">
            <div className="av-field"><label htmlFor="cascade-id">ID</label><input id="cascade-id" name="id" className="av-input" required defaultValue={editCascade?.id ?? 'cascade-1'} readOnly={!!editCascade} /></div>
            <div className="av-field"><label htmlFor="cascade-name">Название</label><input id="cascade-name" name="name" className="av-input" required defaultValue={editCascade?.name ?? ''} placeholder="Entry A → Exit B" /></div>
            <div className="av-field"><label htmlFor="cascade-entry">Entry</label><input id="cascade-entry" name="entry_id" className="av-input" required defaultValue={editCascade?.entry_id ?? 'node-a'} /></div>
            <div className="av-field"><label htmlFor="cascade-exit">Активный Exit</label><input id="cascade-exit" name="exit_id" className="av-input" required defaultValue={editCascade?.exit_id ?? 'node-b'} /></div>
            <div className="av-field"><label htmlFor="cascade-protocol">Протокол</label><select id="cascade-protocol" name="protocol" className="av-select" defaultValue={editCascade?.protocol ?? 'AmneziaWG'}><option>AmneziaWG</option><option>Hysteria 2</option><option>Mieru</option></select></div>
            <div className="av-field"><label htmlFor="cascade-exits">Exit-пул (id:priority через запятую)</label><input id="cascade-exits" name="exits" className="av-input" defaultValue={(editCascade?.exits ?? []).map((exit, index) => `${exit.id}:${exit.priority ?? index + 1}`).join(', ')} placeholder="node-b:1, node-d:2" /></div>
          </div>
          <div className="av-field">
            <label>Правила split routing</label>
            <PolicyRulesEditor rules={policyRules} onChange={setPolicyRules} />
            <span className="av-help">Правила проверяются по порядку; первое совпадение выигрывает. Автоматический RU Direct-список применяется после явных правил. Domain-правила работают для AWG через DNS-прокси Entry.</span>
          </div>
          {formError ? <Notice variant="danger" role="alert" title="Ошибка">{formError}</Notice> : null}
          <div className="av-sheet__actions">
            <button type="submit" className="av-btn av-btn--primary">Продолжить</button>
            <button type="button" className="av-btn av-btn--ghost" onClick={() => setFormOpen(false)}>Отмена</button>
          </div>
        </form>
      </Sheet>
      <section className="av-card av-stack" aria-labelledby="routing-proposals-title">
        <div className="av-card__head" style={{ marginBottom: 0 }}>
          <div>
            <h2 className="av-card__title" id="routing-proposals-title">Предложения правил от пользователей</h2>
            <p className="av-card__sub">Домены и IP-адреса для исключений Double Hop. Предложение не меняет маршрутизацию до одобрения администратором.</p>
          </div>
          <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={proposalsState.reload} disabled={proposalsState.loading}>Обновить</button>
        </div>
        {proposalError ? <Notice variant="danger" role="alert" title="Ошибка предложения">{proposalError}</Notice> : null}
        {proposalsState.error ? <Notice variant="warning" title="Предложения недоступны">{describeError(proposalsState.error).message}</Notice> : null}
        {proposalsState.data && proposalsState.data.length > 0 ? (
          <div className="av-stack av-stack--sm">
            {proposalsState.data.map((proposal) => (
              <article key={proposal.id} className="av-card av-stack av-stack--sm">
                <div className="av-row" style={{ justifyContent: 'space-between' }}>
                  <div>
                    <strong>{proposal.kind} · {proposal.value}</strong>
                    <div className="av-muted av-small">→ {proposal.action} · {proposal.actor_id} · {proposal.cascade_id} · {formatDate(proposal.created_at)}</div>
                    {proposal.note ? <div className="av-small">{proposal.note}</div> : null}
                  </div>
                  <StatusBadge status={proposal.status === 'pending' ? 'Pending' : proposal.status === 'approved' ? 'Applied' : 'Revoked'} />
                </div>
                {proposal.status === 'pending' ? (
                  <div className="ad-inline-actions">
                    <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled={!canWrite} onClick={() => approveProposal(proposal)}>Одобрить и добавить в политику</button>
                    <button type="button" className="av-btn av-btn--secondary av-btn--sm" disabled={!canWrite} onClick={() => { void decideProposal(proposal, 'rejected'); }}>Отклонить</button>
                    <button type="button" className="av-btn av-btn--ghost av-btn--sm" disabled={!canWrite} onClick={() => { void deleteProposal(proposal); }}>Удалить</button>
                  </div>
                ) : (
                  <div className="ad-inline-actions">
                    <span className="av-muted av-small">Рассмотрено: {proposal.decided_by ?? '—'} {proposal.reason ? `· ${proposal.reason}` : ''}</span>
                    <button type="button" className="av-btn av-btn--ghost av-btn--sm" disabled={!canWrite} onClick={() => { void deleteProposal(proposal); }}>Удалить</button>
                  </div>
                )}
              </article>
            ))}
          </div>
        ) : !proposalsState.loading ? <EmptyState icon="inbox" title="Предложений пока нет" /> : <Skeleton />}
      </section>
    </section>
  );
}

// ============================== Limits ==============================
