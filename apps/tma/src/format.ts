import {
  PROTOCOL_CHOICES,
  canonicalProtocol,
  generateClientKeyName,
  isProtocolEnabled,
  protocolDisplayName,
  type OwnAvailabilityServer,
  type Profile,
} from '@avari/client-sdk';

export function routeLabel(route: string): string {
  return route === 'Double Hop' ? 'Каскад' : 'Прямой';
}

export function profileStatusLabel(status: string): string {
  switch (status) {
    case 'Applied':
      return 'Работает';
    case 'Pending':
    case 'Applying':
      return 'Настраивается';
    case 'Draft':
      return 'На проверке у администратора';
    case 'Revoked':
    case 'Blocked':
      return 'Отключён';
    case 'Conflict':
      return 'Конфликт версии';
    case 'Failed':
      return 'Ошибка';
    default:
      return status;
  }
}

export function availabilityStatusLabel(status: string): string {
  switch (status) {
    case 'Available':
      return 'Доступен';
    case 'Checking':
      return 'Проверка';
    case 'Unavailable':
      return 'Недоступен';
    default:
      return status;
  }
}

export function paymentStatusLabel(status: string): string {
  switch (status) {
    case 'pending':
      return 'На проверке';
    case 'confirmed':
      return 'Подтверждён';
    case 'rejected':
      return 'Отклонён';
    default:
      return status;
  }
}

export function formatDate(value?: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleDateString('ru-RU', { day: '2-digit', month: '2-digit', year: 'numeric' });
}

export function formatDateTime(value?: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString('ru-RU', {
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

export function formatTime(value?: string | null): string {
  if (!value) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' });
}

function groupThousands(value: number): string {
  return String(value).replace(/\B(?=(\d{3})+(?!\d))/g, ' ');
}

/** Formats kopecks as a compact ruble label, e.g. "200 ₽" or "1 200,50 ₽". */
export function formatRubles(kopecks: number, currency = 'RUB'): string {
  const value = Number.isFinite(kopecks) ? Math.trunc(kopecks) : 0;
  const abs = Math.abs(value);
  const whole = groupThousands(Math.floor(abs / 100));
  const fraction = abs % 100;
  const amount = fraction === 0 ? whole : `${whole},${String(fraction).padStart(2, '0')}`;
  const symbol = currency === 'RUB' ? '₽' : currency;
  return `${value < 0 ? '−' : ''}${amount} ${symbol}`;
}

export function plainRubles(kopecks: number): string {
  const abs = Math.abs(Math.trunc(kopecks));
  const whole = Math.floor(abs / 100);
  const fraction = abs % 100;
  return fraction === 0 ? String(whole) : `${whole},${String(fraction).padStart(2, '0')}`;
}

export function parseRublesToKopecks(raw: string): number | null {
  const value = raw.trim().replace(/\s+/g, '').replace(',', '.');
  if (!/^\d{1,9}(\.\d{1,2})?$/.test(value)) return null;
  const [whole, fraction = ''] = value.split('.');
  const kopecks = Number.parseInt(whole!, 10) * 100 + Number.parseInt((fraction + '00').slice(0, 2), 10);
  if (!Number.isSafeInteger(kopecks) || kopecks <= 0 || kopecks > 100_000_000) return null;
  return kopecks;
}

/** Canonical enabled protocol IDs supported by a server, in UI order. */
export function enabledProtocolsForServer(server: OwnAvailabilityServer | undefined): string[] {
  if (!server?.protocols?.length) return [];
  const supported = new Set(server.protocols.map(canonicalProtocol).filter(isProtocolEnabled));
  return PROTOCOL_CHOICES.map(canonicalProtocol).filter((protocol) => supported.has(protocol));
}

export function preferredProtocolForServer(server: OwnAvailabilityServer | undefined): string {
  const protocols = enabledProtocolsForServer(server);
  if (protocols.includes('awg')) return 'awg';
  return protocols[0] ?? '';
}

/** Human-readable protocol names for monitoring, including unknown values as-is. */
export function protocolDisplayList(protocols?: readonly string[]): string {
  if (!protocols || protocols.length === 0) return '—';
  const names: string[] = [];
  for (const raw of protocols) {
    const display = protocolDisplayName(raw);
    if (!names.includes(display)) names.push(display);
  }
  return names.length > 0 ? names.join(', ') : '—';
}

export function protocolCanonicalList(protocols?: readonly string[]): string {
  if (!protocols || protocols.length === 0) return '—';
  const names: string[] = [];
  for (const raw of protocols) {
    const canonical = canonicalProtocol(raw);
    const display = protocolDisplayName(canonical);
    if (!names.includes(display)) names.push(display);
  }
  return names.length > 0 ? names.join(', ') : '—';
}

export interface ServerSelectability {
  selectable: boolean;
  reason?: string;
}

export function serverSelectability(server: OwnAvailabilityServer, route: 'Direct' | 'Double Hop'): ServerSelectability {
  if (server.status !== 'Available') {
    return { selectable: false, reason: server.reason?.trim() || availabilityStatusLabel(server.status).toLowerCase() };
  }
  if (route === 'Double Hop' && server.supports_double_hop !== true) {
    return { selectable: false, reason: 'каскад не поддерживается' };
  }
  if (route === 'Direct' && server.supports_direct === false) {
    return { selectable: false, reason: 'прямой маршрут не поддерживается' };
  }
  return { selectable: true };
}

export function resolveProfileServer(
  profile: Profile,
  servers?: readonly OwnAvailabilityServer[],
): { server?: OwnAvailabilityServer; label: string } {
  const serverId = profile.server_id?.trim();
  const serverLabel = profile.server?.trim();
  let server: OwnAvailabilityServer | undefined;
  if (servers && servers.length > 0) {
    server = servers.find((item) => {
      if (serverId) return item.id === serverId;
      if (!serverLabel) return false;
      return item.id === serverLabel || item.name === serverLabel || `${item.name} · ${item.country ?? ''}`.trim() === serverLabel;
    });
  }
  if (server) {
    return {
      server,
      label: server.country?.trim() ? `${server.country.trim()} · ${server.name}` : server.name,
    };
  }
  return {
    label: serverLabel || serverId || '—',
  };
}

export function profileAutoKeyName(
  profile: Profile,
  sessionName: string,
  servers?: readonly OwnAvailabilityServer[],
): string {
  const resolved = resolveProfileServer(profile, servers);
  const serverName = resolved.server?.name ?? profile.server_id ?? profile.server ?? '';
  return generateClientKeyName({
    userName: sessionName,
    route: profile.route,
    protocol: profile.protocol,
    serverName,
    serverCountry: resolved.server?.country,
  });
}
