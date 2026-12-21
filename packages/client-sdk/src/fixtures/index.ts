import * as ed from '@noble/ed25519';
import { sha512 } from '@noble/hashes/sha512';
import { toBase64Url, utf8, bytesToHex, hexToBytes, canonicalJson } from '../encoding';
import { signRegistryPayload } from '../registry';
import type { FetchLike } from '../http';
import type {
  AccessRequest,
  AuditEntry,
  BillingSummary,
  CascadeInfo,
  CatalogUser,
  LimitRecord,
  MembershipRecord,
  MonitoringOverview,
  NodeInfo,
  OwnAvailability,
  Profile,
  RoleMatrix,
  SessionGrant,
  TrustState,
  TopupRequest,
} from '../types';

ed.etc.sha512Sync = (...messages: Uint8Array[]) => sha512(ed.etc.concatBytes(...messages));

/** Synthetic fixture key seed. Not a credential and never used outside fixtures/tests. */
export const FIXTURE_KEY_SEED_HEX = '11'.repeat(32);
const fixturePrivateKey = hexToBytes(FIXTURE_KEY_SEED_HEX);
const fixturePublicKey = ed.getPublicKey(fixturePrivateKey);
export const FIXTURE_PINNED_KEY_HEX = bytesToHex(fixturePublicKey);

export const FIXTURE_CLUSTER = 'cluster-synthetic';
export const FIXTURE_NODES = [
  { id: 'node-a', url: 'https://node-a.synthetic.invalid' },
  { id: 'node-b', url: 'https://node-b.synthetic.invalid' },
] as const;

export const FIXTURE_CONFIG = {
  cluster: FIXTURE_CLUSTER,
  pinnedRegistryKeyHex: FIXTURE_PINNED_KEY_HEX,
  seedUrls: FIXTURE_NODES.map((node) => node.url),
  allowInsecureLoopback: false,
};

export type FixtureScenario = 'normal' | 'stale-trust' | 'conflict' | 'forbidden' | 'owner-unavailable' | 'collector-unavailable' | 'node-b-down' | 'all-down';

const ADMIN_ACTIONS = [
  'create', 'revoke', 'block', 'unblock', 'rotate', 'export',
  'critical:create', 'critical:rotate', 'critical:export', 'critical:revoke',
  'profile:read', 'profile:update',
  'node:read', 'node:write', 'cascade:read', 'cascade:write',
  'user:read', 'user:write', 'request:read', 'request:decide',
  'membership:read', 'membership:write', 'trust:read', 'trust:checkpoint',
  'grant:read', 'grant:issue', 'grant:revoke', 'role:assign',
  'audit:read', 'operation:read', 'billing:read', 'billing:adjust', 'limit:read', 'limit:write',
];
const USER_ACTIONS = [
  'self:profile:read', 'self:profile:create', 'self:profile:export',
  'self:limit:read', 'self:balance:read', 'operation:read', 'profile:read',
];
const CRITICAL_ACTIONS = new Set([
  'critical:create', 'critical:rotate', 'critical:export', 'critical:revoke',
  'node:write', 'cascade:write', 'request:decide', 'membership:write', 'trust:checkpoint',
  'grant:issue', 'grant:revoke', 'role:assign', 'billing:adjust', 'limit:write',
]);

interface FixtureSession {
  actorId: string;
  role: string;
  csrf: string;
  grants: SessionGrant[];
  nodeId: string;
}

interface FixtureOperation {
  operationId: string;
  nodeId: string;
  kind: string;
  action: string;
  targetId?: string;
  ownerId?: string;
  expectedVersion?: number;
  status: 'AcceptedLocally' | 'Applying' | 'Applied' | 'Rejected' | 'Conflict' | 'Failed';
  pollCount: number;
  bodyDigest: string;
  result?: { user_id?: string; version?: number; profile_id?: string };
  auditId: string;
  createdAt: string;
}

interface FixtureState {
  profiles: Profile[];
  users: CatalogUser[];
  memberships: MembershipRecord[];
  requests: AccessRequest[];
  roles: RoleMatrix;
  limits: LimitRecord[];
  nodes: NodeInfo[];
  cascades: CascadeInfo[];
  billing: { summary: BillingSummary; topups: TopupRequest[] };
  monitoring: MonitoringOverview;
  grants: SessionGrant[];
  operations: Record<string, FixtureOperation>;
  audits: AuditEntry[];
  topupSeq: number;
}

export interface FixtureController {
  calls: { method: string; url: string; status: number }[];
  failNode(nodeId: string, failed: boolean): void;
  setScenario(scenario: FixtureScenario): void;
  scenario(): FixtureScenario;
  state(): FixtureState;
  reset(): void;
}

export interface FixtureFetchHandle {
  fetch: FetchLike;
  controller: FixtureController;
}

export interface FixtureOptions {
  scenario?: FixtureScenario;
  persist?: boolean;
  latency?: Partial<Record<'node-a' | 'node-b', number>>;
}

function iso(offsetMs = 0): string {
  return new Date(Date.now() + offsetMs).toISOString();
}

function initialProfiles(): Profile[] {
  return [
    {
      id: 'p-laptop', name: 'MacBook Pro', user_id: 'user-alexey', user_name: 'Алексей', owner_id: 'node-a',
      protocol: 'AmneziaWG', route: 'Direct', status: 'Applied', version: 2, operation_id: 'op-7f34c8a1',
      created_at: iso(-86400000 * 4), updated_at: iso(-3600000), last_activity: iso(-120000),
      traffic: '14,2 ГБ', server: 'Exit B · Финляндия',
    },
    {
      id: 'p-phone', name: 'iPhone', user_id: 'user-alexey', user_name: 'Алексей', owner_id: 'node-b',
      protocol: 'AmneziaWG', route: 'Double Hop', status: 'Pending', version: 1, operation_id: 'op-81b294e6',
      created_at: iso(-86400000 * 2), updated_at: iso(-300000), last_activity: iso(-300000),
      traffic: '6,8 ГБ', server: 'Entry A → Exit B',
    },
    {
      id: 'p-work', name: 'Рабочий ноутбук', user_id: 'user-maria', user_name: 'Мария', owner_id: 'node-a',
      protocol: 'VLESS + REALITY', route: 'Direct', status: 'Conflict', version: 3, operation_id: 'op-5a63d921',
      created_at: iso(-86400000 * 7), updated_at: iso(-7200000), last_activity: iso(-7200000),
      traffic: '3,1 ГБ', server: 'Exit C · Германия',
    },
    {
      id: 'p-router', name: 'Роутер', user_id: 'user-maria', user_name: 'Мария', owner_id: 'node-b',
      protocol: 'Mieru', route: 'Double Hop', status: 'Failed', version: 1, operation_id: 'op-4a31c0e8',
      created_at: iso(-86400000 * 3), updated_at: iso(-86400000), last_activity: iso(-86400000),
      traffic: '—', server: 'Entry B → Exit C',
    },
    {
      id: 'p-old', name: 'Планшет', user_id: 'user-alexey', user_name: 'Алексей', owner_id: 'node-a',
      protocol: 'Hysteria 2', route: 'Direct', status: 'Revoked', version: 4, operation_id: 'op-0f73bd22',
      created_at: iso(-86400000 * 30), updated_at: iso(-86400000 * 5), last_activity: iso(-86400000 * 5),
      traffic: '1,4 ГБ', server: 'Exit B · Финляндия',
    },
    {
      id: 'p-blocked', name: 'Ноутбук Марии', user_id: 'user-maria', user_name: 'Мария', owner_id: 'node-a',
      protocol: 'AmneziaWG', route: 'Direct', status: 'Blocked', version: 2, operation_id: 'op-9d1e7c55',
      created_at: iso(-86400000 * 9), updated_at: iso(-86400000), last_activity: iso(-86400000),
      traffic: '0,8 ГБ', server: 'Exit A · Москва',
    },
    {
      id: 'p-draft', name: 'Игровой ПК', user_id: 'user-alexey', user_name: 'Алексей', owner_id: 'node-a',
      protocol: 'AmneziaWG', route: 'Direct', status: 'Draft', version: 0, operation_id: undefined,
      created_at: iso(-600000), updated_at: iso(-600000), last_activity: undefined,
      traffic: '—', server: 'Ожидает одобрения',
    },
  ];
}

function initialUsers(): CatalogUser[] {
  return [
    { id: 'u-alexey', name: 'Алексей', username: '@alexey', version: 2, role: 'Стандарт', status: 'Активен', profiles_count: 3 },
    { id: 'u-maria', name: 'Мария', username: '@maria', version: 3, role: 'Премиум', status: 'Активен', profiles_count: 3 },
    { id: 'u-ilya', name: 'Илья', username: '@ilya', version: 1, role: 'Тест', status: 'Ожидает', profiles_count: 0 },
    { id: 'u-nikita', name: 'Никита', username: '@nikita', version: 1, role: 'Стандарт', status: 'Заблокирован', profiles_count: 1 },
    { id: 'u-marina', name: 'Марина', username: '@marina', version: 1, role: 'Стандарт', status: 'Активен', profiles_count: 1 },
  ];
}

function initialRoles(): RoleMatrix {
  return {
    roles: [
      { id: 'standard', name: 'Стандарт', description: '6 ключей, общие серверы', servers: ['s1', 's2', 's3'], limits: { keys: 6 } },
      { id: 'premium', name: 'Премиум', description: '20 ключей, общие серверы', servers: ['s1', 's2', 's3'], limits: { keys: 20 } },
      { id: 'exclusive', name: 'Эксклюзив', description: 'Назначенные серверы', servers: ['s4'], limits: { keys: 0 } },
      { id: 'test', name: 'Тест', description: '1 профиль в каскаде, 7 дней', servers: ['s1', 's2', 's3'], limits: { keys: 1 } },
    ],
    servers: [
      { id: 's1', name: 'Entry A' },
      { id: 's2', name: 'Exit B · Финляндия' },
      { id: 's3', name: 'Exit C · Германия' },
      { id: 's4', name: 'Exit D · Эксклюзив', exclusive: true, free: true },
    ],
    stale: false,
  };
}

function initialState(): FixtureState {
  return {
    profiles: initialProfiles(),
    users: initialUsers(),
    memberships: [
      { node_id: 'node-a', subject: 'node-a', role: 'Entry', status: 'Active', key_fingerprint: 'SHA256:fixture-a1', updated_at: iso(-86400000 * 8), last_seen: iso(-60000) },
      { node_id: 'node-b', subject: 'node-b', role: 'Exit', status: 'Active', key_fingerprint: 'SHA256:fixture-b2', updated_at: iso(-86400000 * 8), last_seen: iso(-120000) },
      { actor_id: 'admin-main', subject: 'admin-main', role: 'web-admin', status: 'Active', key_fingerprint: 'SHA256:fixture-u1', updated_at: iso(-86400000 * 2), expires_at: iso(86400000 * 30) },
      { actor_id: 'operator-1', subject: 'operator-1', role: 'operator', status: 'Pending', key_fingerprint: 'SHA256:fixture-u2', updated_at: iso(-3600000) },
    ],
    requests: [
      { id: 'req-101', subject: '@marina', username: '@marina', kind: 'Заявка на доступ', status: 'New', created_at: iso(-1800000), requested_role: 'standard' },
      { id: 'req-102', subject: '@ilya', username: '@ilya', kind: 'Заявка на доступ', status: 'New', created_at: iso(-3600000), requested_role: 'test' },
      { id: 'req-103', subject: '@nikita', username: '@nikita', kind: 'Заявка на повышение роли', status: 'New', created_at: iso(-7200000), requested_role: 'premium' },
      { id: 'req-100', subject: '@sergey', username: '@sergey', kind: 'Заявка на доступ', status: 'Approved', created_at: iso(-86400000), decided_at: iso(-82000000), decided_by: 'admin-main', requested_role: 'standard' },
    ],
    roles: initialRoles(),
    limits: [
      { subject_type: 'role', subject: 'user', role: 'user', limit_key: 'profiles', value: 5, version: 1, updated_at: iso(-86400000) },
    ],
    nodes: [
      { id: 'node-a', role: 'Entry', address: 'entry-a.synthetic.invalid', access: 'public', protocols: ['AmneziaWG', 'Hysteria 2', 'Mieru', 'VLESS + REALITY'], profiles: 14, online: true, api_rtt_ms: 18 },
      { id: 'node-b', role: 'Exit', address: 'exit-b.synthetic.invalid', access: 'public', protocols: ['AmneziaWG', 'Hysteria 2', 'Mieru', 'VLESS + REALITY'], profiles: 9, online: true, api_rtt_ms: 26 },
      { id: 'node-c', role: 'Exit', address: 'exit-c.synthetic.invalid', access: 'public', protocols: ['AmneziaWG', 'Mieru'], profiles: 4, online: false, api_rtt_ms: null, error: 'не отвечает' },
      { id: 'node-d', role: 'Exit', address: 'exit-d.synthetic.invalid', access: 'exclusive', protocols: ['AmneziaWG'], profiles: 1, online: true, api_rtt_ms: 41 },
    ],
    cascades: [
      { id: 'cascade-a-b-awg', name: 'Entry A → Exit B', entry_id: 'node-a', exit_id: 'node-b', protocol: 'AmneziaWG', mode: 'Double Hop', status: 'Active', profiles_count: 14, version: 1, policy_version: 1, last_switch_at: iso(-86400000), exits: [{ id: 'node-b', name: 'Exit B · Финляндия', status: 'Active' }, { id: 'node-d', name: 'Exit D · Эксклюзив', status: 'Reserve' }, { id: 'node-c', name: 'Exit C · Германия', status: 'Unavailable' }] },
      { id: 'cascade-a-c-awg', name: 'Entry A → Exit C', entry_id: 'node-a', exit_id: 'node-c', protocol: 'AmneziaWG', mode: 'Double Hop', status: 'Unavailable', profiles_count: 4, version: 1, policy_version: 1, exits: [{ id: 'node-c', name: 'Exit C · Германия', status: 'Unavailable' }, { id: 'node-d', name: 'Exit D · Эксклюзив', status: 'Reserve' }] },
      { id: 'cascade-a-b-hy2', name: 'Entry A → Exit B · Hysteria 2', entry_id: 'node-a', exit_id: 'node-b', protocol: 'Hysteria 2', mode: 'Double Hop', status: 'Active', profiles_count: 6, version: 1, policy_version: 1, exits: [{ id: 'node-b', name: 'Exit B · Финляндия', status: 'Active' }] },
    ],
    billing: {
      summary: {
        balance: -100,
        currency: 'TRY',
        next_charge_at: iso(86400000 * 10),
        next_charge_amount: 320,
        breakdown: [
          { label: 'Профили', percent: 37.5, amount: 120 },
          { label: 'Серверы', percent: 37.5, amount: 120 },
          { label: 'Трафик', percent: 25, amount: 80 },
        ],
      },
      topups: [
        { id: 'topup-201', actor_id: 'user-alexey', amount: 500, status: 'Pending', created_at: iso(-2400000) },
        { id: 'topup-202', actor_id: 'user-maria', amount: 200, status: 'Pending', created_at: iso(-5400000) },
        { id: 'topup-200', actor_id: 'user-ilya', amount: 100, status: 'Approved', created_at: iso(-86400000), decided_at: iso(-82000000), decided_by: 'admin-main' },
      ],
    },
    monitoring: {
      collected_at: iso(-60000),
      stale: false,
      partial: false,
      collector_available: true,
      sources: [
        { id: 'local', name: 'Local Probe', status: 'ok', at: iso(-60000) },
        { id: 'remote', name: 'Remote Probe', status: 'ok', at: iso(-90000) },
        { id: 'external', name: 'External Probe', status: 'ok', at: iso(-120000) },
      ],
      zones: [
        {
          id: 'critical',
          title: 'Критические',
          checks: [
            { id: 'chk-1', source: 'External', kind: 'TCP', target: 'Exit B · Финляндия', path: 'Entry A → Exit B', protocol: 'AWG', result: 'failed', at: iso(-120000), freshness_seconds: 120, detail: 'Порт 443 недоступен из внешней точки' },
          ],
        },
        {
          id: 'warning',
          title: 'Требуют внимания',
          checks: [
            { id: 'chk-2', source: 'Remote', kind: 'UDP', target: 'Exit C · Германия', path: 'Direct', protocol: 'AWG', result: 'stale', at: iso(-900000), freshness_seconds: 900, detail: 'Возможна фильтрация UDP' },
            { id: 'chk-3', source: 'Datapath', kind: 'TLS', target: 'Exit D · Эксклюзив', path: 'Direct', protocol: 'VLESS', result: 'unknown', at: iso(-600000), freshness_seconds: 600, detail: 'Нет свежего наблюдения' },
          ],
        },
        {
          id: 'healthy',
          title: 'Доступны',
          checks: [
            { id: 'chk-4', source: 'Local', kind: 'Process', target: 'node-a', path: 'Entry', protocol: 'AWG', result: 'ok', at: iso(-30000), freshness_seconds: 30 },
            { id: 'chk-5', source: 'Entry', kind: 'Connectivity', target: 'node-a', path: 'Entry A → Exit A', protocol: 'AWG', result: 'ok', at: iso(-45000), freshness_seconds: 45 },
          ],
        },
      ],
    },
    grants: [
      { grant_id: 'grant-admin-main', action: '*', role: 'web-admin', owner_id: undefined, not_before: Math.floor(Date.now() / 1000) - 3600, not_after: Math.floor(Date.now() / 1000) + 86400, trust_fresh: true },
      { grant_id: 'grant-alexey-read', action: 'self:profile:read', role: 'user', not_after: Math.floor(Date.now() / 1000) + 86400, trust_fresh: true },
      { grant_id: 'grant-alexey-create', action: 'self:profile:create', role: 'user', not_after: Math.floor(Date.now() / 1000) + 86400, trust_fresh: true },
      { grant_id: 'grant-alexey-export', action: 'self:profile:export', role: 'user', not_after: Math.floor(Date.now() / 1000) + 86400, trust_fresh: true },
    ],
    operations: {},
    audits: [],
    topupSeq: 300,
  };
}

function storageKey(): string {
  return 'avari.fixture.state.v1';
}

function jsonResponse(body: unknown, status = 200, headers: Record<string, string> = {}): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', 'Cache-Control': 'no-store', ...headers },
  });
}

function errorResponse(status: number, error: string): Response {
  return jsonResponse({ error }, status);
}

function digest(value: unknown): string {
  // Small deterministic digest for fixture idempotency checks (not crypto).
  const text = canonicalJson(value);
  let hash = 2166136261;
  for (let i = 0; i < text.length; i++) {
    hash ^= text.charCodeAt(i);
    hash = Math.imul(hash, 16777619);
  }
  return (hash >>> 0).toString(16).padStart(8, '0');
}

function randomId(prefix: string): string {
  return `${prefix}-${Math.random().toString(36).slice(2, 10)}`;
}

async function sha256Text(value: string): Promise<string> {
  const bytes = utf8(value);
  const buffer = new ArrayBuffer(bytes.byteLength);
  new Uint8Array(buffer).set(bytes);
  const digest = await globalThis.crypto.subtle.digest('SHA-256', buffer);
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, '0')).join('');
}

function csrfToken(): string {
  const bytes = new Uint8Array(32);
  for (let i = 0; i < bytes.length; i++) bytes[i] = Math.floor(Math.random() * 256);
  return toBase64Url(bytes);
}

export function createFixtureFetch(options: FixtureOptions = {}): FixtureFetchHandle {
  const { persist = true } = options;
  let currentScenario: FixtureScenario = options.scenario ?? 'normal';
  let state: FixtureState = loadState() ?? initialState();
  const sessionKey = 'avari.fixture.sessions.v1';
  const sessions = new Map<string, FixtureSession>();
  try {
    const saved = typeof sessionStorage !== 'undefined' ? sessionStorage.getItem(sessionKey) : null;
    if (saved) {
      const parsed = JSON.parse(saved) as Record<string, FixtureSession>;
      for (const [key, value] of Object.entries(parsed)) sessions.set(key, value);
    }
  } catch {
    // ignore
  }
  const saveSessions = () => {
    try {
      if (typeof sessionStorage === 'undefined') return;
      const data: Record<string, FixtureSession> = {};
      for (const [key, value] of sessions.entries()) data[key] = value;
      sessionStorage.setItem(sessionKey, JSON.stringify(data));
    } catch {
      // ignore
    }
  };
  const failedNodes = new Set<string>();
  if (currentScenario === 'node-b-down') failedNodes.add('node-b');
  if (currentScenario === 'all-down') {
    failedNodes.add('node-a');
    failedNodes.add('node-b');
  }
  const calls: FixtureController['calls'] = [];
  const latencies: Record<string, number> = { 'node-a': options.latency?.['node-a'] ?? 8, 'node-b': options.latency?.['node-b'] ?? 22 };

  function loadState(): FixtureState | null {
    if (!persist || typeof localStorage === 'undefined') return null;
    try {
      const raw = localStorage.getItem(storageKey());
      return raw ? (JSON.parse(raw) as FixtureState) : null;
    } catch {
      return null;
    }
  }

  function saveState(): void {
    if (!persist || typeof localStorage === 'undefined') return;
    try {
      localStorage.setItem(storageKey(), JSON.stringify(state));
    } catch {
      // ignore
    }
  }

  function nodeIdFromUrl(url: URL): string {
    if (url.hostname.startsWith('node-a')) return 'node-a';
    if (url.hostname.startsWith('node-b')) return 'node-b';
    return url.hostname.split('.')[0] ?? 'node-a';
  }

  function sessionFor(nodeId: string): FixtureSession | null {
    return sessions.get(nodeId) ?? null;
  }

  function anySession(): FixtureSession | null {
    for (const session of sessions.values()) return session;
    return null;
  }

  function requireMutationSession(req: Request, nodeId: string): FixtureSession | Response {
    const session = sessionFor(nodeId);
    if (!session) return errorResponse(401, 'reauthentication required');
    const csrf = req.headers.get('X-Avari-CSRF');
    if (!csrf || csrf !== session.csrf) return errorResponse(403, 'forbidden');
    return session;
  }

  function grantsFor(role: string, actorId: string): SessionGrant[] {
    const nowSec = Math.floor(Date.now() / 1000);
    const make = (grantId: string, action: string): SessionGrant => ({
      grant_id: grantId,
      token: `eyJhbGciOiJFZERTQSJ9.${toBase64Url(utf8(JSON.stringify({ typ: 'avari-grant-v3', cluster: FIXTURE_CLUSTER, grant_id: grantId, action, role })))}.fixture-signature`,
      action,
      role,
      not_before: nowSec - 3600,
      not_after: nowSec + 86400,
      trust_fresh: true,
    });
    if (role === 'web-admin' || role === 'desktop-admin') {
      return ADMIN_ACTIONS.map((action) => make(`grant-admin-${action.replaceAll(':', '-')}`, action));
    }
    return USER_ACTIONS.map((action) => make(`grant-${actorId}-${action.replaceAll(':', '-')}`, action));
  }

  function issueSession(nodeId: string, actorId: string, role: string): FixtureSession {
    const session: FixtureSession = { actorId, role, csrf: csrfToken(), grants: grantsFor(role, actorId), nodeId };
    sessions.set(nodeId, session);
    saveSessions();
    return session;
  }

  function sessionResponse(session: FixtureSession): Response {
    return jsonResponse({
      actor_id: session.actorId,
      role: session.role,
      csrf_token: session.csrf,
      node_id: session.nodeId,
      cluster: FIXTURE_CLUSTER,
      grants: session.grants,
    });
  }

  function parseBody(req: Request): Promise<any> {
    return req.json().catch(() => ({}));
  }

  function recordAudit(operationId: string, actorId: string, action: string, target: string, result: string, auditId: string): AuditEntry {
    const entry: AuditEntry = { id: auditId, operation_id: operationId, actor_id: actorId, action, target, result, at: iso() };
    state.audits.push(entry);
    return entry;
  }

  function actionAllowedByRole(role: string, action: string): boolean {
    if (role === 'web-admin' || role === 'desktop-admin') return ADMIN_ACTIONS.includes(action) || action === 'self:profile:read';
    return USER_ACTIONS.includes(action);
  }

  function parseCommand(body: any): { grant: string; command: any; payload: any } | null {
    if (!body || typeof body !== 'object') return null;
    const command = body.command;
    if (typeof body.grant !== 'string' || !body.grant || !command || typeof command !== 'object' || command.v !== 'avari-session-command-v1') return null;
    if (typeof body.payload !== 'object' || body.payload === null) return null;
    return { grant: body.grant, command, payload: body.payload };
  }

  function kindForAction(action: string): 'profile' | 'catalog' | 'admin' | 'self' {
    if (['create', 'critical:create', 'revoke', 'critical:revoke', 'rotate', 'critical:rotate', 'block', 'unblock'].includes(action)) return 'profile';
    if (action === 'user:write') return 'catalog';
    if (action === 'self:profile:create') return 'self';
    return 'admin';
  }

  function handleMutation(req: Request, nodeId: string, path: string, kind: 'profile' | 'catalog' | 'admin' | 'self'): Promise<Response> {
    return (async () => {
      const session = requireMutationSession(req, nodeId);
      if (session instanceof Response) return session;
      const rawBody = await parseBody(req);
      const parsed = parseCommand(rawBody);
      if (!parsed) return errorResponse(400, 'invalid session command');
      const { grant: grantToken, command, payload } = parsed;
      if (command.actor_id !== session.actorId || command.cluster !== FIXTURE_CLUSTER) return errorResponse(403, 'forbidden');
      const granted = session.grants.find((grant) => grant.grant_id === command.grant_id && grant.token === grantToken);
      if (!granted) return errorResponse(403, 'forbidden');
      if (await sha256Text(JSON.stringify(payload)) !== command.payload_sha256) return errorResponse(403, 'payload digest mismatch');
      if (!actionAllowedByRole(session.role, command.action)) return errorResponse(403, 'forbidden');
      if (!session.grants.some((grant) => grant.action === command.action || grant.action === '*')) return errorResponse(403, 'forbidden');
      if (currentScenario === 'forbidden' && command.action !== 'self:profile:create') return errorResponse(403, 'forbidden');
      if ((currentScenario === 'stale-trust') && CRITICAL_ACTIONS.has(command.action)) {
        return errorResponse(403, 'fresh trust required');
      }
      if (currentScenario === 'owner-unavailable' && kind === 'profile' && command.action !== 'create') {
        return errorResponse(503, 'owner temporarily unavailable');
      }
      if (currentScenario === 'conflict') {
        return errorResponse(409, 'operation ID conflict');
      }
      if (!/^[A-Za-z0-9_-]{1,128}$/.test(command.operation_id ?? '')) return errorResponse(400, 'invalid operation id');

      const bodyDigest = digest(rawBody);
      const existing = state.operations[command.operation_id];
      if (existing) {
        if (existing.bodyDigest !== bodyDigest) return errorResponse(409, 'operation ID conflict');
        return jsonResponse({ operation_id: existing.operationId, status: existing.status, audit_id: existing.auditId }, 202, {
          Location: `/api/v1/operations/${existing.operationId}${kind === 'catalog' ? '?kind=catalog' : ''}`,
        });
      }
      // Version check for profile operations.
      const targetProfile = state.profiles.find((profile) => profile.id === command.profile_id) ??
        state.profiles.find((profile) => profile.id === payload.profile_id);
      if (kind === 'profile' && command.action !== 'create' && targetProfile) {
        if (command.expected_version !== targetProfile.version) {
          const auditId = `audit-${randomId('x')}`;
          recordAudit(command.operation_id, session.actorId, command.action, targetProfile.id, 'Conflict', auditId);
          state.operations[command.operation_id] = {
            operationId: command.operation_id, nodeId, kind, action: command.action, targetId: targetProfile.id,
            ownerId: command.owner_id, expectedVersion: command.expected_version, status: 'Conflict', pollCount: 0,
            bodyDigest, auditId, createdAt: iso(),
          };
          saveState();
          return errorResponse(409, 'operation ID conflict');
        }
      }

      const auditId = `audit-${randomId('x')}`;
      const operation: FixtureOperation = {
        operationId: command.operation_id,
        nodeId,
        kind,
        action: command.action,
        targetId: command.profile_id,
        ownerId: command.owner_id,
        expectedVersion: command.expected_version,
        status: 'AcceptedLocally',
        pollCount: 0,
        bodyDigest,
        auditId,
        createdAt: iso(),
      };

      if (kind === 'profile') {
        if (command.action === 'create' || command.action === 'critical:create') {
          const profileId = payload.profile_id ?? command.profile_id ?? randomId('profile');
          const profile: Profile = {
            id: profileId,
            name: payload.name ?? 'Новый профиль',
            user_id: payload.user_id ?? 'user-alexey',
            user_name: payload.user_id === 'user-maria' ? 'Мария' : 'Алексей',
            owner_id: payload.owner_id ?? command.owner_id ?? nodeId,
            protocol: payload.protocol ?? 'AmneziaWG',
            route: payload.route === 'Double Hop' ? 'Double Hop' : 'Direct',
            status: 'Pending',
            version: 0,
            operation_id: command.operation_id,
            created_at: iso(),
            updated_at: iso(),
            server: payload.route === 'Double Hop' ? 'Entry A → Exit B' : 'Exit B · Финляндия',
            traffic: '—',
          };
          state.profiles.unshift(profile);
          operation.targetId = profileId;
          operation.result = { profile_id: profileId };
        } else if (targetProfile) {
          if (command.action === 'block' || command.action === 'unblock') {
            targetProfile.status = command.action === 'block' ? 'Blocked' : 'Applied';
          } else if (command.action === 'critical:rotate' || command.action === 'rotate') {
            targetProfile.status = 'Pending';
          } else if (command.action === 'revoke' || command.action === 'critical:revoke') {
            targetProfile.status = targetProfile.status === 'Applied' ? 'Pending' : targetProfile.status;
          }
          targetProfile.updated_at = iso();
          targetProfile.operation_id = command.operation_id;
          operation.result = { profile_id: targetProfile.id, version: targetProfile.version };
        }
      } else if (kind === 'catalog') {
        if (command.action === 'user:write') {
          const isCreate = command.profile_id === '-' || command.expected_version === 0;
          const isRename = !isCreate && typeof payload.name === 'string' && payload.name.length > 0;
          if (isCreate) {
            const user: CatalogUser = { id: `u-${randomId('usr')}`, name: payload.name ?? 'Пользователь', version: 1, role: 'Стандарт', status: 'Активен', profiles_count: 0 };
            state.users.push(user);
            operation.targetId = user.id;
            operation.result = { user_id: user.id, version: 1 };
          } else if (isRename) {
            const user = state.users.find((item) => item.id === command.profile_id);
            if (!user) return errorResponse(404, 'not found');
            if (user.version !== command.expected_version) return errorResponse(409, 'operation ID conflict');
            user.name = payload.name ?? user.name;
            user.version += 1;
            operation.targetId = user.id;
            operation.result = { user_id: user.id, version: user.version };
          } else {
            const index = state.users.findIndex((item) => item.id === command.profile_id);
            if (index < 0) return errorResponse(404, 'not found');
            const user = state.users[index]!;
            if (user.version !== command.expected_version) return errorResponse(409, 'operation ID conflict');
            state.users.splice(index, 1);
            operation.targetId = user.id;
            operation.result = { user_id: user.id, version: user.version };
          }
        }
      } else if (kind === 'admin') {
        applyAdminMutation(command, payload, operation);
      } else if (kind === 'self') {
        if (command.action === 'self:profile:create') {
          const profileId = payload.profile_id ?? command.profile_id ?? randomId('profile');
          const profile: Profile = {
            id: profileId,
            name: payload.name ?? 'Новый ключ',
            user_id: session.actorId,
            user_name: 'Алексей',
            owner_id: payload.owner_id ?? command.owner_id ?? nodeId,
            protocol: payload.protocol ?? 'AmneziaWG',
            route: payload.route === 'Double Hop' ? 'Double Hop' : 'Direct',
            status: 'Pending',
            version: 0,
            operation_id: command.operation_id,
            created_at: iso(),
            updated_at: iso(),
            server: payload.server_id === 'node-b' ? 'Exit B · Финляндия' : 'Exit A · Москва',
            traffic: '—',
          };
          state.profiles.unshift(profile);
          operation.targetId = profileId;
          operation.result = { profile_id: profileId };
        }
      }
      state.operations[command.operation_id] = operation;
      recordAudit(command.operation_id, session.actorId, command.action, String(operation.targetId ?? '-'), 'AcceptedLocally', auditId);
      saveState();
      return jsonResponse({ operation_id: command.operation_id, status: 'AcceptedLocally', audit_id: auditId }, 202, {
        Location: `/api/v1/operations/${command.operation_id}${kind === 'catalog' ? '?kind=catalog' : ''}`,
      });
    })();
  }

  function applyAdminMutation(command: any, payload: any, operation: FixtureOperation): void {
    switch (command.action) {
      case 'membership:write': {
        const index = state.memberships.findIndex((item) => (item.actor_id ?? item.node_id) === payload.subject);
        if (index >= 0) {
          const current = state.memberships[index]!;
          state.memberships[index] = { ...current, status: payload.status ?? current.status, role: payload.role || current.role, note: payload.note ?? current.note, updated_at: iso(), version: (current.version ?? 1) + 1 };
        } else {
          state.memberships.push({ actor_id: payload.subject, subject: payload.subject, role: payload.role || 'web-admin', status: payload.status ?? 'Pending', note: payload.note, updated_at: iso(), version: 1 });
        }
        operation.targetId = payload.subject;
        break;
      }
      case 'trust:checkpoint': {
        operation.result = { version: 1 };
        break;
      }
      case 'grant:issue': {
        const grant: SessionGrant = {
          grant_id: `grant-${randomId('g')}`, action: payload.action, role: payload.role, owner_id: payload.owner_id,
          profile_id: payload.profile_id, not_before: Math.floor(Date.now() / 1000), not_after: payload.not_after ?? Math.floor(Date.now() / 1000) + 86400, trust_fresh: true,
        };
        state.grants.push(grant);
        operation.targetId = grant.grant_id;
        break;
      }
      case 'grant:revoke': {
        const grant = state.grants.find((item) => item.grant_id === (payload.grant_id ?? command.profile_id));
        if (grant) grant.revoked = true;
        break;
      }
      case 'request:decide': {
        const request = state.requests.find((item) => item.id === command.profile_id);
        if (request) {
          request.status = payload.decision === 'approve' ? 'Approved' : 'Rejected';
          request.decided_at = iso();
          request.decided_by = 'admin-main';
          request.reason = payload.reason;
        }
        break;
      }
      case 'role:assign': {
        if (Array.isArray(payload.roles)) state.roles = { ...state.roles, roles: payload.roles, stale: false };
        break;
      }
      case 'node:write': {
        const existing = state.nodes.find((node) => node.id === payload.id);
        if (existing) {
          Object.assign(existing, {
            role: payload.role, address: payload.address, access: payload.access,
            protocols: payload.protocols ?? [], version: (existing.version ?? 1) + 1, status: 'Applied', error: undefined,
          });
        } else {
          state.nodes.push({
            id: payload.id, role: payload.role, address: payload.address, access: payload.access,
            protocols: payload.protocols ?? [], profiles: 0, online: false, api_rtt_ms: null,
            version: 1, status: 'Applied', error: 'ожидает проверки identity',
          });
        }
        break;
      }
      case 'cascade:write': {
        const cascade = state.cascades.find((item) => item.id === command.profile_id);
        if (cascade && (payload.name || payload.protocol || payload.policy || payload.exits)) {
          Object.assign(cascade, {
            name: payload.name ?? cascade.name,
            entry_id: payload.entry_id ?? cascade.entry_id,
            exit_id: payload.exit_id ?? cascade.exit_id,
            protocol: payload.protocol ?? cascade.protocol,
            mode: payload.mode === 'Direct' ? 'Direct' : 'Double Hop',
            version: (cascade.version ?? 1) + 1,
            policy_version: payload.policy?.version ?? cascade.policy_version ?? 1,
            policy: payload.policy ?? cascade.policy,
            last_switch_at: iso(),
          });
          if (Array.isArray(payload.exits)) {
            cascade.exits = payload.exits.map((exit: any) => ({
              id: exit.id, name: exit.id, priority: exit.priority,
              enabled: exit.enabled !== false,
              status: exit.id === cascade.exit_id ? 'Active' : 'Reserve',
            }));
          }
        } else if (!cascade && payload.name && payload.entry_id && payload.exit_id) {
          const id = command.profile_id && command.profile_id !== '-' ? command.profile_id : randomId('cascade');
          state.cascades.push({
            id, name: payload.name, entry_id: payload.entry_id, exit_id: payload.exit_id,
            protocol: payload.protocol ?? 'AmneziaWG', mode: payload.mode === 'Direct' ? 'Direct' : 'Double Hop',
            status: 'Active', profiles_count: 0, version: 1, policy_version: payload.policy?.version ?? 1,
            policy: payload.policy, last_switch_at: iso(),
            exits: (payload.exits ?? [{ id: payload.exit_id, priority: 1, enabled: true }]).map((exit: any) => ({
              id: exit.id, name: exit.id, priority: exit.priority,
              enabled: exit.enabled !== false,
              status: exit.id === payload.exit_id ? 'Active' : 'Reserve',
            })),
          });
        } else if (cascade) {
          cascade.exit_id = payload.exit_id;
          cascade.last_switch_at = iso();
          cascade.status = 'Active';
          cascade.version = (cascade.version ?? 1) + 1;
          const exit = state.nodes.find((node) => node.id === payload.exit_id);
          cascade.name = `Entry A → ${exit ? exit.address : payload.exit_id}`;
          cascade.exits = cascade.exits?.map((item) => ({
            ...item,
            status: item.id === payload.exit_id ? 'Active' : item.status === 'Active' ? 'Reserve' : item.status,
          }));
        }
        break;
      }
      case 'limit:write': {
        const userSpecific = typeof payload.user_id === 'string' && payload.user_id.length > 0;
        const subjectType: 'role' | 'user' = userSpecific ? 'user' : 'role';
        const subject = String(userSpecific ? payload.user_id : payload.role);
        const existing = state.limits.find((item) => item.subject_type === subjectType && item.subject === subject && item.limit_key === payload.limit_key);
        if (existing) {
          existing.value = payload.value;
          existing.version += 1;
          existing.updated_at = iso();
        } else {
          state.limits.push({
            subject_type: subjectType, subject, ...(userSpecific ? { user_id: subject } : { role: subject }),
            limit_key: payload.limit_key, value: payload.value, version: 1, updated_at: iso(),
          });
        }
        break;
      }
      case 'billing:adjust': {
        const topup = state.billing.topups.find((item) => item.id === command.profile_id);
        if (topup) {
          topup.status = payload.decision === 'approve' ? 'Approved' : 'Rejected';
          topup.decided_at = iso();
          topup.decided_by = 'admin-main';
          topup.reason = payload.reason;
          if (topup.status === 'Approved') state.billing.summary.balance += topup.amount;
        }
        break;
      }
      default:
        break;
    }
  }

  function pollOperation(operationId: string, kind: string | null): Response {
    const operation = state.operations[operationId];
    if (!operation) return errorResponse(404, 'operation not found');
    if (operation.kind === 'catalog' && kind !== 'catalog') return errorResponse(404, 'operation not found');
    if (operation.status === 'Conflict') {
      return errorResponse(409, 'operation ID conflict');
    }
    if (operation.status === 'Applied' || operation.status === 'Rejected') {
      return operationResponse(operation);
    }
    operation.pollCount += 1;
    if (operation.pollCount === 1) {
      operation.status = 'Applying';
    } else {
      operation.status = 'Applied';
      finalizeOperation(operation);
    }
    saveState();
    return operationResponse(operation);
  }

  function operationResponse(operation: FixtureOperation): Response {
    const body: Record<string, unknown> = {
      operation_id: operation.operationId,
      status: operation.status,
      audit_id: operation.auditId,
    };
    if (operation.result?.user_id) body.user_result = { user_id: operation.result.user_id, version: operation.result.version ?? 1 };
    if (operation.result) body.result = operation.result;
    if (operation.status === 'Rejected') return jsonResponse(body, 422);
    return jsonResponse(body, 200);
  }

  function finalizeOperation(operation: FixtureOperation): void {
    if (operation.kind === 'profile' || operation.kind === 'self') {
      const profile = state.profiles.find((item) => item.id === operation.targetId || item.id === operation.result?.profile_id);
      if (profile) {
        if (operation.action === 'revoke' || operation.action === 'critical:revoke') {
          profile.status = 'Revoked';
          profile.version += 1;
        } else if (operation.action === 'critical:rotate' || operation.action === 'rotate') {
          profile.status = 'Applied';
          profile.version += 1;
        } else if (operation.action === 'create' || operation.action === 'critical:create' || operation.action === 'self:profile:create') {
          profile.status = 'Applied';
          profile.version = 1;
        } else if (operation.action === 'block') {
          profile.status = 'Blocked';
          profile.version += 1;
        } else if (operation.action === 'unblock') {
          profile.status = 'Applied';
          profile.version += 1;
        }
        profile.updated_at = iso();
        operation.result = { ...operation.result, profile_id: profile.id, version: profile.version };
      }
    }
    if (operation.kind === 'catalog' && operation.result?.user_id) {
      const user = state.users.find((item) => item.id === operation.result?.user_id);
      if (user) operation.result = { ...operation.result, version: user.version };
    }
    recordAudit(operation.operationId, 'fixture', operation.action, String(operation.targetId ?? '-'), 'Applied', operation.auditId);
  }

  function ownProfiles(actorId: string): Profile[] {
    return state.profiles.filter((profile) => profile.user_id === actorId);
  }

  async function route(req: Request): Promise<Response> {
    const url = new URL(req.url);
    const nodeId = nodeIdFromUrl(url);
    const method = req.method.toUpperCase();
    const path = url.pathname;
    if (failedNodes.has(nodeId) && path !== '/api/v1/node') {
      throw new TypeError('Failed to fetch');
    }
    if (failedNodes.has(nodeId) && path === '/api/v1/node') {
      throw new TypeError('Failed to fetch');
    }
    if (latencies[nodeId]) await new Promise((resolve) => setTimeout(resolve, latencies[nodeId]));
    const session = sessionFor(nodeId);

    // Public routes
    if (method === 'GET' && path === '/api/v1/node') {
      return jsonResponse({ node_id: nodeId });
    }
    if (method === 'GET' && path === '/api/v1/discovery') {
      const envelope = signRegistryPayload({
        cluster: FIXTURE_CLUSTER,
        version: 2,
        expires: 4102444800,
        nodes: FIXTURE_NODES.map((node) => ({ ...node })),
      }, fixturePrivateKey);
      return jsonResponse(envelope);
    }
    if (method === 'POST' && path === '/api/v1/auth/password/login') {
      const body = await parseBody(req);
      let actorId = '';
      let role = '';
      if (body.login === 'admin@avari' || body.login === 'admin') {
        if (body.password !== 'admin-pass') return errorResponse(401, 'invalid credentials');
        actorId = 'admin-main';
        role = 'web-admin';
      } else if (body.login === 'user@avari' || body.login === 'alexey') {
        if (body.password !== 'user-pass') return errorResponse(401, 'invalid credentials');
        actorId = 'user-alexey';
        role = 'user';
      } else {
        return errorResponse(401, 'invalid credentials');
      }
      const issued = issueSession(nodeId, actorId, role);
      return jsonResponse({ actor_id: issued.actorId, role: issued.role, csrf_token: issued.csrf, node_id: nodeId, cluster: FIXTURE_CLUSTER });
    }
    if (method === 'POST' && path === '/api/v1/auth/tma') {
      const body = await parseBody(req);
      const initData = String(body.init_data ?? '');
      if (!initData) return errorResponse(400, 'invalid request');
      if (initData.includes('expired')) return errorResponse(401, 'expired init data');
      if (initData.includes('invalid') || initData.includes('tampered')) return errorResponse(403, 'forbidden');
      if (!initData.includes('synthetic') && !initData.includes('fixture') && !initData.includes('valid')) return errorResponse(403, 'forbidden');
      const issued = issueSession(nodeId, 'user-alexey', 'user');
      return jsonResponse({ actor_id: issued.actorId, role: issued.role, csrf_token: issued.csrf, node_id: nodeId, cluster: FIXTURE_CLUSTER });
    }
    if (method === 'POST' && path === '/api/v1/auth/passkey/login/options') {
      return errorResponse(404, 'passkey not configured');
    }
    if (method === 'POST' && path === '/api/v1/auth/passkey/login/verify') {
      return errorResponse(404, 'passkey not configured');
    }

    // Everything else requires a Node-local session.
    if (method === 'POST' && path === '/api/v1/auth/logout') {
      const checked = requireMutationSession(req, nodeId);
      if (checked instanceof Response) return checked;
      sessions.delete(nodeId);
      saveSessions();
      return new Response(null, { status: 204, headers: { 'Cache-Control': 'no-store' } });
    }
    if (method === 'GET' && path === '/api/v1/session') {
      if (!session) return errorResponse(401, 'reauthentication required');
      return sessionResponse(session);
    }
    if (method === 'GET' && path.startsWith('/api/v1/operations/') && path.endsWith('/session-probe')) {
      if (!session) return errorResponse(401, 'reauthentication required');
      return errorResponse(404, 'operation not found');
    }
    if (method === 'GET' && path === '/api/v1/operations/session-probe') {
      if (!session) return errorResponse(401, 'reauthentication required');
      return errorResponse(404, 'operation not found');
    }
    if (!session && !(path.includes('/config/') || path.endsWith('/config'))) {
      return errorResponse(401, 'reauthentication required');
    }

    // Session/auth reads
    if (method === 'GET' && path === '/api/v1/session') {
      return sessionResponse(session!);
    }

    // Operations status
    const opMatch = path.match(/^\/api\/v1\/operations\/([^/]+)$/);
    if (method === 'GET' && opMatch) {
      if (!session) return errorResponse(401, 'reauthentication required');
      return pollOperation(decodeURIComponent(opMatch[1]!), url.searchParams.get('kind'));
    }

    // Session commands (OpenAPI SessionCommandRequest: {grant, command, payload})
    if (method === 'POST' && path === '/api/v1/session/commands') {
      if (!session) return errorResponse(401, 'reauthentication required');
      const csrf = req.headers.get('X-Avari-CSRF');
      if (!csrf || csrf !== session.csrf) return errorResponse(403, 'forbidden');
      const probe = await req.clone().json().catch(() => null);
      const action = probe?.command?.action;
      if (typeof action !== 'string') return errorResponse(400, 'invalid session command');
      return handleMutation(req, nodeId, path, kindForAction(action));
    }

    // Profiles
    if (method === 'GET' && path === '/api/v1/profiles') {
      if (!session) return errorResponse(401, 'reauthentication required');
      if (session.role !== 'web-admin' && session.role !== 'desktop-admin') return errorResponse(403, 'forbidden');
      return jsonResponse({ owner_id: nodeId, stale: false, profiles: state.profiles, synced_at: iso(-30000) });
    }
    if (method === 'POST' && path === '/api/v1/profiles') {
      return handleMutation(req, nodeId, path, 'profile');
    }
    const profileMatch = path.match(/^\/api\/v1\/profiles\/([^/]+)(\/rotate)?$/);
    if (profileMatch && method !== 'GET') {
      if (method === 'DELETE' || method === 'PATCH' || (method === 'POST' && profileMatch[2])) {
        return handleMutation(req, nodeId, path, 'profile');
      }
    }

    // Direct Owner export (simulates independent Owner auth; requires any valid session)
    const challengeMatch = path.match(/^\/api\/v1\/profiles\/([^/]+)\/config\/challenge$/);
    if (method === 'POST' && challengeMatch) {
      if (currentScenario === 'owner-unavailable') return errorResponse(503, 'owner temporarily unavailable');
      if (!anySession()) return errorResponse(401, 'reauthentication required');
      const ownerHeader = req.headers.get('X-Avari-Owner');
      const profile = state.profiles.find((item) => item.id === decodeURIComponent(challengeMatch[1]!));
      if (!profile) return errorResponse(404, 'not found');
      if (ownerHeader !== nodeId) return errorResponse(421, 'wrong node');
      if (profile.owner_id !== ownerHeader) return errorResponse(421, 'wrong node');
      if (profile.status === 'Revoked' || profile.status === 'Blocked') return errorResponse(403, 'forbidden');
      return jsonResponse({ Nonce: randomId('nonce'), Version: Math.max(1, profile.version) });
    }
    const configMatch = path.match(/^\/api\/v1\/profiles\/([^/]+)\/config$/);
    if (method === 'GET' && configMatch) {
      if (currentScenario === 'owner-unavailable') return errorResponse(503, 'owner temporarily unavailable');
      if (!anySession()) return errorResponse(401, 'reauthentication required');
      const ownerHeader = req.headers.get('X-Avari-Owner');
      const profile = state.profiles.find((item) => item.id === decodeURIComponent(configMatch[1]!));
      if (!profile) return errorResponse(404, 'not found');
      if (ownerHeader !== nodeId || profile.owner_id !== ownerHeader) return errorResponse(421, 'wrong node');
      if (profile.status === 'Revoked' || profile.status === 'Blocked') return errorResponse(403, 'forbidden');
      if (!req.headers.get('X-Avari-Challenge')) return errorResponse(403, 'forbidden');
      const data = utf8(JSON.stringify({
        synthetic: true,
        profile_id: profile.id,
        protocol: profile.protocol,
        route: profile.route,
        owner_id: profile.owner_id,
        awg: { endpoint: '198.51.100.10:51820', address: '10.66.0.2/32' },
      }));
      const buffer = new ArrayBuffer(data.byteLength);
      new Uint8Array(buffer).set(data);
      return new Response(buffer, {
        status: 200,
        headers: { 'Content-Type': 'application/json', 'Cache-Control': 'no-store', 'X-Avari-Owner': nodeId },
      });
    }

    // Catalog users
    if (method === 'GET' && path === '/api/v1/users') {
      if (!session) return errorResponse(401, 'reauthentication required');
      if (session.role !== 'web-admin' && session.role !== 'desktop-admin') return errorResponse(403, 'forbidden');
      const limit = Number(url.searchParams.get('limit') ?? '50');
      const after = url.searchParams.get('after');
      let users = [...state.users].sort((a, b) => a.id.localeCompare(b.id));
      if (after) users = users.filter((user) => user.id > after);
      const page = users.slice(0, Math.min(Math.max(limit, 1), 100));
      const next = users.length > page.length ? page[page.length - 1]?.id : undefined;
      return jsonResponse({ owner_id: 'owner', catalog_epoch: 3, stale: false, users: page, next_after: next });
    }
    if ((method === 'POST' && path === '/api/v1/users') || (method === 'PATCH' && /^\/api\/v1\/users\/[^/]+$/.test(path)) || (method === 'DELETE' && /^\/api\/v1\/users\/[^/]+$/.test(path))) {
      return handleMutation(req, nodeId, path, 'catalog');
    }

    // Admin endpoints
    if (method === 'GET' && path === '/api/v1/membership') {
      if (!session) return errorResponse(401, 'reauthentication required');
      return jsonResponse({ memberships: state.memberships, stale: false });
    }
    if (method === 'POST' && path === '/api/v1/membership') return handleMutation(req, nodeId, path, 'admin');
    if (method === 'GET' && path === '/api/v1/trust') {
      const fresh = currentScenario !== 'stale-trust';
      const trust: TrustState = {
        cluster: FIXTURE_CLUSTER,
        fresh,
        checked_at: iso(-30000),
        valid_until: iso(fresh ? 270000 : -1000),
        checkpoint_version: 3,
        authority: 'authority-synthetic',
        stale_reason: fresh ? undefined : 'Свежесть доверия истекла (fixture stale-trust)',
      };
      return jsonResponse(trust);
    }
    if (method === 'POST' && path === '/api/v1/trust/checkpoint') return handleMutation(req, nodeId, path, 'admin');
    if (method === 'GET' && path === '/api/v1/grants') {
      const grants = session?.grants?.filter((grant) => grant.action !== '*') ?? state.grants;
      return jsonResponse({ grants });
    }
    if (method === 'POST' && path === '/api/v1/grants') return handleMutation(req, nodeId, path, 'admin');
    if (method === 'POST' && /^\/api\/v1\/grants\/[^/]+\/revoke$/.test(path)) return handleMutation(req, nodeId, path, 'admin');
    if (method === 'GET' && path === '/api/v1/requests') {
      if (!session) return errorResponse(401, 'reauthentication required');
      return jsonResponse({ requests: state.requests });
    }
    if (method === 'POST' && /^\/api\/v1\/requests\/[^/]+\/decide$/.test(path)) return handleMutation(req, nodeId, path, 'admin');
    if (method === 'GET' && path === '/api/v1/roles') {
      return jsonResponse(state.roles);
    }
    if (method === 'PUT' && path === '/api/v1/roles/matrix') return handleMutation(req, nodeId, path, 'admin');
    if (method === 'GET' && path === '/api/v1/limits') {
      if (!session) return errorResponse(401, 'reauthentication required');
      return jsonResponse({ limits: state.limits, stale: false });
    }
    if (method === 'PUT' && path === '/api/v1/limits') return handleMutation(req, nodeId, path, 'admin');
    if (method === 'GET' && path === '/api/v1/nodes') {
      const nodes = state.nodes.map((node) => {
        const base = { status: 'Applied', version: 1, ...node };
        if (node.id === 'node-a') return { ...base, online: !failedNodes.has('node-a'), api_rtt_ms: failedNodes.has('node-a') ? null : 18 };
        if (node.id === 'node-b') return { ...base, online: !failedNodes.has('node-b'), api_rtt_ms: failedNodes.has('node-b') ? null : 26 };
        return base;
      });
      return jsonResponse({ nodes });
    }
    if (method === 'POST' && path === '/api/v1/nodes') return handleMutation(req, nodeId, path, 'admin');
    if (method === 'GET' && path === '/api/v1/cascades') {
      return jsonResponse({ cascades: state.cascades });
    }
    if ((method === 'POST' || method === 'PUT') && path === '/api/v1/cascades') return handleMutation(req, nodeId, path, 'admin');
    if (method === 'POST' && /^\/api\/v1\/cascades\/[^/]+\/switch$/.test(path)) return handleMutation(req, nodeId, path, 'admin');
    if (method === 'GET' && path === '/api/v1/billing') {
      return jsonResponse(state.billing);
    }
    if (method === 'POST' && /^\/api\/v1\/billing\/topups\/[^/]+\/decide$/.test(path)) return handleMutation(req, nodeId, path, 'admin');
    if (method === 'GET' && path === '/api/v1/monitoring/overview') {
      const collectorDown = currentScenario === 'collector-unavailable';
      const overview: MonitoringOverview = {
        ...state.monitoring,
        collected_at: iso(-60000),
        stale: collectorDown,
        partial: collectorDown,
        collector_available: !collectorDown,
        collector_error: collectorDown ? 'Collector недоступен; показаны последние сохранённые наблюдения' : undefined,
        sources: collectorDown
          ? state.monitoring.sources.map((source) => source.id === 'external' ? { ...source, status: 'unavailable', error: 'Collector недоступен' } : source)
          : state.monitoring.sources,
      };
      return jsonResponse(overview);
    }
    if (method === 'GET' && path === '/api/v1/audit') {
      const operationId = url.searchParams.get('operation_id');
      const entries = operationId ? state.audits.filter((entry) => entry.operation_id === operationId) : state.audits.slice(-100);
      return jsonResponse({ entries, audit_id: entries[entries.length - 1]?.id });
    }

    // Self resources
    if (method === 'GET' && path === '/api/v1/self/profiles') {
      if (!session) return errorResponse(401, 'reauthentication required');
      return jsonResponse({ owner_id: nodeId, stale: false, profiles: ownProfiles(session.actorId), synced_at: iso(-30000) });
    }
    if (method === 'POST' && path === '/api/v1/self/profiles') {
      return handleMutation(req, nodeId, path, 'self');
    }
    const selfProfileMatch = path.match(/^\/api\/v1\/self\/profiles\/([^/]+)$/);
    if (method === 'GET' && selfProfileMatch) {
      if (!session) return errorResponse(401, 'reauthentication required');
      const profile = state.profiles.find((item) => item.id === decodeURIComponent(selfProfileMatch[1]!));
      if (!profile) return errorResponse(404, 'not found');
      if (profile.user_id !== session.actorId) return errorResponse(403, 'forbidden');
      return jsonResponse(profile);
    }
    if (method === 'GET' && path === '/api/v1/self/limits') {
      if (!session) return errorResponse(401, 'reauthentication required');
      const limits = state.limits
        .filter((item) => (item.subject_type === 'user' && item.subject === session.actorId) || (item.subject_type === 'role' && item.subject === session.role))
        .map((item) => ({ ...item, ...(item.limit_key === 'profiles' || item.limit_key === 'keys' ? { used: ownProfiles(session.actorId).filter((profile) => profile.status !== 'Revoked').length } : {}) }));
      return jsonResponse({ limits, stale: false });
    }
    if (method === 'GET' && path === '/api/v1/self/availability') {
      if (!session) return errorResponse(401, 'reauthentication required');
      const availability: OwnAvailability = {
        checked_at: iso(-30000),
        stale: false,
        servers: [
          { id: 'node-a', name: 'Entry A', country: 'Финляндия', exit: 'Direct', status: 'Available', at: iso(-30000), source: 'Local Probe' },
          { id: 'node-b', name: 'Exit B', country: 'Финляндия', exit: 'Entry A → Exit B', status: 'Available', at: iso(-30000), source: 'Remote Probe' },
          { id: 'node-c', name: 'Exit C', country: 'Германия', exit: 'Entry A → Exit C', status: 'Unavailable', at: iso(-300000), source: 'External Probe', reason: 'Нет ответа' },
        ],
      };
      return jsonResponse(availability);
    }

    return errorResponse(404, 'not found');
  }

  const fixtureFetch: FetchLike = async (input, init) => {
    const request = new Request(typeof input === 'string' ? input : input.toString(), init);
    let response: Response;
    try {
      response = await route(request);
    } catch (error) {
      if (error instanceof TypeError) {
        calls.push({ method: request.method, url: request.url, status: 0 });
        throw error;
      }
      calls.push({ method: request.method, url: request.url, status: 500 });
      throw error;
    }
    calls.push({ method: request.method, url: request.url, status: response.status });
    return response;
  };

  const controller: FixtureController = {
    calls,
    failNode(nodeId: string, failed: boolean) {
      if (failed) failedNodes.add(nodeId);
      else failedNodes.delete(nodeId);
    },
    setScenario(scenario: FixtureScenario) {
      currentScenario = scenario;
    },
    scenario() {
      return currentScenario;
    },
    state() {
      return state;
    },
    reset() {
      state = initialState();
      sessions.clear();
      saveSessions();
      failedNodes.clear();
      calls.length = 0;
      if (persist && typeof localStorage !== 'undefined') {
        try { localStorage.removeItem(storageKey()); } catch { /* ignore */ }
      }
    },
  };

  return { fetch: fixtureFetch, controller };
}
