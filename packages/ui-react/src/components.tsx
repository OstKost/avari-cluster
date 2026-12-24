import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type ReactNode,
} from 'react';
import { Icon, type IconName } from './icons';
import { encodeQr } from './qr';
import { APP_VERSION_LABEL } from './version';
import { isAvariError, protocolDisplayName } from '@avari/client-sdk';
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
  Forbidden: { label: 'Недостаточно прав', variant: 'danger' },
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
  const [authTick, setAuthTick] = useState(0);
  const refresh = useCallback(() => setTick((value) => value + 1), []);
  useEffect(() => {
    const unsubSelector = client.subscribeSelector((next) => setSnapshot(next));
    const unsubOps = client.subscribeOperations(() => {
      setOperations(client.tracker.list());
    });
    const unsubDrafts = client.subscribeDrafts(() => {
      setDrafts(client.tracker.listDrafts());
    });
    const unsubAuth = client.subscribeAuth(() => setAuthTick((value) => value + 1));
    return () => {
      unsubSelector();
      unsubOps();
      unsubDrafts();
      unsubAuth();
    };
  }, [client]);
  const session = client.auth.session;
  const sessionAccepted = client.isSessionAccepted();
  return useMemo(
    () => ({ snapshot, operations, drafts, session, sessionAccepted, refresh, tick }),
    [snapshot, operations, drafts, session, sessionAccepted, refresh, tick, authTick],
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
  const canAudit = client.auth.hasPermission('audit:read');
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
  const [qrVisible, setQrVisible] = useState(false);
  const qrId = useId();

  useEffect(() => {
    if (!open || !profile) return;
    let active = true;
    setState('loading');
    setError(null);
    setResult(null);
    setCopied(false);
    setQrVisible(false);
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

  const text = result ? new TextDecoder().decode(result.bytes) : '';
  const qrMatrix = useMemo(() => (qrVisible && result ? encodeQr(text) : null), [qrVisible, result, text]);
  if (!profile) return null;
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
            Секрет показывается только для копирования, скачивания или QR-кода по явному действию. Не пересылайте его в открытых каналах.
          </Notice>
          <div className="av-row">
            <button type="button" className="av-btn av-btn--primary" onClick={download}>
              <Icon name="download" className="av-icon--sm" /> Скачать файл
            </button>
            <button type="button" className="av-btn av-btn--secondary" onClick={copy}>
              <Icon name="copy" className="av-icon--sm" /> {copied ? 'Скопировано' : 'Скопировать ссылку'}
            </button>
            <button
              type="button"
              className="av-btn av-btn--secondary"
              onClick={() => setQrVisible((visible) => !visible)}
              aria-expanded={qrVisible}
              aria-controls={qrVisible ? qrId : undefined}
              data-testid="config-qr-toggle"
            >
              <Icon name="eye" className="av-icon--sm" /> {qrVisible ? 'Скрыть QR-код' : 'Показать QR-код'}
            </button>
          </div>
          {qrVisible ? (
            <div id={qrId} data-testid="config-qr-panel">
              {qrMatrix ? (
                <div className="av-qr-panel" data-testid="config-qr">
                  <div className="av-qr">
                    <svg
                      className="av-qr__svg"
                      viewBox={`0 0 ${qrMatrix.size} ${qrMatrix.size}`}
                      role="img"
                      aria-label={`QR-код конфигурации профиля ${profile.name}`}
                      shapeRendering="crispEdges"
                    >
                      <rect className="av-qr__bg" width={qrMatrix.size} height={qrMatrix.size} />
                      <path className="av-qr__fg" d={qrMatrix.path} />
                    </svg>
                  </div>
                  <p className="av-help">Отсканируйте QR-код в VPN-приложении на другом устройстве. Если код не считывается, скопируйте ссылку или скачайте файл — они содержат ту же конфигурацию.</p>
                </div>
              ) : (
                <Notice variant="warning" role="status" title="QR-код недоступен" testId="config-qr-error">
                  Конфигурация слишком большая для QR-кода ({result.bytes.byteLength} байт). Скачайте файл или скопируйте значение.
                </Notice>
              )}
            </div>
          ) : null}
        </div>
      ) : null}
    </Sheet>
  );
}

type RegistrationMode = 'login' | 'register' | 'pending' | 'reset' | 'reset-pending';

function hasControlChars(value: string): boolean {
  for (const char of value) {
    const code = char.charCodeAt(0);
    if (code < 0x20 || code === 0x7f) return true;
  }
  return false;
}

function validatePassword(password: string): string | null {
  if (password.length < 6 || password.length > 256) {
    return 'Пароль должен быть 6–256 символов';
  }
  if (!/\p{L}/u.test(password) || !/\p{Nd}/u.test(password)) {
    return 'Пароль должен содержать минимум одну букву и одну цифру';
  }
  return null;
}

function validateRegistration(login: string, password: string, name: string): string | null {
  if (!/^[A-Za-z0-9][A-Za-z0-9._@-]{2,127}$/.test(login)) {
    return 'Логин: 3–128 символов, латинские буквы/цифры и символы . _ @ -';
  }
  if (name.length > 128 || hasControlChars(name)) {
    return 'Имя должно быть не длиннее 128 символов и без управляющих символов';
  }
  return validatePassword(password);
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
  audience: 'admin' | 'web-lk';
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
  const [resetLogin, setResetLogin] = useState('');
  const [resetPassword, setResetPassword] = useState('');
  const [pendingLogin, setPendingLogin] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [errorKind, setErrorKind] = useState<string | null>(null);
  const [passkeyError, setPasskeyError] = useState<string | null>(null);
  const [telegramError, setTelegramError] = useState<string | null>(null);
  const [telegramBusy, setTelegramBusy] = useState(false);
  const [telegramPending, setTelegramPending] = useState<{
    token: string;
    pollToken: string;
    expiresAt: number;
    deepLink: string;
  } | null>(null);
  const clientRef = useRef(client);
  const onSuccessRef = useRef(onSuccess);
  clientRef.current = client;
  onSuccessRef.current = onSuccess;
  const snapshot = client.snapshot;
  const passkeyAvailable = client.auth.isPasskeySupported();

  useEffect(() => {
    if (mode !== 'login') {
      setTelegramPending(null);
      setTelegramError(null);
    }
  }, [mode]);

  useEffect(() => {
    if (mode !== 'login' || !telegramPending) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const poll = async () => {
      if (cancelled) return;
      try {
        const session = await clientRef.current.pollTelegramLogin(telegramPending.token, telegramPending.pollToken);
        if (cancelled) return;
        if (session) {
          setTelegramPending(null);
          onSuccessRef.current();
          return;
        }
        if (Date.now() >= telegramPending.expiresAt) {
          setTelegramPending(null);
          setTelegramError('Время входа через Telegram истекло. Нажмите «Войти через Telegram» ещё раз.');
          return;
        }
        timer = setTimeout(() => { void poll(); }, 2000);
      } catch (cause) {
        if (cancelled) return;
        setTelegramPending(null);
        setTelegramError(cause instanceof Error ? cause.message : 'Не удалось войти через Telegram');
      }
    };
    void poll();
    return () => {
      cancelled = true;
      if (timer !== undefined) clearTimeout(timer);
    };
  }, [mode, telegramPending]);

  const startTelegramLogin = async () => {
    if (fixtureMode || !telegramBotUsername || telegramBusy || telegramPending) return;
    setTelegramBusy(true);
    setTelegramError(null);
    setError(null);
    setErrorKind(null);
    try {
      const started = await clientRef.current.startTelegramLogin();
      const deepLink = `https://t.me/${telegramBotUsername}?start=login_${encodeURIComponent(started.token)}`;
      if (typeof window !== 'undefined') {
        window.open(deepLink, '_blank', 'noopener,noreferrer');
      }
      const expiresAt = Date.parse(started.expires_at);
      setTelegramPending({
        token: started.token,
        pollToken: started.poll_token,
        expiresAt: Number.isFinite(expiresAt) ? expiresAt : Date.now() + 10 * 60 * 1000,
        deepLink,
      });
    } catch (cause) {
      setTelegramError(cause instanceof Error ? cause.message : 'Не удалось начать вход через Telegram');
    } finally {
      setTelegramBusy(false);
    }
  };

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

  const submitPasswordReset = async (event: React.FormEvent) => {
    event.preventDefault();
    setError(null);
    setErrorKind(null);
    const trimmedLogin = resetLogin.trim();
    if (!/^[A-Za-z0-9][A-Za-z0-9._@-]{2,127}$/.test(trimmedLogin)) {
      setError('Логин: 3–128 символов, латинские буквы/цифры и символы . _ @ -');
      setErrorKind('invalid');
      return;
    }
    const validation = validatePassword(resetPassword);
    if (validation) {
      setError(validation);
      setErrorKind('invalid');
      return;
    }
    setBusy(true);
    try {
      await client.requestPasswordReset(trimmedLogin, resetPassword);
      setLogin(trimmedLogin);
      setPendingLogin(trimmedLogin);
      setResetPassword('');
      setMode('reset-pending');
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Не удалось отправить заявку на сброс пароля');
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
        <Brand caption={`${APP_VERSION_LABEL} · ${audience === 'admin' ? 'Админка' : 'Личный кабинет'}`} />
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
        ) : mode === 'reset-pending' ? (
          <>
            <div>
              <p className="av-eyebrow">Безопасность учётной записи</p>
              <h1>Заявка на сброс пароля</h1>
              <p className="av-secondary">Новый пароль начнёт действовать только после одобрения администратора.</p>
            </div>
            <Notice variant="success" role="status" title="Ожидает одобрения" testId="password-reset-pending">
              Заявка на сброс пароля для логина <strong>{pendingLogin}</strong> отправлена. До одобрения администратором действует текущий пароль; после одобрения все активные сессии будут завершены.
            </Notice>
            <button type="button" className="av-btn av-btn--primary" onClick={() => { setMode('login'); setError(null); setErrorKind(null); }} data-testid="reset-pending-back">
              Вернуться ко входу
            </button>
          </>
        ) : mode === 'reset' ? (
          <>
            <div>
              <p className="av-eyebrow">Безопасность учётной записи</p>
              <h1>Сброс пароля</h1>
              <p className="av-secondary">Укажите логин и новый пароль. Заявку проверит и одобрит администратор.</p>
            </div>
            {fixtureMode ? (
              <Notice variant="warning" title="Режим fixtures — не свидетельство готовности">
                Данные синтетические. Сброс пароля создаёт синтетическую заявку в fixtures.
              </Notice>
            ) : null}
            {snapshot.state === 'offline' ? (
              <Notice variant="danger" role="alert" title="Нет доступного доверенного API Node" actions={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={() => client.connect().catch(() => undefined)}>Повторить проверку</button>}>
                Проверьте сеть или выберите другой известный адрес из доверенного registry.
              </Notice>
            ) : null}
            <form className="av-stack" onSubmit={submitPasswordReset} noValidate>
              <div className="av-field">
                <label htmlFor="reset-login">Логин</label>
                <input
                  id="reset-login"
                  className="av-input"
                  name="login"
                  autoComplete="username"
                  value={resetLogin}
                  onChange={(event) => setResetLogin(event.target.value)}
                  aria-invalid={error ? 'true' : undefined}
                  required
                  data-testid="reset-login"
                />
              </div>
              <div className="av-field">
                <label htmlFor="reset-password">Новый пароль</label>
                <input
                  id="reset-password"
                  className="av-input"
                  name="password"
                  type="password"
                  autoComplete="new-password"
                  value={resetPassword}
                  onChange={(event) => setResetPassword(event.target.value)}
                  aria-invalid={error ? 'true' : undefined}
                  required
                  data-testid="reset-password"
                />
                <p className="av-note">6–256 символов, минимум одна буква и одна цифра. Текущий пароль действует до одобрения администратором.</p>
              </div>
              {error ? <Notice variant="danger" role="alert" title="Заявка не отправлена" testId="reset-error">{error}</Notice> : null}
              <button type="submit" className="av-btn av-btn--primary" disabled={busy} data-testid="reset-submit">
                {busy ? 'Отправляем…' : 'Отправить заявку'}
              </button>
              <button type="button" className="av-btn av-btn--ghost" onClick={() => { setMode('login'); setError(null); setErrorKind(null); }} data-testid="reset-back">
                Вернуться ко входу
              </button>
            </form>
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
                <p className="av-note">6–256 символов, минимум одна буква и одна цифра.</p>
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
              <p className="av-eyebrow">{audience === 'admin' ? 'Административный контур' : 'Пользовательский кабинет'}</p>
              <h1>{audience === 'admin' ? 'Вход в Admin' : 'Вход в личный кабинет'}</h1>
              <p className="av-secondary">Логин и пароль, Telegram-бот или passkey — дополнительный способ входа после настройки.</p>
            </div>
            {fixtureMode ? (
              <Notice variant="warning" title="Режим fixtures — не свидетельство готовности">
                Данные синтетические. Для приёмки используйте реальный API Node. Демо-доступ: {audience === 'admin' ? 'admin@avari / admin-pass' : 'user@avari / user-pass'}.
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
            <button
              type="button"
              className="av-btn av-btn--ghost"
              onClick={() => { setMode('reset'); setResetLogin(login); setResetPassword(''); setError(null); setErrorKind(null); }}
              data-testid="show-reset"
            >
              Забыли пароль?
            </button>
            <div className="av-stack av-stack--sm">
              <div className="login-methods" data-testid="login-methods">
                <div className="login-method" data-testid="telegram-login">
                  <button
                    type="button"
                    className="av-btn av-btn--secondary"
                    onClick={() => { void startTelegramLogin(); }}
                    disabled={fixtureMode || !telegramBotUsername || telegramBusy || !!telegramPending || busy}
                    data-testid="telegram-login-button"
                  >
                    {telegramPending ? 'Ожидаем Telegram…' : telegramBusy ? 'Открываем Telegram…' : 'Войти через Telegram'}
                  </button>
                </div>
                <button type="button" className="av-btn av-btn--secondary" onClick={passkey} disabled={busy || !passkeyAvailable || fixtureMode} data-testid="passkey-login">
                  Войти с passkey
                </button>
              </div>
              {!telegramBotUsername && !fixtureMode ? <p className="av-note">Telegram-вход не настроен на сервере.</p> : null}
              {fixtureMode ? <p className="av-note">Telegram-вход недоступен в режиме fixtures: нужен реальный бот и API Node.</p> : null}
              {telegramPending ? (
                <Notice
                  variant="info"
                  role="status"
                  title="Подтвердите вход в Telegram"
                  testId="telegram-login-pending"
                  actions={(
                    <>
                      <a className="av-btn av-btn--secondary av-btn--sm" href={telegramPending.deepLink} target="_blank" rel="noreferrer">
                        Открыть бота
                      </a>
                      <button
                        type="button"
                        className="av-btn av-btn--ghost av-btn--sm"
                        onClick={() => { setTelegramPending(null); setTelegramError(null); }}
                        data-testid="telegram-login-cancel"
                      >
                        Отменить
                      </button>
                    </>
                  )}
                >
                  Откройте бота в Telegram, нажмите Start и подтвердите вход кнопкой «Подтвердить вход».
                </Notice>
              ) : null}
              {telegramError ? <Notice variant="warning" role="status" title="Telegram-вход" testId="telegram-login-error">{telegramError}</Notice> : null}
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

export type ArchitectureNodeStatus = 'available' | 'unavailable' | 'checking' | 'unknown';

export interface ArchitectureNode {
  id: string;
  name: string;
  role?: string;
  address?: string;
  status: ArchitectureNodeStatus;
  statusLabel?: string;
  /** Installed protocols/services on the server. */
  installed?: string[];
  profiles?: number;
  rttMs?: number | null;
  error?: string;
  source?: string;
  meta?: string;
}

const ARCHITECTURE_STARS = Array.from({ length: 46 }, (_, index) => {
  const seed = (index * 9301 + 49297) % 233280;
  const x = (seed / 233280) * 1000;
  const y = (((index * 4241 + 19381) % 233280) / 233280) * 420;
  const r = 0.7 + ((index * 7) % 10) * 0.14;
  const o = 0.16 + ((index * 13) % 10) * 0.06;
  return { x, y, r, o, bright: index % 3 === 0 };
});

function architectureMonogram(name: string): string {
  const tokens = name.trim().split(/[^\p{L}\p{N}]+/u).filter(Boolean);
  if (tokens.length >= 2) return `${tokens[0]![0]!}${tokens[1]![0]!}`.toUpperCase();
  const single = tokens[0] ?? name.trim();
  return (single.slice(0, 2) || '?').toUpperCase();
}

function architectureStatusLabel(node: ArchitectureNode): string {
  if (node.statusLabel) return node.statusLabel;
  switch (node.status) {
    case 'available':
      return 'Доступен';
    case 'unavailable':
      return 'Недоступен';
    case 'checking':
      return 'Проверка';
    default:
      return 'Статус неизвестен';
  }
}

function architectureInstalled(node: ArchitectureNode): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const item of node.installed ?? []) {
    const trimmed = item.trim();
    if (!trimmed) continue;
    const label = protocolDisplayName(trimmed);
    if (!seen.has(label)) {
      seen.add(label);
      out.push(label);
    }
  }
  return out;
}

function ArchitectureInstalledList({ items }: { items: string[] }) {
  if (items.length === 0) {
    return <span className="av-arch__muted">Данные об установленном ПО не переданы</span>;
  }
  return (
    <ul className="av-arch__installed">
      {items.slice(0, 5).map((item, index) => (
        <li key={`${item}-${index}`}>
          <i aria-hidden="true" data-tone={index % 5} />
          <span>{item}</span>
        </li>
      ))}
      {items.length > 5 ? <li className="av-arch__installed-more">ещё {items.length - 5}</li> : null}
    </ul>
  );
}

function usePrefersReducedMotion(): boolean {
  const [reduced, setReduced] = useState(false);
  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
    const media = window.matchMedia('(prefers-reduced-motion: reduce)');
    const update = () => setReduced(media.matches);
    update();
    media.addEventListener?.('change', update);
    return () => media.removeEventListener?.('change', update);
  }, []);
  return reduced;
}

export function ClusterArchitecture({
  title = 'Архитектура',
  subtitle,
  clusterName,
  nodes,
  testId = 'cluster-architecture',
}: {
  title?: string;
  subtitle?: string;
  clusterName?: string;
  nodes: ArchitectureNode[];
  testId?: string;
}) {
  const headingId = useId();
  const tooltipDomId = `${useId()}-tooltip`;
  const reducedMotion = usePrefersReducedMotion();
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [hoveredId, setHoveredId] = useState<string | null>(null);
  const [focusedId, setFocusedId] = useState<string | null>(null);

  const availableCount = nodes.filter((node) => node.status === 'available').length;
  const unavailableCount = nodes.filter((node) => node.status === 'unavailable').length;
  const checkingCount = nodes.filter((node) => node.status === 'checking' || node.status === 'unknown').length;
  const initialActiveId = (nodes.find((node) => node.status === 'available') ?? nodes[0])?.id ?? null;
  const selected = nodes.find((node) => node.id === selectedId)?.id ?? null;
  const activeId = hoveredId ?? focusedId ?? selected ?? initialActiveId;
  const activeNode = nodes.find((node) => node.id === activeId) ?? nodes[0] ?? null;
  const tooltipNode = (hoveredId ? nodes.find((node) => node.id === hoveredId) : null)
    ?? (focusedId ? nodes.find((node) => node.id === focusedId) : null)
    ?? null;

  const viewWidth = 1000;
  const stageHeight = Math.max(420, nodes.length * 76 + 88);
  const nodeX = 124;
  const hubX = 448;
  const hubY = stageHeight / 2;
  const panelX = 632;
  const padY = 68;
  const yFor = (index: number) => (nodes.length <= 1 ? hubY : padY + (index * (stageHeight - padY * 2)) / (nodes.length - 1));
  const nodePath = (y: number) => `M ${nodeX + 28} ${y} C 300 ${y} 280 ${hubY} ${hubX - 36} ${hubY}`;
  const outputPath = `M ${hubX + 36} ${hubY} Q 560 ${hubY - 16} ${panelX} ${hubY}`;
  const stageStyle = { '--av-arch-height': `${stageHeight}px` } as CSSProperties;

  const activeInstalled = activeNode ? architectureInstalled(activeNode) : [];
  const activeStatus = activeNode ? architectureStatusLabel(activeNode) : '';
  const activeMetaRows = activeNode
    ? ([
        activeNode.role ? ['Роль', activeNode.role] : null,
        activeNode.address ? ['Адрес', activeNode.address] : null,
        activeNode.meta ? ['Локация', activeNode.meta] : null,
        activeNode.rttMs != null ? ['API RTT', `${activeNode.rttMs} мс`] : null,
        activeNode.profiles != null ? ['Профили', String(activeNode.profiles)] : null,
        activeNode.source ? ['Источник', activeNode.source] : null,
      ].filter(Boolean) as string[][])
    : [];

  return (
    <section className="av-architecture" aria-labelledby={headingId} data-testid={testId}>
      <header className="av-arch__head">
        <div className="av-arch__head-text">
          <p className="av-eyebrow">{clusterName ? `Кластер · ${clusterName}` : 'Кластер'}</p>
          <h2 className="av-arch__title" id={headingId}>{title}</h2>
          {subtitle ? <p className="av-arch__sub">{subtitle}</p> : null}
        </div>
        <div className="av-arch__summary" aria-label="Сводка по нодам">
          <span className="av-badge av-badge--success"><span className="av-badge__dot" aria-hidden="true" />Доступно: {availableCount}</span>
          {unavailableCount > 0 ? (
            <span className="av-badge av-badge--danger"><span className="av-badge__dot" aria-hidden="true" />Недоступно: {unavailableCount}</span>
          ) : null}
          {checkingCount > 0 ? (
            <span className="av-badge av-badge--warning"><span className="av-badge__dot" aria-hidden="true" />Проверка: {checkingCount}</span>
          ) : null}
          <span className="av-badge av-badge--neutral">Всего нод: {nodes.length}</span>
        </div>
      </header>

      {nodes.length === 0 ? (
        <div className="av-arch__empty">
          <Icon name="nodes" />
          <strong>Ноды кластера не найдены</strong>
          <p>В ответе API нет серверов для отображения архитектуры.</p>
        </div>
      ) : (
        <div className="av-arch__stage" style={stageStyle}>
          <span className="av-arch__caption">
            {clusterName ? `Кластер ${clusterName}` : 'Текущий кластер'} · {availableCount} из {nodes.length} доступно
          </span>
          <svg className="av-arch__stars" viewBox="0 0 1000 420" preserveAspectRatio="none" aria-hidden="true" focusable="false">
            {ARCHITECTURE_STARS.map((star, index) => (
              <circle
                key={index}
                cx={star.x}
                cy={star.y}
                r={star.r * 0.72}
                opacity={star.o * 0.9}
                className={star.bright ? 'av-arch__star av-arch__star--bright' : 'av-arch__star'}
              />
            ))}
          </svg>
          <svg
            className="av-arch__network"
            viewBox={`0 0 ${viewWidth} ${stageHeight}`}
            preserveAspectRatio="none"
            aria-hidden="true"
            focusable="false"
          >
            {nodes.map((node, index) => {
              const y = yFor(index);
              const path = nodePath(y);
              const isActive = node.id === activeNode?.id;
              const offline = node.status === 'unavailable';
              const checking = node.status === 'checking' || node.status === 'unknown';
              const classes = [
                'av-arch__path',
                isActive ? 'is-active' : '',
                offline ? 'is-offline' : '',
                checking ? 'is-checking' : '',
              ].filter(Boolean).join(' ');
              return (
                <g key={node.id}>
                  <path d={path} className={classes} />
                  {!reducedMotion && isActive && node.status === 'available'
                    ? [0, 0.3, 0.6].map((offset) => (
                        <circle key={offset} r="3.4" className="av-arch__flow-dot">
                          <animateMotion path={path} dur="2.4s" begin={`-${offset * 2.4}s`} repeatCount="indefinite" />
                        </circle>
                      ))
                    : null}
                </g>
              );
            })}
            <path d={outputPath} className="av-arch__path av-arch__path--out" />
            {!reducedMotion
              ? [0, 0.33, 0.66].map((offset) => (
                  <circle key={offset} r="3.8" className="av-arch__flow-dot av-arch__flow-dot--out">
                    <animateMotion path={outputPath} dur="2.2s" begin={`-${offset * 2.2}s`} repeatCount="indefinite" />
                  </circle>
                ))
              : null}
          </svg>

          <ul className="av-arch__nodes" aria-label="Ноды кластера">
            {nodes.map((node, index) => {
              const y = yFor(index);
              const statusText = architectureStatusLabel(node);
              const installed = architectureInstalled(node);
              const isActive = node.id === activeNode?.id;
              const showTooltip = tooltipNode?.id === node.id;
              const tooltipAlign = index === 0 ? 'start' : index === nodes.length - 1 ? 'end' : 'middle';
              const nodeStyle = {
                '--av-node-x': `${(nodeX / viewWidth) * 100}%`,
                '--av-node-y': `${(y / stageHeight) * 100}%`,
              } as CSSProperties;
              return (
                <li
                  key={node.id}
                  className={`av-arch__node${isActive ? ' is-active' : ''}`}
                  data-status={node.status}
                  data-testid={`architecture-item-${node.id}`}
                  style={nodeStyle}
                >
                  <button
                    type="button"
                    className="av-arch__node-btn"
                    data-status={node.status}
                    data-testid={`architecture-node-${node.id}`}
                    aria-label={`${node.name}: ${statusText}${node.role ? `, роль ${node.role}` : ''}`}
                    aria-pressed={node.id === (selected ?? initialActiveId)}
                    aria-describedby={showTooltip ? tooltipDomId : undefined}
                    onMouseEnter={() => setHoveredId(node.id)}
                    onMouseLeave={() => setHoveredId((current) => (current === node.id ? null : current))}
                    onFocus={() => setFocusedId(node.id)}
                    onBlur={() => setFocusedId((current) => (current === node.id ? null : current))}
                    onClick={() => setSelectedId(node.id)}
                  >
                    <span aria-hidden="true">{architectureMonogram(node.name)}</span>
                  </button>
                  <span className="av-arch__node-meta" aria-hidden="true">
                    <strong className="av-arch__node-name">{node.name}</strong>
                    <span className="av-arch__status"><i aria-hidden="true" />{statusText}</span>
                  </span>
                  {showTooltip ? (
                    <span
                      role="tooltip"
                      id={tooltipDomId}
                      className={`av-arch__tooltip av-arch__tooltip--${tooltipAlign}`}
                      data-testid={`architecture-tooltip-${node.id}`}
                    >
                      <span className="av-arch__tooltip-head">
                        <strong>{node.name}</strong>
                        <span className="av-arch__badge" data-status={node.status}><i aria-hidden="true" />{statusText}</span>
                      </span>
                      {(node.role || node.address) ? (
                        <span className="av-arch__tooltip-meta">{[node.role, node.address].filter(Boolean).join(' · ')}</span>
                      ) : null}
                      <span className="av-arch__tooltip-label">Установлено на сервере</span>
                      <ArchitectureInstalledList items={installed} />
                      {node.error ? <span className="av-arch__tooltip-error">{node.error}</span> : null}
                    </span>
                  ) : null}
                </li>
              );
            })}
          </ul>

          <div className="av-arch__hub" aria-hidden="true">
            <span className="av-arch__orbits">
              <span className="av-arch__orbit av-arch__orbit--1" />
              <span className="av-arch__orbit av-arch__orbit--2" />
              <span className="av-arch__orbit av-arch__orbit--3" />
            </span>
            <span className="av-arch__bars"><i /><i /><i /><i /></span>
            <span className="av-arch__hub-label">{clusterName ?? 'Кластер'}</span>
          </div>

          {activeNode ? (
            <aside className="av-arch__panel" aria-label="Выбранная нода" data-testid="architecture-panel">
              <div className="av-arch__panel-head">
                <i aria-hidden="true" />
                <span>Установлено на сервере</span>
              </div>
              <div className="av-arch__panel-title">
                <strong>{activeNode.name}</strong>
                <span className="av-arch__badge" data-status={activeNode.status}><i aria-hidden="true" />{activeStatus}</span>
              </div>
              <ArchitectureInstalledList items={activeInstalled} />
              {activeMetaRows.length > 0 ? (
                <div className="av-arch__panel-meta">
                  {activeMetaRows.slice(0, 4).map(([label, value]) => (
                    <div key={label}><span>{label}</span><strong className={label === 'Адрес' ? 'av-mono' : undefined}>{value}</strong></div>
                  ))}
                </div>
              ) : null}
              {activeNode.error ? <p className="av-arch__panel-error">{activeNode.error}</p> : null}
              <p className="av-arch__panel-hint">Наведите или сфокусируйте ноду на схеме, чтобы увидеть её подсказку.</p>
            </aside>
          ) : null}
        </div>
      )}
    </section>
  );
}

export * from './icons';
