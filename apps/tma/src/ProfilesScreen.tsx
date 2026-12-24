import { useEffect, useMemo } from 'react';
import {
  EmptyState,
  ErrorState,
  Icon,
  Notice,
  OperationCard,
  Skeleton,
  StatusBadge,
  errorMessage,
  useAsyncData,
  type LoadedClient,
} from '@avari/ui-react';
import {
  AvariError,
  isAvariError,
  protocolDisplayName,
  type OperationRecord,
  type OwnAvailabilityServer,
  type Profile,
} from '@avari/client-sdk';
import {
  formatDate,
  profileAutoKeyName,
  profileStatusLabel,
  resolveProfileServer,
  routeLabel,
} from './format';

interface ProfilesScreenProps {
  client: LoadedClient['client'];
  opsTick: number;
  sessionName: string;
  operations: OperationRecord[];
  onOpenCreate: () => void;
  onExport: (profile: Profile) => void;
  onSelectProfile: (profile: Profile) => void;
}

function statusRank(profile: Profile): number {
  if (profile.status === 'Applied') return 0;
  if (profile.status === 'Pending' || (profile.status as string) === 'Applying') return 1;
  if (profile.status === 'Draft') return 2;
  return 3;
}

function isArchived(profile: Profile): boolean {
  return profile.status === 'Revoked' || profile.status === 'Blocked';
}

function isPending(profile: Profile): boolean {
  return profile.status === 'Pending' || (profile.status as string) === 'Applying';
}

function ProfileCard({
  profile,
  sessionName,
  servers,
  onExport,
  onSelectProfile,
}: {
  profile: Profile;
  sessionName: string;
  servers: readonly OwnAvailabilityServer[] | undefined;
  onExport: (profile: Profile) => void;
  onSelectProfile: (profile: Profile) => void;
}) {
  const resolved = resolveProfileServer(profile, servers);
  const autoName = profileAutoKeyName(profile, sessionName, servers);
  const statusText = profileStatusLabel(profile.status);
  const pending = isPending(profile);
  const archived = isArchived(profile);
  const stateName = archived ? 'archived' : pending ? 'pending' : profile.status === 'Draft' ? 'draft' : 'active';

  return (
    <article
      className="av-key-card tma-profile-card"
      data-key-state={stateName}
      data-testid={`tma-profile-${profile.id}`}
    >
      <div className="av-key-card__head">
        <div className="av-key-card__device">
          <span className="av-key-card__icon" aria-hidden="true"><Icon name="laptop" /></span>
          <div>
            <h3>{profile.name}</h3>
            <p className="tma-key-auto-name" data-testid={`tma-profile-auto-name-${profile.id}`}>
              {autoName || resolved.label}
            </p>
          </div>
        </div>
        <StatusBadge status={profile.status} label={statusText} />
      </div>

      <div className="tma-profile-meta">
        <span>{protocolDisplayName(profile.protocol)}</span>
        <span aria-hidden="true">·</span>
        <span>{routeLabel(profile.route)}</span>
        {resolved.label && resolved.label !== '—' ? (
          <>
            <span aria-hidden="true">·</span>
            <span>{resolved.label}</span>
          </>
        ) : null}
      </div>

      {profile.status === 'Draft' ? (
        <p className="av-key-card__note">
          <Icon name="clock" className="av-icon--sm" />
          <span>На проверке у администратора. Подключение станет доступно после одобрения.</span>
        </p>
      ) : null}
      {pending ? (
        <p className="av-key-card__note" role="status">
          <Icon name="clock" className="av-icon--sm" />
          <span>Настраивается автоматически. Статус обновится без действий.</span>
        </p>
      ) : null}
      {archived ? (
        <p className="av-key-card__note">
          <Icon name="archive" className="av-icon--sm" />
          <span>Отключён. Подключение и восстановление недоступны.</span>
        </p>
      ) : null}
      {profile.status === 'Conflict' || profile.status === 'Failed' ? (
        <p className="av-key-card__note">
          <Icon name="alert" className="av-icon--sm" />
          <span>Не удалось применить изменения. Откройте подробности.</span>
        </p>
      ) : null}

      <div className="av-key-card__actions tma-key-actions">
        {profile.status === 'Applied' ? (
          <button type="button" className="av-btn av-btn--primary av-btn--sm" onClick={() => onExport(profile)}>
            Подключиться
          </button>
        ) : null}
        {pending ? (
          <button type="button" className="av-btn av-btn--primary av-btn--sm" disabled aria-busy="true">
            Настраивается…
          </button>
        ) : null}
        <button type="button" className="av-btn av-btn--ghost av-btn--sm" onClick={() => onSelectProfile(profile)}>
          Открыть
        </button>
      </div>
    </article>
  );
}

export function ProfilesScreen({
  client,
  opsTick,
  sessionName,
  operations,
  onOpenCreate,
  onExport,
  onSelectProfile,
}: ProfilesScreenProps) {
  const canRead = client.hasPermission('self:profile:read');
  const canCreate = client.hasPermission('self:profile:create');
  const profilesState = useAsyncData(
    () => {
      if (!canRead) {
        return Promise.reject(new AvariError('forbidden', 'Недостаточно прав для просмотра профилей (self:profile:read).'));
      }
      return client.api.listOwnProfiles();
    },
    [client, opsTick, canRead],
  );
  const availability = useAsyncData(() => client.api.getOwnAvailability(), [client, opsTick]);

  const profiles = useMemo(
    () => (profilesState.data?.profiles ?? []).filter((profile) => (profile as Profile & { is_own?: boolean }).is_own !== false),
    [profilesState.data],
  );
  const currentProfiles = useMemo(
    () => profiles.filter((profile) => !isArchived(profile)).sort((a, b) => statusRank(a) - statusRank(b)),
    [profiles],
  );
  const archivedProfiles = useMemo(() => profiles.filter(isArchived), [profiles]);
  const hasPending = useMemo(() => profiles.some(isPending), [profiles]);
  const { reload } = profilesState;
  const servers = availability.data?.servers;

  useEffect(() => {
    if (!hasPending) return;
    const timer = window.setInterval(() => reload(), 4000);
    return () => window.clearInterval(timer);
  }, [hasPending, reload]);

  const error = profilesState.error;
  const forbidden = !canRead || (isAvariError(error) && (error.kind === 'forbidden' || error.kind === 'unauthorized'));
  const loading = profilesState.loading;
  const data = profilesState.data;

  return (
    <section className="tma-view" aria-labelledby="tma-keys-title" data-testid="tma-profiles">
      <div className="tma-view-head">
        <div>
          <p className="av-eyebrow">Профили</p>
          <h1 id="tma-keys-title">Мои профили</h1>
          <p>Только собственные ключи. Подключение и конфигурация выдаются напрямую с узла-владельца.</p>
        </div>
        <button
          type="button"
          className="av-btn av-btn--primary av-btn--sm"
          disabled={!canCreate}
          onClick={onOpenCreate}
          data-testid="tma-create-key"
        >
          <Icon name="plus" className="av-icon--sm" /> Создать ключ
        </button>
      </div>

      {!canCreate ? (
        <Notice variant="warning" role="status" title="Создание ключа недоступно">
          У текущей роли нет права self:profile:create.
        </Notice>
      ) : null}

      {data?.stale ? (
        <Notice variant="warning" role="status" title="Данные могут быть устаревшими">
          API вернул сохранённый снимок списка ключей. Обновите экран позже.
        </Notice>
      ) : null}

      {loading && !data ? <Skeleton label="Загрузка ключей" /> : null}
      {error && forbidden ? (
        <Notice
          variant="warning"
          role="alert"
          title="Доступ к профилям ограничен"
          testId="tma-profiles-forbidden"
          actions={
            <button type="button" className="av-btn av-btn--secondary av-btn--sm" onClick={profilesState.reload}>
              Повторить
            </button>
          }
        >
          Недостаточно прав self:profile:read или сессия не подтверждена. Если доступ не вернулся, откройте Mini App из Telegram заново.
        </Notice>
      ) : null}
      {error && !forbidden ? (
        <ErrorState title="Не удалось загрузить ключи" error={errorMessage(error)} retry={profilesState.reload} />
      ) : null}

      {data && profiles.length === 0 ? (
        <EmptyState
          icon="key"
          title="Пока нет ключей"
          text="Создайте первый ключ — он появится в списке и начнёт настраиваться автоматически."
          action={
            canCreate ? (
              <button type="button" className="av-btn av-btn--primary av-btn--sm" onClick={onOpenCreate}>
                Создать ключ
              </button>
            ) : undefined
          }
        />
      ) : null}

      <div className="tma-card-list" data-testid="tma-keys">
        {currentProfiles.map((profile) => (
          <ProfileCard
            key={profile.id}
            profile={profile}
            sessionName={sessionName}
            servers={servers}
            onExport={onExport}
            onSelectProfile={onSelectProfile}
          />
        ))}
      </div>

      {archivedProfiles.length > 0 ? (
        <details className="tma-details" data-testid="tma-profiles-archive">
          <summary>Отключённые ключи ({archivedProfiles.length})</summary>
          <div className="tma-details__body tma-card-list">
            {archivedProfiles.map((profile) => (
              <ProfileCard
                key={profile.id}
                profile={profile}
                sessionName={sessionName}
                servers={servers}
                onExport={onExport}
                onSelectProfile={onSelectProfile}
              />
            ))}
          </div>
        </details>
      ) : null}

      {operations.length > 0 ? (
        <details className="tma-details" data-testid="tma-profiles-operations">
          <summary>Операции ({operations.length})</summary>
          <div className="tma-details__body tma-card-list">
            {operations.slice(0, 5).map((operation) => (
              <OperationCard key={operation.operationId} client={client} operation={operation} />
            ))}
            {operations.length > 5 ? (
              <p className="av-help">Показаны последние 5 операций. Всего: {operations.length}.</p>
            ) : null}
          </div>
        </details>
      ) : null}

      {profiles.length > 0 ? (
        <p className="av-help">Обновлено {formatDate(data?.synced_at)}. Технические поля ключа доступны в «Открыть» → «Подробности».</p>
      ) : null}
    </section>
  );
}
