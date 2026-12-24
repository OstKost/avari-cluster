import { describe, expect, it } from 'vitest';
import { AvariClient, MemoryStorage } from '../src';
import { FIXTURE_CONFIG, createFixtureFetch } from '../src/fixtures';

function makeClient() {
  const fixture = createFixtureFetch({ persist: false });
  const client = new AvariClient({
    cluster: FIXTURE_CONFIG.cluster,
    pinnedRegistryKeyHex: FIXTURE_CONFIG.pinnedRegistryKeyHex,
    seedUrls: FIXTURE_CONFIG.seedUrls,
    fetch: fixture.fetch,
    storage: new MemoryStorage(),
    sessionStorage: new MemoryStorage(),
  });
  return { client, fixture };
}

describe('fixture self availability', () => {
  it('returns all fixture servers with display, capability and status metadata', async () => {
    const { client } = makeClient();
    await client.connect();
    await client.loginPassword('user@avari', 'user-pass');
    const availability = await client.api.getOwnAvailability();
    expect(availability.stale).toBe(false);
    expect(availability.servers.map((server) => server.id)).toEqual(['node-a', 'node-b', 'node-c', 'node-d']);
    for (const server of availability.servers) {
      expect(server.name).toBeTruthy();
      expect(server.country).toBeTruthy();
      expect(server.role).toBeTruthy();
      expect(server.access).toBeTruthy();
      expect(server.protocols?.length).toBeGreaterThan(0);
      expect(server.at).toBeTruthy();
      expect(server.source).toBeTruthy();
      expect(typeof server.supports_direct).toBe('boolean');
      expect(typeof server.supports_double_hop).toBe('boolean');
    }
    const byId = new Map(availability.servers.map((server) => [server.id, server]));
    expect(byId.get('node-a')).toMatchObject({ name: 'Entry A', role: 'Entry', access: 'public', status: 'Available', country: 'Финляндия' });
    expect(byId.get('node-b')).toMatchObject({ name: 'Exit B', role: 'Exit', access: 'public', status: 'Available', country: 'Финляндия' });
    expect(byId.get('node-c')).toMatchObject({ name: 'Exit C', role: 'Exit', access: 'public', status: 'Unavailable', country: 'Германия' });
    expect(byId.get('node-c')?.reason).toBeTruthy();
    expect(byId.get('node-c')?.protocols).toEqual(['AmneziaWG', 'Mieru']);
    expect(byId.get('node-d')).toMatchObject({ name: 'Exit D', role: 'Exit', access: 'exclusive', status: 'Available', country: 'Нидерланды' });
    expect(availability.servers.some((server) => server.status === 'Unavailable' && Boolean(server.reason))).toBe(true);
    expect(availability.servers.some((server) => server.status === 'Available')).toBe(true);
  });
});

describe('fixture self profile create', () => {
  it('keeps chosen route, protocol and server id/label in the profile view', async () => {
    const { client } = makeClient();
    await client.connect();
    await client.loginPassword('user@avari', 'user-pass');
    const created = await client.api.createOwnProfile({
      name: 'Каскад в Германию',
      protocol: 'Hysteria 2',
      route: 'Double Hop',
      ownerId: 'node-b',
      serverId: 'node-c',
    });
    expect(created.operationId).toBeTruthy();
    const own = await client.api.listOwnProfiles();
    const profile = own.profiles.find((item) => item.name === 'Каскад в Германию');
    expect(profile).toMatchObject({
      name: 'Каскад в Германию',
      protocol: 'hy2',
      route: 'Double Hop',
      server_id: 'node-c',
      server: 'Exit C · Германия',
      user_id: 'user-alexey',
    });

    const direct = await client.api.createOwnProfile({
      name: 'Прямой эксклюзив',
      protocol: 'Mieru',
      route: 'Direct',
      ownerId: 'node-d',
      serverId: 'node-d',
    });
    expect(direct.operationId).toBeTruthy();
    const directProfile = (await client.api.listOwnProfiles()).profiles.find((item) => item.name === 'Прямой эксклюзив');
    expect(directProfile).toMatchObject({
      name: 'Прямой эксклюзив',
      protocol: 'mieru',
      route: 'Direct',
      server_id: 'node-d',
      server: 'Exit D · Нидерланды',
    });
  });
});
