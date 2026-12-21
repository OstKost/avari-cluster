import { AvariError, isAvariError } from './errors';
import type { HttpTransport } from './http';
import type { NodeSelector } from './node-selector';
import type { ExportChallenge, Profile, RegistryNode } from './types';

export interface OwnerExportOptions {
  transport: HttpTransport;
  selector: NodeSelector;
}

export interface ExportProfileResult {
  bytes: Uint8Array;
  owner: RegistryNode;
  version: number;
  contentType: string;
}

/**
 * Direct Owner export. The request always goes to the trusted origin of the
 * profile Owner, never through the active API Node when they differ.
 * Secrets are returned to the caller and never cached, stored or logged.
 */
export class OwnerExportClient {
  constructor(private readonly options: OwnerExportOptions) {}

  resolveOwner(profile: Pick<Profile, 'owner_id'>): RegistryNode {
    const owner = this.options.selector.findTrustedNode(profile.owner_id);
    if (!owner) {
      throw new AvariError('owner-unavailable', 'Узел-владелец профиля отсутствует среди доверенных Node', {
        code: 'owner_unavailable',
        retryable: true,
      });
    }
    return owner;
  }

  async exportProfileConfig(
    profile: Pick<Profile, 'id' | 'owner_id'>,
    options: { authorizationProof?: string } = {},
  ): Promise<ExportProfileResult> {
    const owner = this.resolveOwner(profile);
    const basePath = `/api/v1/profiles/${encodeURIComponent(profile.id)}/config`;
    let challenge: ExportChallenge;
    try {
      challenge = await this.options.transport.request<ExportChallenge>('POST', `${basePath}/challenge`, {
        baseUrl: owner.url,
        headers: { 'X-Avari-Owner': profile.owner_id },
      });
    } catch (error) {
      if (isAvariError(error) && error.status === 421) {
        throw new AvariError('owner-unavailable', 'Узел не является владельцем профиля', {
          status: 421,
          code: 'wrong_owner',
          retryable: false,
        });
      }
      throw error;
    }
    if (!challenge || typeof challenge.Nonce !== 'string' || !challenge.Nonce) {
      throw new AvariError('unavailable', 'Узел-владелец не выдал challenge экспорта');
    }
    const headers: Record<string, string> = {
      'X-Avari-Owner': profile.owner_id,
      'X-Avari-Challenge': challenge.Nonce,
      Accept: 'application/octet-stream',
    };
    if (options.authorizationProof) headers.Authorization = `Avari ${options.authorizationProof}`;
    let response;
    try {
      response = await this.options.transport.requestRaw('GET', basePath, {
        baseUrl: owner.url,
        headers,
        raw: true,
      });
    } catch (error) {
      if (isAvariError(error) && error.status === 421) {
        throw new AvariError('owner-unavailable', 'Узел не является владельцем профиля', {
          status: 421,
          code: 'wrong_owner',
          retryable: false,
        });
      }
      throw error;
    }
    const cacheControl = response.headers.get('Cache-Control') ?? '';
    if (!cacheControl.toLowerCase().includes('no-store')) {
      throw new AvariError('unavailable', 'Узел-владелец не подтвердил запрет кеширования конфигурации');
    }
    if (response.bytes.length === 0) {
      throw new AvariError('owner-unavailable', 'Узел-владелец вернул пустую конфигурацию', { retryable: true });
    }
    return {
      bytes: response.bytes,
      owner,
      version: challenge.Version,
      contentType: response.headers.get('Content-Type') ?? 'application/octet-stream',
    };
  }
}
