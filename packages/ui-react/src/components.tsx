import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { Icon, type IconName } from './icons';
import { isAvariError } from '@avari/client-sdk';
import type {
  AuditEntry,
  AvariClient,
  NodeSelectorSnapshot,
  OperationRecord,
  OperationStatus,
  Profile,
} from '@avari/client-sdk';

export type ThemeName = 'dark' | 'light' | 'fantasy';

export function useTheme(): [ThemeName, (theme: ThemeName) => void] {
  const [theme, setThemeState] = useState<ThemeName>(() => {
    try {
      const stored = localStorage.getItem('avari-theme');
      if (stored === 'dark' || stored === 'light' || stored === 'fantasy') return stored;
    } catch {
      // ignore
    }
    return 'dark';
  });
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try {
      localStorage.setItem('avari-theme', theme);
    } catch {
      // ignore
    }
  }, [theme]);
  return [theme, setThemeState];
}

export function ThemeSwitch({ theme, onChange }: { theme: ThemeName; onChange: (theme: ThemeName) => void }) {
  const names: { id: ThemeName; label: string }[] = [
    { id: 'dark', label: 'Dark' },
    { id: 'light', label: 'Light' },
    { id: 'fantasy', label: 'Fantasy' },
  ];
  return (
    <div className="av-theme-switch" role="group" aria-label="Тема оформления">
      {names.map((item) => (
        <button
          key={item.id}
          type="button"
          aria-pressed={theme === item.id}
          onClick={() => onChange(item.id)}
        >
          {item.label}
        </button>
      ))}
    </div>
  );
}

export function Brand({ caption }: { caption: string }) {
  return (
    <span className="av-brand">
      <span className="av-brand__mark" aria-hidden="true"><span className="av-brand__water" /></span>
      <span className="av-brand__text">
        <span className="av-brand__name">Avari<span className="av-brand__accent">.Keys</span></span>
        <small>{caption}</small>
      </span>
    </span>
  );
}

export function Notice({
  variant = 'info',
  title,
  children,
  role,
  actions,
  tabIndex,
  testId,
}: {
  variant?: 'info' | 'warning' | 'danger' | 'success';
  title: string;
  children?: ReactNode;
  role?: 'alert' | 'status';
  actions?: ReactNode;
  tabIndex?: number;
  testId?: string;
}) {
  const icon: IconName = variant === 'danger' ? 'alert' : variant === 'warning' ? 'alert' : variant === 'success' ? 'shield' : 'info';
  return (
    <div
      className={`av-notice ${variant === 'warning' ? 'av-notice--warning' : variant === 'danger' ? 'av-notice--danger' : variant === 'success' ? 'av-notice--success' : ''}`.trim()}
      role={role}
      tabIndex={tabIndex}
      data-testid={testId}
    >
      <Icon name={icon} />
      <div>
        <strong>{title}</strong>
        {children ? <span>{children}</span> : null}
        {actions ? <div className="av-notice__actions">{actions}</div> : null}
      </div>
    </div>
  );
}

export function Skeleton({ label = 'Загрузка' }: { label?: string }) {
  return (
    <div className="av-skeleton" role="status" aria-label={label}>
      <span /><span /><span />
    </div>
  );
}

export function EmptyState({
  icon = 'key',
  title,
  text,
  action,
}: {
  icon?: IconName;
  title: string;
  text?: string;
  action?: ReactNode;
}) {
  return (
    <div className="av-state-card">
      <Icon name={icon} />
      <strong>{title}</strong>
      {text ? <p>{text}</p> : null}
      {action}
    </div>
  );
}

export function ErrorState({
  title,
  error,
  retry,
}: {
  title: string;
  error?: string;
  retry?: () => void;
}) {
  return (
    <Notice
      variant="danger"
      role="alert"
      title={title}
      actions={retry ? <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={retry}>Повторить</button> : undefined}
    >
      {error ?? 'Проверьте соединение с API и повторите запрос.'}
    </Notice>
  );
}

const STATUS_LABELS: Record<string, { label: string; variant: 'success' | 'warning' | 'danger' | 'info' | 'neutral' }> = {
  Applied: { label: 'Применено', variant: 'success' },
  Active: { label: 'Активен', variant: 'success' },
  Available: { label: 'Доступен', variant: 'success' },
  ok: { label: 'Доступен', variant: 'success' },
  Approved: { label: 'Одобрено', variant: 'success' },
  Pending: { label: 'Ожидает узел-владелец', variant: 'warning' },
  AcceptedLocally: { label: 'Ожидает узел-владелец', variant: 'warning' },
  Applying: { label: 'Применяется', variant: 'warning' },
  Submitting: { label: 'Отправляется', variant: 'warning' },
  Reserving: { label: 'Резерв', variant: 'info' },
  Reserve: { label: 'Резерв', variant: 'info' },
  Draft: { label: 'Черновик', variant: 'info' },
  Conflict: { label: 'Конфликт версии', variant: 'danger' },
  Failed: { label: 'Ошибка', variant: 'danger' },
  Rejected: { label: 'Отклонено', variant: 'danger' },
  Forbidden: { label: 'Отказ прав', variant: 'danger' },
  StaleTrust: { label: 'Требуется актуальное доверие', variant: 'danger' },
  AuthRequired: { label: 'Требуется повторный вход', variant: 'warning' },
  Revoked: { label: 'Отозван', variant: 'neutral' },
  Blocked: { label: 'Заблокирован', variant: 'neutral' },
  archived: { label: 'Архив', variant: 'neutral' },
  Unavailable: { label: 'Недоступен', variant: 'danger' },
  failed: { label: 'Недоступен', variant: 'danger' },
  unknown: { label: 'Неизвестно', variant: 'neutral' },
  stale: { label: 'Устарело', variant: 'warning' },
  Unknown: { label: 'Исход неизвестен', variant: 'warning' },
  Offline: { label: 'Нет связи', variant: 'warning' },
  NotFound: { label: 'Не найдено на Node', variant: 'warning' },
  New: { label: 'Новая', variant: 'info' },
  Checking: { label: 'Проверка', variant: 'info' },
  PendingReview: { label: 'На проверке', variant: 'warning' },
  due: { label: 'Требуется оплата', variant: 'danger' },
  paid: { label: 'Оплачено', variant: 'success' },
  pending: { label: 'На проверке', variant: 'warning' },
  confirmed: { label: 'Подтверждён', variant: 'success' },
  rejected: { label: 'Отклонён', variant: 'danger' },
  snoozed: { label: 'Напоминание отложено', variant: 'warning' },
};

export function StatusBadge({ status, label }: { status: string; label?: string }) {
  const info = STATUS_LABELS[status] ?? { label: status, variant: 'neutral' as const };
  return (
    <span className={`av-badge av-badge--${info.variant}`}>
      {info.variant === 'success' || info.variant === 'warning' || info.variant === 'danger' ? (
        <span className="av-badge__dot" aria-hidden="true" />
      ) : null}
      {label ?? info.label}
    </span>
  );
}

export function operationLabel(status: OperationStatus): string {
  return STATUS_LABELS[status]?.label ?? status;
}

export function Sheet({
  open,
  onClose,
  title,
  subtitle,
  children,
  footer,
  wide,
  testId,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  subtitle?: string;
  children: ReactNode;
  footer?: ReactNode;
  wide?: boolean;
  testId?: string;
}) {
  const titleId = useId();
  const panelRef = useRef<HTMLElement | null>(null);
  const previousFocus = useRef<HTMLElement | null>(null);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;

  useEffect(() => {
    if (!open) return;
    previousFocus.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const focusFirst = () => {
      const panel = panelRef.current;
      if (!panel) return;
      const target = panel.querySelector<HTMLElement>('[data-autofocus]') ??
        panel.querySelector<HTMLElement>('input:not([disabled]), select:not([disabled]), textarea:not([disabled])') ??
        panel.querySelector<HTMLElement>('button:not([disabled]), a[href]');
      target?.focus();
    };
    focusFirst();
    const timer = window.setTimeout(focusFirst, 0);
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault();
        onCloseRef.current();
        return;
      }
      if (event.key !== 'Tab') return;
      const panel = panelRef.current;
      if (!panel) return;
      const focusable = Array.from(
        panel.querySelectorAll<HTMLElement>('a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'),
      ).filter((element) => element.offsetParent !== null || element === document.activeElement);
      if (focusable.length === 0) return;
      const first = focusable[0]!;
      const last = focusable[focusable.length - 1]!;
      if (event.shiftKey && document.activeElement === first) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault();
        first.focus();
      }
    };
    document.addEventListener('keydown', onKey);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener('keydown', onKey);
      previousFocus.current?.focus?.();
    };
  }, [open]);

  if (!open) return null;
  return (
    <>
      <div className="av-overlay is-open" aria-hidden="true" onClick={onClose} />
      <section
        ref={panelRef}
        className={`av-sheet av-sheet--desktop is-open ${wide ? 'av-sheet--wide' : ''}`.trim()}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        data-testid={testId}
      >
        <div className="av-sheet__handle" aria-hidden="true" />
        <div className="av-sheet__head">
          <div>
            <h2 className="av-sheet__title" id={titleId}>{title}</h2>
            {subtitle ? <p className="av-sheet__sub">{subtitle}</p> : null}
          </div>
          <button className="av-btn av-btn--icon" type="button" aria-label="Закрыть" onClick={onClose}>
            <Icon name="close" />
          </button>
        </div>
        {children}
        {footer ? <div className="av-sheet__actions">{footer}</div> : null}
      </section>
    </>
  );
}

export interface ConfirmDialogProps {
  open: boolean;
  title: string;
  subtitle?: string;
  targetLabel: string;
  target: string;
  consequence: string;
  confirmLabel: string;
  cancelLabel?: string;
  danger?: boolean;
  busy?: boolean;
  error?: string | null;
  extra?: ReactNode;
  onConfirm: () => void;
  onCancel: () => void;
}

export function ConfirmDialog({
  open,
  title,
  subtitle,
  targetLabel,
  target,
  consequence,
  confirmLabel,
  cancelLabel = 'Отмена',
  danger,
  busy,
  error,
  extra,
  onConfirm,
  onCancel,
}: ConfirmDialogProps) {
  return (
    <Sheet
      open={open}
      onClose={onCancel}
      title={title}
      subtitle={subtitle}
      testId="confirm-dialog"
      footer={
        <>
          <button
            type="button"
            className={`av-btn ${danger ? 'av-btn--primary' : 'av-btn--primary'}`}
            disabled={busy}
            onClick={onConfirm}
            data-testid="confirm-action"
          >
            {busy ? 'Выполняем…' : confirmLabel}
          </button>
          <button type="button" className="av-btn av-btn--ghost" onClick={onCancel} data-autofocus data-testid="cancel-action">
            {cancelLabel}
          </button>
        </>
      }
    >
      <div className="ad-confirm-target">
        <span>{targetLabel}</span>
        <strong>{target}</strong>
      </div>
      {extra}
      <Notice variant="warning" title="Последствие">
        {consequence}
      </Notice>
      {error ? <Notice variant="danger" role="alert" title="Действие не выполнено">{error}</Notice> : null}
    </Sheet>
  );
}

export function useClientState(client: AvariClient) {
  const [snapshot, setSnapshot] = useState<NodeSelectorSnapshot>(() => client.snapshot);
  const [operations, setOperations] = useState<OperationRecord[]>(() => client.tracker.list());
  const [drafts, setDrafts] = useState(() => client.tracker.listDrafts());
  const [tick, setTick] = useState(0);
  const refresh = useCallback(() => setTick((value) => value + 1), []);
  useEffect(() => {
    const unsubSelector = client.subscribeSelector((next) => setSnapshot(next));
    const unsubOps = client.subscribeOperations(() => {
      setOperations(client.tracker.list());
    });
    const unsubDrafts = client.subscribeDrafts(() => {
      setDrafts(client.tracker.listDrafts());
    });
    return () => {
      unsubSelector();
      unsubOps();
      unsubDrafts();
    };
  }, [client]);
  const session = client.auth.session;
  const sessionAccepted = client.isSessionAccepted();
  return useMemo(
    () => ({ snapshot, operations, drafts, session, sessionAccepted, refresh, tick }),
    [snapshot, operations, drafts, session, sessionAccepted, refresh, tick],
  );
}

export function ConnectionBanner({
  client,
  snapshot,
  sessionAccepted,
  onLoginRequired,
  compact,
}: {
  client: AvariClient;
  snapshot: NodeSelectorSnapshot;
  sessionAccepted: boolean;
  onLoginRequired: () => void;
  compact?: boolean;
}) {
  const [dialogOpen, setDialogOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<string | null>(null);
  const selected = snapshot.selected;
  const candidate = snapshot.candidate;
  const state = snapshot.state;

  const confirmSwitch = async () => {
    if (!candidate) return;
    setBusy(true);
    setError(null);
    try {
      const outcome = await client.confirmSwitch(candidate.id);
      setDialogOpen(false);
      if (!outcome.ok) {
        setError(outcome.error ?? 'Не удалось переключиться на выбранный Node');
        return;
      }
      if (outcome.session === 'reauth-required') {
        setResult(`Связь восстановлена через ${candidate.id}. Требуется повторный вход — черновик и операция сохранены.`);
        onLoginRequired();
      } else if (outcome.session === 'forbidden') {
        setResult(`Связь восстановлена через ${candidate.id}. Сервер отклонил действия для текущей сессии — автоматический повтор не выполняется.`);
      } else {
        setResult(`Связь восстановлена через ${candidate.id}. VPN-подключение и маршрут Entry → Exit не изменились.`);
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Не удалось переключиться');
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className={compact ? 'tma-banner-slot' : 'av-stack av-stack--sm'} data-testid="connection-banner">
      {state === 'connection-lost' || state === 'switch-offered' || state === 'offline' ? (
        <Notice
          variant="danger"
          role="alert"
          title={state === 'offline' ? 'Нет связи с API-узлами' : 'Соединение с API-узлом потеряно'}
          testId="offline-banner"
          actions={
            <>
              {candidate ? (
                <button
                  type="button"
                  className="av-btn av-btn--primary av-btn--sm"
                  onClick={() => { setError(null); setDialogOpen(true); }}
                  data-testid="offer-switch"
                >
                  Переключить на {candidate.id}
                </button>
              ) : null}
              <button
                type="button"
                className="av-btn av-btn--ghost av-btn--sm"
                onClick={async () => {
                  setError(null);
                  try {
                    const outcome = await client.retryConnection();
                    if (outcome.ok) {
                      setResult(`Связь с ${selected?.id ?? 'текущим Node'} восстановлена.`);
                      if (outcome.session === 'reauth-required') onLoginRequired();
                    }
                  } catch (cause) {
                    setError(cause instanceof Error ? cause.message : 'Проверка не удалась');
                  }
                }}
                data-testid="retry-connection"
              >
                Повторить проверку
              </button>
            </>
          }
        >
          {state === 'offline'
            ? 'Ни один доверенный API Node не отвечает. Показаны сохранённые данные — они могут быть устаревшими. VPN-подключение не прерывается.'
            : `${selected?.id ?? 'Текущий Node'} не отвечает. Показаны сохранённые данные${snapshot.lastSyncAt ? ` (последняя синхронизация ${new Date(snapshot.lastSyncAt).toLocaleTimeString('ru-RU')})` : ''} — они могут быть устаревшими. Переключение выполняется только после подтверждения.`}
        </Notice>
      ) : null}
      {error ? <Notice variant="danger" role="alert" title="Переключение не выполнено">{error}</Notice> : null}
      {result ? (
        <Notice
          variant="success"
          role="status"
          title="Связь восстановлена"
          testId="connection-result"
          actions={<button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => setResult(null)}>Скрыть</button>}
        >
          {result}
        </Notice>
      ) : null}
      {!sessionAccepted && client.auth.session && state === 'connected' ? (
        <Notice
          variant="warning"
          role="status"
          title="Требуется повторная аутентификация на этом API Node"
          actions={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={onLoginRequired}>Войти повторно</button>}
        >
          Сессия Node-локальна: после смены API Node прежняя сессия не принимается. Черновик и статус операции сохранены.
        </Notice>
      ) : null}
      <ConfirmDialog
        open={dialogOpen}
        title={`Переключить API Node на ${candidate?.id ?? ''}?`}
        subtitle="Переключение не меняет VPN-подключение"
        targetLabel="API Node"
        target={`${selected?.id ?? '—'} → ${candidate?.id ?? '—'} (${candidate?.url ?? ''})`}
        consequence="VPN-подключение, VPN-профиль и маршрут Entry → Exit останутся прежними. API Node отвечает за метаданные и статусы. Если новый Node не примет сессию, потребуется повторный вход; черновик и OperationID сохранятся."
        confirmLabel={busy ? 'Переключаем…' : `Переключить на ${candidate?.id ?? ''}`}
        cancelLabel="Остаться на текущем"
        busy={busy}
        error={error}
        onConfirm={confirmSwitch}
        onCancel={() => { client.selector.cancelSwitch(); setDialogOpen(false); setError(null); }}
      />
    </div>
  );
}

function pendingAuthority(result: Record<string, unknown> | undefined): unknown {
  if (!result || typeof result !== 'object') return null;
  const pending = result.pending_authority;
  if (!pending || typeof pending !== 'object') return null;
  return pending;
}

export function OperationCard({
  client,
  operation,
  onResume,
}: {
  client: AvariClient;
  operation: OperationRecord;
  onResume?: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [audit, setAudit] = useState<AuditEntry[]>([]);
  const [message, setMessage] = useState<string | null>(null);

  const poll = async () => {
    setBusy(true);
    setMessage(null);
    try {
      await client.tracker.poll(operation.operationId);
    } catch (cause) {
      setMessage(cause instanceof Error ? cause.message : 'Не удалось проверить статус');
    } finally {
      setBusy(false);
    }
  };

  const resend = async () => {
    setBusy(true);
    setMessage(null);
    try {
      await client.tracker.resend(operation.operationId);
      onResume?.();
    } catch (cause) {
      setMessage(cause instanceof Error ? cause.message : 'Не удалось продолжить операцию');
    } finally {
      setBusy(false);
    }
  };

  const loadAudit = async () => {
    setBusy(true);
    try {
      const result = await client.tracker.fetchAudit(operation.operationId);
      setAudit(result.entries);
    } catch (cause) {
      setMessage(cause instanceof Error ? cause.message : 'Аудит недоступен');
    } finally {
      setBusy(false);
    }
  };

  const terminal = ['Applied', 'Rejected', 'Conflict', 'Forbidden', 'StaleTrust'].includes(operation.status);
  const canAudit = client.auth.hasGrant('audit:read');
  return (
    <article className="av-card operation-card" data-testid={`operation-${operation.operationId}`} data-status={operation.status}>
      <div className="av-row av-between">
        <div className="av-grow">
          <div className="av-eyebrow">Операция</div>
          <h3 className="av-card__title">{operation.title}</h3>
        </div>
        <StatusBadge status={operation.status} />
      </div>
      <div className="av-detail-grid">
        <div><span>OperationID</span><strong className="av-mono">{operation.operationId}</strong></div>
        <div><span>API Node</span><strong>{operation.lastNodeId ?? '—'}</strong></div>
        <div><span>Обновлено</span><strong>{new Date(operation.updatedAt).toLocaleString('ru-RU')}</strong></div>
        <div><span>Audit ID</span><strong className="av-mono">{operation.auditId ?? '—'}</strong></div>
      </div>
      {operation.error ? <Notice variant={operation.status === 'AcceptedLocally' || operation.status === 'Applying' ? 'warning' : 'danger'} title="Сообщение"><span>{operation.error}</span></Notice> : null}
      {operation.status === 'AcceptedLocally' || operation.status === 'Applying' ? (
        <Notice variant="warning" title={operation.status === 'AcceptedLocally' ? 'Ожидает подтверждение' : 'Применяется'}>
          Команда принята локально. Статус обновится после подтверждения authority/Owner/runtime. Повтор с тем же OperationID безопасен.
        </Notice>
      ) : null}
      {pendingAuthority(operation.serverResult) ? (
        <Notice variant="info" title="Ожидает подписи authority" testId="pending-authority-notice">
          <p>Операция сохранена. Передайте handoff оператору authority; после доставки подписанного события статус станет Applied.</p>
          <pre data-testid="authority-handoff" style={{ overflowX: 'auto', fontSize: 11, margin: 0 }}>{JSON.stringify(pendingAuthority(operation.serverResult), null, 2)}</pre>
        </Notice>
      ) : null}
      {operation.status === 'Conflict' ? (
        <Notice variant="danger" title="Конфликт версии">Данные изменились. Обновите объект и повторите действие с новой версией.</Notice>
      ) : null}
      {operation.status === 'AuthRequired' ? (
        <Notice variant="warning" title="Требуется повторный вход">После входа операция продолжится с тем же OperationID.</Notice>
      ) : null}
      {message ? <Notice variant="danger" role="alert" title="Ошибка">{message}</Notice> : null}
      {audit.length > 0 ? (
        <ul className="operation-audit">
          {audit.map((entry) => (
            <li key={entry.id}>
              <span className="av-mono">{entry.id}</span> · {entry.actor_id} · {entry.action} · {entry.result} · {new Date(entry.at).toLocaleString('ru-RU')}
            </li>
          ))}
        </ul>
      ) : null}
      <div className="av-row">
        {!terminal ? (
          <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={poll} disabled={busy} data-testid="poll-operation">
            Проверить статус
          </button>
        ) : null}
        {!terminal && client.isSessionAccepted() ? (
          <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={resend} disabled={busy}>
            Продолжить с тем же ID
          </button>
        ) : null}
        {canAudit ? (
          <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={loadAudit} disabled={busy}>
            Аудит
          </button>
        ) : null}
      </div>
    </article>
  );
}

export function OperationList({
  client,
  operations,
  emptyText = 'Операций пока нет',
}: {
  client: AvariClient;
  operations: OperationRecord[];
  emptyText?: string;
}) {
  if (operations.length === 0) return <EmptyState icon="archive" title={emptyText} text="Здесь появятся операции после отправки команд." />;
  return (
    <div className="av-stack" data-testid="operation-list">
      {operations.map((operation) => (
        <OperationCard key={operation.operationId} client={client} operation={operation} />
      ))}
    </div>
  );
}

export function ConfigExportSheet({
  client,
  profile,
  open,
  onClose,
}: {
  client: AvariClient;
  profile: Pick<Profile, 'id' | 'name' | 'owner_id' | 'protocol'> | null;
  open: boolean;
  onClose: () => void;
}) {
  const [state, setState] = useState<'idle' | 'loading' | 'ready' | 'error'>('idle');
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<{ bytes: Uint8Array; version: number; contentType: string; ownerId: string } | null>(null);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!open || !profile) return;
    let active = true;
    setState('loading');
    setError(null);
    setResult(null);
    client
      .exportProfileConfig(profile)
      .then((exported) => {
        if (!active) return;
        setResult({ bytes: exported.bytes, version: exported.version, contentType: exported.contentType, ownerId: exported.owner.id });
        setState('ready');
      })
      .catch((cause) => {
        if (!active) return;
        setError(cause instanceof Error ? cause.message : 'Не удалось получить конфигурацию');
        setState('error');
      });
    return () => { active = false; };
  }, [open, profile, client]);

  if (!profile) return null;
  const text = result ? new TextDecoder().decode(result.bytes) : '';
  const download = () => {
    if (!result) return;
    const blob = new Blob([result.bytes as unknown as BlobPart], { type: result.contentType });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = `${profile.id}.avari-config`;
    anchor.click();
    URL.revokeObjectURL(url);
  };
  const copy = async () => {
    if (!result) return;
    try {
      await navigator.clipboard?.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 2500);
    } catch {
      setError('Буфер обмена недоступен');
    }
  };

  return (
    <Sheet
      open={open}
      onClose={onClose}
      title="Конфигурация профиля"
      subtitle={`${profile.name} · ${profile.protocol} · узел-владелец ${profile.owner_id}`}
      testId="config-export-sheet"
      footer={<button type="button" className="av-btn av-btn--ghost" onClick={onClose}>Закрыть</button>}
    >
      <Notice title="Выдача напрямую с узла-владельца">
        Запрос выполняется к доверенному origin Owner ({profile.owner_id}); другие Node не проксируют секреты. Содержимое не кешируется и не сохраняется в локальном хранилище.
      </Notice>
      {state === 'loading' ? <Skeleton label="Запрашиваем конфигурацию у узла-владельца" /> : null}
      {state === 'error' ? (
        <Notice variant="danger" role="alert" title="Конфигурация временно недоступна" testId="export-error">
          {error}
        </Notice>
      ) : null}
      {state === 'ready' && result ? (
        <div className="av-stack" data-testid="export-ready">
          <div className="av-detail-grid">
            <div><span>Узел-владелец</span><strong>{result.ownerId}</strong></div>
            <div><span>Версия профиля</span><strong>{result.version}</strong></div>
            <div><span>Размер</span><strong>{result.bytes.byteLength} байт</strong></div>
            <div><span>Тип</span><strong>{result.contentType}</strong></div>
          </div>
          <Notice variant="success" role="status" title="Конфигурация готова">
            Секрет показан только для копирования или скачивания. Не пересылайте его в открытых каналах.
          </Notice>
          <div className="av-row">
            <button type="button" className="av-btn av-btn--primary" onClick={download}>
              <Icon name="download" className="av-icon--sm" /> Скачать файл
            </button>
            <button type="button" className="av-btn av-btn--secondary" onClick={copy}>
              <Icon name="copy" className="av-icon--sm" /> {copied ? 'Скопировано' : 'Скопировать ссылку'}
            </button>
          </div>
        </div>
      ) : null}
    </Sheet>
  );
}

type RegistrationMode = 'login' | 'register' | 'pending';

function hasControlChars(value: string): boolean {
  for (const char of value) {
    const code = char.charCodeAt(0);
    if (code < 0x20 || code === 0x7f) return true;
  }
  return false;
}

function validateRegistration(login: string, password: string, name: string): string | null {
  if (!/^[A-Za-z0-9][A-Za-z0-9._@-]{2,127}$/.test(login)) {
    return 'Логин: 3–128 символов, латинские буквы/цифры и символы . _ @ -';
  }
  if (name.length > 128 || hasControlChars(name)) {
    return 'Имя должно быть не длиннее 128 символов и без управляющих символов';
  }
  if (password.length < 12 || password.length > 256) {
    return 'Пароль должен быть 12–256 символов';
  }
  if (!/\p{L}/u.test(password) || !/[^\p{L}]/u.test(password)) {
    return 'Пароль должен содержать буквы и хотя бы один не-буквенный символ';
  }
  if (password === login) {
    return 'Пароль не должен совпадать с логином';
  }
  return null;
}

export function LoginScreen({
  client,
  audience,
  fixtureMode,
  notice,
  onSuccess,
  allowRegistration = false,
  telegramBotUsername,
}: {
  client: AvariClient;
  audience: 'web-admin' | 'web-lk';
  fixtureMode: boolean;
  notice?: string | null;
  onSuccess: () => void;
  allowRegistration?: boolean;
  telegramBotUsername?: string;
}) {
  const [mode, setMode] = useState<RegistrationMode>('login');
  const [login, setLogin] = useState('');
  const [password, setPassword] = useState('');
  const [regLogin, setRegLogin] = useState('');
  const [regPassword, setRegPassword] = useState('');
  const [regName, setRegName] = useState('');
  const [pendingLogin, setPendingLogin] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [errorKind, setErrorKind] = useState<string | null>(null);
  const [passkeyError, setPasskeyError] = useState<string | null>(null);
  const [telegramError, setTelegramError] = useState<string | null>(null);
  const [telegramWidgetFailed, setTelegramWidgetFailed] = useState(false);
  const telegramBoxRef = useRef<HTMLDivElement | null>(null);
  const clientRef = useRef(client);
  const onSuccessRef = useRef(onSuccess);
  clientRef.current = client;
  onSuccessRef.current = onSuccess;
  const snapshot = client.snapshot;
  const passkeyAvailable = client.auth.isPasskeySupported();

  useEffect(() => {
    if (mode !== 'login' || fixtureMode || !telegramBotUsername) return;
    const container = telegramBoxRef.current;
    if (!container) return;
    container.innerHTML = '';
    setTelegramWidgetFailed(false);
    const handler = async (raw: Record<string, unknown>) => {
      setBusy(true);
      setTelegramError(null);
      setError(null);
      setErrorKind(null);
      try {
        const data: Record<string, string> = {};
        for (const [key, value] of Object.entries(raw ?? {})) {
          if (typeof value === 'string' || typeof value === 'number') data[key] = String(value);
        }
        await clientRef.current.loginTelegramWeb(data);
        onSuccessRef.current();
      } catch (cause) {
        setTelegramError(cause instanceof Error ? cause.message : 'Не удалось войти через Telegram');
      } finally {
        setBusy(false);
      }
    };
    const windowWithCallback = window as Window & { __avariTelegramAuth?: (user: Record<string, unknown>) => void };
    windowWithCallback.__avariTelegramAuth = handler;
    const script = document.createElement('script');
    script.async = true;
    script.src = 'https://telegram.org/js/telegram-widget.js?22';
    script.setAttribute('data-telegram-login', telegramBotUsername);
    script.setAttribute('data-size', 'large');
    script.setAttribute('data-radius', '12');
    script.setAttribute('data-onauth', '__avariTelegramAuth(user)');
    script.setAttribute('data-request-access', 'write');
    script.onerror = () => setTelegramWidgetFailed(true);
    container.appendChild(script);
    return () => {
      container.innerHTML = '';
      if (windowWithCallback.__avariTelegramAuth === handler) delete windowWithCallback.__avariTelegramAuth;
    };
  }, [mode, fixtureMode, telegramBotUsername]);

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    setBusy(true);
    setError(null);
    setErrorKind(null);
    try {
      await client.loginPassword(login, password);
      onSuccess();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Не удалось войти');
      setErrorKind(isAvariError(cause) ? cause.kind : null);
    } finally {
      setBusy(false);
    }
  };

  const submitRegistration = async (event: React.FormEvent) => {
    event.preventDefault();
    setError(null);
    setErrorKind(null);
    const trimmedLogin = regLogin.trim();
    const trimmedName = regName.trim();
    const validation = validateRegistration(trimmedLogin, regPassword, trimmedName);
    if (validation) {
      setError(validation);
      setErrorKind('invalid');
      return;
    }
    setBusy(true);
    try {
      await client.register(trimmedLogin, regPassword, trimmedName || undefined);
      setPendingLogin(trimmedLogin);
      setLogin(trimmedLogin);
      setRegPassword('');
      setMode('pending');
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Не удалось отправить заявку');
      setErrorKind(isAvariError(cause) ? cause.kind : null);
    } finally {
      setBusy(false);
    }
  };

  const passkey = async () => {
    setBusy(true);
    setPasskeyError(null);
    try {
      await client.loginWithPasskey(login || undefined);
      onSuccess();
    } catch (cause) {
      setPasskeyError(cause instanceof Error ? cause.message : 'Passkey недоступен');
    } finally {
      setBusy(false);
    }
  };

  return (
    <main className="login-shell" data-testid="login-screen">
      <div className="av-card av-card--glass login-card">
        <Brand caption={audience === 'web-admin' ? 'v2.0 · Админка' : 'v2.0 · Личный кабинет'} />
        {mode === 'pending' ? (
          <>
            <div>
              <p className="av-eyebrow">Пользовательский кабинет</p>
              <h1>Заявка на регистрацию</h1>
              <p className="av-secondary">Самостоятельная регистрация требует одобрения администратора.</p>
            </div>
            <Notice variant="success" role="status" title="Ожидает одобрения" testId="registration-pending">
              Заявка для логина <strong>{pendingLogin}</strong> отправлена. Вход станет доступен после одобрения администратором; до этого попытки входа будут отклоняться.
            </Notice>
            <button type="button" className="av-btn av-btn--primary" onClick={() => { setMode('login'); setError(null); setErrorKind(null); }} data-testid="pending-back">
              Вернуться ко входу
            </button>
          </>
        ) : mode === 'register' ? (
          <>
            <div>
              <p className="av-eyebrow">Пользовательский кабинет</p>
              <h1>Регистрация</h1>
              <p className="av-secondary">Логин, пароль и имя. После отправки заявка ожидает одобрения администратора.</p>
            </div>
            {fixtureMode ? (
              <Notice variant="warning" title="Режим fixtures — не свидетельство готовности">
                Данные синтетические. Регистрация создаёт синтетическую Pending-заявку в fixtures.
              </Notice>
            ) : null}
            {snapshot.state === 'offline' ? (
              <Notice variant="danger" role="alert" title="Нет доступного доверенного API Node" actions={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => client.connect().catch(() => undefined)}>Повторить проверку</button>}>
                Проверьте сеть или выберите другой известный адрес из доверенного registry.
              </Notice>
            ) : null}
            <form className="av-stack" onSubmit={submitRegistration} noValidate>
              <div className="av-field">
                <label htmlFor="register-login">Логин</label>
                <input
                  id="register-login"
                  className="av-input"
                  name="login"
                  autoComplete="username"
                  value={regLogin}
                  onChange={(event) => setRegLogin(event.target.value)}
                  aria-invalid={error ? 'true' : undefined}
                  required
                  data-testid="register-login"
                />
              </div>
              <div className="av-field">
                <label htmlFor="register-password">Пароль</label>
                <input
                  id="register-password"
                  className="av-input"
                  name="password"
                  type="password"
                  autoComplete="new-password"
                  value={regPassword}
                  onChange={(event) => setRegPassword(event.target.value)}
                  aria-invalid={error ? 'true' : undefined}
                  required
                  data-testid="register-password"
                />
                <p className="av-note">12–256 символов, буквы и хотя бы один не-буквенный символ; пароль не равен логину.</p>
              </div>
              <div className="av-field">
                <label htmlFor="register-name">Имя (необязательно)</label>
                <input
                  id="register-name"
                  className="av-input"
                  name="name"
                  autoComplete="name"
                  value={regName}
                  onChange={(event) => setRegName(event.target.value)}
                  data-testid="register-name"
                />
              </div>
              {error ? <Notice variant="danger" role="alert" title="Регистрация не выполнена" testId="register-error">{error}</Notice> : null}
              <button type="submit" className="av-btn av-btn--primary" disabled={busy} data-testid="register-submit">
                {busy ? 'Отправляем…' : 'Отправить заявку'}
              </button>
              <button type="button" className="av-btn av-btn--ghost" onClick={() => { setMode('login'); setError(null); setErrorKind(null); }} data-testid="register-back">
                Уже есть аккаунт? Войти
              </button>
            </form>
          </>
        ) : (
          <>
            <div>
              <p className="av-eyebrow">{audience === 'web-admin' ? 'Административный контур' : 'Пользовательский кабинет'}</p>
              <h1>{audience === 'web-admin' ? 'Вход в Web Admin' : 'Вход в личный кабинет'}</h1>
              <p className="av-secondary">Логин и пароль, Telegram или passkey — дополнительный способ входа после настройки.</p>
            </div>
            {fixtureMode ? (
              <Notice variant="warning" title="Режим fixtures — не свидетельство готовности">
                Данные синтетические. Для приёмки используйте реальный API Node. Демо-доступ: {audience === 'web-admin' ? 'admin@avari / admin-pass' : 'user@avari / user-pass'}.
              </Notice>
            ) : null}
            {notice ? <Notice variant="warning" role="status" title="Контекст сохранён">{notice}</Notice> : null}
            <div className="av-row av-between login-status">
              <span className="av-secondary av-small">API Node: <strong>{snapshot.selected?.id ?? 'не выбран'}</strong></span>
              <StatusBadge status={snapshot.state === 'connected' ? 'Active' : snapshot.state === 'offline' ? 'Unavailable' : 'Pending'} label={snapshot.state === 'connected' ? 'На связи' : snapshot.state === 'offline' ? 'Нет связи' : 'Проверка'} />
            </div>
            {snapshot.state === 'offline' ? (
              <Notice variant="danger" role="alert" title="Нет доступного доверенного API Node" actions={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => client.connect().catch(() => undefined)}>Повторить проверку</button>}>
                Проверьте сеть или выберите другой известный адрес из доверенного registry.
              </Notice>
            ) : null}
            <form className="av-stack" onSubmit={submit} noValidate>
              <div className="av-field">
                <label htmlFor="login-name">Логин</label>
                <input
                  id="login-name"
                  className="av-input"
                  name="login"
                  autoComplete="username"
                  value={login}
                  onChange={(event) => setLogin(event.target.value)}
                  aria-invalid={error ? 'true' : undefined}
                  required
                />
              </div>
              <div className="av-field">
                <label htmlFor="login-password">Пароль</label>
                <input
                  id="login-password"
                  className="av-input"
                  name="password"
                  type="password"
                  autoComplete="current-password"
                  value={password}
                  onChange={(event) => setPassword(event.target.value)}
                  aria-invalid={error ? 'true' : undefined}
                  required
                />
              </div>
              {error ? (
                <Notice
                  variant={errorKind === 'registration-pending' || errorKind === 'registration-rejected' ? 'warning' : 'danger'}
                  role="alert"
                  title={errorKind === 'registration-pending' ? 'Ожидает одобрения' : errorKind === 'registration-rejected' ? 'Регистрация отклонена' : 'Вход не выполнен'}
                  testId="login-error"
                >
                  {error}
                </Notice>
              ) : null}
              <button type="submit" className="av-btn av-btn--primary" disabled={busy} data-testid="login-submit">
                {busy ? 'Проверяем…' : 'Войти'}
              </button>
            </form>
            {allowRegistration ? (
              <button type="button" className="av-btn av-btn--secondary" onClick={() => { setMode('register'); setError(null); setErrorKind(null); }} data-testid="show-register">
                Зарегистрироваться
              </button>
            ) : null}
            <div className="av-stack av-stack--sm">
              <div className="login-telegram" data-testid="telegram-login">
                {telegramBotUsername && !fixtureMode ? (
                  <>
                    <div ref={telegramBoxRef} className="login-telegram__widget" />
                    {telegramWidgetFailed ? (
                      <Notice variant="warning" role="status" title="Telegram-вход">
                        Не удалось загрузить Telegram Login Widget. Проверьте доступ к telegram.org или откройте <a href={`https://t.me/${telegramBotUsername}`} target="_blank" rel="noreferrer">бота</a>.
                      </Notice>
                    ) : null}
                    {telegramError ? <Notice variant="warning" role="status" title="Telegram-вход">{telegramError}</Notice> : null}
                  </>
                ) : (
                  <>
                    <button type="button" className="av-btn av-btn--secondary" disabled data-testid="telegram-login-button">
                      Войти через Telegram
                    </button>
                    <p className="av-note">
                      {fixtureMode ? 'Telegram-вход недоступен в режиме fixtures: нужен реальный бот и API Node.' : 'Telegram-вход не настроен на сервере.'}
                    </p>
                  </>
                )}
              </div>
              <button type="button" className="av-btn av-btn--secondary" onClick={passkey} disabled={busy || !passkeyAvailable || fixtureMode} data-testid="passkey-login">
                Войти с passkey
              </button>
              {!passkeyAvailable ? <p className="av-note">Passkey не поддерживается этим браузером.</p> : null}
              {fixtureMode ? <p className="av-note">Passkey недоступен в режиме fixtures: серверный контракт passkey подключается потоком A.</p> : null}
              {passkeyError ? <Notice variant="warning" role="status" title="Passkey недоступен">{passkeyError}</Notice> : null}
            </div>
          </>
        )}
      </div>
    </main>
  );
}

export function AppShellError({ message, onRetry }: { message: string; onRetry?: () => void }) {
  return (
    <main className="login-shell">
      <div className="av-card login-card">
        <h1>Не удалось запустить клиент</h1>
        <ErrorState title="Ошибка подключения" error={message} retry={onRetry} />
      </div>
    </main>
  );
}

export * from './icons';
