import { AvariError, classifyHttpError, errorMessage, networkError } from './errors';

export type FetchLike = (input: string | URL, init?: RequestInit) => Promise<Response>;

export interface HttpRequestOptions {
  body?: unknown;
  headers?: Record<string, string>;
  authenticated?: boolean;
  timeoutMs?: number;
  baseUrl?: string;
  raw?: boolean;
  signal?: AbortSignal;
}

export interface RawResponse {
  status: number;
  bytes: Uint8Array;
  headers: Headers;
}

export interface HttpTransportOptions {
  fetch?: FetchLike;
  getBaseUrl: () => string | null;
  getCsrf: () => string | null;
  defaultTimeoutMs?: number;
}

const MUTATING = new Set(['POST', 'PUT', 'PATCH', 'DELETE']);

export class HttpTransport {
  private readonly fetchImpl: FetchLike;
  private readonly timeoutMs: number;

  constructor(private readonly options: HttpTransportOptions) {
    const injected = options.fetch;
    this.fetchImpl = injected ?? ((input, init) => globalThis.fetch(input, init));
    this.timeoutMs = options.defaultTimeoutMs ?? 15000;
  }

  private resolveUrl(path: string, baseUrl?: string): string {
    const base = baseUrl ?? this.options.getBaseUrl();
    if (!base && !/^https?:\/\//.test(path)) {
      throw new AvariError('no-trusted-nodes', 'Нет активного API Node', { code: 'no_trusted_nodes' });
    }
    if (/^https?:\/\//.test(path)) return path;
    return `${(base ?? '').replace(/\/+$/, '')}${path.startsWith('/') ? path : `/${path}`}`;
  }

  async request<T = unknown>(method: string, path: string, options: HttpRequestOptions = {}): Promise<T> {
    const raw = await this.requestRaw(method, path, options);
    if (raw.bytes.length === 0) return undefined as T;
    const text = new TextDecoder().decode(raw.bytes);
    if (!text.trim()) return undefined as T;
    try {
      return JSON.parse(text) as T;
    } catch {
      throw new AvariError('unavailable', 'Ответ API Node не является JSON', { status: raw.status, code: 'invalid_json' });
    }
  }

  async requestRaw(method: string, path: string, options: HttpRequestOptions = {}): Promise<RawResponse> {
    const baseUrl = options.baseUrl;
    const url = this.resolveUrl(path, baseUrl);
    const upper = method.toUpperCase();
    const headers: Record<string, string> = { Accept: 'application/json', ...(options.headers ?? {}) };
    if (!headers['Cache-Control']) headers['Cache-Control'] = 'no-store';
    let body: BodyInit | undefined;
    if (options.body !== undefined) {
      headers['Content-Type'] = headers['Content-Type'] ?? 'application/json';
      body = JSON.stringify(options.body);
    }
    if (MUTATING.has(upper) && options.authenticated !== false) {
      const csrf = this.options.getCsrf();
      if (csrf) headers['X-Avari-CSRF'] = csrf;
    }
    if (options.authenticated !== false) headers['X-Avari-Request'] = 'client-sdk';

    const controller = new AbortController();
    const timeoutMs = options.timeoutMs ?? this.timeoutMs;
    const timer = setTimeout(() => controller.abort(), timeoutMs);
    const onAbort = () => controller.abort();
    if (options.signal) {
      if (options.signal.aborted) controller.abort();
      else options.signal.addEventListener('abort', onAbort, { once: true });
    }
    let response: Response;
    try {
      response = await this.fetchImpl(url, {
        method: upper,
        headers,
        body,
        credentials: 'include',
        cache: 'no-store',
        redirect: 'error',
        signal: controller.signal,
      });
    } catch (error) {
      throw networkError(error);
    } finally {
      clearTimeout(timer);
      options.signal?.removeEventListener('abort', onAbort);
    }
    const bytes = new Uint8Array(await response.arrayBuffer());
    if (!response.ok) {
      let parsed: unknown = null;
      const text = new TextDecoder().decode(bytes);
      if (text.trim()) {
        try {
          parsed = JSON.parse(text);
        } catch {
          parsed = { error: errorMessage({ error: text.slice(0, 200) }) ? text.slice(0, 200) : `HTTP ${response.status}` };
        }
      }
      throw classifyHttpError(response.status, parsed, { path });
    }
    return { status: response.status, bytes, headers: response.headers };
  }
}
