import { useEffect, useMemo, useState } from 'react';
import {
  ErrorState,
  Notice,
  Sheet,
  Skeleton,
  StatusBadge,
  errorMessage,
  useAsyncData,
  type LoadedClient,
} from '@avari/ui-react';
import {
  canonicalProtocol,
  generateClientKeyName,
  isAvariError,
  isProtocolEnabled,
  protocolDisplayName,
  type OwnAvailability,
  type OwnAvailabilityServer,
} from '@avari/client-sdk';
import {
  availabilityStatusLabel,
  enabledProtocolsForServer,
  preferredProtocolForServer,
  protocolDisplayList,
  serverSelectability,
} from './format';

interface CreateKeySheetProps {
  open: boolean;
  onClose: () => void;
  client: LoadedClient['client'];
  sessionName: string;
  onCreated: (name: string) => void;
}

const DRAFT_ID = 'tma-create-profile';
const MAX_NAME_LENGTH = 64;

export function CreateKeySheet({ open, onClose, client, sessionName, onCreated }: CreateKeySheetProps) {
  const [name, setName] = useState('');
  const [protocol, setProtocol] = useState('awg');
  const [route, setRoute] = useState<'Direct' | 'Double Hop'>('Direct');
  const [serverId, setServerId] = useState('');
  const [nameError, setNameError] = useState<string | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const availability = useAsyncData<OwnAvailability | null>(
    () => (open ? client.api.getOwnAvailability() : Promise.resolve(null)),
    [client, open],
  );

  useEffect(() => {
    if (!open) return;
    const draft = client.tracker.getDraft(DRAFT_ID);
    const payload = draft?.payload ?? {};
    const rawProtocol = canonicalProtocol(typeof payload.protocol === 'string' ? payload.protocol : 'awg');
    setName(typeof payload.name === 'string' ? payload.name : '');
    setProtocol(isProtocolEnabled(rawProtocol) ? rawProtocol : 'awg');
    setRoute(payload.route === 'Double Hop' ? 'Double Hop' : 'Direct');
    setServerId(typeof payload.serverId === 'string' ? payload.serverId : '');
    setNameError(null);
    setFormError(null);
    setBusy(false);
  }, [client, open]);

  const servers = useMemo(() => availability.data?.servers ?? [], [availability.data]);

  const serverGroups = useMemo(() => {
    const groups = new Map<string, OwnAvailabilityServer[]>();
    for (const server of servers) {
      const country = server.country?.trim() || 'Страна не указана';
      const list = groups.get(country) ?? [];
      list.push(server);
      groups.set(country, list);
    }
    return [...groups.entries()];
  }, [servers]);

  const selectableServers = useMemo(
    () => servers.filter((server) => serverSelectability(server, route).selectable),
    [servers, route],
  );
  const effectiveServerId = selectableServers.some((server) => server.id === serverId)
    ? serverId
    : (selectableServers[0]?.id ?? '');
  const selectedServer = servers.find((server) => server.id === effectiveServerId);

  const supportedProtocols = enabledProtocolsForServer(selectedServer);
  const preferredProtocol = preferredProtocolForServer(selectedServer);
  const effectiveProtocol = supportedProtocols.includes(protocol) ? protocol : preferredProtocol;
  const protocolLabel = effectiveProtocol ? protocolDisplayName(effectiveProtocol) : '';

  const autoKeyName = selectedServer && effectiveProtocol
    ? generateClientKeyName({
        userName: sessionName,
        route,
        protocol: effectiveProtocol,
        serverName: selectedServer.name,
        serverCountry: selectedServer.country,
      })
    : '';

  const canCreate = client.hasPermission('self:profile:create');

  const saveDraft = (patch: { name?: string; protocol?: string; route?: 'Direct' | 'Double Hop'; serverId?: string }) => {
    client.tracker.saveDraft({
      id: DRAFT_ID,
      kind: 'self',
      action: 'self:profile:create',
      payload: {
        name: patch.name ?? name,
        protocol: patch.protocol ?? protocol,
        route: patch.route ?? route,
        serverId: patch.serverId ?? serverId,
      },
    });
  };

  const handleRouteChange = (nextRoute: 'Direct' | 'Double Hop') => {
    setRoute(nextRoute);
    const nextSelectable = servers.filter((server) => serverSelectability(server, nextRoute).selectable);
    const nextServerId = nextSelectable.some((server) => server.id === serverId)
      ? serverId
      : (nextSelectable[0]?.id ?? '');
    setServerId(nextServerId);
    saveDraft({ route: nextRoute, serverId: nextServerId });
  };

  const close = () => {
    if (busy) return;
    onClose();
  };

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    if (busy) return;
    const trimmedName = name.trim();
    if (!trimmedName) {
      setNameError('Укажите название ключа');
      return;
    }
    if (trimmedName.length > MAX_NAME_LENGTH) {
      setNameError(`Название должно быть не длиннее ${MAX_NAME_LENGTH} символов`);
      return;
    }
    if (!canCreate) {
      setFormError('Недостаточно прав для создания ключа в текущей роли.');
      return;
    }
    if (!selectedServer) {
      setFormError('Выберите доступный сервер для подключения.');
      return;
    }
    if (!effectiveProtocol) {
      setFormError('У выбранного сервера нет доступного протокола.');
      return;
    }
    const ownerId = client.snapshot.selected?.id ?? client.snapshot.trustedNodes[0]?.id ?? '';
    if (!ownerId) {
      setFormError('Нет доступного доверенного API Node для создания ключа.');
      return;
    }
    setNameError(null);
    setFormError(null);
    setBusy(true);
    try {
      const operation = await client.api.createOwnProfile({
        name: trimmedName,
        protocol: effectiveProtocol,
        route,
        ownerId,
        serverId: selectedServer.id,
      });
      const accepted = operation.status === 'AcceptedLocally'
        || operation.status === 'Applying'
        || operation.status === 'Applied';
      if (!accepted) {
        if (operation.status === 'Forbidden') {
          setFormError('Недостаточно прав для создания ключа в текущей роли.');
        } else if (operation.status === 'AuthRequired') {
          setFormError('Сессия истекла. Войдите заново — черновик формы сохранён.');
        } else {
          setFormError(operation.error || 'Сервер отклонил создание ключа. Черновик формы сохранён.');
        }
        return;
      }
      client.tracker.deleteDraft(DRAFT_ID);
      onCreated(trimmedName);
    } catch (error) {
      if (isAvariError(error) && error.kind === 'forbidden') {
        setFormError('Недостаточно прав для создания ключа в текущей роли.');
      } else if (isAvariError(error) && error.kind === 'unauthorized') {
        setFormError('Сессия истекла. Войдите заново — черновик формы сохранён.');
      } else {
        setFormError(errorMessage(error));
      }
    } finally {
      setBusy(false);
    }
  };

  const availabilityLoading = open && !availability.data && !availability.error;

  return (
    <Sheet
      open={open}
      onClose={close}
      title="Создать ключ"
      subtitle="Черновик сохраняется без секретов и переживает reload и смену API Node"
      testId="create-key-sheet"
    >
      <form className="av-stack" onSubmit={(event) => { void submit(event); }} noValidate>
        <div className="av-field">
          <label htmlFor="tma-create-name">Название</label>
          <input
            id="tma-create-name"
            className="av-input"
            value={name}
            maxLength={MAX_NAME_LENGTH}
            onChange={(event) => {
              setName(event.target.value);
              if (nameError && event.target.value.trim()) setNameError(null);
              setFormError(null);
              saveDraft({ name: event.target.value });
            }}
            placeholder="Например, Мой телефон"
            required
            aria-invalid={nameError ? 'true' : undefined}
            aria-describedby={nameError ? 'tma-create-name-error' : 'tma-create-name-help'}
            data-testid="create-key-name"
            data-autofocus
          />
          {nameError ? (
            <p id="tma-create-name-error" className="tma-field-error" role="alert" data-testid="create-key-name-error">
              {nameError}
            </p>
          ) : null}
          <p id="tma-create-name-help" className="av-help">Понятное название для вас: можно на русском, с пробелами, до {MAX_NAME_LENGTH} символов.</p>
        </div>

        <div className="av-field">
          <label htmlFor="tma-create-route">Тип подключения</label>
          <select
            id="tma-create-route"
            className="av-select"
            value={route}
            onChange={(event) => handleRouteChange(event.target.value === 'Double Hop' ? 'Double Hop' : 'Direct')}
            aria-describedby="tma-create-route-help"
            data-testid="create-key-route"
          >
            <option value="Direct">Прямой</option>
            <option value="Double Hop">Каскад</option>
          </select>
          <p id="tma-create-route-help" className="av-help">Прямой подключает к одному серверу. Каскад строит двойной маршрут Entry → Exit.</p>
        </div>

        <div className="av-field">
          <label htmlFor="tma-create-server">Страна / сервер</label>
          {availabilityLoading ? <Skeleton label="Загрузка серверов" /> : null}
          {availability.error ? (
            <ErrorState title="Не удалось загрузить серверы" error={errorMessage(availability.error)} retry={availability.reload} />
          ) : null}
          <select
            id="tma-create-server"
            className="av-select"
            value={effectiveServerId}
            disabled={availabilityLoading || servers.length === 0}
            onChange={(event) => {
              setServerId(event.target.value);
              setFormError(null);
              saveDraft({ serverId: event.target.value });
            }}
            data-testid="create-key-server"
          >
            {availabilityLoading ? <option value="">Загрузка серверов…</option> : null}
            {!availabilityLoading && selectableServers.length === 0 ? (
              <option value="">Нет подходящих серверов для выбранного типа</option>
            ) : null}
            {serverGroups.map(([country, groupServers]) => (
              <optgroup key={country} label={country}>
                {groupServers.map((server) => {
                  const selectability = serverSelectability(server, route);
                  const statusText = availabilityStatusLabel(server.status);
                  const reason = !selectability.selectable
                    ? (server.reason?.trim() || selectability.reason || statusText.toLowerCase())
                    : '';
                  const label = `${server.country?.trim() ? `${server.country.trim()} · ` : ''}${server.name} — ${statusText}${reason ? ` (${reason})` : ''}`;
                  return (
                    <option key={server.id} value={server.id} disabled={!selectability.selectable}>
                      {label}
                    </option>
                  );
                })}
              </optgroup>
            ))}
          </select>
          {selectedServer ? (
            <div className="tma-server-summary" data-testid="create-key-server-summary">
              <div className="av-row av-between">
                <span>
                  {selectedServer.country?.trim() ? `${selectedServer.country.trim()} · ` : ''}
                  {selectedServer.name}
                </span>
                <StatusBadge status={selectedServer.status} label={availabilityStatusLabel(selectedServer.status)} />
              </div>
              <p className="av-help">
                {selectedServer.role ? `Роль: ${selectedServer.role} · ` : ''}
                Протоколы: {protocolDisplayList(selectedServer.protocols)}
              </p>
            </div>
          ) : null}
          <p className="av-help">Показаны все серверы кластера из доступности. Недоступные и неподходящие для типа подключения отключены с причиной.</p>
        </div>

        <div className="av-field">
          <label htmlFor="tma-create-auto-name">Название ключа</label>
          <input
            id="tma-create-auto-name"
            className="av-input tma-auto-name"
            value={autoKeyName}
            readOnly
            placeholder="Выберите тип, протокол и сервер"
            aria-describedby="tma-create-auto-name-help"
            data-testid="create-key-auto-name"
          />
          <p id="tma-create-auto-name-help" className="av-help">
            {autoKeyName
              ? `Формируется автоматически: имя, тип, протокол ${protocolLabel || '—'} и сервер.`
              : 'Название ключа формируется автоматически после выбора типа, протокола и сервера.'}
          </p>
        </div>

        <details className="tma-details" data-testid="create-key-advanced">
          <summary>Дополнительно</summary>
          <div className="tma-details__body">
            <div className="av-field">
              <label htmlFor="tma-create-protocol">Протокол</label>
              <select
                id="tma-create-protocol"
                className="av-select"
                value={effectiveProtocol}
                disabled={supportedProtocols.length === 0}
                onChange={(event) => {
                  setProtocol(event.target.value);
                  setFormError(null);
                  saveDraft({ protocol: event.target.value });
                }}
                data-testid="create-key-protocol"
              >
                {supportedProtocols.length === 0 ? (
                  <option value="">Нет доступных протоколов</option>
                ) : supportedProtocols.map((item) => (
                  <option key={item} value={item}>{protocolDisplayName(item)}</option>
                ))}
              </select>
              <p className="av-help">Автовыбор: AmneziaWG, если он поддерживается сервером, иначе первый доступный протокол. Здесь можно переопределить выбор.</p>
            </div>
          </div>
        </details>

        {!canCreate ? (
          <Notice variant="warning" role="status" title="Создание недоступно">
            Недостаточно прав self:profile:create для создания ключа в текущей роли.
          </Notice>
        ) : null}
        {formError ? (
          <Notice variant="danger" role="alert" title="Не удалось создать" testId="create-key-error">
            {formError}
          </Notice>
        ) : null}

        <div className="av-sheet__actions">
          <button
            type="submit"
            className="av-btn av-btn--primary"
            disabled={busy || !canCreate || availabilityLoading || !selectedServer || !effectiveProtocol}
            data-testid="create-key-submit"
          >
            {busy ? 'Создаём…' : 'Создать ключ'}
          </button>
          <button type="button" className="av-btn av-btn--ghost" onClick={close} disabled={busy}>
            Отмена
          </button>
        </div>
      </form>
    </Sheet>
  );
}
