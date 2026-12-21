import { AvariError, isAvariError } from './errors';
import type { FetchLike } from './http';
import { normalizeTrustedOrigin, type RegistryClient } from './registry';
import type { KeyValueStorage } from './storage';
import type { ConnectionState, NodeProbeResult, NodeSwitchResult, RegistryNode } from './types';

export interface NodeSelectorOptions {
  cluster: string;
  registry: RegistryClient;
  fetch?: FetchLike;
  storage?: KeyValueStorage;
  timeoutMs?: number;
  failureThreshold?: number;
  now?: () => number;
  allowInsecureLoopback?: boolean;
  verifySession?: (node: RegistryNode) => Promise<'accepted' | 'reauth-required' | 'forbidden'>;
}

export interface NodeSelectorSnapshot {
  state: ConnectionState;
  selected: RegistryNode | null;
  pinnedNodeId: string | null;
  candidate: RegistryNode | null;
  trustedNodes: RegistryNode[];
  probes: NodeProbeResult[];
  consecutiveFailures: number;
  lastSyncAt: string | null;
  lastError?: string;
}

type Listener = (snapshot: NodeSelectorSnapshot) => void;

export class NodeSelector {
  private readonly fetchImpl: FetchLike;
  private readonly timeoutMs: number;
  private readonly failureThreshold: number;
  private readonly now: () => number;
  private readonly listeners = new Set<Listener>();
  private readonly probes = new Map<string, NodeProbeResult>();
  private trusted: RegistryNode[] = [];
  private selected: RegistryNode | null = null;
  private pinnedNodeId: string | null = null;
  private candidate: RegistryNode | null = null;
  private state: ConnectionState = 'selecting';
  private consecutiveFailures = 0;
  private lastSyncAt: string | null = null;
  private lastError: string | undefined;
  private initialized = false;

  constructor(private readonly options: NodeSelectorOptions) {
    this.fetchImpl = options.fetch ?? ((input, init) => globalThis.fetch(input, init));
    this.timeoutMs = options.timeoutMs ?? 5000;
    this.failureThreshold = options.failureThreshold ?? 2;
    this.now = options.now ?? Date.now;
    this.pinnedNodeId = this.loadPinned();
  }

  private stateKey(): string {
    return `selector.v1.${this.options.cluster}`;
  }

  private loadPinned(): string | null {
    try {
      const raw = this.options.storage?.getItem(this.stateKey());
      if (!raw) return null;
      const parsed = JSON.parse(raw) as { pinnedNodeId?: unknown };
      return typeof parsed.pinnedNodeId === 'string' ? parsed.pinnedNodeId : null;
    } catch {
      return null;
    }
  }

  private persist(): void {
    try {
      this.options.storage?.setItem(
        this.stateKey(),
        JSON.stringify({ pinnedNodeId: this.pinnedNodeId, selectedNodeId: this.selected?.id ?? null, lastSyncAt: this.lastSyncAt }),
      );
    } catch {
      // ignore
    }
  }

  getSnapshot(): NodeSelectorSnapshot {
    return {
      state: this.state,
      selected: this.selected,
      pinnedNodeId: this.pinnedNodeId,
      candidate: this.candidate,
      trustedNodes: [...this.trusted],
      probes: [...this.probes.values()],
      consecutiveFailures: this.consecutiveFailures,
      lastSyncAt: this.lastSyncAt,
      lastError: this.lastError,
    };
  }

  subscribe(listener: Listener): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  private emit(): void {
    const snapshot = this.getSnapshot();
    for (const listener of this.listeners) {
      try {
        listener(snapshot);
      } catch {
        // listeners must not break selector state
      }
    }
  }

  private setState(state: ConnectionState): void {
    this.state = state;
    this.emit();
  }

  private async probeNode(node: RegistryNode, options: { enforceTrusted?: boolean } = {}): Promise<NodeProbeResult> {
    if (options.enforceTrusted !== false) {
      const trusted = this.trusted.find((item) => item.id === node.id && item.url === node.url);
      if (!trusted) {
        const result: NodeProbeResult = { id: node.id, url: node.url, ok: false, error: 'node is not trusted' };
        this.probes.set(node.id, result);
        return result;
      }
    }
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), this.timeoutMs);
    const started = this.now();
    try {
      const response = await this.fetchImpl(`${node.url}/api/v1/node`, {
        method: 'GET',
        headers: { Accept: 'application/json' },
        cache: 'no-store',
        credentials: 'omit',
        signal: controller.signal,
      });
      const rttMs = Math.max(0, this.now() - started);
      if (!response.ok) {
        const result: NodeProbeResult = { id: node.id, url: node.url, ok: false, rttMs, error: `HTTP ${response.status}` };
        this.probes.set(node.id, result);
        return result;
      }
      const body = (await response.json()) as { node_id?: unknown };
      if (typeof body.node_id !== 'string' || body.node_id !== node.id) {
        const result: NodeProbeResult = { id: node.id, url: node.url, ok: false, rttMs, error: 'identity mismatch' };
        this.probes.set(node.id, result);
        return result;
      }
      const result: NodeProbeResult = { id: node.id, url: node.url, ok: true, rttMs, nodeId: body.node_id };
      this.probes.set(node.id, result);
      return result;
    } catch (error) {
      const result: NodeProbeResult = {
        id: node.id,
        url: node.url,
        ok: false,
        error: isAvariError(error) ? error.message : 'network error',
      };
      this.probes.set(node.id, result);
      return result;
    } finally {
      clearTimeout(timer);
    }
  }

  private async probeAll(nodes: RegistryNode[]): Promise<NodeProbeResult[]> {
    return Promise.all(nodes.map((node) => this.probeNode(node)));
  }

  private availableNodes(): RegistryNode[] {
    return this.trusted
      .filter((node) => this.probes.get(node.id)?.ok)
      .sort((a, b) => (this.probes.get(a.id)?.rttMs ?? Number.MAX_SAFE_INTEGER) - (this.probes.get(b.id)?.rttMs ?? Number.MAX_SAFE_INTEGER));
  }

  private bestCandidate(excludeId?: string): RegistryNode | null {
    return this.availableNodes().find((node) => node.id !== excludeId) ?? null;
  }

  async initialize(): Promise<NodeSelectorSnapshot> {
    this.state = 'selecting';
    this.emit();
    let cache;
    try {
      cache = await this.options.registry.refresh();
    } catch (error) {
      // Cached valid registry may still be usable when discovery seeds are down.
      cache = this.options.registry.current;
      if (!cache) {
        this.lastError = isAvariError(error) ? error.message : 'registry unavailable';
        this.state = 'offline';
        this.emit();
        throw isAvariError(error) ? error : new AvariError('no-trusted-nodes', this.lastError);
      }
    }
    this.trusted = cache.payload.nodes.filter((node) => !node.url.startsWith('http://') || this.options.allowInsecureLoopback);
    await this.probeAll(this.trusted);

    const pinned = this.pinnedNodeId ? this.trusted.find((node) => node.id === this.pinnedNodeId) : undefined;
    if (pinned && this.probes.get(pinned.id)?.ok) {
      this.selected = pinned;
    } else {
      this.selected = this.bestCandidate() ?? null;
    }
    this.consecutiveFailures = 0;
    this.lastError = undefined;
    if (!this.selected) {
      this.candidate = null;
      this.state = 'offline';
      this.lastError = 'no trusted api node available';
      this.emit();
      throw new AvariError('no-trusted-nodes', 'Нет доступного доверенного API Node', { code: 'no_trusted_nodes' });
    }
    this.candidate = null;
    this.state = 'connected';
    this.initialized = true;
    this.persist();
    this.emit();
    return this.getSnapshot();
  }

  isInitialized(): boolean {
    return this.initialized;
  }

  getSelected(): RegistryNode | null {
    return this.selected;
  }

  getTrustedNodes(): RegistryNode[] {
    return [...this.trusted];
  }

  findTrustedNode(nodeId: string): RegistryNode | null {
    return this.trusted.find((node) => node.id === nodeId) ?? null;
  }

  private async verifySession(node: RegistryNode): Promise<'accepted' | 'reauth-required' | 'forbidden' | 'unchecked'> {
    if (!this.options.verifySession) return 'unchecked';
    try {
      return await this.options.verifySession(node);
    } catch (error) {
      if (isAvariError(error) && error.kind === 'unauthorized') return 'reauth-required';
      if (isAvariError(error) && (error.kind === 'forbidden' || error.kind === 'stale-trust')) return 'forbidden';
      return 'unchecked';
    }
  }

  reportSuccess(): void {
    this.consecutiveFailures = 0;
    if (this.lastSyncAt) this.persist();
  }

  markSynced(): void {
    this.lastSyncAt = new Date(this.now()).toISOString();
    this.consecutiveFailures = 0;
    this.persist();
    this.emit();
  }

  /** Counts one confirmed request failure. After threshold offers a manual switch. */
  async reportFailure(error?: unknown): Promise<NodeSelectorSnapshot> {
    if (!this.selected) {
      this.state = 'offline';
      this.emit();
      return this.getSnapshot();
    }
    this.consecutiveFailures += 1;
    this.lastError = isAvariError(error) ? error.message : 'connection lost';
    if (this.consecutiveFailures < this.failureThreshold) {
      this.emit();
      return this.getSnapshot();
    }
    if (this.state === 'connected' || this.state === 'connection-lost') {
      this.state = 'connection-lost';
      this.emit();
      const others = this.trusted.filter((node) => node.id !== this.selected?.id);
      await this.probeAll(others);
      const candidate = this.bestCandidate(this.selected.id);
      if (candidate) {
        this.candidate = candidate;
        this.state = 'switch-offered';
      } else {
        this.candidate = null;
        this.state = 'offline';
      }
      this.emit();
    }
    return this.getSnapshot();
  }

  cancelSwitch(): void {
    if (this.state === 'switch-offered') {
      this.state = 'connection-lost';
      this.candidate = null;
      this.emit();
    }
  }

  async retryCurrent(): Promise<NodeSwitchResult> {
    if (!this.selected) {
      return { ok: false, nodeId: '', session: 'unchecked', error: 'no selected node' };
    }
    const node = this.selected;
    this.state = 'reconnecting';
    this.emit();
    const probe = await this.probeNode(node);
    if (!probe.ok) {
      this.lastError = probe.error ?? 'node unavailable';
      this.consecutiveFailures = Math.max(this.consecutiveFailures, this.failureThreshold);
      const others = this.trusted.filter((item) => item.id !== node.id);
      await this.probeAll(others);
      const candidate = this.bestCandidate(node.id);
      this.candidate = candidate;
      this.state = candidate ? 'switch-offered' : 'offline';
      this.emit();
      return { ok: false, nodeId: node.id, session: 'unchecked', error: probe.error };
    }
    const session = await this.verifySession(node);
    this.consecutiveFailures = 0;
    this.lastError = undefined;
    this.state = 'connected';
    this.candidate = null;
    this.persist();
    this.emit();
    return { ok: true, nodeId: node.id, session };
  }

  private async activateNode(node: RegistryNode, options: { pin: boolean }): Promise<NodeSwitchResult> {
    const previousState = this.state;
    const previousCandidate = this.candidate;
    this.state = 'reconnecting';
    this.emit();
    const probe = await this.probeNode(node);
    if (!probe.ok) {
      this.lastError = probe.error ?? 'node unavailable';
      this.candidate = this.bestCandidate(this.selected?.id);
      this.state = this.candidate && this.selected ? 'switch-offered' : this.selected ? 'connection-lost' : 'offline';
      if (!this.selected) this.state = 'offline';
      void previousState;
      void previousCandidate;
      this.emit();
      return { ok: false, nodeId: node.id, session: 'unchecked', error: probe.error };
    }
    const session = await this.verifySession(node);
    this.selected = node;
    if (options.pin) this.pinnedNodeId = node.id;
    this.consecutiveFailures = 0;
    this.candidate = null;
    this.lastError = undefined;
    this.state = 'connected';
    this.initialized = true;
    this.persist();
    this.emit();
    return { ok: true, nodeId: node.id, session };
  }

  /** Confirms a user-approved switch to another trusted Node. */
  async confirmSwitch(nodeId: string): Promise<NodeSwitchResult> {
    const node = this.findTrustedNode(nodeId);
    if (!node) {
      return { ok: false, nodeId, session: 'unchecked', error: 'node is not trusted' };
    }
    if (this.selected && node.id === this.selected.id) {
      return this.retryCurrent();
    }
    const wasPinned = this.pinnedNodeId !== null;
    return this.activateNode(node, { pin: wasPinned });
  }

  /** Manual selection pins the node; automatic selection never moves a pin. */
  async selectManually(nodeId: string): Promise<NodeSwitchResult> {
    const node = this.findTrustedNode(nodeId);
    if (!node) return { ok: false, nodeId, session: 'unchecked', error: 'node is not trusted' };
    return this.activateNode(node, { pin: true });
  }

  unpin(): void {
    this.pinnedNodeId = null;
    this.persist();
    this.emit();
  }

  async refreshRegistry(): Promise<NodeSelectorSnapshot> {
    const cache = await this.options.registry.refresh();
    const previousSelected = this.selected;
    this.trusted = cache.payload.nodes;
    await this.probeAll(this.trusted);
    if (this.pinnedNodeId && !this.trusted.some((node) => node.id === this.pinnedNodeId)) {
      this.pinnedNodeId = null;
    }
    if (previousSelected) {
      const stillTrusted = this.trusted.find((node) => node.id === previousSelected.id);
      if (stillTrusted && this.probes.get(stillTrusted.id)?.ok) {
        this.selected = stillTrusted;
      } else {
        const candidate = this.bestCandidate(previousSelected.id);
        this.candidate = candidate;
        if (candidate && this.state === 'connected') {
          this.state = 'switch-offered';
        } else if (!candidate) {
          this.selected = null;
          this.state = 'offline';
        }
      }
    } else {
      this.selected = this.bestCandidate();
      this.state = this.selected ? 'connected' : 'offline';
    }
    this.persist();
    this.emit();
    return this.getSnapshot();
  }
}

export function trustedOriginFor(url: string, allowInsecureLoopback = false): string {
  return normalizeTrustedOrigin(url, allowInsecureLoopback);
}
