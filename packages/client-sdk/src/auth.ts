import { fromBase64Url, toBase64Url, utf8 } from './encoding';
import { AvariError, isAvariError } from './errors';
import type { HttpTransport } from './http';
import type { KeyValueStorage } from './storage';
import type { RegistrationAccepted, SessionGrant, SessionInfoResponse, SessionIssued, SessionState } from './types';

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

export class AuthSession {
  private state: SessionState | null = null;
  private readonly now: () => number;

  constructor(private readonly options: AuthSessionOptions) {
    this.now = options.now ?? Date.now;
    this.state = this.restore();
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
        grants: Array.isArray(parsed.grants) ? parsed.grants : [],
        authenticated: true,
        login: typeof parsed.login === 'string' ? parsed.login : undefined,
        passkey_enrolled: parsed.passkey_enrolled === true,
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
    this.state = {
      actorId: issued.actor_id,
      role: issued.role,
      csrfToken: issued.csrf_token,
      nodeId: issued.node_id ?? nodeId,
      cluster: issued.cluster ?? this.options.cluster,
      grants: [],
      authenticated: true,
      login: login ?? this.state?.login,
      passkey_enrolled: previousEnrolled,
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
      if (Array.isArray(info.grants)) this.state.grants = info.grants;
      this.persist();
      return this.state;
    } catch (error) {
      if (isAvariError(error) && (error.kind === 'not-found' || error.kind === 'forbidden')) return this.state;
      if (isAvariError(error) && error.kind === 'unauthorized') {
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
    this.state = null;
    this.persist();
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

  hasGrant(action: string, target: { ownerId?: string; profileId?: string; role?: string } = {}): boolean {
    if (!this.state) return false;
    const nowSeconds = Math.floor(this.now() / 1000);
    return this.state.grants.some((grant) => {
      if (grant.revoked) return false;
      if (grant.action !== action && grant.action !== '*') return false;
      if (grant.role && this.state?.role && grant.role !== this.state.role) return false;
      if (grant.not_before && nowSeconds < grant.not_before) return false;
      if (grant.not_after && nowSeconds >= grant.not_after) return false;
      if (grant.owner_id && target.ownerId && grant.owner_id !== target.ownerId) return false;
      if (grant.profile_id && target.profileId && grant.profile_id !== target.profileId) return false;
      return true;
    });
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
    return result;
  }
}
