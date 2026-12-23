import { AvariError, isAvariError } from './errors';
import type { HttpTransport } from './http';
import { ClientStateStore, stripSecrets, type KeyValueStorage } from './storage';
import type {
  AuditEntry,
  DraftRecord,
  OperationRecord,
  OperationResponse,
  OperationStatus,
  StoredRequest,
} from './types';

export interface OperationTrackerOptions {
  cluster: string;
  transport: HttpTransport;
  storage: KeyValueStorage;
  getActiveNodeId: () => string | null;
  now?: () => number;
  onUnauthorized?: () => void;
}

export interface SubmitOperationInput {
  operationId?: string;
  kind: OperationRecord['kind'];
  action: string;
  title: string;
  targetId?: string;
  ownerId?: string;
  expectedVersion?: number;
  request: StoredRequest;
}

export interface OperationTrackerSnapshot {
  operations: OperationRecord[];
  drafts: DraftRecord[];
}

type Listener = () => void;

function statusFromError(error: unknown): { status: OperationStatus; message: string; retryable: boolean } {
  if (!isAvariError(error)) return { status: 'Unknown', message: 'Неизвестная ошибка', retryable: true };
  switch (error.kind) {
    case 'unauthorized':
      return { status: 'AuthRequired', message: error.message, retryable: true };
    case 'forbidden':
      return { status: 'Forbidden', message: error.message, retryable: false };
    case 'stale-trust':
      return { status: 'StaleTrust', message: error.message, retryable: false };
    case 'conflict':
      return { status: 'Conflict', message: error.message, retryable: false };
    case 'rejected':
      return { status: 'Rejected', message: error.message, retryable: false };
    case 'network':
      return { status: 'Unknown', message: error.message, retryable: true };
    case 'not-found':
      return { status: 'NotFound', message: error.message, retryable: false };
    default:
      return { status: 'Unknown', message: error.message, retryable: error.retryable };
  }
}

export class OperationTracker {
  private readonly store: ClientStateStore;
  private readonly now: () => number;
  private operations: OperationRecord[] = [];
  private drafts: DraftRecord[] = [];
  private readonly listeners = new Set<Listener>();
  private readonly draftListeners = new Set<Listener>();

  constructor(private readonly options: OperationTrackerOptions) {
    this.store = new ClientStateStore(options.storage);
    this.now = options.now ?? Date.now;
    this.operations = this.store.loadOperations(options.cluster);
    this.drafts = this.store.loadDrafts(options.cluster);
  }

  list(): OperationRecord[] {
    return [...this.operations].sort((a, b) => b.updatedAt.localeCompare(a.updatedAt));
  }

  get(operationId: string): OperationRecord | undefined {
    return this.operations.find((record) => record.operationId === operationId);
  }

  listDrafts(): DraftRecord[] {
    return [...this.drafts].sort((a, b) => b.updatedAt.localeCompare(a.updatedAt));
  }

  getDraft(id: string): DraftRecord | undefined {
    return this.drafts.find((draft) => draft.id === id);
  }

  subscribe(listener: Listener): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  /** Draft autosave must not look like a new/updated operation to consumers. */
  subscribeDrafts(listener: Listener): () => void {
    this.draftListeners.add(listener);
    return () => this.draftListeners.delete(listener);
  }

  private notify(listeners: Set<Listener>): void {
    for (const listener of listeners) {
      try {
        listener();
      } catch {
        // ignore listener failure
      }
    }
  }

  private emit(): void {
    this.store.saveOperations(this.options.cluster, this.operations);
    this.notify(this.listeners);
  }

  private emitDrafts(): void {
    this.store.saveDrafts(this.options.cluster, this.drafts);
    this.notify(this.draftListeners);
  }

  private upsert(record: OperationRecord): OperationRecord {
    const index = this.operations.findIndex((item) => item.operationId === record.operationId);
    if (index >= 0) this.operations[index] = record;
    else this.operations.push(record);
    this.emit();
    return record;
  }

  saveDraft(draft: Omit<DraftRecord, 'updatedAt' | 'cluster'> & { cluster?: string }): DraftRecord {
    const record: DraftRecord = {
      ...draft,
      cluster: draft.cluster ?? this.options.cluster,
      payload: stripSecrets(draft.payload),
      updatedAt: new Date(this.now()).toISOString(),
    };
    const index = this.drafts.findIndex((item) => item.id === record.id);
    if (index >= 0) this.drafts[index] = record;
    else this.drafts.push(record);
    this.emitDrafts();
    return record;
  }

  deleteDraft(id: string): void {
    this.drafts = this.drafts.filter((draft) => draft.id !== id);
    this.emitDrafts();
  }

  async submit(input: SubmitOperationInput): Promise<OperationRecord> {
    const operationId = input.operationId ?? input.request.body?.operation_id;
    if (typeof operationId !== 'string' || !operationId) {
      throw new AvariError('invalid', 'Операция без OperationID');
    }
    const now = new Date(this.now()).toISOString();
    const existing = this.get(operationId);
    if (existing && existing.status !== 'Draft' && existing.status !== 'Unknown' && existing.status !== 'AuthRequired' && existing.status !== 'Offline') {
      return existing;
    }
    const record: OperationRecord = {
      operationId,
      cluster: this.options.cluster,
      kind: input.kind,
      action: input.action,
      title: input.title,
      targetId: input.targetId,
      ownerId: input.ownerId,
      expectedVersion: input.expectedVersion,
      status: 'Submitting',
      createdAt: existing?.createdAt ?? now,
      updatedAt: now,
      lastNodeId: this.options.getActiveNodeId() ?? undefined,
      request: input.request,
    };
    this.upsert(record);
    return this.sendRecord(record);
  }

  private async sendRecord(record: OperationRecord): Promise<OperationRecord> {
    if (!record.request) throw new AvariError('invalid', 'У операции нет сохранённого запроса');
    const sending: OperationRecord = {
      ...record,
      status: 'Submitting',
      updatedAt: new Date(this.now()).toISOString(),
      lastNodeId: this.options.getActiveNodeId() ?? record.lastNodeId,
      error: undefined,
    };
    this.upsert(sending);
    try {
      // One safe retry on ambiguous network/TLS failures (for example nginx
      // bad record mac) with the exact same OperationID and body; the server
      // deduplicates by operation_id and payload digest.
      let response: OperationResponse | { operation_id?: string; status?: string } | undefined;
      for (let attempt = 0; attempt < 2; attempt += 1) {
        try {
          response = await this.options.transport.request<OperationResponse | { operation_id?: string; status?: string }>(
            record.request.method,
            record.request.path,
            { body: record.request.body },
          );
          break;
        } catch (error) {
          if (attempt === 0 && isAvariError(error) && error.kind === 'network') continue;
          throw error;
        }
      }
      if (!response) throw new AvariError('network', 'Ответ API Node не получен');
      const status = mapServerStatus(response?.status);
      const role = (response as { role?: string } | undefined)?.role;
      const version = (response as { version?: number } | undefined)?.version;
      const updated: OperationRecord = {
        ...sending,
        status: status ?? 'AcceptedLocally',
        httpStatus: status === 'Applied' ? 200 : 202,
        updatedAt: new Date(this.now()).toISOString(),
        lastNodeId: this.options.getActiveNodeId() ?? sending.lastNodeId,
        auditId: (response as { audit_id?: string })?.audit_id ?? sending.auditId,
        result: (role || typeof version === 'number') ? { ...sending.result, role, version } : sending.result,
        error: undefined,
      };
      return this.upsert(updated);
    } catch (error) {
      const mapped = statusFromError(error);
      if (mapped.status === 'AuthRequired') this.options.onUnauthorized?.();
      const updated: OperationRecord = {
        ...sending,
        status: mapped.status,
        httpStatus: isAvariError(error) ? error.status : undefined,
        error: mapped.message,
        updatedAt: new Date(this.now()).toISOString(),
      };
      this.upsert(updated);
      return updated;
    }
  }

  /** Re-sends the stored request with the same stable OperationID. */
  async resend(operationId: string): Promise<OperationRecord> {
    const record = this.get(operationId);
    if (!record) throw new AvariError('not-found', 'Операция не найдена локально');
    if (!record.request) throw new AvariError('invalid', 'Операция без сохранённого запроса');
    if (record.status === 'Applied' || record.status === 'Rejected') return record;
    return this.sendRecord(record);
  }

  async poll(operationId: string): Promise<OperationRecord> {
    const record = this.get(operationId);
    if (!record) throw new AvariError('not-found', 'Операция не найдена локально');
    if (record.status === 'Applied' || record.status === 'Rejected' || record.status === 'Conflict') {
      return record;
    }
    const query = record.kind === 'catalog' ? '?kind=catalog' : '';
    try {
      const response = await this.options.transport.request<OperationResponse>(
        'GET',
        `/api/v1/operations/${encodeURIComponent(operationId)}${query}`,
      );
      const status = mapServerStatus(response?.status) ?? 'AcceptedLocally';
      const updated: OperationRecord = {
        ...record,
        status,
        updatedAt: new Date(this.now()).toISOString(),
        lastNodeId: this.options.getActiveNodeId() ?? record.lastNodeId,
        auditId: response?.audit_id ?? record.auditId,
        result: response?.user_result
          ? { userId: response.user_result.user_id, version: response.user_result.version }
          : record.result,
        serverResult: response?.result ?? record.serverResult,
        error: response?.error,
      };
      return this.upsert(updated);
    } catch (error) {
      const mapped = statusFromError(error);
      if (mapped.status === 'AuthRequired') this.options.onUnauthorized?.();
      if (isAvariError(error) && error.status === 422) {
        return this.upsert({
          ...record,
          status: 'Rejected',
          httpStatus: 422,
          error: mapped.message,
          updatedAt: new Date(this.now()).toISOString(),
        });
      }
      if (mapped.status === 'NotFound') {
        return this.upsert({
          ...record,
          status: 'NotFound',
          error: 'Операция ещё не видна на текущем API Node',
          updatedAt: new Date(this.now()).toISOString(),
        });
      }
      if (mapped.status === 'AuthRequired' || mapped.status === 'Forbidden' || mapped.status === 'StaleTrust') {
        return this.upsert({
          ...record,
          status: mapped.status,
          error: mapped.message,
          updatedAt: new Date(this.now()).toISOString(),
        });
      }
      return this.upsert({
        ...record,
        error: mapped.message,
        updatedAt: new Date(this.now()).toISOString(),
      });
    }
  }

  /**
   * Called after a Node switch or page reload. Checks the operation on the new
   * Node by its stable ID; if unknown, re-sends the exact same request.
   */
  async resumeAfterSwitch(operationId: string): Promise<OperationRecord> {
    const record = this.get(operationId);
    if (!record) throw new AvariError('not-found', 'Операция не найдена локально');
    if (record.status === 'Applied' || record.status === 'Rejected') return record;
    let current = await this.poll(operationId);
    if (current.status === 'NotFound' || current.status === 'Unknown' || current.status === 'Offline') {
      current = await this.resend(operationId);
      if (current.status === 'AcceptedLocally' || current.status === 'Applying') {
        current = await this.poll(operationId);
      }
    }
    return current;
  }

  async pollUntilTerminal(
    operationId: string,
    options: { intervalMs?: number; timeoutMs?: number; signal?: AbortSignal } = {},
  ): Promise<OperationRecord> {
    const intervalMs = options.intervalMs ?? 500;
    const timeoutMs = options.timeoutMs ?? 30000;
    const started = this.now();
    let record = await this.poll(operationId);
    while (!['Applied', 'Rejected', 'Conflict', 'Forbidden', 'StaleTrust'].includes(record.status)) {
      if (options.signal?.aborted) break;
      if (this.now() - started >= timeoutMs) break;
      await new Promise((resolve) => setTimeout(resolve, intervalMs));
      record = await this.poll(operationId);
    }
    return record;
  }

  async fetchAudit(operationId: string): Promise<{ entries: AuditEntry[]; auditId?: string }> {
    const result = await this.options.transport.request<{ entries?: AuditEntry[]; audit_id?: string }>(
      'GET',
      `/api/v1/audit?operation_id=${encodeURIComponent(operationId)}`,
    );
    return { entries: Array.isArray(result?.entries) ? result.entries : [], auditId: result?.audit_id };
  }

  clearTerminal(): void {
    this.operations = this.operations.filter(
      (record) => !['Applied', 'Rejected', 'Conflict'].includes(record.status),
    );
    this.emit();
  }
}

function mapServerStatus(value: unknown): OperationStatus | null {
  switch (value) {
    case 'AcceptedLocally':
    case 'Applying':
    case 'Applied':
    case 'Failed':
    case 'Conflict':
    case 'Rejected':
    case 'Draft':
    case 'Submitting':
    case 'AuthRequired':
    case 'Forbidden':
    case 'StaleTrust':
    case 'Unknown':
    case 'Offline':
    case 'NotFound':
      return value;
    default:
      return null;
  }
}

export class DraftStore {
  constructor(private readonly tracker: OperationTracker) {}
  save(draft: Omit<DraftRecord, 'updatedAt' | 'cluster'> & { cluster?: string }): DraftRecord {
    return this.tracker.saveDraft(draft);
  }
  get(id: string): DraftRecord | undefined {
    return this.tracker.getDraft(id);
  }
  list(): DraftRecord[] {
    return this.tracker.listDrafts();
  }
  delete(id: string): void {
    this.tracker.deleteDraft(id);
  }
}
