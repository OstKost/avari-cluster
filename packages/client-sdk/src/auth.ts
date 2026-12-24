import { fromBase64Url, toBase64Url, utf8 } from './encoding';
import { AvariError, isAvariError } from './errors';
import type { HttpTransport } from './http';
import type { KeyValueStorage } from './storage';
import type {
  MCPTokenCreated,
  MCPTokenListResponse,
  MCPTokenView,
  RegistrationAccepted,
  SelfAccountResponse,
  SessionGrant,
  SessionInfoResponse,
  SessionIssued,
  SessionState,
  TelegramBotLoginStart,
} from './types';

export interface AuthSessionOptions {
  cluster: string;
  transport: HttpTransport;
  storage?: KeyValueStorage;
  now?: () => number;
}

export interface PasskeyChallengeResponse {
  challenge_id: string;
  challenge: string;
  rp_id: string;
}

function toArrayBuffer(bytes: Uint8Array): ArrayBuffer {
  const buffer = new ArrayBuffer(bytes.byteLength);
  new Uint8Array(buffer).set(bytes);
  return buffer;
}

function hasControlChars(value: string): boolean {
  for (const char of value) {
    const code = char.charCodeAt(0);
    if (code < 0x20 || code === 0x7f) return true;
  }
  return false;
}

export class AuthSession {
  private state: SessionState | null = null;
  private readonly now: () => number;
  private readonly listeners = new Set<() => void>();

  constructor(private readonly options: AuthSessionOptions) {
    this.now = options.now ?? Date.now;
    this.state = this.restore();
  }

  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  private notify(): void {
    for (const listener of this.listeners) {
      try {
        listener();
      } catch {
        // listeners must not break session state
      }
    }
  }

  private storageKey(): string {
    return `auth.v1.${this.options.cluster}`;
  }

  private restore(): SessionState | null {
    try {
      const raw = this.options.storage?.getItem(this.storageKey());
      if (!raw) return null;
      const parsed = JSON.parse(raw) as Partial<SessionState>;
      if (!parsed.actorId || !parsed.role || !parsed.csrfToken || !parsed.nodeId || !parsed.cluster) return null;
      return {
        actorId: parsed.actorId,
        role: parsed.role,
        csrfToken: parsed.csrfToken,
        nodeId: parsed.nodeId,
        cluster: parsed.cluster,
        permissions: Array.isArray(parsed.permissions) ? parsed.permissions : [],
        grants: Array.isArray(parsed.grants) ? parsed.grants : [],
        authenticated: true,
        login: typeof parsed.login === 'string' ? parsed.login : undefined,
        passkey_enrolled: parsed.passkey_enrolled === true,
        ...(typeof parsed.name === 'string' ? { name: parsed.name } : {}),
        ...(typeof parsed.telegram_bound === 'boolean' ? { telegram_bound: parsed.telegram_bound } : {}),
      };
    } catch {
      return null;
    }
  }

  private persist(): void {
    try {
      if (!this.state) this.options.storage?.removeItem(this.storageKey());
      else this.options.storage?.setItem(this.storageKey(), JSON.stringify(this.state));
    } catch {
      // session storage can be unavailable in restricted browsers
    }
  }

  get session(): SessionState | null {
    return this.state;
  }

  get csrfToken(): string | null {
    return this.state?.csrfToken ?? null;
  }

  get isAuthenticated(): boolean {
    return !!this.state?.authenticated;
  }

  private setFromIssued(issued: SessionIssued, nodeId: string, login?: string): SessionState {
    if (!issued || typeof issued.actor_id !== 'string' || typeof issued.role !== 'string' || typeof issued.csrf_token !== 'string' || issued.csrf_token.length < 32) {
      throw new AvariError('unavailable', 'Некорректный ответ входа');
    }
    const previousEnrolled = this.state?.actorId === issued.actor_id ? this.state.passkey_enrolled === true : false;
    const previousName = this.state?.actorId === issued.actor_id && typeof this.state.name === 'string' ? this.state.name : undefined;
    this.state = {
      actorId: issued.actor_id,
      role: issued.role,
      csrfToken: issued.csrf_token,
      nodeId: issued.node_id ?? nodeId,
      cluster: issued.cluster ?? this.options.cluster,
      permissions: [],
      grants: [],
      authenticated: true,
      login: login ?? this.state?.login,
      passkey_enrolled: previousEnrolled,
      ...(previousName !== undefined ? { name: previousName } : {}),
    };
    this.persist();
    return this.state;
  }

  /**
   * Public self-registration. Server returns generic 202 Pending for valid
   * requests (including duplicate logins) and never issues a session here.
   */
  async registerPassword(login: string, password: string, name?: string): Promise<RegistrationAccepted> {
    if (!login.trim() || !password) throw new AvariError('invalid', 'Укажите логин и пароль');
    const displayName = name?.trim();
    const accepted = await this.options.transport.request<RegistrationAccepted>('POST', '/api/v1/auth/register', {
      body: { login: login.trim(), password, ...(displayName ? { name: displayName } : {}) },
      authenticated: false,
    });
    if (!accepted || accepted.status !== 'Pending') {
      throw new AvariError('unavailable', 'Некорректный ответ регистрации');
    }
    return accepted;
  }

  /**
   * Public password reset request. The server stores only a hash of the
   * proposed new password and an administrator must approve it before the
   * current password stops working. A valid request always receives the
   * generic Pending response.
   */
  async requestPasswordReset(login: string, password: string): Promise<RegistrationAccepted> {
    if (!login.trim() || !password) throw new AvariError('invalid', 'Укажите логин и новый пароль');
    const accepted = await this.options.transport.request<RegistrationAccepted>('POST', '/api/v1/auth/password/reset', {
      body: { login: login.trim(), password },
      authenticated: false,
    });
    if (!accepted || accepted.status !== 'Pending') {
      throw new AvariError('unavailable', 'Некорректный ответ сброса пароля');
    }
    return accepted;
  }

  async loginPassword(login: string, password: string, nodeId: string): Promise<SessionState> {
    if (!login.trim() || !password) throw new AvariError('invalid', 'Укажите логин и пароль');
    const issued = await this.options.transport.request<SessionIssued>('POST', '/api/v1/auth/password/login', {
      body: { login: login.trim(), password },
      authenticated: false,
    });
    const state = this.setFromIssued(issued, nodeId, login.trim());
    await this.loadSessionInfo(nodeId).catch(() => undefined);
    return this.state ?? state;
  }

  async loginTma(initData: string, nodeId: string): Promise<SessionState> {
    if (!initData) throw new AvariError('invalid', 'Telegram initData отсутствует');
    const issued = await this.options.transport.request<SessionIssued>('POST', '/api/v1/auth/tma', {
      body: { init_data: initData },
      authenticated: false,
    });
    const state = this.setFromIssued(issued, nodeId);
    await this.loadSessionInfo(nodeId).catch(() => undefined);
    return this.state ?? state;
  }

  async loginTelegramWeb(data: Record<string, string>, nodeId: string): Promise<SessionState> {
    if (!data || !data.id || !data.hash) {
      throw new AvariError('invalid', 'Данные Telegram-входа отсутствуют');
    }
    const issued = await this.options.transport.request<SessionIssued>('POST', '/api/v1/auth/telegram/web', {
      body: { data },
      authenticated: false,
    });
    const state = this.setFromIssued(issued, nodeId);
    await this.loadSessionInfo(nodeId).catch(() => undefined);
    return this.state ?? state;
  }

  /**
   * Starts a Telegram bot deep-link sign-in request. The returned token goes
   * into t.me/<bot>?start=login_<token>; poll_token stays in the browser and
   * is required to exchange the approved request for a session.
   */
  async startTelegramLogin(): Promise<TelegramBotLoginStart> {
    const result = await this.options.transport.request<Partial<TelegramBotLoginStart>>('POST', '/api/v1/auth/telegram/bot/start', {
      body: {},
      authenticated: false,
    });
    if (
      !result ||
      typeof result.token !== 'string' || !result.token ||
      typeof result.poll_token !== 'string' || !result.poll_token ||
      typeof result.expires_at !== 'string' || !result.expires_at
    ) {
      throw new AvariError('unavailable', 'Некорректный ответ запуска Telegram-входа');
    }
    return { token: result.token, poll_token: result.poll_token, expires_at: result.expires_at };
  }

  /**
   * Polls a Telegram bot sign-in request. Returns null while the bot awaits
   * confirmation; once approved the request is consumed and a session is set.
   */
  async pollTelegramLogin(token: string, pollToken: string, nodeId: string): Promise<SessionState | null> {
    if (!token || !pollToken) {
      throw new AvariError('invalid', 'Не хватает данных Telegram-входа');
    }
    const result = await this.options.transport.request<SessionIssued | { status?: string }>('POST', '/api/v1/auth/telegram/bot/exchange', {
      body: { token, poll_token: pollToken },
      authenticated: false,
    });
    if (result && typeof result === 'object' && (result as { status?: unknown }).status === 'pending') {
      return null;
    }
    const state = this.setFromIssued(result as SessionIssued, nodeId);
    await this.loadSessionInfo(nodeId).catch(() => undefined);
    return this.state ?? state;
  }

  /** Loads role/grants for the current Node session. Contract: GET /api/v1/session. */
  async loadSessionInfo(_nodeId: string): Promise<SessionState | null> {
    if (!this.state) return null;
    try {
      const info = await this.options.transport.request<SessionInfoResponse>('GET', '/api/v1/session', {
        authenticated: true,
      });
      if (info.actor_id) this.state.actorId = info.actor_id;
      if (info.role) this.state.role = info.role;
      if (info.csrf_token) this.state.csrfToken = info.csrf_token;
      if (info.node_id) this.state.nodeId = info.node_id;
      if (Array.isArray(info.permissions)) this.state.permissions = info.permissions;
      if (Array.isArray(info.grants)) this.state.grants = info.grants;
      if (typeof info.name === 'string') this.state.name = info.name;
      if (typeof info.telegram_bound === 'boolean') this.state.telegram_bound = info.telegram_bound;
      this.persist();
      this.notify();
      return this.state;
    } catch (error) {
      if (isAvariError(error) && error.kind === 'not-found') return this.state;
      if (isAvariError(error) && (error.kind === 'unauthorized' || error.kind === 'forbidden')) {
        // Contract: GET /api/v1/session returns 401 for a missing/expired
        // session. Older Node wrappers returned an empty 403 for the same
        // condition; either way the cached local session is not accepted and
        // must be cleared so the UI asks for re-authentication instead of
        // showing stale grants and a cascade of "forbidden" errors.
        this.clear();
        return null;
      }
      throw error;
    }
  }

  async logout(): Promise<void> {
    try {
      await this.options.transport.request<void>('POST', '/api/v1/auth/logout', { authenticated: true });
    } catch (error) {
      if (!(isAvariError(error) && error.kind === 'unauthorized')) throw error;
    } finally {
      this.clear();
    }
  }

  clear(): void {
    const hadState = this.state !== null;
    this.state = null;
    this.persist();
    if (hadState) this.notify();
  }

  /**
   * Checks whether the Node-local session is accepted by the target Node.
   * 401 -> reauthentication required; 403 -> refusal without retry.
   * Probe uses operations read route which returns 404 for authorized callers.
   */
  async verifyOnNode(nodeId: string, baseUrl: string): Promise<'accepted' | 'reauth-required' | 'forbidden'> {
    if (!this.state) return 'reauth-required';
    try {
      await this.options.transport.request('GET', '/api/v1/operations/session-probe', {
        authenticated: true,
        baseUrl,
      });
      return 'accepted';
    } catch (error) {
      if (isAvariError(error) && error.kind === 'unauthorized') return 'reauth-required';
      if (isAvariError(error) && (error.kind === 'forbidden' || error.kind === 'stale-trust')) return 'forbidden';
      if (isAvariError(error) && error.kind === 'not-found') return 'accepted';
      throw error;
    }
  }

  /** Checks the server-provided permissions for the current session role. */
  hasPermission(action: string | string[]): boolean {
    if (!this.state) return false;
    const actions = Array.isArray(action) ? action : [action];
    const permissions = this.state.permissions ?? [];
    return actions.some((item) => permissions.includes(item) || permissions.includes('*'));
  }

  get permissions(): string[] {
    return this.state?.permissions ?? [];
  }

  findGrant(action: string, target: { ownerId?: string; profileId?: string } = {}): SessionGrant | null {
    if (!this.state) return null;
    const nowSeconds = Math.floor(this.now() / 1000);
    const matching = this.state.grants.find((grant) => {
      if (grant.revoked) return false;
      if (grant.action !== action && grant.action !== '*') return false;
      if (grant.owner_id && target.ownerId && grant.owner_id !== target.ownerId) return false;
      if (grant.profile_id && target.profileId && grant.profile_id !== target.profileId) return false;
      if (grant.not_before && nowSeconds < grant.not_before) return false;
      if (grant.not_after && nowSeconds >= grant.not_after) return false;
      return true;
    });
    return matching ?? null;
  }

  get grants(): SessionGrant[] {
    return this.state?.grants ?? [];
  }

  /** Links a Telegram account verified by Login Widget callback data. */
  async linkTelegramAccount(data: Record<string, string>): Promise<{ telegram_bound: boolean }> {
    if (!this.state) throw new AvariError('unauthorized', 'Требуется вход');
    if (!data || !data.id || !data.hash) {
      throw new AvariError('invalid', 'Данные Telegram-привязки отсутствуют');
    }
    const result = await this.options.transport.request<{ telegram_bound?: boolean }>('POST', '/api/v1/self/telegram/link', {
      body: { data },
      authenticated: true,
    });
    if (!result || typeof result.telegram_bound !== 'boolean') {
      throw new AvariError('unavailable', 'Некорректный ответ привязки Telegram');
    }
    this.state = { ...this.state, telegram_bound: result.telegram_bound };
    this.persist();
    this.notify();
    return { telegram_bound: result.telegram_bound };
  }

  /** Creates a single-use deep-link token for Telegram account linking via the bot. */
  async createTelegramLinkToken(): Promise<{ token: string; expires_at: string }> {
    if (!this.state) throw new AvariError('unauthorized', 'Требуется вход');
    if (!this.state.telegram_bound) {
      const result = await this.options.transport.request<{ token?: string; expires_at?: string }>('POST', '/api/v1/self/telegram/link-token', {
        body: {},
        authenticated: true,
      });
      if (!result || typeof result.token !== 'string' || !result.token || typeof result.expires_at !== 'string' || !result.expires_at) {
        throw new AvariError('unavailable', 'Некорректный ответ создания токена привязки Telegram');
      }
      return { token: result.token, expires_at: result.expires_at };
    }
    throw new AvariError('conflict', 'Telegram уже привязан к этому аккаунту', { code: 'telegram_already_bound' });
  }

  get connectedTelegram(): boolean {
    return this.state?.telegram_bound === true;
  }

  /**
   * Lists metadata of MCP tokens owned by the authenticated account. The raw
   * token value and its hash are never returned by the server here.
   */
  async listMcpTokens(): Promise<MCPTokenView[]> {
    if (!this.state) throw new AvariError('unauthorized', 'Требуется вход');
    const result = await this.options.transport.request<Partial<MCPTokenListResponse>>('GET', '/api/v1/self/mcp/tokens', {
      authenticated: true,
    });
    if (!result || !Array.isArray(result.tokens)) {
      throw new AvariError('unavailable', 'Некорректный ответ списка MCP-токенов');
    }
    return result.tokens.map((token) => ({
      id: String(token.id),
      name: String(token.name),
      scopes: Array.isArray(token.scopes) ? token.scopes.map(String) : [],
      created_at: String(token.created_at),
      expires_at: String(token.expires_at),
      ...(typeof token.revoked_at === 'string' ? { revoked_at: token.revoked_at } : {}),
      ...(typeof token.last_used_at === 'string' ? { last_used_at: token.last_used_at } : {}),
      active: token.active === true,
    }));
  }

  /**
   * Creates an MCP token for the authenticated account. The raw token is
   * returned only in this call's result for one-time display; it is never
   * written to session state, storage, drafts or logs.
   */
  async createMcpToken(input: { name: string; scopes: string[] }): Promise<MCPTokenCreated> {
    if (!this.state) throw new AvariError('unauthorized', 'Требуется вход');
    const name = typeof input?.name === 'string' ? input.name.trim() : '';
    if (!name || [...name].length > 64 || hasControlChars(name)) {
      throw new AvariError('invalid', 'Название токена должно быть от 1 до 64 символов и без управляющих символов');
    }
    const rawScopes = input?.scopes;
    const scopes = Array.isArray(rawScopes) ? rawScopes.filter((scope): scope is string => typeof scope === 'string') : [];
    if (!Array.isArray(rawScopes) || scopes.length === 0 || scopes.length !== rawScopes.length || new Set(scopes).size !== scopes.length) {
      throw new AvariError('invalid', 'Выберите непустой набор допустимых прав MCP-токена');
    }
    const result = await this.options.transport.request<Partial<MCPTokenCreated>>('POST', '/api/v1/self/mcp/tokens', {
      body: { name, scopes },
      authenticated: true,
    });
    if (!result || typeof result.id !== 'string' || !result.id || typeof result.token !== 'string' || !result.token) {
      throw new AvariError('unavailable', 'Некорректный ответ создания MCP-токена');
    }
    return {
      id: result.id,
      token: result.token,
      name: typeof result.name === 'string' ? result.name : name,
      scopes: Array.isArray(result.scopes) ? result.scopes.map(String) : scopes,
      expires_at: typeof result.expires_at === 'string' ? result.expires_at : '',
    };
  }

  /** Revokes one own MCP token immediately. Unknown/foreign tokens return 404. */
  async revokeMcpToken(id: string): Promise<void> {
    if (!this.state) throw new AvariError('unauthorized', 'Требуется вход');
    if (typeof id !== 'string' || !id.trim()) {
      throw new AvariError('invalid', 'Не указан идентификатор MCP-токена');
    }
    await this.options.transport.request<void>('DELETE', `/api/v1/self/mcp/tokens/${encodeURIComponent(id)}`, {
      authenticated: true,
    });
  }

  /** Updates the authenticated account's own display name. */
  async updateAccountName(name: string): Promise<SelfAccountResponse> {
    if (!this.state) throw new AvariError('unauthorized', 'Требуется вход');
    const trimmed = name.trim();
    if (utf8(trimmed).length > 128 || hasControlChars(trimmed)) {
      throw new AvariError('invalid', 'Имя должно быть не длиннее 128 символов и без управляющих символов');
    }
    const result = await this.options.transport.request<Partial<SelfAccountResponse>>('PATCH', '/api/v1/self/account', {
      body: { name: trimmed },
      authenticated: true,
    });
    if (!result || typeof result.actor_id !== 'string' || typeof result.name !== 'string') {
      throw new AvariError('unavailable', 'Некорректный ответ обновления имени');
    }
    this.state = { ...this.state, name: result.name };
    this.persist();
    this.notify();
    return { actor_id: result.actor_id, name: result.name };
  }

  /** Additional passkey login (WebAuthn). Gated by server contract availability. */
  isPasskeySupported(): boolean {
    return typeof window !== 'undefined' && typeof window.PublicKeyCredential !== 'undefined' && typeof navigator !== 'undefined' && !!navigator.credentials;
  }

  async loginWithPasskey(login: string | undefined, nodeId: string): Promise<SessionState> {
    if (!this.isPasskeySupported()) {
      throw new AvariError('not-supported', 'Passkey не поддерживается этим браузером');
    }
    if (!login || !login.trim()) {
      throw new AvariError('invalid', 'Укажите логин для входа по passkey');
    }
    const challenge = await this.options.transport.request<PasskeyChallengeResponse>('POST', '/api/v1/auth/passkey/login/challenge', {
      body: { login: login.trim() },
      authenticated: false,
    });
    if (!challenge || typeof challenge.challenge !== 'string' || typeof challenge.challenge_id !== 'string' || typeof challenge.rp_id !== 'string') {
      throw new AvariError('not-supported', 'Сервер не поддерживает passkey');
    }
    const publicKey: PublicKeyCredentialRequestOptions = {
      challenge: toArrayBuffer(fromBase64Url(challenge.challenge)),
      rpId: challenge.rp_id,
      userVerification: 'preferred',
    };
    const credential = (await navigator.credentials.get({ publicKey })) as PublicKeyCredential | null;
    if (!credential) throw new AvariError('invalid', 'Passkey не выбран');
    const assertion = credential.response as AuthenticatorAssertionResponse;
    const body: Record<string, unknown> = {
      challenge_id: challenge.challenge_id,
      credential_id: toBase64Url(new Uint8Array(credential.rawId)),
      client_data_json: toBase64Url(new Uint8Array(assertion.clientDataJSON)),
      authenticator_data: toBase64Url(new Uint8Array(assertion.authenticatorData)),
      signature: toBase64Url(new Uint8Array(assertion.signature)),
    };
    if (assertion.userHandle) body.user_handle = toBase64Url(new Uint8Array(assertion.userHandle));
    const issued = await this.options.transport.request<SessionIssued>('POST', '/api/v1/auth/passkey/login', {
      body,
      authenticated: false,
    });
    const state = this.setFromIssued(issued, nodeId, login.trim());
    this.state = { ...state, passkey_enrolled: true };
    this.persist();
    await this.loadSessionInfo(nodeId).catch(() => undefined);
    return this.state ?? state;
  }

  get hasPasskeyCredential(): boolean {
    return this.state?.passkey_enrolled === true;
  }

  get loginName(): string | null {
    return this.state?.login ?? null;
  }

  async registerPasskey(displayName?: string): Promise<{ credential_id: string }> {
    if (!this.isPasskeySupported()) {
      throw new AvariError('not-supported', 'Passkey не поддерживается этим браузером');
    }
    if (!this.state) throw new AvariError('unauthorized', 'Требуется вход');
    const challenge = await this.options.transport.request<PasskeyChallengeResponse>('POST', '/api/v1/auth/passkey/register/challenge', {
      authenticated: true,
    });
    if (!challenge || typeof challenge.challenge !== 'string' || typeof challenge.challenge_id !== 'string' || typeof challenge.rp_id !== 'string') {
      throw new AvariError('not-supported', 'Сервер не поддерживает регистрацию passkey');
    }
    const publicKey: PublicKeyCredentialCreationOptions = {
      challenge: toArrayBuffer(fromBase64Url(challenge.challenge)),
      rp: { id: challenge.rp_id, name: 'Avari Cluster' },
      user: {
        id: toArrayBuffer(utf8(this.state.actorId)),
        name: this.state.login ?? this.state.actorId,
        displayName: displayName ?? this.state.actorId,
      },
      pubKeyCredParams: [
        { type: 'public-key', alg: -7 },
        { type: 'public-key', alg: -8 },
      ],
      timeout: 60000,
      attestation: 'none',
      authenticatorSelection: { residentKey: 'preferred', userVerification: 'preferred' },
    };
    const credential = (await navigator.credentials.create({ publicKey })) as PublicKeyCredential | null;
    if (!credential) throw new AvariError('invalid', 'Passkey не создан');
    const attestation = credential.response as AuthenticatorAttestationResponse;
    const result = await this.options.transport.request<{ credential_id: string }>('POST', '/api/v1/auth/passkey/register', {
      body: {
        challenge_id: challenge.challenge_id,
        client_data_json: toBase64Url(new Uint8Array(attestation.clientDataJSON)),
        attestation_object: toBase64Url(new Uint8Array(attestation.attestationObject)),
      },
      authenticated: true,
    });
    this.state = { ...this.state, passkey_enrolled: true };
    this.persist();
    this.notify();
    return result;
  }
}
