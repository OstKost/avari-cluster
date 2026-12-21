import type { DraftRecord, OperationRecord } from './types';

export interface KeyValueStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
}

export class MemoryStorage implements KeyValueStorage {
  private readonly map = new Map<string, string>();
  getItem(key: string): string | null {
    return this.map.get(key) ?? null;
  }
  setItem(key: string, value: string): void {
    this.map.set(key, value);
  }
  removeItem(key: string): void {
    this.map.delete(key);
  }
}

export function browserSessionStorage(): KeyValueStorage {
  try {
    if (typeof window !== 'undefined' && window.sessionStorage) return withNamespace(window.sessionStorage, 'avari-session.');
  } catch {
    // Storage may be disabled (privacy mode); fall back to memory.
  }
  return new MemoryStorage();
}

export function browserLocalStorage(): KeyValueStorage {
  try {
    if (typeof window !== 'undefined' && window.localStorage) return withNamespace(window.localStorage, 'avari.');
  } catch {
    // Storage may be disabled; fall back to memory.
  }
  return new MemoryStorage();
}

function withNamespace(storage: Storage, prefix: string): KeyValueStorage {
  return {
    getItem: (key) => storage.getItem(prefix + key),
    setItem: (key, value) => storage.setItem(prefix + key, value),
    removeItem: (key) => storage.removeItem(prefix + key),
  };
}

export interface PersistedClientState {
  selectedNodeId?: string;
  pinnedNodeId?: string;
  lastSyncAt?: string;
  clientVersion: string;
}

export class ClientStateStore {
  constructor(private readonly storage: KeyValueStorage) {}

  private key(cluster: string): string {
    return `state.v1.${cluster}`;
  }
  private operationsKey(cluster: string): string {
    return `operations.v1.${cluster}`;
  }
  private draftsKey(cluster: string): string {
    return `drafts.v1.${cluster}`;
  }

  load(cluster: string, clientVersion: string): PersistedClientState {
    try {
      const raw = this.storage.getItem(this.key(cluster));
      if (!raw) return { clientVersion };
      const parsed = JSON.parse(raw) as Partial<PersistedClientState>;
      return {
        selectedNodeId: typeof parsed.selectedNodeId === 'string' ? parsed.selectedNodeId : undefined,
        pinnedNodeId: typeof parsed.pinnedNodeId === 'string' ? parsed.pinnedNodeId : undefined,
        lastSyncAt: typeof parsed.lastSyncAt === 'string' ? parsed.lastSyncAt : undefined,
        clientVersion,
      };
    } catch {
      return { clientVersion };
    }
  }

  save(cluster: string, state: PersistedClientState): void {
    try {
      this.storage.setItem(this.key(cluster), JSON.stringify(state));
    } catch {
      // Quota or disabled storage must not break the client.
    }
  }

  loadOperations(cluster: string): OperationRecord[] {
    try {
      const raw = this.storage.getItem(this.operationsKey(cluster));
      if (!raw) return [];
      const parsed = JSON.parse(raw);
      return Array.isArray(parsed) ? (parsed as OperationRecord[]) : [];
    } catch {
      return [];
    }
  }

  saveOperations(cluster: string, records: OperationRecord[]): void {
    try {
      this.storage.setItem(this.operationsKey(cluster), JSON.stringify(records.slice(-200)));
    } catch {
      // ignore
    }
  }

  loadDrafts(cluster: string): DraftRecord[] {
    try {
      const raw = this.storage.getItem(this.draftsKey(cluster));
      if (!raw) return [];
      const parsed = JSON.parse(raw);
      return Array.isArray(parsed) ? (parsed as DraftRecord[]) : [];
    } catch {
      return [];
    }
  }

  saveDrafts(cluster: string, drafts: DraftRecord[]): void {
    try {
      this.storage.setItem(this.draftsKey(cluster), JSON.stringify(drafts.slice(-100)));
    } catch {
      // ignore
    }
  }
}

const FORBIDDEN_KEYS = new Set([
  'password',
  'init_data',
  'initData',
  'token',
  'session',
  'csrf',
  'csrf_token',
  'session_token',
  'envelope',
  'credentials',
  'private_key',
  'privateKey',
  'vpn_config',
]);

/** Draft payloads must never contain credentials or secrets. */
export function stripSecrets<T>(value: T): T {
  if (Array.isArray(value)) return value.map((item) => stripSecrets(item)) as unknown as T;
  if (value && typeof value === 'object') {
    const result: Record<string, unknown> = {};
    for (const [key, inner] of Object.entries(value as Record<string, unknown>)) {
      if (FORBIDDEN_KEYS.has(key)) continue;
      result[key] = stripSecrets(inner);
    }
    return result as T;
  }
  return value;
}
