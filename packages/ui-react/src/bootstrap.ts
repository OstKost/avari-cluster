import { AvariClient, type FetchLike } from '@avari/client-sdk';

export interface RuntimeClientConfig {
  mode?: 'api' | 'fixtures';
  cluster: string;
  pinnedRegistryKeyHex: string;
  seedUrls: string[];
  allowInsecureLoopback?: boolean;
  passkeyEnabled?: boolean;
  /** Public bot username for Telegram Login Widget on web sign-in screens. */
  telegramBotUsername?: string;
  registryUrl?: string;
  /** Stable bootstrap host for TMA start URL recovery. */
  startUrl?: string;
  fallbackStartUrl?: string;
}

declare global {
  interface Window {
    __AVARI_CONFIG__?: RuntimeClientConfig;
    __avariFixture?: unknown;
  }
}

export interface LoadedClient {
  client: AvariClient;
  mode: 'api' | 'fixtures';
  fixtureMode: boolean;
  runtimeConfig?: RuntimeClientConfig;
  connectError?: string;
  configError?: string;
}

export async function loadRuntimeConfig(): Promise<RuntimeClientConfig | null> {
  if (typeof window !== 'undefined' && window.__AVARI_CONFIG__) return window.__AVARI_CONFIG__;
  try {
    const response = await fetch('/avari-config.json', { cache: 'no-store', headers: { Accept: 'application/json' } });
    if (!response.ok) return null;
    const data = (await response.json()) as RuntimeClientConfig;
    return data;
  } catch {
    return null;
  }
}

async function readConfig(): Promise<RuntimeClientConfig | null> {
  return loadRuntimeConfig();
}

export async function loadClient(): Promise<LoadedClient> {
  const params = new URLSearchParams(typeof location !== 'undefined' ? location.search : '');
  const forceFixtures = params.get('fixtures') === '1';
  if (forceFixtures) {
    const { createFixtureFetch, FIXTURE_CONFIG, FIXTURE_CLUSTER } = await import('@avari/client-sdk/fixtures');
    const scenarioParam = params.get('fixtureScenario');
    const scenarios = ['normal', 'stale-trust', 'conflict', 'forbidden', 'owner-unavailable', 'collector-unavailable', 'node-b-down', 'all-down', 'registration-rate-limited', 'self-read-forbidden', 'single-node'] as const;
    const scenario = scenarioParam && (scenarios as readonly string[]).includes(scenarioParam)
      ? (scenarioParam as (typeof scenarios)[number])
      : 'normal';
    const handle = createFixtureFetch({ scenario, persist: true });
    window.__avariFixture = handle.controller;
    const client = new AvariClient({
      cluster: FIXTURE_CLUSTER,
      pinnedRegistryKeyHex: FIXTURE_CONFIG.pinnedRegistryKeyHex,
      seedUrls: [...FIXTURE_CONFIG.seedUrls],
      fetch: handle.fetch,
      useBrowserStorage: true,
    });
    let connectError: string | undefined;
    try {
      await client.connect();
      client.touchSync();
    } catch (error) {
      connectError = error instanceof Error ? error.message : 'Не удалось подключиться';
    }
    return { client, mode: 'fixtures', fixtureMode: true, connectError };
  }

  const config = await readConfig();
  if (!config) {
    return {
      client: new AvariClient({
        cluster: 'unconfigured',
        pinnedRegistryKeyHex: '00'.repeat(32),
        seedUrls: [],
        useBrowserStorage: true,
      }),
      mode: 'api',
      fixtureMode: false,
      configError: 'Не найдена конфигурация клиента /avari-config.json (cluster, pinnedRegistryKeyHex, seedUrls).',
    };
  }
  if (!config.cluster || !/^[0-9a-fA-F]{64}$/.test(config.pinnedRegistryKeyHex ?? '') || !Array.isArray(config.seedUrls) || config.seedUrls.length === 0) {
    return {
      client: new AvariClient({
        cluster: config.cluster || 'unconfigured',
        pinnedRegistryKeyHex: '00'.repeat(32),
        seedUrls: [],
        useBrowserStorage: true,
      }),
      mode: 'api',
      fixtureMode: false,
      configError: 'Некорректная конфигурация клиента: нужны cluster, pinnedRegistryKeyHex (64 hex) и seedUrls.',
    };
  }
  const fetchImpl: FetchLike | undefined = undefined;
  const client = new AvariClient({
    cluster: config.cluster,
    pinnedRegistryKeyHex: config.pinnedRegistryKeyHex,
    seedUrls: config.seedUrls,
    allowInsecureLoopback: config.allowInsecureLoopback,
    fetch: fetchImpl,
    useBrowserStorage: true,
  });
  let connectError: string | undefined;
  try {
    await client.connect();
    client.touchSync();
  } catch (error) {
    connectError = error instanceof Error ? error.message : 'Не удалось подключиться';
  }
  return { client, mode: 'api', fixtureMode: false, runtimeConfig: config, connectError };
}
