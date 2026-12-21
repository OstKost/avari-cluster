import * as ed from '@noble/ed25519';
import { sha512 } from '@noble/hashes/sha512';
import { toBase64Url, utf8, bytesToHex, hexToBytes, canonicalJson } from '../encoding';
import { signRegistryPayload } from '../registry';
import type { FetchLike } from '../http';
import type {
  AccessRequest,
  AuditEntry,
  BillingAdminOverview,
  BillingAuditEntry,
  BillingPayment,
  BillingSettings,
  BillingStatus,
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
  'audit:read', 'operation:read', 'billing:read', 'billing:adjust', 'billing:review', 'billing:configure', 'limit:read', 'limit:write',
];
const USER_ACTIONS = [
  'self:profile:read', 'self:profile:create', 'self:profile:export',
  'self:limit:read', 'self:balance:read', 'self:billing:pay', 'self:billing:snooze', 'operation:read', 'profile:read',
];
const CRITICAL_ACTIONS = new Set([
  'critical:create', 'critical:rotate', 'critical:export', 'critical:revoke',
  'node:write', 'cascade:write', 'request:decide', 'membership:write', 'trust:checkpoint',
  'grant:issue', 'grant:revoke', 'role:assign', 'billing:adjust', 'billing:review', 'billing:configure', 'limit:write',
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
  result?: { user_id?: string; version?: number; profile_id?: string; payment_id?: number };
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
  billing: {
    settings: BillingSettings;
    payments: BillingPayment[];
    paidUntil: Record<string, string>;
    snoozedUntil: Record<string, string>;
    nextPaymentId: number;
  };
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
      settings: {
        currency: 'RUB',
        recommended_amount_kopecks: 20000,
        period_days: 30,
        requisites: {
          sbp_phone: '+7 (900) 000-00-00',
          sbp_bank: 'Т-Банк',
          payment_note: 'Переведите сумму взноса и отправьте подтверждение оплаты.',
        },
        updated_at: iso(-86400000),
        updated_by: 'admin-main',
      },
      payments: [
        {
          id: 3, operation_id: 'fixture-pay-3', owner_id: 'node-a', actor_id: 'user-alexey', submitted_by: 'user-alexey',
          source: 'user', amount_kopecks: 20000, currency: 'RUB', period_days: 30, status: 'confirmed',
          note: 'Взнос за прошлый период', created_at: iso(-86400000 * 5), reviewed_at: iso(-86400000 * 4),
          reviewed_by: 'admin-main', rejection_reason: '', period_start: iso(-86400000 * 5), period_end: iso(86400000 * 25),
        },
        {
          id: 2, operation_id: 'fixture-pay-2', owner_id: 'node-a', actor_id: 'user-maria', submitted_by: 'user-maria',
          source: 'user', amount_kopecks: 20000, currency: 'RUB', period_days: 30, status: 'pending',
          note: 'Оплата за месяц', created_at: iso(-2400000), reviewed_at: null,
          reviewed_by: '', rejection_reason: '', period_start: null, period_end: null,
        },
        {
          id: 4, operation_id: 'fixture-pay-4', owner_id: 'node-a', actor_id: 'user-ilya', submitted_by: 'user-ilya',
          source: 'user', amount_kopecks: 20000, currency: 'RUB', period_days: 30, status: 'pending',
          note: 'Повторная оплата', created_at: iso(-3600000), reviewed_at: null,
          reviewed_by: '', rejection_reason: '', period_start: null, period_end: null,
        },
        {
          id: 1, operation_id: 'fixture-pay-1', owner_id: 'node-a', actor_id: 'user-ilya', submitted_by: 'user-ilya',
          source: 'user', amount_kopecks: 15000, currency: 'RUB', period_days: 30, status: 'rejected',
          note: 'Оплата переводом', created_at: iso(-86400000 * 2), reviewed_at: iso(-86400000),
          reviewed_by: 'admin-main', rejection_reason: 'Сумма не совпадает с переводом', period_start: null, period_end: null,
        },
      ],
      paidUntil: {
        'user-alexey': iso(-86400000 * 2),
        'user-maria': iso(86400000 * 10),
      },
      snoozedUntil: {},
      nextPaymentId: 5,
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
    if (action === 'self:profile:create' || action === 'self:billing:pay' || action === 'self:billing:snooze') return 'self';
    return 'admin';
  }

  function isBillingAction(action: string): boolean {
    return ['billing:review', 'billing:adjust', 'billing:configure', 'self:billing:pay', 'self:billing:snooze'].includes(action);
  }

  function billingPaymentsFor(actorId: string): BillingPayment[] {
    return state.billing.payments.filter((payment) => payment.actor_id === actorId).sort((a, b) => b.id - a.id);
  }

  function billingStatusFor(actorId: string, nodeId: string): BillingStatus {
    const settings = state.billing.settings;
    const history = billingPaymentsFor(actorId);
    const now = Date.now();
    const paidUntil = state.billing.paidUntil[actorId] ? new Date(state.billing.paidUntil[actorId]!) : null;
    const snoozedUntil = state.billing.snoozedUntil[actorId] ? new Date(state.billing.snoozedUntil[actorId]!) : null;
    const nextDue = paidUntil ?? new Date(now);
    const daysRemaining = nextDue.getTime() > now ? Math.ceil((nextDue.getTime() - now) / 86400000) : 0;
    const activeSnooze = snoozedUntil && snoozedUntil.getTime() > now ? snoozedUntil : null;
    const hasPending = history.some((payment) => payment.status === 'pending');
    const lastConfirmed = history.find((payment) => payment.status === 'confirmed');
    let status: BillingStatus['status'] = 'paid';
    let isDue = false;
    if (hasPending) {
      status = 'pending';
    } else if (nextDue.getTime() <= now) {
      if (activeSnooze) {
        status = 'snoozed';
      } else {
        status = 'due';
        isDue = true;
      }
    }
    return {
      owner_id: nodeId,
      actor_id: actorId,
      status,
      is_due: isDue,
      currency: settings.currency,
      recommended_amount_kopecks: settings.recommended_amount_kopecks,
      period_days: settings.period_days,
      next_due_at: nextDue.toISOString(),
      days_remaining: daysRemaining,
      last_paid_at: lastConfirmed ? (lastConfirmed.reviewed_at ?? lastConfirmed.created_at) : null,
      snoozed_until: activeSnooze ? activeSnooze.toISOString() : null,
      requisites: { ...settings.requisites },
      history,
      checked_at: new Date(now).toISOString(),
    };
  }

  function billingAdminOverview(nodeId: string): BillingAdminOverview {
    const settings = state.billing.settings;
    const payments = [...state.billing.payments].sort((a, b) => b.id - a.id);
    const pending = payments.filter((payment) => payment.status === 'pending');
    const confirmed = payments.filter((payment) => payment.status === 'confirmed');
    const rejected = payments.filter((payment) => payment.status === 'rejected');
    return {
      owner_id: nodeId,
      summary: {
        balance: 0,
        currency: settings.currency,
        breakdown: [],
        collected_kopecks: confirmed.reduce((sum, payment) => sum + payment.amount_kopecks, 0),
        pending_count: pending.length,
        confirmed_count: confirmed.length,
        rejected_count: rejected.length,
        total_payments: payments.length,
        users_with_pending: new Set(pending.map((payment) => payment.actor_id)).size,
        recommended_amount_kopecks: settings.recommended_amount_kopecks,
        period_days: settings.period_days,
      },
      topups: [],
      payments,
      settings: { ...settings, requisites: { ...settings.requisites } },
    };
  }

  function billingAuditEntries(): BillingAuditEntry[] {
    return state.audits
      .filter((entry) => entry.action.startsWith('billing:') || entry.action.startsWith('self:billing:'))
      .slice(-100)
      .map((entry, index) => ({
        id: index + 1,
        at: entry.at,
        actor_id: entry.actor_id,
        action: entry.action,
        payment_id: null,
        outcome: entry.result === 'Applied' ? 'Allowed' : entry.result,
        detail: entry.target ? `target=${entry.target}` : '',
      }));
  }

  function applyBillingMutation(
    session: FixtureSession,
    nodeId: string,
    action: string,
    payload: any,
  ): { error?: Response; paymentId?: number; targetId?: string } {
    const settings = state.billing.settings;
    const now = new Date();
    const nowIso = now.toISOString();
    const startOf = (actorId: string): Date => {
      const current = state.billing.paidUntil[actorId] ? new Date(state.billing.paidUntil[actorId]!) : null;
      return current && current.getTime() > now.getTime() ? current : now;
    };
    switch (action) {
      case 'self:billing:pay': {
        const amount = payload.amount_kopecks;
        if (!Number.isSafeInteger(amount) || amount <= 0 || amount > 100_000_000 || typeof payload.note !== 'string') {
          return { error: errorResponse(400, 'invalid billing payload') };
        }
        if (state.billing.payments.some((payment) => payment.actor_id === session.actorId && payment.status === 'pending')) {
          return { error: errorResponse(409, 'pending payment already exists') };
        }
        const id = state.billing.nextPaymentId++;
        const payment: BillingPayment = {
          id, operation_id: '', owner_id: nodeId, actor_id: session.actorId, submitted_by: session.actorId,
          source: 'user', amount_kopecks: amount, currency: settings.currency, period_days: settings.period_days,
          status: 'pending', note: payload.note.trim(), created_at: nowIso, reviewed_at: null,
          reviewed_by: '', rejection_reason: '', period_start: null, period_end: null,
        };
        state.billing.payments.unshift(payment);
        return { paymentId: id, targetId: String(id) };
      }
      case 'self:billing:snooze': {
        const days = payload.days;
        if (!Number.isSafeInteger(days) || days < 1 || days > 30) {
          return { error: errorResponse(400, 'invalid billing payload') };
        }
        state.billing.snoozedUntil[session.actorId] = new Date(now.getTime() + days * 86400000).toISOString();
        return { targetId: session.actorId };
      }
      case 'billing:review': {
        const payment = state.billing.payments.find((item) => item.id === payload.payment_id);
        if (!payment) return { error: errorResponse(404, 'payment not found') };
        if (payment.status !== 'pending') return { error: errorResponse(409, 'payment already reviewed') };
        if (payload.decision === 'confirm') {
          if (typeof payload.reason !== 'string' || payload.reason.trim() !== '') {
            return { error: errorResponse(400, 'invalid billing payload') };
          }
          const start = startOf(payment.actor_id);
          const end = new Date(start.getTime() + payment.period_days * 86400000);
          payment.status = 'confirmed';
          payment.reviewed_at = nowIso;
          payment.reviewed_by = session.actorId;
          payment.rejection_reason = '';
          payment.period_start = start.toISOString();
          payment.period_end = end.toISOString();
          state.billing.paidUntil[payment.actor_id] = end.toISOString();
          delete state.billing.snoozedUntil[payment.actor_id];
          return { paymentId: payment.id, targetId: String(payment.id) };
        }
        if (payload.decision === 'reject') {
          const reason = typeof payload.reason === 'string' ? payload.reason.trim() : '';
          if (!reason) return { error: errorResponse(400, 'invalid billing payload') };
          payment.status = 'rejected';
          payment.reviewed_at = nowIso;
          payment.reviewed_by = session.actorId;
          payment.rejection_reason = reason;
          payment.period_start = null;
          payment.period_end = null;
          return { paymentId: payment.id, targetId: String(payment.id) };
        }
        return { error: errorResponse(400, 'invalid billing payload') };
      }
      case 'billing:adjust': {
        const actorId = typeof payload.actor_id === 'string' ? payload.actor_id : '';
        const amount = payload.amount_kopecks;
        const periodDays = payload.period_days;
        if (!actorId || !Number.isSafeInteger(amount) || amount <= 0 || amount > 100_000_000 ||
          typeof payload.note !== 'string' || !Number.isSafeInteger(periodDays) || periodDays < 0 || periodDays > 365) {
          return { error: errorResponse(400, 'invalid billing payload') };
        }
        const days = periodDays === 0 ? settings.period_days : periodDays;
        const start = startOf(actorId);
        const end = new Date(start.getTime() + days * 86400000);
        const id = state.billing.nextPaymentId++;
        const payment: BillingPayment = {
          id, operation_id: '', owner_id: nodeId, actor_id: actorId, submitted_by: session.actorId,
          source: 'admin', amount_kopecks: amount, currency: settings.currency, period_days: days,
          status: 'confirmed', note: payload.note.trim(), created_at: nowIso, reviewed_at: nowIso,
          reviewed_by: session.actorId, rejection_reason: '', period_start: start.toISOString(), period_end: end.toISOString(),
        };
        state.billing.payments.unshift(payment);
        state.billing.paidUntil[actorId] = end.toISOString();
        delete state.billing.snoozedUntil[actorId];
        return { paymentId: id, targetId: String(id) };
      }
      case 'billing:configure': {
        if (typeof payload.currency !== 'string' || !/^[A-Z]{3}$/.test(payload.currency) ||
          !Number.isSafeInteger(payload.recommended_amount_kopecks) || payload.recommended_amount_kopecks <= 0 || payload.recommended_amount_kopecks > 100_000_000 ||
          !Number.isSafeInteger(payload.period_days) || payload.period_days < 1 || payload.period_days > 365 ||
          typeof payload.sbp_phone !== 'string' || typeof payload.sbp_bank !== 'string' || typeof payload.payment_note !== 'string') {
          return { error: errorResponse(400, 'invalid billing payload') };
        }
        state.billing.settings = {
          currency: payload.currency,
          recommended_amount_kopecks: payload.recommended_amount_kopecks,
          period_days: payload.period_days,
          requisites: {
            sbp_phone: payload.sbp_phone.trim(),
            sbp_bank: payload.sbp_bank.trim(),
            payment_note: payload.payment_note.trim(),
          },
          updated_at: nowIso,
          updated_by: session.actorId,
        };
        return { targetId: 'settings' };
      }
      default:
        return { error: errorResponse(400, 'invalid billing payload') };
    }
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
        const replayBody: Record<string, unknown> = { operation_id: existing.operationId, status: existing.status, audit_id: existing.auditId };
        if (existing.result?.payment_id) replayBody.payment_id = existing.result.payment_id;
        if (isBillingAction(command.action)) return jsonResponse(replayBody, 200);
        return jsonResponse(replayBody, 202, {
          Location: `/api/v1/operations/${existing.operationId}${kind === 'catalog' ? '?kind=catalog' : ''}`,
        });
      }
      if (isBillingAction(command.action)) {
        const applied = applyBillingMutation(session, nodeId, command.action, payload);
        if (applied.error) return applied.error;
        const auditId = `audit-${randomId('x')}`;
        const operation: FixtureOperation = {
          operationId: command.operation_id, nodeId, kind, action: command.action,
          targetId: applied.targetId ?? command.profile_id, ownerId: command.owner_id,
          expectedVersion: command.expected_version, status: 'Applied', pollCount: 0,
          bodyDigest, auditId, createdAt: iso(),
          result: applied.paymentId ? { payment_id: applied.paymentId } : undefined,
        };
        state.operations[command.operation_id] = operation;
        recordAudit(command.operation_id, session.actorId, command.action, String(operation.targetId ?? '-'), 'Applied', auditId);
        saveState();
        const body: Record<string, unknown> = { operation_id: command.operation_id, status: 'Applied', audit_id: auditId };
        if (applied.paymentId) body.payment_id = applied.paymentId;
        return jsonResponse(body, 200);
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
      if (!session) return errorResponse(401, 'reauthentication required');
      if (session.role !== 'web-admin' && session.role !== 'desktop-admin') return errorResponse(403, 'forbidden');
      if (!session.grants.some((grant) => grant.action === 'billing:read' || grant.action === '*')) return errorResponse(403, 'forbidden');
      return jsonResponse(billingAdminOverview(nodeId));
    }
    if (method === 'GET' && path === '/api/v1/billing/audit') {
      if (!session) return errorResponse(401, 'reauthentication required');
      if (session.role !== 'web-admin' && session.role !== 'desktop-admin') return errorResponse(403, 'forbidden');
      if (!session.grants.some((grant) => grant.action === 'billing:read' || grant.action === '*')) return errorResponse(403, 'forbidden');
      return jsonResponse({ owner_id: nodeId, entries: billingAuditEntries() });
    }
    const billingPaymentMatch = path.match(/^\/api\/v1\/billing\/payments\/([^/]+)$/);
    if (method === 'GET' && billingPaymentMatch) {
      if (!session) return errorResponse(401, 'reauthentication required');
      const id = Number(decodeURIComponent(billingPaymentMatch[1]!));
      if (!Number.isSafeInteger(id) || id <= 0) return errorResponse(400, 'invalid request');
      const payment = state.billing.payments.find((item) => item.id === id);
      if (!payment) return errorResponse(404, 'payment not found');
      const admin = session.role === 'web-admin' || session.role === 'desktop-admin';
      if (admin) {
        if (!session.grants.some((grant) => grant.action === 'billing:read' || grant.action === '*')) return errorResponse(403, 'forbidden');
      } else {
        if (!session.grants.some((grant) => grant.action === 'self:balance:read' || grant.action === '*')) return errorResponse(403, 'forbidden');
        if (payment.actor_id !== session.actorId) return errorResponse(403, 'forbidden');
      }
      return jsonResponse(payment);
    }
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
    if (method === 'GET' && path === '/api/v1/self/billing') {
      if (!session) return errorResponse(401, 'reauthentication required');
      if (session.role !== 'user') return errorResponse(403, 'forbidden');
      if (!session.grants.some((grant) => grant.action === 'self:balance:read' || grant.action === '*')) return errorResponse(403, 'forbidden');
      return jsonResponse(billingStatusFor(session.actorId, nodeId));
    }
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
