import { AvariApi, forbiddenPermission, type MutationContext } from './api';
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
      onUnauthorized: () => this.auth.clear(),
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

  subscribeAuth(listener: () => void): () => void {
    return this.auth.subscribe(listener);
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

  async requestPasswordReset(login: string, password: string) {
    const selected = this.selector.getSelected();
    if (!selected) throw new AvariError('no-trusted-nodes', 'Нет активного API Node');
    return this.auth.requestPasswordReset(login, password);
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

  async startTelegramLogin() {
    const selected = this.selector.getSelected();
    if (!selected) throw new AvariError('no-trusted-nodes', 'Нет активного API Node');
    return this.auth.startTelegramLogin();
  }

  async pollTelegramLogin(token: string, pollToken: string) {
    const selected = this.selector.getSelected();
    if (!selected) throw new AvariError('no-trusted-nodes', 'Нет активного API Node');
    return this.auth.pollTelegramLogin(token, pollToken, selected.id);
  }

  async loginWithPasskey(login?: string) {
    const selected = this.selector.getSelected();
    if (!selected) throw new AvariError('no-trusted-nodes', 'Нет активного API Node');
    return this.auth.loginWithPasskey(login, selected.id);
  }

  async logout(): Promise<void> {
    await this.auth.logout();
  }

  async linkTelegramAccount(data: Record<string, string>) {
    return this.auth.linkTelegramAccount(data);
  }

  async createTelegramLinkToken() {
    return this.auth.createTelegramLinkToken();
  }

  async updateAccountName(name: string) {
    return this.auth.updateAccountName(name);
  }

  async listMcpTokens() {
    return this.auth.listMcpTokens();
  }

  async createMcpToken(input: { name: string; scopes: string[] }) {
    return this.auth.createMcpToken(input);
  }

  async revokeMcpToken(id: string) {
    return this.auth.revokeMcpToken(id);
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
          // Contract: 401 means the Node-local session is missing or expired.
          // Keep the local draft/operation context, but clear the cached session
          // so the UI returns to the login screen instead of showing stale
          // grants/forbidden errors.
          this.auth.clear();
        }
      }
      throw error;
    }
  }

  async mutate(context: MutationContext): Promise<OperationRecord> {
    const session = this.auth.session;
    if (!session?.authenticated) throw new AvariError('unauthorized', 'Требуется вход');
    const requested = Array.isArray(context.action) ? context.action : [context.action];
    const action = requested.find((item) => this.auth.hasPermission(item));
    if (!action) throw forbiddenPermission(requested);
    const operationId = context.operationId ?? randomId();
    const payload = context.payload ?? {};
    const payloadJson = JSON.stringify(payload);
    const command = await buildSessionCommand({
      session,
      operationId,
      action,
      ownerId: context.ownerId ?? 'owner',
      targetId: context.targetId ?? '-',
      expectedVersion: context.expectedVersion ?? 0,
      payload,
      payloadJson,
    });
    const body = sessionCommandBody(command, { payload });
    return this.tracker.submit({
      operationId,
      kind: context.kind,
      action,
      title: context.title,
      targetId: context.targetId,
      ownerId: context.ownerId,
      expectedVersion: context.expectedVersion,
      request: { method: 'POST', path: '/api/v1/session/commands', body },
    });
  }

  hasPermission(action: string | string[]): boolean {
    return this.auth.hasPermission(action);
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
