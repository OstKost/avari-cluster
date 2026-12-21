export interface RegistryNode {
  id: string;
  url: string;
}

export interface RegistryPayload {
  cluster: string;
  version: number;
  expires: number;
  nodes: RegistryNode[];
  revoked?: string[];
}

export interface SignedEnvelope {
  payload: string;
  signature: string;
}

export interface NodeProbeResult {
  id: string;
  url: string;
  ok: boolean;
  rttMs?: number;
  nodeId?: string;
  error?: string;
}

export type ConnectionState =
  | 'selecting'
  | 'connected'
  | 'connection-lost'
  | 'switch-offered'
  | 'reconnecting'
  | 'offline';

export interface NodeSwitchResult {
  ok: boolean;
  nodeId: string;
  session: 'accepted' | 'reauth-required' | 'forbidden' | 'unchecked';
  error?: string;
}

export interface SessionGrant {
  grant_id: string;
  /** Compact authority-signed JWS avari-grant-v3, if delivered by the server/config. */
  token?: string;
  action: string;
  role: string;
  owner_id?: string;
  profile_id?: string;
  not_before?: number;
  not_after?: number;
  revoked?: boolean;
  trust_fresh?: boolean;
}

export type SessionRole = 'web-admin' | 'desktop-admin' | 'user' | string;

export interface SessionIssued {
  actor_id: string;
  role: SessionRole;
  csrf_token: string;
  node_id?: string;
  cluster?: string;
}

export interface SessionState {
  actorId: string;
  role: SessionRole;
  csrfToken: string;
  nodeId: string;
  cluster: string;
  grants: SessionGrant[];
  authenticated: boolean;
  /** Login used for password/passkey step-up; never the password itself. */
  login?: string;
  passkey_enrolled?: boolean;
}

export interface SessionInfoResponse {
  actor_id: string;
  role: SessionRole;
  csrf_token?: string;
  node_id?: string;
  cluster?: string;
  grants?: SessionGrant[];
}

export type OperationStatus =
  | 'Draft'
  | 'Submitting'
  | 'AcceptedLocally'
  | 'Applying'
  | 'Applied'
  | 'Failed'
  | 'Conflict'
  | 'Rejected'
  | 'AuthRequired'
  | 'Forbidden'
  | 'StaleTrust'
  | 'Unknown'
  | 'Offline'
  | 'NotFound';

export interface OperationResponse {
  operation_id: string;
  status: 'AcceptedLocally' | 'Applying' | 'Applied' | 'Failed' | 'Conflict' | 'Rejected';
  user_result?: { user_id: string; version: number };
  result?: Record<string, unknown>;
  audit_id?: string;
  error?: string;
}

export interface StoredRequest {
  method: string;
  path: string;
  body?: Record<string, unknown>;
}

export interface OperationRecord {
  operationId: string;
  cluster: string;
  kind: 'profile' | 'catalog' | 'admin' | 'self';
  action: string;
  title: string;
  targetId?: string;
  ownerId?: string;
  expectedVersion?: number;
  status: OperationStatus;
  createdAt: string;
  updatedAt: string;
  lastNodeId?: string;
  httpStatus?: number;
  auditId?: string;
  result?: { profileId?: string; version?: number; userId?: string };
  serverResult?: Record<string, unknown>;
  error?: string;
  request?: StoredRequest;
}

export interface DraftRecord {
  id: string;
  cluster: string;
  kind: 'profile' | 'catalog' | 'admin' | 'self';
  action: string;
  operationId?: string;
  payload: Record<string, unknown>;
  updatedAt: string;
}

export interface AuditEntry {
  id: string;
  operation_id: string;
  actor_id: string;
  action: string;
  target: string;
  result: string;
  at: string;
  detail?: string;
}

export interface Profile {
  id: string;
  name: string;
  user_id?: string;
  user_name?: string;
  owner_id: string;
  protocol: string;
  route: 'Direct' | 'Double Hop';
  status: 'Applied' | 'Pending' | 'Conflict' | 'Failed' | 'Revoked' | 'Blocked' | 'Draft';
  version: number;
  operation_id?: string;
  created_at?: string;
  updated_at?: string;
  last_activity?: string;
  traffic?: string;
  server?: string;
  stale?: boolean;
}

export interface ProfileListResponse {
  owner_id?: string;
  stale: boolean;
  profiles: Profile[];
  synced_at?: string;
}

export interface CatalogUser {
  id: string;
  name: string;
  version: number;
  role?: string;
  status?: string;
  profiles_count?: number;
  username?: string;
}

export interface UserPageResponse {
  owner_id: string;
  catalog_epoch: number;
  stale: boolean;
  users: CatalogUser[];
  next_after?: string;
}

export interface MembershipRecord {
  node_id?: string;
  actor_id?: string;
  subject: string;
  role?: string;
  status: 'Active' | 'Pending' | 'Revoked' | 'Expired';
  key_fingerprint?: string;
  note?: string;
  version?: number;
  updated_at?: string;
  expires_at?: string;
  last_seen?: string;
}

export interface TrustState {
  cluster: string;
  fresh: boolean;
  checked_at: string;
  valid_until: string;
  checkpoint_version?: number;
  authority?: string;
  stale_reason?: string;
  grants?: SessionGrant[];
}

export interface AccessRequest {
  id: string;
  subject: string;
  username?: string;
  kind: string;
  status: 'New' | 'Approved' | 'Rejected';
  created_at: string;
  decided_at?: string;
  decided_by?: string;
  reason?: string;
  requested_role?: string;
}

export interface RoleDefinition {
  id: string;
  name: string;
  description?: string;
  servers: string[];
  limits?: Record<string, number | string | boolean>;
}

export interface RoleMatrix {
  roles: RoleDefinition[];
  servers: { id: string; name: string; exclusive?: boolean; free?: boolean }[];
  stale?: boolean;
}

export interface NodeInfo {
  id: string;
  role: 'Entry' | 'Exit' | 'Owner' | string;
  address: string;
  access: 'public' | 'exclusive' | 'admin';
  protocols: string[];
  profiles: number;
  online: boolean;
  api_rtt_ms?: number | null;
  status?: string;
  version?: number;
  error?: string;
}

export interface CascadePolicyRule {
  kind: 'domain' | 'domain-suffix' | 'ip-cidr' | 'cidr' | 'port' | 'transport';
  value: string;
  action: 'Direct' | 'Cascade';
}

export interface CascadePolicy {
  version: number;
  rules: CascadePolicyRule[];
}

export interface CascadeExit {
  id: string;
  name: string;
  priority?: number;
  enabled?: boolean;
  status: string;
}

export interface CascadeInfo {
  id: string;
  name: string;
  entry_id: string;
  exit_id: string;
  protocol: string;
  mode: 'Direct' | 'Double Hop';
  status: 'Active' | 'Reserve' | 'Unavailable' | 'Pending';
  profiles_count: number;
  last_switch_at?: string;
  version?: number;
  policy_version?: number;
  policy?: CascadePolicy;
  exits?: CascadeExit[];
}

export interface LimitRecord {
  subject_type: 'role' | 'user';
  subject: string;
  role?: string;
  user_id?: string;
  limit_key: string;
  value: number;
  version: number;
  updated_at?: string;
  used?: number;
}

export interface BillingSummary {
  balance: number;
  currency: string;
  next_charge_at?: string;
  next_charge_amount?: number;
  breakdown?: { label: string; percent: number; amount: number }[];
}

export interface TopupRequest {
  id: string;
  actor_id: string;
  amount: number;
  status: 'Pending' | 'Approved' | 'Rejected';
  created_at: string;
  decided_at?: string;
  decided_by?: string;
  reason?: string;
  operation_id?: string;
}

export interface MonitoringCheck {
  id: string;
  source: 'Local' | 'Remote' | 'External' | 'Entry' | 'Datapath' | string;
  kind: string;
  target: string;
  path?: string;
  protocol?: string;
  result: 'ok' | 'failed' | 'unknown' | 'stale';
  at: string;
  freshness_seconds?: number;
  detail?: string;
}

export interface MonitoringZone {
  id: 'critical' | 'warning' | 'healthy';
  title: string;
  checks: MonitoringCheck[];
}

export interface MonitoringOverview {
  collected_at: string;
  stale: boolean;
  partial: boolean;
  collector_available: boolean;
  collector_error?: string;
  sources: { id: string; name: string; status: string; at?: string; error?: string }[];
  zones: MonitoringZone[];
}

export interface OwnProfile extends Profile {
  is_own?: boolean;
}

export interface OwnAvailability {
  checked_at: string;
  stale: boolean;
  servers: { id: string; name: string; country?: string; exit?: string; status: 'Available' | 'Checking' | 'Unavailable'; at?: string; source?: string; reason?: string }[];
}

export interface ExportChallenge {
  Nonce: string;
  Version: number;
}
