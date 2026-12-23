import { EmptyState, ErrorState, Notice, Skeleton } from '@avari/ui-react';
import { describeError } from '../hooks';

export function AsyncContent<T>({
  loading,
  error,
  data,
  reload,
  children,
  empty,
}: {
  loading: boolean;
  error?: unknown;
  data?: T;
  reload: () => void;
  children: (data: T) => React.ReactNode;
  empty?: React.ReactNode;
}) {
  if (loading && data === undefined) return <Skeleton />;
  if (error) {
    const described = describeError(error);
    if (described.forbidden) {
      return (
        <Notice
          variant="danger"
          role="alert"
          title="Недостаточно прав"
          actions={<button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={reload}>Повторить</button>}
        >
          {described.message}. Запрещённое действие не исполняется на сервере даже при прямом вызове API.
        </Notice>
      );
    }
    return <ErrorState title="Не удалось загрузить данные" error={described.message} retry={reload} />;
  }
  if (data === undefined) return <>{empty ?? <EmptyState title="Данных пока нет" />}</>;
  return <>{children(data)}</>;
}

export function PageHead({
  id,
  eyebrow,
  title,
  description,
  actions,
}: {
  id?: string;
  eyebrow: string;
  title: string;
  description?: string;
  actions?: React.ReactNode;
}) {
  return (
    <div className="ad-page-head">
      <div>
        <p className="av-eyebrow">{eyebrow}</p>
        <h1 id={id}>{title}</h1>
        {description ? <p>{description}</p> : null}
      </div>
      {actions ? <div className="ad-page-head__actions">{actions}</div> : null}
    </div>
  );
}

// ============================== Monitoring (E07-S05) ==============================
