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

export type SessionRole = 'admin' | 'user' | string;

export interface RegistrationRequest {
  login: string;
  password: string;
  name?: string;
}

export interface RegistrationAccepted {
  status: 'Pending';
}

export interface RegistrationDecision {
  decision: 'approve' | 'reject';
  reason?: string;
  role?: 'user';
}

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
  /** Effective server-provided actions for the session role. */
  permissions: string[];
  /** Legacy grant list kept for compatibility/diagnostics; not used for access checks. */
  grants: SessionGrant[];
  authenticated: boolean;
  /** Login used for password/passkey step-up; never the password itself. */
  login?: string;
  passkey_enrolled?: boolean;
  /** Display name of the authenticated account (GET /api/v1/session). */
  name?: string;
  /** Whether a Telegram account is linked (GET /api/v1/session). */
  telegram_bound?: boolean;
}

export interface SessionInfoResponse {
  actor_id: string;
  role: SessionRole;
  csrf_token?: string;
  node_id?: string;
  cluster?: string;
  permissions?: string[];
  grants?: SessionGrant[];
  name?: string;
  telegram_bound?: boolean;
}

export interface SelfAccountResponse {
  actor_id: string;
  name: string;
}

export interface TelegramLinkResponse {
  telegram_bound: boolean;
}

export interface TelegramBotLoginStart {
  token: string;
  poll_token: string;
  expires_at: string;
}

export interface MCPTokenView {
  id: string;
  name: string;
  scopes: string[];
  created_at: string;
  expires_at: string;
  revoked_at?: string;
  last_used_at?: string;
  active: boolean;
}

export interface MCPTokenListResponse {
  tokens: MCPTokenView[];
}

export interface MCPTokenCreateRequest {
  name: string;
  scopes: string[];
}

export interface MCPTokenCreated {
  id: string;
  token: string;
  name: string;
  scopes: string[];
  expires_at: string;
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
  role?: string;
  version?: number;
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
  result?: { profileId?: string; version?: number; userId?: string; role?: string };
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
  server_id?: string;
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
  name?: string;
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
  /** access — роль доступа аккаунта; tariff — исходная тарифная роль матрицы/лимитов. */
  kind?: 'access' | 'tariff';
  servers: string[];
  limits?: Record<string, number | string | boolean>;
  assignable?: boolean;
}

export interface RoleAccount {
  actor_id: string;
  login: string;
  name?: string;
  role: SessionRole;
  status: string;
  version: number;
  self_registered: boolean;
  telegram_user_id?: number;
}

export interface RoleAssignmentRequest {
  role: 'user' | 'admin';
}

export interface RoleMatrix {
  roles: RoleDefinition[];
  servers: { id: string; name: string; exclusive?: boolean; free?: boolean }[];
  accounts?: RoleAccount[];
  stale?: boolean;
}

export interface NodeInfo {
  id: string;
  /** Optional human-readable display name from admin metadata. */
  name?: string;
  /** Optional human-readable country/region from admin metadata. */
  country?: string;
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

export interface CascadeListResult {
  cascades: CascadeInfo[];
  stale: boolean;
  runtime_error?: string;
}

export interface RoutingProposal {
  id: string;
  actor_id: string;
  cascade_id: string;
  kind: 'domain' | 'domain-suffix' | 'ip-cidr';
  value: string;
  action: 'Direct' | 'Cascade';
  note: string;
  status: 'pending' | 'approved' | 'rejected';
  decided_by?: string;
  decided_at?: string;
  reason?: string;
  created_at: string;
  updated_at: string;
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

export type BillingPaymentStatus = 'pending' | 'confirmed' | 'rejected';

export interface BillingRequisites {
  sbp_phone: string;
  sbp_bank: string;
  payment_note: string;
}

export interface BillingSettings {
  currency: string;
  recommended_amount_kopecks: number;
  period_days: number;
  requisites: BillingRequisites;
  updated_at: string;
  updated_by: string;
}

export interface BillingPayment {
  id: number;
  operation_id: string;
  owner_id: string;
  actor_id: string;
  submitted_by: string;
  source: 'user' | 'admin';
  amount_kopecks: number;
  currency: string;
  period_days: number;
  status: BillingPaymentStatus;
  note: string;
  created_at: string;
  reviewed_at: string | null;
  reviewed_by: string;
  rejection_reason: string;
  period_start: string | null;
  period_end: string | null;
}

export type BillingSelfStatus = 'due' | 'paid' | 'pending' | 'snoozed';

export interface BillingStatus {
  owner_id: string;
  actor_id: string;
  status: BillingSelfStatus;
  is_due: boolean;
  currency: string;
  recommended_amount_kopecks: number;
  period_days: number;
  next_due_at: string;
  days_remaining: number;
  last_paid_at: string | null;
  snoozed_until: string | null;
  requisites: BillingRequisites;
  history: BillingPayment[];
  checked_at: string;
}

export interface BillingAdminSummary {
  balance: number;
  currency: string;
  breakdown: Record<string, unknown>[];
  collected_kopecks: number;
  pending_count: number;
  confirmed_count: number;
  rejected_count: number;
  total_payments: number;
  users_with_pending: number;
  recommended_amount_kopecks: number;
  period_days: number;
}

export interface BillingAdminOverview {
  owner_id: string;
  summary: BillingAdminSummary;
  topups: Record<string, unknown>[];
  payments: BillingPayment[];
  settings: BillingSettings;
}

export interface BillingAuditEntry {
  id: number;
  at: string;
  actor_id: string;
  action: string;
  payment_id: number | null;
  outcome: string;
  detail: string;
}

export interface BillingAuditList {
  owner_id: string;
  entries: BillingAuditEntry[];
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

export interface OwnAvailabilityServer {
  id: string;
  name: string;
  country?: string;
  exit?: string;
  role?: string;
  address?: string;
  access?: string;
  protocols?: string[];
  status: 'Available' | 'Checking' | 'Unavailable';
  at?: string;
  source?: string;
  reason?: string;
  supports_direct?: boolean;
  supports_double_hop?: boolean;
}

export interface OwnAvailability {
  checked_at: string;
  stale: boolean;
  servers: OwnAvailabilityServer[];
}

export interface ExportChallenge {
  Nonce: string;
  Version: number;
}
