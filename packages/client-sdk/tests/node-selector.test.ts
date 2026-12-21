import * as ed from '@noble/ed25519';
import { sha512 } from '@noble/hashes/sha512';
import { describe, expect, it } from 'vitest';
import {
  AvariError,
  MemoryStorage,
  NodeSelector,
  RegistryClient,
  bytesToHex,
  hexToBytes,
  signRegistryPayload,
} from '../src';

ed.etc.sha512Sync = (...messages: Uint8Array[]) => sha512(ed.etc.concatBytes(...messages));

const key = hexToBytes('55'.repeat(32));
const pinnedKeyHex = bytesToHex(ed.getPublicKey(key));
const signed = signRegistryPayload(
  {
    cluster: 'cluster-synthetic',
    version: 2,
    expires: 4102444800,
    nodes: [
      { id: 'node-a', url: 'https://node-a.synthetic.invalid' },
      { id: 'node-b', url: 'https://node-b.synthetic.invalid' },
    ],
  },
  key,
);

function harness(options: { failed?: Set<string>; sessionResult?: 'accepted' | 'reauth-required' | 'forbidden' } = {}) {
  const failed = options.failed ?? new Set<string>();
  const calls: string[] = [];
  const fetchStub = async (input: string | URL): Promise<Response> => {
    const url = String(input);
    calls.push(url);
    if (url.endsWith('/api/v1/discovery')) return new Response(JSON.stringify(signed), { status: 200 });
    if (url.startsWith('https://node-a')) {
      if (failed.has('node-a')) throw new TypeError('fetch failed');
      await new Promise((resolve) => setTimeout(resolve, 5));
      return new Response(JSON.stringify({ node_id: 'node-a' }), { status: 200 });
    }
    if (url.startsWith('https://node-b')) {
      if (failed.has('node-b')) throw new TypeError('fetch failed');
      await new Promise((resolve) => setTimeout(resolve, 60));
      return new Response(JSON.stringify({ node_id: 'node-b' }), { status: 200 });
    }
    return new Response('not found', { status: 404 });
  };
  const registry = new RegistryClient({
    cluster: 'cluster-synthetic',
    pinnedKeyHex,
    seedUrls: ['https://node-a.synthetic.invalid'],
    fetch: fetchStub as typeof fetch,
    timeoutMs: 1000,
  });
  const selector = new NodeSelector({
    cluster: 'cluster-synthetic',
    registry,
    fetch: fetchStub,
    storage: new MemoryStorage(),
    timeoutMs: 1000,
    failureThreshold: 2,
    verifySession: async () => options.sessionResult ?? 'accepted',
  });
  return { selector, failed, calls, registry };
}

describe('NodeSelector (POC-010 P10-01/05/06/07/16)', () => {
  it('selects the trusted node with minimal HTTPS RTT', async () => {
    const { selector } = harness();
    const snapshot = await selector.initialize();
    expect(snapshot.state).toBe('connected');
    expect(snapshot.selected?.id).toBe('node-a');
    expect((snapshot.probes.find((probe) => probe.id === 'node-a')?.rttMs ?? 999)).toBeLessThan(
      snapshot.probes.find((probe) => probe.id === 'node-b')?.rttMs ?? 0,
    );
  });

  it('offers a manual switch after two confirmed failures and never auto-switches', async () => {
    const { selector, failed } = harness();
    await selector.initialize();
    failed.add('node-a');
    await selector.reportFailure(new AvariError('network', 'lost'));
    expect(selector.getSnapshot().state).toBe('connected');
    expect(selector.getSnapshot().selected?.id).toBe('node-a');
    await selector.reportFailure(new AvariError('network', 'lost'));
    const offered = selector.getSnapshot();
    expect(offered.state).toBe('switch-offered');
    expect(offered.selected?.id).toBe('node-a');
    expect(offered.candidate?.id).toBe('node-b');
    const result = await selector.confirmSwitch('node-b');
    expect(result.ok).toBe(true);
    expect(selector.getSnapshot().selected?.id).toBe('node-b');
    expect(selector.getSnapshot().state).toBe('connected');
  });

  it('keeps a manually pinned node during failure and moves the pin after confirmed switch', async () => {
    const { selector, failed } = harness();
    await selector.initialize();
    const manual = await selector.selectManually('node-b');
    expect(manual.ok).toBe(true);
    expect(selector.getSnapshot().pinnedNodeId).toBe('node-b');
    failed.add('node-b');
    await selector.reportFailure();
    await selector.reportFailure();
    expect(selector.getSnapshot().selected?.id).toBe('node-b');
    expect(selector.getSnapshot().state).toBe('switch-offered');
    const switched = await selector.confirmSwitch('node-a');
    expect(switched.ok).toBe(true);
    expect(selector.getSnapshot().selected?.id).toBe('node-a');
    expect(selector.getSnapshot().pinnedNodeId).toBe('node-a');
  });

  it('goes offline when all trusted nodes are unavailable and reports no trusted nodes at startup', async () => {
    const { selector, failed } = harness();
    await selector.initialize();
    failed.add('node-a');
    failed.add('node-b');
    await selector.reportFailure();
    await selector.reportFailure();
    expect(selector.getSnapshot().state).toBe('offline');
    const fresh = harness({ failed: new Set(['node-a', 'node-b']) });
    await expect(fresh.selector.initialize()).rejects.toMatchObject({ kind: 'no-trusted-nodes' });
    expect(fresh.selector.getSnapshot().state).toBe('offline');
  });

  it('restores connection to the current node without changing selection', async () => {
    const { selector, failed } = harness();
    await selector.initialize();
    failed.add('node-a');
    await selector.reportFailure();
    await selector.reportFailure();
    failed.delete('node-a');
    const result = await selector.retryCurrent();
    expect(result.ok).toBe(true);
    expect(selector.getSnapshot().state).toBe('connected');
    expect(selector.getSnapshot().selected?.id).toBe('node-a');
  });

  it('reports reauth-required and forbidden after switch without retry', async () => {
    const reauth = harness({ sessionResult: 'reauth-required' });
    await reauth.selector.initialize();
    const reauthResult = await reauth.selector.confirmSwitch('node-b');
    expect(reauthResult.session).toBe('reauth-required');
    const forbidden = harness({ sessionResult: 'forbidden' });
    await forbidden.selector.initialize();
    const forbiddenResult = await forbidden.selector.confirmSwitch('node-b');
    expect(forbiddenResult.session).toBe('forbidden');
    expect(forbiddenResult.ok).toBe(true);
  });
});
