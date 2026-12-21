import * as ed from '@noble/ed25519';
import { sha512 } from '@noble/hashes/sha512';
import { concatBytes, fromBase64, fromBase64Url, fromUtf8, hexToBytes, toBase64Url, utf8 } from './encoding';
import { AvariError } from './errors';
import type { KeyValueStorage } from './storage';
import type { RegistryNode, RegistryPayload, SignedEnvelope } from './types';

// @noble/ed25519 v2 uses a pluggable SHA-512 for synchronous verify/sign.
ed.etc.sha512Sync = (...messages: Uint8Array[]) => sha512(ed.etc.concatBytes(...messages));

export const DISCOVERY_PREFIX = 'avari.discovery.v1\u0000';
export const REGISTRY_KEY_PREFIX = 'avari.registry-key-v1\u0000';

export interface RegistryCache {
  envelope: SignedEnvelope;
  version: number;
  digestHex: string;
  payload: RegistryPayload;
  receivedAt: string;
}

export interface RegistryVerifierOptions {
  cluster: string;
  pinnedKey: Uint8Array;
  now?: () => number;
  minVersion?: number;
  previous?: RegistryCache | null;
  allowInsecureLoopback?: boolean;
}

export function isLoopbackUrl(value: string): boolean {
  try {
    const url = new URL(value);
    if (url.protocol === 'https:') return false;
    if (url.protocol !== 'http:') return false;
    return url.hostname === 'localhost' || url.hostname === '127.0.0.1' || url.hostname === '[::1]' || url.hostname === '::1';
  } catch {
    return false;
  }
}

export function normalizeTrustedOrigin(value: string, allowInsecureLoopback = false): string {
  let url: URL;
  try {
    url = new URL(value);
  } catch {
    throw new AvariError('registry-rejected', 'Некорректный адрес API Node');
  }
  if (url.username || url.password || url.search || url.hash) {
    throw new AvariError('registry-rejected', 'Адрес API Node содержит запрещённые части');
  }
  if (url.pathname !== '/' && url.pathname !== '') {
    throw new AvariError('registry-rejected', 'Адрес API Node должен быть origin без пути');
  }
  if (url.protocol !== 'https:' && !(allowInsecureLoopback && isLoopbackUrl(value))) {
    throw new AvariError('registry-rejected', 'Доверенный API Node должен использовать HTTPS');
  }
  return url.origin;
}

export function strongRegistryHash(envelope: SignedEnvelope): string {
  return bytesOrHex(envelope.payload) + '.' + bytesOrHex(envelope.signature);
}

function bytesOrHex(value: string): string {
  try {
    return Array.from(fromBase64(value), (b) => b.toString(16).padStart(2, '0')).join('');
  } catch {
    return value;
  }
}

function verifyEd25519(signature: Uint8Array, message: Uint8Array, publicKey: Uint8Array): boolean {
  try {
    if (signature.length !== 64 || publicKey.length !== 32) return false;
    return ed.verify(signature, message, publicKey);
  } catch {
    return false;
  }
}

function decodeEnvelope(envelope: unknown): { payloadBytes: Uint8Array; signature: Uint8Array; payload: RegistryPayload } {
  if (!envelope || typeof envelope !== 'object') {
    throw new AvariError('registry-rejected', 'Реестр не является подписанным конвертом');
  }
  const record = envelope as Record<string, unknown>;
  if (typeof record.payload !== 'string' || typeof record.signature !== 'string' || !record.payload || !record.signature) {
    throw new AvariError('registry-rejected', 'Подписанный реестр неполон');
  }
  let payloadBytes: Uint8Array;
  let signature: Uint8Array;
  try {
    payloadBytes = fromBase64(record.payload);
    signature = fromBase64(record.signature);
  } catch {
    throw new AvariError('registry-rejected', 'Некорректная кодировка реестра');
  }
  let payload: unknown;
  try {
    payload = JSON.parse(fromUtf8(payloadBytes));
  } catch {
    throw new AvariError('registry-rejected', 'Payload реестра не является JSON');
  }
  if (!payload || typeof payload !== 'object') {
    throw new AvariError('registry-rejected', 'Payload реестра некорректен');
  }
  const p = payload as Record<string, unknown>;
  if (
    typeof p.cluster !== 'string' || p.cluster.length === 0 ||
    typeof p.version !== 'number' || !Number.isSafeInteger(p.version) || p.version <= 0 ||
    typeof p.expires !== 'number' || !Number.isFinite(p.expires) ||
    !Array.isArray(p.nodes) || p.nodes.length === 0 ||
    (p.revoked !== undefined && !Array.isArray(p.revoked))
  ) {
    throw new AvariError('registry-rejected', 'Payload реестра не прошёл схему');
  }
  const nodes: RegistryNode[] = [];
  const seen = new Set<string>();
  for (const node of p.nodes) {
    if (!node || typeof node !== 'object') throw new AvariError('registry-rejected', 'Некорректная запись Node');
    const n = node as Record<string, unknown>;
    if (typeof n.id !== 'string' || !/^[A-Za-z0-9_-]{1,128}$/.test(n.id) || typeof n.url !== 'string' || seen.has(n.id)) {
      throw new AvariError('registry-rejected', 'Некорректная запись Node');
    }
    seen.add(n.id);
    nodes.push({ id: n.id, url: n.url });
  }
  const revoked = p.revoked?.map((id) => {
    if (typeof id !== 'string') throw new AvariError('registry-rejected', 'Некорректный список отозванных Node');
    return id;
  });
  return {
    payloadBytes,
    signature,
    payload: {
      cluster: p.cluster,
      version: p.version,
      expires: p.expires,
      nodes,
      revoked,
      ...cacheExtension(p),
    } as RegistryPayload,
  };
}

function cacheExtension(payload: Record<string, unknown>): Partial<RegistryPayload> & { delegated_key?: string; delegated_signature?: string } {
  const extra: Record<string, unknown> = {};
  if (typeof payload.delegated_key === 'string') extra.delegated_key = payload.delegated_key;
  if (typeof payload.delegated_signature === 'string') extra.delegated_signature = payload.delegated_signature;
  return extra as Partial<RegistryPayload> & { delegated_key?: string; delegated_signature?: string };
}

/**
 * Verifies a signed discovery/registry envelope.
 *
 * - payload bytes are signed with Ed25519 over `avari.discovery.v1\0 + payload`
 * - if payload carries a delegated registry key, it must be signed by the pinned
 *   root over `avari.registry-key-v1\0 + rawKey + cluster`; the envelope is then
 *   verified with the delegated key.
 */
export function verifyRegistry(envelope: unknown, options: RegistryVerifierOptions): RegistryCache {
  const rawEnvelope = envelope as SignedEnvelope;
  const { payloadBytes, signature, payload } = decodeEnvelope(envelope);
  if (payload.cluster !== options.cluster) {
    throw new AvariError('registry-rejected', 'Реестр принадлежит другому кластеру');
  }
  const now = Math.floor((options.now ?? Date.now)() / 1000);
  if (payload.expires <= now) {
    throw new AvariError('registry-rejected', 'Срок действия реестра истёк');
  }
  if (options.pinnedKey.length !== 32) {
    throw new AvariError('registry-rejected', 'Не задан доверенный ключ реестра');
  }
  const delegatedKey = (payload as unknown as Record<string, unknown>).delegated_key;
  const delegatedSignature = (payload as unknown as Record<string, unknown>).delegated_signature;
  let verifyingKey = options.pinnedKey;
  if (delegatedKey !== undefined || delegatedSignature !== undefined) {
    if (typeof delegatedKey !== 'string' || typeof delegatedSignature !== 'string') {
      throw new AvariError('registry-rejected', 'Неполная цепочка ключа реестра');
    }
    let rawKey: Uint8Array;
    let rawSig: Uint8Array;
    try {
      rawKey = fromBase64Url(delegatedKey);
      rawSig = fromBase64Url(delegatedSignature);
    } catch {
      throw new AvariError('registry-rejected', 'Некорректная цепочка ключа реестра');
    }
    const delegationMessage = concatBytes(utf8(REGISTRY_KEY_PREFIX), rawKey, utf8('\u0000' + options.cluster));
    if (!verifyEd25519(rawSig, delegationMessage, options.pinnedKey)) {
      throw new AvariError('registry-rejected', 'Делегированный ключ реестра не подписан доверенным корнем');
    }
    verifyingKey = rawKey;
  }
  const message = concatBytes(utf8(DISCOVERY_PREFIX), payloadBytes);
  if (!verifyEd25519(signature, message, verifyingKey)) {
    throw new AvariError('registry-rejected', 'Подпись реестра недействительна');
  }

  const normalizedNodes: RegistryNode[] = [];
  for (const node of payload.nodes) {
    const url = normalizeTrustedOrigin(node.url, options.allowInsecureLoopback);
    normalizedNodes.push({ id: node.id, url });
  }
  const revoked = new Set(payload.revoked ?? []);
  const activeNodes = normalizedNodes.filter((node) => !revoked.has(node.id));
  if (activeNodes.length === 0) {
    throw new AvariError('registry-rejected', 'В реестре нет активных доверенных Node');
  }
  const digestHex = bytesOrHex(rawEnvelope.payload) + '.' + bytesOrHex(rawEnvelope.signature);
  const previous = options.previous;
  if (previous) {
    if (payload.version < previous.version) {
      throw new AvariError('registry-rejected', 'Откат версии реестра запрещён');
    }
    if (payload.version === previous.version && strongRegistryHash(rawEnvelope) !== previous.digestHex) {
      throw new AvariError('registry-rejected', 'Конфликт версии реестра (fork) запрещён');
    }
  }
  if (options.minVersion !== undefined && payload.version < options.minVersion) {
    throw new AvariError('registry-rejected', 'Версия реестра ниже принятой');
  }
  const normalizedPayload: RegistryPayload = { ...payload, nodes: activeNodes };
  return {
    envelope: rawEnvelope,
    version: payload.version,
    digestHex,
    payload: normalizedPayload,
    receivedAt: new Date().toISOString(),
  };
}

export interface RegistryClientOptions {
  cluster: string;
  pinnedKeyHex: string;
  seedUrls: string[];
  fetch?: (input: string | URL, init?: RequestInit) => Promise<Response>;
  timeoutMs?: number;
  now?: () => number;
  storage?: KeyValueStorage;
  allowInsecureLoopback?: boolean;
}

/** Loads, verifies and caches a signed registry from discovery endpoints or cache. */
export class RegistryClient {
  private readonly storage?: KeyValueStorage;
  private readonly fetchImpl: (input: string | URL, init?: RequestInit) => Promise<Response>;
  private readonly timeoutMs: number;
  private readonly now: () => number;
  private cached: RegistryCache | null = null;

  constructor(private readonly options: RegistryClientOptions) {
    this.storage = options.storage;
    this.fetchImpl = options.fetch ?? ((input, init) => globalThis.fetch(input, init));
    this.timeoutMs = options.timeoutMs ?? 5000;
    this.now = options.now ?? Date.now;
    this.cached = this.loadCache();
  }

  private cacheKey(): string {
    return `registry.v1.${this.options.cluster}`;
  }

  private loadCache(): RegistryCache | null {
    if (!this.storage) return null;
    try {
      const raw = this.storage.getItem(this.cacheKey());
      if (!raw) return null;
      const parsed = JSON.parse(raw) as RegistryCache;
      if (!parsed || typeof parsed !== 'object' || !parsed.envelope) return null;
      const verified = verifyRegistry(parsed.envelope, {
        cluster: this.options.cluster,
        pinnedKey: hexToBytes(this.options.pinnedKeyHex),
        now: this.now,
        allowInsecureLoopback: this.options.allowInsecureLoopback,
      });
      return { ...verified, receivedAt: parsed.receivedAt ?? verified.receivedAt };
    } catch {
      return null;
    }
  }

  get current(): RegistryCache | null {
    return this.cached;
  }

  private async fetchEnvelope(url: string): Promise<SignedEnvelope> {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), this.timeoutMs);
    try {
      const response = await this.fetchImpl(`${url.replace(/\/+$/, '')}/api/v1/discovery`, {
        method: 'GET',
        headers: { Accept: 'application/json' },
        cache: 'no-store',
        signal: controller.signal,
      });
      if (!response.ok) {
        throw new AvariError('registry-rejected', `Discovery вернул HTTP ${response.status}`);
      }
      const body = (await response.json()) as unknown;
      return body as SignedEnvelope;
    } catch (error) {
      if (error instanceof AvariError) throw error;
      throw new AvariError('network', 'Не удалось получить реестр discovery', { cause: error });
    } finally {
      clearTimeout(timer);
    }
  }

  /**
   * Tries every seed in parallel and accepts the highest valid version.
   * Invalid, expired, rolled-back or forked envelopes never replace the cache.
   */
  async refresh(seedUrls: string[] = this.options.seedUrls): Promise<RegistryCache> {
    const pinnedKey = hexToBytes(this.options.pinnedKeyHex);
    const errors: AvariError[] = [];
    const results = await Promise.allSettled(
      seedUrls.map(async (url) => {
        const origin = normalizeTrustedOrigin(url, this.options.allowInsecureLoopback);
        const envelope = await this.fetchEnvelope(origin);
        return verifyRegistry(envelope, {
          cluster: this.options.cluster,
          pinnedKey,
          now: this.now,
          previous: this.cached,
          allowInsecureLoopback: this.options.allowInsecureLoopback,
        });
      }),
    );
    let best: RegistryCache | null = null;
    for (const result of results) {
      if (result.status === 'fulfilled') {
        if (!best || result.value.version > best.version) best = result.value;
      } else {
        errors.push(result.reason instanceof AvariError ? result.reason : new AvariError('registry-rejected', 'Реестр отклонён'));
      }
    }
    if (best) {
      this.cached = best;
      try {
        this.storage?.setItem(this.cacheKey(), JSON.stringify({ ...best, payload: { ...best.payload, envelope: undefined } }));
        // Store the original envelope separately to keep exact replay bytes.
        this.storage?.setItem(`${this.cacheKey()}.envelope`, JSON.stringify(best.envelope));
      } catch {
        // ignore storage failures
      }
      return best;
    }
    if (this.cached && this.cached.payload.expires > Math.floor(this.now() / 1000)) return this.cached;
    throw new AvariError('no-trusted-nodes', errors[0]?.message ?? 'Нет действительного доверенного реестра', {
      code: 'no_trusted_nodes',
      details: { errors: errors.map((e) => e.message) },
    });
  }

  /** Normalizes seeds from local bootstrap; used only when discovery is unreachable. */
  seedNodes(): RegistryNode[] {
    const seen = new Set<string>();
    const result: RegistryNode[] = [];
    for (const seed of this.options.seedUrls) {
      const url = normalizeTrustedOrigin(seed, this.options.allowInsecureLoopback);
      if (seen.has(url)) continue;
      seen.add(url);
      result.push({ id: `seed-${result.length + 1}`, url });
    }
    return result;
  }
}

/** Signs a registry envelope. Test/fixture helper; production authorities sign offline. */
export function signRegistryPayload(
  payload: RegistryPayload,
  privateKey: Uint8Array,
  options: { delegatedKey?: Uint8Array; delegatedRootKey?: Uint8Array } = {},
): SignedEnvelope {
  if (!payload.nodes.length) throw new AvariError('registry-rejected', 'Реестр не может быть пустым');
  const data: RegistryPayload = { ...payload };
  if (options.delegatedKey) {
    if (!options.delegatedRootKey) throw new AvariError('registry-rejected', 'Нужен корневой ключ для делегирования');
    const rawKey = options.delegatedKey;
    const delegationMessage = concatBytes(utf8(REGISTRY_KEY_PREFIX), rawKey, utf8('\u0000' + payload.cluster));
    const delegatedSignature = ed.sign(delegationMessage, options.delegatedRootKey);
    (data as unknown as Record<string, unknown>).delegated_key = toBase64Url(rawKey);
    (data as unknown as Record<string, unknown>).delegated_signature = toBase64Url(delegatedSignature);
  }
  const payloadBytes = utf8(JSON.stringify(data));
  const signature = ed.sign(concatBytes(utf8(DISCOVERY_PREFIX), payloadBytes), privateKey);
  return { payload: btoa(String.fromCharCode(...payloadBytes)), signature: btoa(String.fromCharCode(...signature)) };
}
