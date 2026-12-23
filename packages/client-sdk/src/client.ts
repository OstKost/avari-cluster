import { AvariApi, forbiddenGrant, selectGrant, type MutationContext } from './api';
import { AuthSession } from './auth';
import { buildSessionCommand, randomId, sessionCommandBody } from './command';
import { AvariError, isAvariError } from './errors';
import { HttpTransport, type FetchLike, type HttpRequestOptions } from './http';
import { NodeSelector, type NodeSelectorSnapshot } from './node-selector';
import { OperationTracker } from './operations';
import { OwnerExportClient } from './owner-export';
import { RegistryClient } from './registry';
import { browserLocalStorage, browserSessionStorage, MemoryStorage, type KeyValueStorage } from './storage';
import type { NodeSwitchResult, OperationRecord, Profile } from './types';

export const SDK_VERSION = '0.1.0';

export interface AvariClientConfig {
  cluster: string;
  pinnedRegistryKeyHex: string;
  seedUrls: string[];
  fetch?: FetchLike;
  storage?: KeyValueStorage;
  sessionStorage?: KeyValueStorage;
  now?: () => number;
  timeoutMs?: number;
  failureThreshold?: number;
  allowInsecureLoopback?: boolean;
  useBrowserStorage?: boolean;
}

export class AvariClient {
  readonly registry: RegistryClient;
  readonly selector: NodeSelector;
  readonly http: HttpTransport;
  readonly auth: AuthSession;
  readonly tracker: OperationTracker;
  readonly ownerExport: OwnerExportClient;
  readonly api: AvariApi;
  private readonly storage: KeyValueStorage;
  private readonly config: AvariClientConfig;

  constructor(config: AvariClientConfig) {
    this.config = config;
    const localStorage = config.storage ?? (config.useBrowserStorage ? browserLocalStorage() : new MemoryStorage());
    const sessionStorage = config.sessionStorage ?? (config.useBrowserStorage ? browserSessionStorage() : new MemoryStorage());
    this.storage = localStorage;
    const fetchImpl = config.fetch ?? ((input, init) => globalThis.fetch(input, init));
    this.registry = new RegistryClient({
      cluster: config.cluster,
      pinnedKeyHex: config.pinnedRegistryKeyHex,
      seedUrls: config.seedUrls,
      fetch: fetchImpl,
      timeoutMs: config.timeoutMs,
      now: config.now,
      storage: localStorage,
      allowInsecureLoopback: config.allowInsecureLoopback,
    });
    this.http = new HttpTransport({
      fetch: fetchImpl,
      getBaseUrl: () => this.selector.getSelected()?.url ?? null,
      getCsrf: () => this.auth.csrfToken,
      defaultTimeoutMs: config.timeoutMs,
    });
    this.auth = new AuthSession({
      cluster: config.cluster,
      transport: this.http,
      storage: sessionStorage,
      now: config.now,
    });
    this.selector = new NodeSelector({
      cluster: config.cluster,
      registry: this.registry,
      fetch: fetchImpl,
      storage: localStorage,
      timeoutMs: config.timeoutMs,
      failureThreshold: config.failureThreshold,
      now: config.now,
      allowInsecureLoopback: config.allowInsecureLoopback,
      verifySession: async (node) => this.auth.verifyOnNode(node.id, node.url),
    });
    this.tracker = new OperationTracker({
      cluster: config.cluster,
      transport: this.http,
      storage: localStorage,
      getActiveNodeId: () => this.selector.getSelected()?.id ?? null,
      now: config.now,
    });
    this.ownerExport = new OwnerExportClient({ transport: this.http, selector: this.selector });
    this.api = new AvariApi(this);
  }

  async connect(): Promise<NodeSelectorSnapshot> {
    const snapshot = await this.selector.initialize();
    if (this.auth.session) {
      await this.auth.loadSessionInfo(snapshot.selected?.id ?? 'unknown').catch(() => undefined);
    }
    return snapshot;
  }

  get snapshot(): NodeSelectorSnapshot {
    return this.selector.getSnapshot();
  }

  subscribeSelector(listener: (snapshot: NodeSelectorSnapshot) => void): () => void {
    return this.selector.subscribe(listener);
  }

  subscribeOperations(listener: () => void): () => void {
    return this.tracker.subscribe(listener);
  }

  subscribeDrafts(listener: () => void): () => void {
    return this.tracker.subscribeDrafts(listener);
  }

  /** Session is accepted only on the Node that issued it. */
  isSessionAccepted(): boolean {
    const session = this.auth.session;
    const selected = this.selector.getSelected();
    return !!session?.authenticated && !!selected && session.nodeId === selected.id;
  }

  async register(login: string, password: string, name?: string) {
    const selected = this.selector.getSelected();
    if (!selected) throw new AvariError('no-trusted-nodes', 'Нет активного API Node');
    return this.auth.registerPassword(login, password, name);
  }

  async loginPassword(login: string, password: string) {
    const selected = this.selector.getSelected();
    if (!selected) throw new AvariError('no-trusted-nodes', 'Нет активного API Node');
    return this.auth.loginPassword(login, password, selected.id);
  }

  async loginTma(initData: string) {
    const selected = this.selector.getSelected();
    if (!selected) throw new AvariError('no-trusted-nodes', 'Нет активного API Node');
    return this.auth.loginTma(initData, selected.id);
  }

  async loginTelegramWeb(data: Record<string, string>) {
    const selected = this.selector.getSelected();
    if (!selected) throw new AvariError('no-trusted-nodes', 'Нет активного API Node');
    return this.auth.loginTelegramWeb(data, selected.id);
  }

  async loginWithPasskey(login?: string) {
    const selected = this.selector.getSelected();
    if (!selected) throw new AvariError('no-trusted-nodes', 'Нет активного API Node');
    return this.auth.loginWithPasskey(login, selected.id);
  }

  async logout(): Promise<void> {
    await this.auth.logout();
  }

  async registerPasskey(displayName?: string): Promise<{ credential_id: string }> {
    return this.auth.registerPasskey(displayName);
  }

  /** Re-authenticates the current account with a passkey (step-up confirmation). */
  async stepUpWithPasskey(): Promise<void> {
    const selected = this.selector.getSelected();
    if (!selected) throw new AvariError('no-trusted-nodes', 'Нет активного API Node');
    const login = this.auth.loginName;
    if (!login) throw new AvariError('invalid', 'Неизвестен логин для подтверждения passkey; войдите по паролю заново');
    await this.auth.loginWithPasskey(login, selected.id);
  }

  async refreshSession(): Promise<void> {
    const selected = this.selector.getSelected();
    if (!selected) return;
    await this.auth.loadSessionInfo(selected.id);
  }

  async request<T = unknown>(method: string, path: string, options: HttpRequestOptions = {}): Promise<T> {
    const selected = this.selector.getSelected();
    if (!selected) {
      throw new AvariError('no-trusted-nodes', 'Нет активного API Node', { code: 'no_trusted_nodes' });
    }
    try {
      const result = await this.http.request<T>(method, path, { ...options, baseUrl: options.baseUrl ?? selected.url });
      this.selector.reportSuccess();
      return result;
    } catch (error) {
      if (isAvariError(error)) {
        if (error.kind === 'network' || error.kind === 'unavailable') {
          await this.selector.reportFailure(error);
        } else if (error.kind === 'unauthorized' && options.authenticated !== false) {
          // Keep the local draft/operation context; the UI asks to reauthenticate.
        }
      }
      throw error;
    }
  }

  async mutate(context: MutationContext): Promise<OperationRecord> {
    const session = this.auth.session;
    if (!session?.authenticated) throw new AvariError('unauthorized', 'Требуется вход');
    const target = { ownerId: context.ownerId, profileId: context.targetId };
    const selected = selectGrant(session, context.action, target, (action, scope) => this.auth.findGrant(action, scope));
    if (!selected) throw forbiddenGrant(context.action);
    const operationId = context.operationId ?? randomId();
    const payload = context.payload ?? {};
    const payloadJson = JSON.stringify(payload);
    const grantToken = selected.grant.token;
    if (!grantToken) {
      throw new AvariError('forbidden', 'Сервер не выдал JWS grant v3 для действия ' + selected.action, { code: 'grant_token_missing' });
    }
    const command = await buildSessionCommand({
      session,
      operationId,
      grantId: selected.grant.grant_id,
      action: selected.action,
      ownerId: context.ownerId ?? 'owner',
      targetId: context.targetId ?? '-',
      expectedVersion: context.expectedVersion ?? 0,
      payload,
      payloadJson,
    });
    const body = sessionCommandBody(command, { grant: grantToken, payload });
    return this.tracker.submit({
      operationId,
      kind: context.kind,
      action: selected.action,
      title: context.title,
      targetId: context.targetId,
      ownerId: context.ownerId,
      expectedVersion: context.expectedVersion,
      request: { method: 'POST', path: '/api/v1/session/commands', body },
    });
  }

  hasGrant(action: string | string[], target: { ownerId?: string; profileId?: string } = {}): boolean {
    const actions = Array.isArray(action) ? action : [action];
    return actions.some((item) => !!this.auth.findGrant(item, target));
  }

  async confirmSwitch(nodeId: string): Promise<NodeSwitchResult> {
    return this.selector.confirmSwitch(nodeId);
  }

  async selectNodeManually(nodeId: string): Promise<NodeSwitchResult> {
    return this.selector.selectManually(nodeId);
  }

  unpinNode(): void {
    this.selector.unpin();
  }

  async retryConnection(): Promise<NodeSwitchResult> {
    return this.selector.retryCurrent();
  }

  async refreshRegistry(): Promise<NodeSelectorSnapshot> {
    return this.selector.refreshRegistry();
  }

  async reportFailure(error?: unknown): Promise<NodeSelectorSnapshot> {
    return this.selector.reportFailure(error);
  }

  async exportProfileConfig(profile: Pick<Profile, 'id' | 'owner_id'>, options?: { authorizationProof?: string }) {
    return this.ownerExport.exportProfileConfig(profile, options);
  }

  /** After re-login or Node switch, continue pending operations by stable ID. */
  async resumePendingOperations(): Promise<OperationRecord[]> {
    if (!this.isSessionAccepted()) return [];
    const results: OperationRecord[] = [];
    for (const record of this.tracker.list()) {
      if (record.status === 'Applied' || record.status === 'Rejected' || record.status === 'Forbidden' || record.status === 'StaleTrust') continue;
      if (record.status === 'AuthRequired' || record.status === 'Unknown' || record.status === 'Offline') {
        results.push(await this.tracker.resend(record.operationId));
      } else if (record.status === 'AcceptedLocally' || record.status === 'Applying' || record.status === 'NotFound') {
        results.push(await this.tracker.resumeAfterSwitch(record.operationId));
      }
    }
    return results;
  }

  touchSync(): void {
    this.selector.markSynced();
  }

  storageKeyValue(): KeyValueStorage {
    return this.storage;
  }

  configSummary(): { cluster: string; seedCount: number; version: string } {
    return { cluster: this.config.cluster, seedCount: this.config.seedUrls.length, version: SDK_VERSION };
  }
}
