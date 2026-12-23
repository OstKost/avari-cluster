import { useState } from 'react';
import { McpTokensCard, Notice, StatusBadge, ThemeSwitch, type ThemeName } from '@avari/ui-react';
import { type NodeSelectorSnapshot } from '@avari/client-sdk';
import { describeError, formatDate } from '../hooks';
import { BILLING_ACTIONS_V7, OUT_OF_RELEASE_MUTATIONS, OUT_OF_RELEASE_SECTIONS, OWNER_SCOPE_DECISION, READ_ONLY_SECTIONS } from '../backend-limits';
import { PageHead } from './shared';
import type { PageProps } from '../App';

export function SettingsPage({
  client,
  fixtureMode,
  passkeyEnabled,
  theme,
  setTheme,
  onLogout,
  snapshot,
  refresh,
}: PageProps & {
  theme: ThemeName;
  setTheme: (theme: ThemeName) => void;
  onLogout: () => Promise<void>;
  snapshot?: NodeSelectorSnapshot;
  refresh?: () => void;
}) {
  const state = snapshot ?? client.snapshot;
  const session = client.auth.session;
  const [message, setMessage] = useState<string | null>(null);
  const [passkeyBusy, setPasskeyBusy] = useState(false);
  const permissions = session?.permissions ?? [];
  return (
    <section className="ad-panel" aria-labelledby="settings-title">
      <PageHead id="settings-title"
        eyebrow="Админка / Настройки" title="Настройки Admin" description="Оформление, профиль администратора, права, API Node и доверенный реестр." />
      {message ? <Notice variant="info" role="status" title="Состояние">{message}</Notice> : null}
      <div className="ad-settings-grid">
        <section className="av-card av-stack">
          <h2 className="av-card__title">Профиль администратора</h2>
          <div className="av-detail-grid">
            <div><span>Учётная запись</span><strong>{session?.actorId ?? '—'}</strong></div>
            <div><span>Роль</span><strong>{session?.role ?? '—'}</strong></div>
            <div><span>API Node</span><strong>{state.selected?.id ?? '—'}</strong></div>
            <div><span>Cluster</span><strong>{session?.cluster ?? '—'}</strong></div>
            <div><span>Сессия принята Node</span><strong>{client.isSessionAccepted() ? 'да' : 'нет'}</strong></div>
            <div><span>Последняя синхронизация</span><strong>{formatDate(state.lastSyncAt)}</strong></div>
          </div>
          <div className="ad-inline-actions">
            <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => { void onLogout(); }}>Выйти</button>
            <button
              type="button"
              className="av-btn av-btn--secondary av-btn--sm"
              onClick={() => {
                void client.refreshRegistry().then((next) => { setMessage(`Реестр обновлён: версия ${client.registry.current?.version ?? '—'}, доверенных Node ${next.trustedNodes.length}.`); refresh?.(); }).catch((cause) => setMessage(describeError(cause).message));
              }}
            >
              Обновить доверенный реестр
            </button>
            {state.pinnedNodeId ? (
              <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => { client.unpinNode(); setMessage('Ручное закрепление снято. При следующем запуске выбор — по минимальному RTT.'); refresh?.(); }}>Снять закрепление {state.pinnedNodeId}</button>
            ) : null}
            <button
              type="button"
              className="av-btn av-btn--secondary av-btn--sm"
              onClick={() => { void client.retryConnection().then((result) => { setMessage(result.ok ? `Связь с ${result.nodeId} подтверждена.` : result.error ?? 'Проверка не удалась'); refresh?.(); }); }}
            >
              Проверить связь
            </button>
          </div>
        </section>
        <section className="av-card av-stack">
          <h2 className="av-card__title">Оформление</h2>
          <div className="av-field">
            <span className="av-field__label">Тема оформления</span>
            <ThemeSwitch theme={theme} onChange={setTheme} />
            <span className="av-help">Выбор сохраняется в браузере. Статусы остаются текстовыми и не зависят только от цвета.</span>
          </div>
        </section>
        <section className="av-card av-stack">
          <h2 className="av-card__title">Доверенные API Node</h2>
          <div className="ad-table-wrap">
            <table className="ad-table ad-table--stack">
              <thead><tr><th scope="col">Node</th><th scope="col">Origin</th><th scope="col">RTT</th><th scope="col">Статус</th></tr></thead>
              <tbody>
                {state.probes.map((probe) => (
                  <tr key={probe.id}>
                    <td data-label="Node"><strong>{probe.id}</strong></td>
                    <td data-label="Origin" className="av-mono">{probe.url}</td>
                    <td data-label="RTT">{probe.rttMs != null ? `${Math.round(probe.rttMs)} мс` : '—'}</td>
                    <td data-label="Статус"><StatusBadge status={probe.ok ? 'Active' : 'Unavailable'} label={probe.ok ? 'Доступен' : probe.error ?? 'Недоступен'} /></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p className="av-help">RTT измеряется только среди узлов из подписанного реестра после проверки identity. Ручной выбор закрепляет узел.</p>
        </section>
        <section className="av-card av-stack">
          <h2 className="av-card__title">Права роли</h2>
          {permissions.length === 0 ? <p className="ad-empty-inline">Сервер не вернул список прав.</p> : (
            <div className="ad-table-wrap">
              <table className="ad-table ad-table--stack">
                <thead><tr><th scope="col">Действие</th></tr></thead>
                <tbody>
                  {permissions.slice(0, 120).map((action) => (
                    <tr key={action}>
                      <td data-label="Действие" className="av-mono">{action}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <p className="av-help">Passkey — дополнительный способ входа и step-up подтверждения критических действий. Обязательный клиентский ключ в первом релизе не требуется.</p>
          <div className="av-row">
            <button
              type="button"
              className="av-btn av-btn--secondary av-btn--sm"
              disabled={!passkeyEnabled || passkeyBusy}
              title={!passkeyEnabled ? 'Passkey не настроен на сервере' : undefined}
              onClick={async () => {
                setPasskeyBusy(true);
                setMessage(null);
                try {
                  const result = await client.registerPasskey(session?.actorId);
                  setMessage(`Passkey зарегистрирован: ${result.credential_id.slice(0, 12)}…`);
                } catch (cause) {
                  setMessage(describeError(cause).message);
                } finally {
                  setPasskeyBusy(false);
                }
              }}
              data-testid="register-passkey"
            >
              {passkeyBusy ? 'Регистрируем passkey…' : client.auth.hasPasskeyCredential ? 'Добавить ещё passkey' : 'Зарегистрировать passkey'}
            </button>
            <span className="av-badge av-badge--info">{client.auth.hasPasskeyCredential ? 'Passkey зарегистрирован' : passkeyEnabled ? 'Passkey доступен' : 'Passkey недоступен'}</span>
          </div>
        </section>
        <McpTokensCard client={client} fixtureMode={fixtureMode} className="mcp-card--full" />
        <section className="av-card av-stack" data-testid="backend-limitations" style={{ gridColumn: '1 / -1' }}>
          <h2 className="av-card__title">Admin-мутации и состав релиза (contracts/e06-v8 поверх v7/v6)</h2>
          <p className="av-help">
            {OWNER_SCOPE_DECISION} В этом срезе реализованы membership, trust checkpoint (authority-signed handoff), grant issue/revoke, метаданные узлов, каскады с ApplyCascade/ObserveCascade и лимиты (с реальным применением при создании профиля); v6 и v7 backend/UI сохранены. Потоком B добавлены UI публичной регистрации Web ЛК и назначения ролей user ↔ admin.
            {fixtureMode ? ' В режиме fixtures разделы доступны только для демонстрации UI и не являются свидетельством готовности backend.' : ''}
          </p>
          <ul className="av-stack av-stack--sm av-small">
            <li><strong>Реализовано в v6:</strong> регистрация/одобрение/reject заявок; роли user ↔ admin.</li>
            <li><strong>Биллинг v7 (доступно в первом релизе):</strong> <span className="av-mono">{BILLING_ACTIONS_V7.join(', ')}</span>; admin-действия критические (grant + свежий trust), self-действия только для роли user.</li>
            {READ_ONLY_SECTIONS.map((item) => (
              <li key={item.id}><strong>Только чтение · {item.title}:</strong> {item.detail}</li>
            ))}
            {OUT_OF_RELEASE_SECTIONS.map((item) => (
              <li key={item.id}><strong>Ожидает смежный контракт · {item.title}:</strong> {item.detail}</li>
            ))}
            {OUT_OF_RELEASE_MUTATIONS.length ? <li><strong>Смежные мутации (v6/v7):</strong> <span className="av-mono">{OUT_OF_RELEASE_MUTATIONS.join(', ')}</span></li> : null}
            <li><strong>Вне scope:</strong> <span className="av-mono">expires_at / длительная изоляция, Mobile Client, v0.8 M19–M23</span></li>
          </ul>
        </section>
      </div>
    </section>
  );
}
