export { AvariClient, SDK_VERSION } from './client';
export type { AvariClientConfig } from './client';
export { AvariApi, forbiddenGrant, forbiddenPermission, selectGrant, makeSessionBody } from './api';
export type { ApiClientLike, MutationContext } from './api';
export { AuthSession } from './auth';
export type { AuthSessionOptions, PasskeyChallengeResponse } from './auth';
export { SESSION_COMMAND_VERSION, buildSessionCommand, randomId, sessionCommandBody, sha256Hex } from './command';
export type { BuildSessionCommandInput, SessionCommand } from './command';
export { canonicalJson, fromBase64, fromBase64Url, hexToBytes, bytesToHex, toBase64, toBase64Url, utf8, fromUtf8 } from './encoding';
export { AvariError, ERROR_MATRIX, classifyHttpError, errorMessage, isAvariError, networkError } from './errors';
export type { ApiErrorKind, ErrorMatrixCase } from './errors';
export { HttpTransport } from './http';
export type { FetchLike, HttpRequestOptions, HttpTransportOptions, RawResponse } from './http';
export { clientKeyFileName, generateClientKeyName } from './key-name';
export type { ClientKeyRoute, GenerateClientKeyNameInput } from './key-name';
export { NodeSelector, trustedOriginFor } from './node-selector';
export type { NodeSelectorOptions, NodeSelectorSnapshot } from './node-selector';
export { DraftStore, OperationTracker } from './operations';
export type { OperationTrackerOptions, OperationTrackerSnapshot, SubmitOperationInput } from './operations';
export { OwnerExportClient } from './owner-export';
export type { ExportProfileResult, OwnerExportOptions } from './owner-export';
export {
  ENABLED_RUNTIME_PROTOCOLS,
  PROTOCOL_CHOICES,
  canonicalProtocol,
  canonicalProtocols,
  isProtocolEnabled,
  protocolDisplayName,
} from './protocol';
export type { EnabledRuntimeProtocol, RuntimeProtocol } from './protocol';
export { DISCOVERY_PREFIX, REGISTRY_KEY_PREFIX, RegistryClient, normalizeTrustedOrigin, signRegistryPayload, verifyRegistry } from './registry';
export type { RegistryCache, RegistryClientOptions, RegistryVerifierOptions } from './registry';
export { ClientStateStore, MemoryStorage, browserLocalStorage, browserSessionStorage, stripSecrets } from './storage';
export type { KeyValueStorage, PersistedClientState } from './storage';
export type * from './types';
