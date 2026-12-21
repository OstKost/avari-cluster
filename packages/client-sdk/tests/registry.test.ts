import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import * as ed from '@noble/ed25519';
import { sha512 } from '@noble/hashes/sha512';
import { describe, expect, it } from 'vitest';
import {
  AvariError,
  bytesToHex,
  hexToBytes,
  signRegistryPayload,
  verifyRegistry,
  type RegistryPayload,
} from '../src';

ed.etc.sha512Sync = (...messages: Uint8Array[]) => sha512(ed.etc.concatBytes(...messages));

const rootPrivate = hexToBytes('22'.repeat(32));
const rootPublic = ed.getPublicKey(rootPrivate);
const pinnedKey = rootPublic;

function payload(overrides: Partial<RegistryPayload> = {}): RegistryPayload {
  return {
    cluster: 'cluster-synthetic',
    version: 2,
    expires: 4102444800,
    nodes: [
      { id: 'node-a', url: 'https://node-a.synthetic.invalid' },
      { id: 'node-b', url: 'https://node-b.synthetic.invalid' },
    ],
    ...overrides,
  };
}

function fixture(name: string): Record<string, unknown> {
  const path = resolve(__dirname, '../../../_docs/development/poc-010/fixtures', `${name}.json`);
  return JSON.parse(readFileSync(path, 'utf8')) as Record<string, unknown>;
}

describe('signed registry (POC-010 P10-01..04)', () => {
  it('accepts a valid signed registry and normalizes trusted origins', () => {
    const envelope = signRegistryPayload(payload(), rootPrivate);
    const result = verifyRegistry(envelope, { cluster: 'cluster-synthetic', pinnedKey, now: () => 1800000000000 });
    expect(result.version).toBe(2);
    expect(result.payload.nodes.map((node) => node.id)).toEqual(['node-a', 'node-b']);
  });

  it('rejects an unsigned or tampered registry', () => {
    const envelope = signRegistryPayload(payload(), rootPrivate);
    const tampered = { ...envelope, payload: btoa('{"cluster":"cluster-synthetic","version":9}') };
    expect(() => verifyRegistry(tampered, { cluster: 'cluster-synthetic', pinnedKey, now: () => 1800000000000 })).toThrow(AvariError);
    expect(() => verifyRegistry({ ...envelope, signature: btoa('x'.repeat(64)) }, { cluster: 'cluster-synthetic', pinnedKey, now: () => 1800000000000 })).toThrow(AvariError);
  });

  it('rejects expired, foreign-cluster and insecure registries', () => {
    const expired = signRegistryPayload(payload({ expires: 1700000000 }), rootPrivate);
    expect(() => verifyRegistry(expired, { cluster: 'cluster-synthetic', pinnedKey, now: () => 1800000000000 })).toThrow(/Срок действия/);
    const foreign = signRegistryPayload(payload({ cluster: 'other' }), rootPrivate);
    expect(() => verifyRegistry(foreign, { cluster: 'cluster-synthetic', pinnedKey, now: () => 1800000000000 })).toThrow(/другому кластеру/);
    const insecure = signRegistryPayload(payload({ nodes: [{ id: 'node-a', url: 'http://node-a.synthetic.invalid' }] }), rootPrivate);
    expect(() => verifyRegistry(insecure, { cluster: 'cluster-synthetic', pinnedKey, now: () => 1800000000000 })).toThrow(/HTTPS/);
  });

  it('rejects rollback and same-version fork, accepts newer version and revocation', () => {
    const v2 = signRegistryPayload(payload(), rootPrivate);
    const first = verifyRegistry(v2, { cluster: 'cluster-synthetic', pinnedKey, now: () => 1800000000000 });
    const rollback = signRegistryPayload(payload({ version: 1 }), rootPrivate);
    expect(() => verifyRegistry(rollback, { cluster: 'cluster-synthetic', pinnedKey, previous: first, now: () => 1800000000000 })).toThrow(/Откат/);
    const fork = signRegistryPayload(payload({ nodes: [{ id: 'node-a', url: 'https://node-a.synthetic.invalid' }] }), rootPrivate);
    expect(() => verifyRegistry(fork, { cluster: 'cluster-synthetic', pinnedKey, previous: first, now: () => 1800000000000 })).toThrow(/fork/);
    const v3 = signRegistryPayload(
      payload({ version: 3, nodes: [{ id: 'node-a', url: 'https://node-a.synthetic.invalid' }, { id: 'node-b', url: 'https://node-b.synthetic.invalid' }], revoked: ['node-b'] }),
      rootPrivate,
    );
    const next = verifyRegistry(v3, { cluster: 'cluster-synthetic', pinnedKey, previous: first, now: () => 1800000000000 });
    expect(next.payload.nodes.map((node) => node.id)).toEqual(['node-a']);
    expect(next.version).toBe(3);
  });

  it('supports delegated registry key rotation and rejects broken delegation', () => {
    const delegatedPrivate = hexToBytes('33'.repeat(32));
    const delegatedPublic = ed.getPublicKey(delegatedPrivate);
    const signed = signRegistryPayload(payload(), delegatedPrivate, { delegatedKey: delegatedPublic, delegatedRootKey: rootPrivate });
    const verified = verifyRegistry(signed, { cluster: 'cluster-synthetic', pinnedKey, now: () => 1800000000000 });
    expect(verified.version).toBe(2);
    expect(() =>
      verifyRegistry(signed, { cluster: 'cluster-synthetic', pinnedKey: hexToBytes('44'.repeat(32)), now: () => 1800000000000 }),
    ).toThrow(/подписан доверенным корнем/);
  });

  it('keeps POC-010 structural fixtures rejected when they are not validly signed', () => {
    for (const name of ['registry-expired', 'registry-rollback', 'registry-revoked-node']) {
      const data = fixture(name);
      expect(() =>
        verifyRegistry(data, { cluster: 'cluster-synthetic', pinnedKey, now: () => 1800000000000 }),
      ).toThrow(AvariError);
    }
    const validFixture = fixture('registry-valid');
    expect(validFixture.nodes).toHaveLength(2);
  });

  it('rejects a node with mismatched identity during selection', async () => {
    const { NodeSelector, RegistryClient, MemoryStorage } = await import('../src');
    let clock = 0;
    const signed = signRegistryPayload(payload(), rootPrivate);
    const fetchStub = async (input: string | URL): Promise<Response> => {
      const url = String(input);
      if (url.endsWith('/api/v1/discovery')) return new Response(JSON.stringify(signed), { status: 200 });
      if (url.startsWith('https://node-a')) {
        clock += 10;
        return new Response(JSON.stringify({ node_id: 'spoofed-node' }), { status: 200 });
      }
      clock += 20;
      return new Response(JSON.stringify({ node_id: 'node-b' }), { status: 200 });
    };
    const registry = new RegistryClient({
      cluster: 'cluster-synthetic',
      pinnedKeyHex: bytesToHex(pinnedKey),
      seedUrls: ['https://node-a.synthetic.invalid'],
      fetch: fetchStub as typeof fetch,
      now: () => clock,
    });
    const selector = new NodeSelector({
      cluster: 'cluster-synthetic',
      registry,
      fetch: fetchStub,
      storage: new MemoryStorage(),
      now: () => clock,
    });
    const snapshot = await selector.initialize();
    expect(snapshot.selected?.id).toBe('node-b');
    expect(snapshot.probes.find((probe) => probe.id === 'node-a')?.error).toBe('identity mismatch');
  });
});
