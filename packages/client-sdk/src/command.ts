import { utf8 } from './encoding';
import { AvariError } from './errors';
import type { SessionState } from './types';

export const SESSION_COMMAND_VERSION = 'avari-session-command-v1';

export interface SessionCommand {
  v: typeof SESSION_COMMAND_VERSION;
  cluster: string;
  operation_id: string;
  actor_id: string;
  grant_id: string;
  action: string;
  owner_id: string;
  profile_id: string;
  expected_version: number;
  payload_sha256: string;
}

export interface BuildSessionCommandInput {
  session: SessionState;
  /** Exact JSON text of payload; when omitted JSON.stringify(payload) is used. */
  payloadJson?: string;
  operationId: string;
  grantId: string;
  action: string;
  ownerId?: string;
  targetId?: string;
  expectedVersion?: number;
  payload?: unknown;
}

export async function sha256Hex(value: unknown): Promise<string> {
  const bytes = utf8(typeof value === 'string' ? value : JSON.stringify(value ?? null));
  if (!globalThis.crypto?.subtle) {
    throw new AvariError('unavailable', 'WebCrypto SHA-256 недоступен');
  }
  const buffer = new ArrayBuffer(bytes.byteLength);
  new Uint8Array(buffer).set(bytes);
  const digest = await globalThis.crypto.subtle.digest('SHA-256', buffer);
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, '0')).join('');
}

export function randomId(prefix = ''): string {
  const raw = globalThis.crypto?.randomUUID?.() ?? `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
  return prefix ? `${prefix}-${raw}` : raw;
}

export async function buildSessionCommand(input: BuildSessionCommandInput): Promise<SessionCommand> {
  const { session } = input;
  if (!session.authenticated) throw new AvariError('unauthorized', 'Требуется вход');
  if (!input.operationId || !/^[A-Za-z0-9_-]{1,128}$/.test(input.operationId)) {
    throw new AvariError('invalid', 'Некорректный OperationID');
  }
  if (!input.grantId) throw new AvariError('forbidden', 'Нет действующего grant для действия');
  const cluster = session.cluster;
  const actorId = session.actorId;
  const ownerId = input.ownerId ?? 'owner';
  const target = input.targetId ?? '-';
  const expectedVersion = input.expectedVersion ?? 0;
  const payloadText = input.payloadJson ?? JSON.stringify(input.payload ?? {});
  const payloadSha = await sha256Hex(payloadText);
  return {
    v: SESSION_COMMAND_VERSION,
    cluster,
    operation_id: input.operationId,
    actor_id: actorId,
    grant_id: input.grantId,
    action: input.action,
    owner_id: ownerId,
    profile_id: target,
    expected_version: expectedVersion,
    payload_sha256: payloadSha,
  };
}

/** Wire body of POST /api/v1/session/commands (OpenAPI SessionCommandRequest). */
export function sessionCommandBody(command: SessionCommand, fields: Record<string, unknown> = {}): Record<string, unknown> {
  return { grant: fields.grant ?? '', command, payload: fields.payload ?? {} };
}
