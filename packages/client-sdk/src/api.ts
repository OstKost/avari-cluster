import { buildSessionCommand, randomId, sessionCommandBody } from './command';
import { AvariError } from './errors';
import { canonicalProtocol, canonicalProtocols, isProtocolEnabled } from './protocol';
import type { OperationRecord } from './types';
import type {
  AccessRequest,
  AuditEntry,
  BillingAdminOverview,
  BillingAuditEntry,
  BillingAuditList,
  BillingPayment,
  BillingStatus,
  CascadeInfo,
  CatalogUser,
  LimitRecord,
  MembershipRecord,
  MonitoringOverview,
  NodeInfo,
  OwnAvailability,
  OwnProfile,
  Profile,
  ProfileListResponse,
  RoleAccount,
  RoutingProposal,
  RoleMatrix,
  SessionGrant,
  TrustState,
  UserPageResponse,
} from './types';

function enabledProtocol(input: string): string {
  const protocol = canonicalProtocol(input);
  if (!isProtocolEnabled(protocol)) {
    throw new AvariError('invalid', `Протокол ${input} отключён`);
  }
  return protocol;
}

function enabledProtocols(input: readonly string[]): string[] {
  const protocols = canonicalProtocols(input);
  if (protocols.some((protocol) => !isProtocolEnabled(protocol))) {
    throw new AvariError('invalid', 'Один из выбранных протоколов отключён');
  }
  return protocols;
}

export interface MutationContext {
  action: string | string[];
  method: string;
  path: string;
  kind: OperationRecord['kind'];
  title: string;
  targetId?: string;
  ownerId?: string;
  expectedVersion?: number;
  payload?: Record<string, unknown>;
  operationId?: string;
  prefetchedOperationId?: string;
}

export interface ApiClientLike {
  auth: {
    session: import('./types').SessionState | null;
  };
  mutate: (context: MutationContext) => Promise<OperationRecord>;
  request: <T>(method: string, path: string, options?: import('./http').HttpRequestOptions) => Promise<T>;
  tracker: import('./operations').OperationTracker;
}

export class AvariApi {
  constructor(private readonly client: ApiClientLike) {}

  // ---------- Session / grants ----------

  async loadSessionInfo(): Promise<void> {
    // AuthSession handles this; kept for explicit refresh from UI.
  }

  async listAudit(operationId: string): Promise<AuditEntry[]> {
    const response = await this.client.request<{ entries?: AuditEntry[]; items?: AuditEntry[] }>(
      'GET',
      `/api/v1/audit?operation_id=${encodeURIComponent(operationId)}`,
    );
    return response.entries ?? response.items ?? [];
  }

  // ---------- Profiles (Admin) ----------

  async listProfiles(): Promise<ProfileListResponse> {
    const response = await this.client.request<ProfileListResponse | { profiles?: Profile[]; stale?: boolean; owner_id?: string }>(
      'GET',
      '/api/v1/profiles',
    );
    return {
      owner_id: response.owner_id,
      stale: response.stale ?? false,
      profiles: Array.isArray(response.profiles) ? response.profiles : [],
      synced_at: (response as ProfileListResponse).synced_at,
    };
  }

  async createProfile(
    input: { id?: string; name: string; ownerId: string; protocol: string; route: 'Direct' | 'Double Hop'; userId?: string },
    operationId?: string,
  ): Promise<OperationRecord> {
    const id = input.id ?? randomId('profile');
    return this.client.mutate({
      action: ['create', 'critical:create'],
      method: 'POST',
      path: '/api/v1/profiles',
      kind: 'profile',
      title: `Создание профиля ${input.name}`,
      targetId: id,
      ownerId: input.ownerId,
      expectedVersion: 0,
      payload: { name: input.name, protocol: enabledProtocol(input.protocol), route: input.route, owner_id: input.ownerId, user_id: input.userId, profile_id: id },
      operationId,
    });
  }

  async blockProfile(profile: Profile, block = true): Promise<OperationRecord> {
    return this.client.mutate({
      action: block ? 'block' : 'unblock',
      method: 'PATCH',
      path: `/api/v1/profiles/${encodeURIComponent(profile.id)}`,
      kind: 'profile',
      title: block ? `Блокировка профиля ${profile.name}` : `Разблокировка профиля ${profile.name}`,
      targetId: profile.id,
      ownerId: profile.owner_id,
      expectedVersion: profile.version,
      payload: { access: block ? 'blocked' : 'active' },
    });
  }

  async rotateProfile(profile: Profile): Promise<OperationRecord> {
    return this.client.mutate({
      action: ['critical:rotate', 'rotate'],
      method: 'POST',
      path: `/api/v1/profiles/${encodeURIComponent(profile.id)}/rotate`,
      kind: 'profile',
      title: `Ротация credentials профиля ${profile.name}`,
      targetId: profile.id,
      ownerId: profile.owner_id,
      expectedVersion: profile.version,
      payload: { profile_id: profile.id },
    });
  }

  async revokeProfile(profile: Profile): Promise<OperationRecord> {
    return this.client.mutate({
      action: ['revoke', 'critical:revoke'],
      method: 'DELETE',
      path: `/api/v1/profiles/${encodeURIComponent(profile.id)}`,
      kind: 'profile',
      title: `Отзыв профиля ${profile.name}`,
      targetId: profile.id,
      ownerId: profile.owner_id,
      expectedVersion: profile.version,
      payload: { profile_id: profile.id },
    });
  }

  // ---------- Users catalog (Admin) ----------

  async listUsers(after?: string, limit = 100): Promise<UserPageResponse> {
    const query = new URLSearchParams();
    if (after) query.set('after', after);
    query.set('limit', String(limit));
    return this.client.request<UserPageResponse>('GET', `/api/v1/users?${query.toString()}`);
  }

  async createUser(name: string, ownerId: string, catalogEpoch: number, operationId?: string): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'user:write',
      method: 'POST',
      path: '/api/v1/users',
      kind: 'catalog',
      title: `Создание пользователя ${name}`,
      targetId: '-',
      ownerId,
      expectedVersion: 0,
      payload: { name, catalog_epoch: catalogEpoch },
      operationId,
    });
  }

  async renameUser(user: CatalogUser, name: string, ownerId: string, catalogEpoch: number): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'user:write',
      method: 'PATCH',
      path: `/api/v1/users/${encodeURIComponent(user.id)}`,
      kind: 'catalog',
      title: `Переименование пользователя ${user.name}`,
      targetId: user.id,
      ownerId,
      expectedVersion: user.version,
      payload: { name, catalog_epoch: catalogEpoch },
    });
  }

  async deleteUser(user: CatalogUser, ownerId: string, catalogEpoch: number): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'user:write',
      method: 'DELETE',
      path: `/api/v1/users/${encodeURIComponent(user.id)}`,
      kind: 'catalog',
      title: `Удаление пользователя ${user.name}`,
      targetId: user.id,
      ownerId,
      expectedVersion: user.version,
      payload: { catalog_epoch: catalogEpoch },
    });
  }

  // ---------- Membership, trust, grants ----------

  async getMembership(): Promise<{ memberships: MembershipRecord[]; stale: boolean }> {
    const response = await this.client.request<{ memberships?: MembershipRecord[]; stale?: boolean }>('GET', '/api/v1/membership');
    return { memberships: response.memberships ?? [], stale: response.stale ?? false };
  }

  async changeMembership(input: {
    subject: string;
    role?: string;
    status: MembershipRecord['status'];
    note?: string;
    nodeId?: string;
    expiresAt?: number;
    expectedVersion?: number;
  }): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'membership:write',
      method: 'POST',
      path: '/api/v1/membership',
      kind: 'admin',
      title: `Изменение membership ${input.subject}`,
      targetId: input.subject,
      ownerId: 'cluster',
      expectedVersion: input.expectedVersion ?? 0,
      payload: {
        subject: input.subject,
        role: input.role ?? '',
        status: input.status,
        ...(input.note ? { note: input.note } : {}),
        ...(input.nodeId ? { node_id: input.nodeId } : {}),
        ...(input.expiresAt ? { expires_at: input.expiresAt } : {}),
      },
    });
  }

  async getTrust(): Promise<TrustState> {
    return this.client.request<TrustState>('GET', '/api/v1/trust');
  }

  async refreshTrustCheckpoint(input: { checkpoint?: string } = {}): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'trust:checkpoint',
      method: 'POST',
      path: '/api/v1/trust/checkpoint',
      kind: 'admin',
      title: 'Обновление trust checkpoint',
      targetId: 'trust-checkpoint',
      ownerId: 'cluster',
      expectedVersion: 0,
      payload: input.checkpoint ? { checkpoint: input.checkpoint } : {},
    });
  }

  async listGrants(): Promise<{ grants: SessionGrant[] }> {
    const response = await this.client.request<{ grants?: SessionGrant[] }>('GET', '/api/v1/grants');
    return { grants: response.grants ?? [] };
  }

  async issueGrant(input: {
    actor_id: string;
    action: string;
    role: string;
    owner_id?: string;
    profile_id?: string;
    not_after?: number;
    ttl_seconds?: number;
    grant_id?: string;
  }): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'grant:issue',
      method: 'POST',
      path: '/api/v1/grants',
      kind: 'admin',
      title: `Выдача grant ${input.action} для ${input.actor_id}`,
      targetId: input.grant_id ?? 'grant',
      ownerId: input.owner_id ?? 'cluster',
      expectedVersion: 0,
      payload: input,
    });
  }

  async revokeGrant(grant: SessionGrant): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'grant:revoke',
      method: 'POST',
      path: `/api/v1/grants/${encodeURIComponent(grant.grant_id)}/revoke`,
      kind: 'admin',
      title: `Отзыв grant ${grant.grant_id}`,
      targetId: grant.grant_id,
      ownerId: grant.owner_id ?? 'cluster',
      expectedVersion: 0,
      payload: { grant_id: grant.grant_id },
    });
  }

  // ---------- Requests, roles, nodes, cascades, billing ----------

  async listRequests(): Promise<AccessRequest[]> {
    const response = await this.client.request<{ requests?: AccessRequest[] }>('GET', '/api/v1/requests');
    return response.requests ?? [];
  }

  async decideRequest(request: AccessRequest, decision: 'approve' | 'reject', input: { reason?: string; role?: 'user' } = {}): Promise<OperationRecord> {
    const reason = input.reason?.trim();
    if (decision === 'reject' && !reason) {
      throw new AvariError('invalid', 'Укажите причину отклонения заявки', { code: 'invalid_request' });
    }
    if (input.role && input.role !== 'user') {
      throw new AvariError('invalid', 'При одобрении регистрации допустима только роль user', { code: 'invalid_request' });
    }
    const isReset = request.kind === 'password_reset';
    if (isReset && input.role) {
      throw new AvariError('invalid', 'Сброс пароля не назначает роль', { code: 'invalid_request' });
    }
    const payload: Record<string, unknown> = { decision };
    if (input.role) payload.role = input.role;
    if (reason) payload.reason = reason;
    const label = request.name ?? request.username ?? request.subject;
    const subject = isReset ? 'сброса пароля' : 'регистрации';
    return this.client.mutate({
      action: 'request:decide',
      method: 'POST',
      path: '/api/v1/session/commands',
      kind: 'admin',
      title: decision === 'approve' ? `Одобрение ${subject} ${label}` : `Отклонение ${subject} ${label}`,
      targetId: request.id,
      ownerId: 'cluster',
      expectedVersion: 0,
      payload,
    });
  }

  async getRoleMatrix(): Promise<RoleMatrix> {
    const matrix = await this.client.request<RoleMatrix>('GET', '/api/v1/roles');
    return {
      roles: Array.isArray(matrix.roles) ? matrix.roles.map((role) => ({ ...role, assignable: role.kind === 'tariff' || ['standard', 'premium', 'exclusive', 'test'].includes(role.id) ? false : role.assignable ?? true })) : [],
      servers: Array.isArray(matrix.servers) ? matrix.servers : [],
      accounts: Array.isArray(matrix.accounts) ? matrix.accounts : [],
      stale: matrix.stale ?? false,
    };
  }

  async assignRole(account: RoleAccount, role: 'user' | 'admin'): Promise<OperationRecord> {
    if (role !== 'user' && role !== 'admin') {
      throw new AvariError('invalid', 'Роль недоступна в первом релизе', { code: 'invalid_role' });
    }
    return this.client.mutate({
      action: 'role:assign',
      method: 'POST',
      path: '/api/v1/session/commands',
      kind: 'admin',
      title: `Смена роли ${account.login}: ${account.role} → ${role}`,
      targetId: account.actor_id,
      ownerId: 'cluster',
      expectedVersion: account.version,
      payload: { role },
    });
  }

  async listNodes(): Promise<NodeInfo[]> {
    const response = await this.client.request<{ nodes?: NodeInfo[] }>('GET', '/api/v1/nodes');
    return response.nodes ?? [];
  }

  async addNode(input: {
    id: string;
    name?: string;
    country?: string;
    role: string;
    address: string;
    access: NodeInfo['access'];
    protocols: string[];
    expectedVersion?: number;
  }): Promise<OperationRecord> {
    const editing = (input.expectedVersion ?? 0) > 0;
    return this.client.mutate({
      action: 'node:write',
      method: editing ? 'PUT' : 'POST',
      path: '/api/v1/nodes',
      kind: 'admin',
      title: editing ? `Изменение узла ${input.id}` : `Добавление узла ${input.id}`,
      targetId: input.id,
      ownerId: 'cluster',
      expectedVersion: input.expectedVersion ?? 0,
      payload: {
        id: input.id,
        role: input.role,
        address: input.address,
        access: input.access,
        protocols: enabledProtocols(input.protocols),
        ...(input.name !== undefined ? { name: input.name } : {}),
        ...(input.country !== undefined ? { country: input.country } : {}),
      },
    });
  }

  async listLimits(): Promise<LimitRecord[]> {
    const response = await this.client.request<{ limits?: LimitRecord[] }>('GET', '/api/v1/limits');
    return response.limits ?? [];
  }

  async listOwnLimits(): Promise<LimitRecord[]> {
    const response = await this.client.request<{ limits?: LimitRecord[] }>('GET', '/api/v1/self/limits');
    return response.limits ?? [];
  }

  async writeLimit(input: {
    role?: string;
    user_id?: string;
    limit_key: string;
    value: number;
    expectedVersion?: number;
  }): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'limit:write',
      method: 'PUT',
      path: '/api/v1/limits',
      kind: 'admin',
      title: `Лимит ${input.limit_key} для ${input.user_id ?? input.role ?? '—'}`,
      targetId: '-',
      ownerId: 'cluster',
      expectedVersion: input.expectedVersion ?? 0,
      payload: {
        ...(input.role ? { role: input.role } : {}),
        ...(input.user_id ? { user_id: input.user_id } : {}),
        limit_key: input.limit_key,
        value: input.value,
      },
    });
  }

  async listCascadesWithStatus(): Promise<import('./types').CascadeListResult> {
    const response = await this.client.request<{ cascades?: CascadeInfo[]; stale?: boolean; runtime_error?: string }>('GET', '/api/v1/cascades');
    return { cascades: response.cascades ?? [], stale: response.stale ?? false, runtime_error: response.runtime_error };
  }

  async listCascades(): Promise<CascadeInfo[]> {
    return (await this.listCascadesWithStatus()).cascades;
  }

  async switchCascadeExit(cascade: CascadeInfo, exitId: string, force = false): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'cascade:write',
      method: 'POST',
      path: `/api/v1/cascades/${encodeURIComponent(cascade.id)}/switch`,
      kind: 'admin',
      title: `Переключение Exit каскада ${cascade.name}`,
      targetId: cascade.id,
      ownerId: 'cluster',
      expectedVersion: cascade.version ?? 0,
      payload: force ? { exit_id: exitId, force: true } : { exit_id: exitId },
    });
  }

  async saveCascade(input: {
    id: string;
    name: string;
    entry_id: string;
    exit_id: string;
    protocol: string;
    mode?: 'Double Hop' | 'Direct';
    policy?: import('./types').CascadePolicy;
    exits?: { id: string; priority: number; enabled?: boolean }[];
    expectedVersion?: number;
  }): Promise<OperationRecord> {
    const editing = (input.expectedVersion ?? 0) > 0;
    return this.client.mutate({
      action: 'cascade:write',
      method: editing ? 'PUT' : 'POST',
      path: '/api/v1/cascades',
      kind: 'admin',
      title: editing ? `Изменение каскада ${input.name}` : `Создание каскада ${input.name}`,
      targetId: input.id,
      ownerId: 'cluster',
      expectedVersion: input.expectedVersion ?? 0,
      payload: {
        name: input.name,
        entry_id: input.entry_id,
        exit_id: input.exit_id,
        protocol: enabledProtocol(input.protocol),
        mode: input.mode ?? 'Double Hop',
        ...(input.policy ? { policy: input.policy } : {}),
        ...(input.exits ? { exits: input.exits } : {}),
      },
    });
  }

  async listRoutingProposals(): Promise<RoutingProposal[]> {
    const response = await this.client.request<{ proposals?: RoutingProposal[] }>('GET', '/api/v1/routing-proposals');
    return response.proposals ?? [];
  }

  async listMyRoutingProposals(): Promise<RoutingProposal[]> {
    const response = await this.client.request<{ proposals?: RoutingProposal[] }>('GET', '/api/v1/self/routing-proposals');
    return response.proposals ?? [];
  }

  async proposeRoutingRule(input: {
    kind: 'domain' | 'domain-suffix' | 'ip-cidr';
    value: string;
    action: 'Direct' | 'Cascade';
    note?: string;
    cascade_id?: string;
  }): Promise<RoutingProposal> {
    return this.client.request<RoutingProposal>('POST', '/api/v1/routing-proposals', {
      body: { cascade_id: input.cascade_id ?? 'cascade-awg-1', kind: input.kind, value: input.value, action: input.action, note: input.note ?? '' },
    });
  }

  async decideRoutingProposal(id: string, decision: 'approve' | 'reject' | 'approved' | 'rejected', reason = ''): Promise<RoutingProposal> {
    return this.client.request<RoutingProposal>('POST', `/api/v1/routing-proposals/${encodeURIComponent(id)}/decide`, {
      body: { decision, reason },
    });
  }

  async deleteRoutingProposal(id: string): Promise<void> {
    await this.client.request<void>('DELETE', `/api/v1/routing-proposals/${encodeURIComponent(id)}`);
  }

  async getBilling(): Promise<BillingAdminOverview> {
    return this.client.request<BillingAdminOverview>('GET', '/api/v1/billing');
  }

  async getBillingAudit(): Promise<BillingAuditEntry[]> {
    const response = await this.client.request<BillingAuditList>('GET', '/api/v1/billing/audit');
    return Array.isArray(response.entries) ? response.entries : [];
  }

  async getBillingPayment(id: number): Promise<BillingPayment> {
    return this.client.request<BillingPayment>('GET', `/api/v1/billing/payments/${encodeURIComponent(String(id))}`);
  }

  private billingOwnerId(): string {
    return this.client.auth.session?.nodeId ?? 'cluster';
  }

  async reviewBillingPayment(
    payment: Pick<BillingPayment, 'id'>,
    decision: 'confirm' | 'reject',
    reason = '',
  ): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'billing:review',
      method: 'POST',
      path: '/api/v1/session/commands',
      kind: 'admin',
      title: decision === 'confirm' ? `Подтверждение оплаты #${payment.id}` : `Отклонение оплаты #${payment.id}`,
      targetId: String(payment.id),
      ownerId: this.billingOwnerId(),
      expectedVersion: 0,
      payload: { payment_id: payment.id, decision, reason },
    });
  }

  async recordBillingPayment(input: { actorId: string; amountKopecks: number; note?: string; periodDays?: number }): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'billing:adjust',
      method: 'POST',
      path: '/api/v1/session/commands',
      kind: 'admin',
      title: `Ручная запись платежа ${input.actorId}`,
      targetId: input.actorId,
      ownerId: this.billingOwnerId(),
      expectedVersion: 0,
      payload: {
        actor_id: input.actorId,
        amount_kopecks: input.amountKopecks,
        note: input.note ?? '',
        period_days: input.periodDays ?? 0,
      },
    });
  }

  async updateBillingSettings(input: {
    currency: string;
    recommendedAmountKopecks: number;
    periodDays: number;
    sbpPhone: string;
    sbpBank: string;
    paymentNote: string;
  }): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'billing:configure',
      method: 'POST',
      path: '/api/v1/session/commands',
      kind: 'admin',
      title: 'Настройка реквизитов и стоимости взноса',
      targetId: 'billing',
      ownerId: this.billingOwnerId(),
      expectedVersion: 0,
      payload: {
        currency: input.currency,
        recommended_amount_kopecks: input.recommendedAmountKopecks,
        period_days: input.periodDays,
        sbp_phone: input.sbpPhone,
        sbp_bank: input.sbpBank,
        payment_note: input.paymentNote,
      },
    });
  }

  async getMonitoring(): Promise<MonitoringOverview> {
    return this.client.request<MonitoringOverview>('GET', '/api/v1/monitoring/overview');
  }

  // ---------- Own resources (Web ЛК / TMA) ----------

  async listOwnProfiles(): Promise<ProfileListResponse> {
    const response = await this.client.request<ProfileListResponse>('GET', '/api/v1/self/profiles');
    return { owner_id: response.owner_id, stale: response.stale ?? false, profiles: response.profiles ?? [], synced_at: response.synced_at };
  }

  async getOwnProfile(profileId: string): Promise<OwnProfile> {
    return this.client.request<OwnProfile>('GET', `/api/v1/self/profiles/${encodeURIComponent(profileId)}`);
  }

  async createOwnProfile(input: { name: string; protocol: string; route: 'Direct' | 'Double Hop'; ownerId: string; serverId?: string }): Promise<OperationRecord> {
    const id = randomId('profile');
    return this.client.mutate({
      action: 'self:profile:create',
      method: 'POST',
      path: '/api/v1/self/profiles',
      kind: 'self',
      title: `Создание собственного профиля ${input.name}`,
      targetId: id,
      ownerId: input.ownerId,
      expectedVersion: 0,
      payload: { name: input.name, protocol: enabledProtocol(input.protocol), route: input.route, owner_id: input.ownerId, server_id: input.serverId, profile_id: id },
    });
  }

  async getOwnAvailability(): Promise<OwnAvailability> {
    return this.client.request<OwnAvailability>('GET', '/api/v1/self/availability');
  }

  async getOwnBilling(): Promise<BillingStatus> {
    return this.client.request<BillingStatus>('GET', '/api/v1/self/billing');
  }

  async submitOwnPayment(input: { amountKopecks: number; note?: string; operationId?: string }): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'self:billing:pay',
      method: 'POST',
      path: '/api/v1/session/commands',
      kind: 'self',
      title: 'Отправка подтверждения оплаты',
      targetId: '-',
      ownerId: this.billingOwnerId(),
      expectedVersion: 0,
      payload: { amount_kopecks: input.amountKopecks, note: input.note ?? '' },
      operationId: input.operationId,
    });
  }

  async snoozeOwnReminder(input: { days: number; operationId?: string }): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'self:billing:snooze',
      method: 'POST',
      path: '/api/v1/session/commands',
      kind: 'self',
      title: `Откладывание напоминания на ${input.days} дн.`,
      targetId: '-',
      ownerId: this.billingOwnerId(),
      expectedVersion: 0,
      payload: { days: input.days },
      operationId: input.operationId,
    });
  }
}

export function makeSessionBody(
  session: import('./types').SessionState,
  _grant: SessionGrant | null,
  action: string,
  operationId: string,
  ownerId: string,
  targetId: string,
  expectedVersion: number,
  payload: Record<string, unknown>,
): Promise<Record<string, unknown>> {
  return buildSessionCommand({
    session,
    operationId,
    action,
    ownerId,
    targetId,
    expectedVersion,
    payload,
  }).then((command) => sessionCommandBody(command, { payload }));
}

export function selectGrant(
  session: import('./types').SessionState | null,
  actions: string | string[],
  target: { ownerId?: string; profileId?: string },
  findGrant: (action: string, target?: { ownerId?: string; profileId?: string }) => SessionGrant | null,
): { action: string; grant: SessionGrant } | null {
  if (!session) return null;
  const list = Array.isArray(actions) ? actions : [actions];
  for (const action of list) {
    const grant = findGrant(action, target);
    if (grant) return { action, grant };
  }
  return null;
}

export function forbiddenPermission(actions: string | string[]): AvariError {
  const action = Array.isArray(actions) ? actions[0] : actions;
  return new AvariError('forbidden', action ? `Недостаточно прав для действия ${action}` : 'Недостаточно прав', { code: 'permission_denied' });
}

/** @deprecated Use forbiddenPermission. */
export const forbiddenGrant = forbiddenPermission;

export function assertUuidLike(value: string): void {
  if (!/^[A-Za-z0-9_-]{1,128}$/.test(value)) throw new AvariError('invalid', 'Некорректный идентификатор');
}
