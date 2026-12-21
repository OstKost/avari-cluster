import { buildSessionCommand, randomId, sessionCommandBody } from './command';
import { AvariError } from './errors';
import type { OperationRecord } from './types';
import type {
  AccessRequest,
  AuditEntry,
  BillingSummary,
  CascadeInfo,
  CatalogUser,
  MembershipRecord,
  MonitoringOverview,
  NodeInfo,
  OwnAvailability,
  OwnProfile,
  Profile,
  ProfileListResponse,
  RoleAccount,
  RoleMatrix,
  SessionGrant,
  TrustState,
  TopupRequest,
  UserPageResponse,
} from './types';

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
    findGrant: (action: string, target?: { ownerId?: string; profileId?: string }) => SessionGrant | null;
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

  // ---------- Profiles (Web Admin) ----------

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
      payload: { name: input.name, protocol: input.protocol, route: input.route, owner_id: input.ownerId, user_id: input.userId, profile_id: id },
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

  // ---------- Users catalog (Web Admin) ----------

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

  async changeMembership(input: { subject: string; role?: string; status: MembershipRecord['status']; note?: string }): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'membership:write',
      method: 'POST',
      path: '/api/v1/membership',
      kind: 'admin',
      title: `Изменение membership ${input.subject}`,
      targetId: 'membership',
      ownerId: 'cluster',
      expectedVersion: 0,
      payload: input,
    });
  }

  async getTrust(): Promise<TrustState> {
    return this.client.request<TrustState>('GET', '/api/v1/trust');
  }

  async refreshTrustCheckpoint(): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'trust:checkpoint',
      method: 'POST',
      path: '/api/v1/trust/checkpoint',
      kind: 'admin',
      title: 'Обновление trust checkpoint',
      targetId: 'trust',
      ownerId: 'cluster',
      expectedVersion: 0,
      payload: {},
    });
  }

  async listGrants(): Promise<{ grants: SessionGrant[] }> {
    const response = await this.client.request<{ grants?: SessionGrant[] }>('GET', '/api/v1/grants');
    return { grants: response.grants ?? [] };
  }

  async issueGrant(input: { actor_id: string; action: string; role: string; owner_id?: string; profile_id?: string; not_after?: number }): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'grant:issue',
      method: 'POST',
      path: '/api/v1/grants',
      kind: 'admin',
      title: `Выдача grant ${input.action} для ${input.actor_id}`,
      targetId: 'grant',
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
    const payload: Record<string, unknown> = { decision };
    if (input.role) payload.role = input.role;
    if (reason) payload.reason = reason;
    const label = request.name ?? request.username ?? request.subject;
    return this.client.mutate({
      action: 'request:decide',
      method: 'POST',
      path: '/api/v1/session/commands',
      kind: 'admin',
      title: decision === 'approve' ? `Одобрение регистрации ${label}` : `Отклонение регистрации ${label}`,
      targetId: request.id,
      ownerId: 'cluster',
      expectedVersion: 0,
      payload,
    });
  }

  async getRoleMatrix(): Promise<RoleMatrix> {
    const matrix = await this.client.request<RoleMatrix>('GET', '/api/v1/roles');
    return {
      roles: Array.isArray(matrix.roles) ? matrix.roles.map((role) => ({ ...role, assignable: role.id === 'desktop-admin' ? false : role.assignable ?? true })) : [],
      servers: Array.isArray(matrix.servers) ? matrix.servers : [],
      accounts: Array.isArray(matrix.accounts) ? matrix.accounts : [],
      stale: matrix.stale ?? false,
    };
  }

  async assignRole(account: RoleAccount, role: 'user' | 'web-admin'): Promise<OperationRecord> {
    if (role !== 'user' && role !== 'web-admin') {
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

  async addNode(input: { id: string; role: string; address: string; access: NodeInfo['access']; protocols: string[] }): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'node:write',
      method: 'POST',
      path: '/api/v1/nodes',
      kind: 'admin',
      title: `Добавление узла ${input.id}`,
      targetId: input.id,
      ownerId: 'cluster',
      expectedVersion: 0,
      payload: input,
    });
  }

  async listCascades(): Promise<CascadeInfo[]> {
    const response = await this.client.request<{ cascades?: CascadeInfo[] }>('GET', '/api/v1/cascades');
    return response.cascades ?? [];
  }

  async switchCascadeExit(cascade: CascadeInfo, exitId: string): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'cascade:write',
      method: 'POST',
      path: `/api/v1/cascades/${encodeURIComponent(cascade.id)}/switch`,
      kind: 'admin',
      title: `Переключение Exit каскада ${cascade.name}`,
      targetId: cascade.id,
      ownerId: 'cluster',
      expectedVersion: 0,
      payload: { exit_id: exitId },
    });
  }

  async getBilling(): Promise<{ summary: BillingSummary; topups: TopupRequest[] }> {
    const response = await this.client.request<{ summary: BillingSummary; topups?: TopupRequest[] }>('GET', '/api/v1/billing');
    return { summary: response.summary, topups: response.topups ?? [] };
  }

  async decideTopup(topup: TopupRequest, decision: 'approve' | 'reject', reason?: string): Promise<OperationRecord> {
    return this.client.mutate({
      action: 'billing:adjust',
      method: 'POST',
      path: `/api/v1/billing/topups/${encodeURIComponent(topup.id)}/decide`,
      kind: 'admin',
      title: decision === 'approve' ? `Подтверждение пополнения ${topup.id}` : `Отклонение пополнения ${topup.id}`,
      targetId: topup.id,
      ownerId: 'cluster',
      expectedVersion: 0,
      payload: { decision, reason },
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
      payload: { name: input.name, protocol: input.protocol, route: input.route, owner_id: input.ownerId, server_id: input.serverId, profile_id: id },
    });
  }

  async getOwnAvailability(): Promise<OwnAvailability> {
    return this.client.request<OwnAvailability>('GET', '/api/v1/self/availability');
  }
}

export function makeSessionBody(
  session: import('./types').SessionState,
  grant: SessionGrant,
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
    grantId: grant.grant_id,
    action,
    ownerId,
    targetId,
    expectedVersion,
    payload,
  }).then((command) => sessionCommandBody(command, { grant: grant.token ?? '', payload }));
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

export function forbiddenGrant(actions: string | string[]): AvariError {
  const action = Array.isArray(actions) ? actions[0] : actions;
  return new AvariError('forbidden', `Нет выданного grant для действия ${action}`, { code: 'forbidden' });
}

export function assertUuidLike(value: string): void {
  if (!/^[A-Za-z0-9_-]{1,128}$/.test(value)) throw new AvariError('invalid', 'Некорректный идентификатор');
}
