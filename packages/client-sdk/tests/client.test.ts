import { describe, expect, it } from 'vitest';
import {
  AvariClient,
  AvariError,
  ENABLED_RUNTIME_PROTOCOLS,
  ERROR_MATRIX,
  MemoryStorage,
  PROTOCOL_CHOICES,
  canonicalProtocol,
  canonicalProtocols,
  classifyHttpError,
  isProtocolEnabled,
  protocolDisplayName,
  toBase64,
  utf8,
} from '../src';
import { FIXTURE_CONFIG, FIXTURE_PINNED_KEY_HEX, createFixtureFetch } from '../src/fixtures';

function makeClient(scenario: Parameters<typeof createFixtureFetch>[0] = {}) {
  const fixture = createFixtureFetch({ persist: false, ...scenario });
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

describe('error matrix', () => {
  it('classifies 401/403/stale trust/owner unavailable/no trusted nodes', () => {
    for (const item of ERROR_MATRIX) {
      const error = classifyHttpError(item.status, item.body);
      if (item.id === 'http-401') expect(error.kind).toBe('unauthorized');
      if (item.id === 'http-403') expect(error.kind).toBe('forbidden');
      if (item.id === 'stale-trust') expect(error.kind).toBe('stale-trust');
      if (item.id === 'owner-unavailable') expect(error.kind).toBe('owner-unavailable');
      if (item.id === 'no-trusted-nodes') expect(error.kind).toBe('no-trusted-nodes');
    }
    expect(classifyHttpError(409, { error: 'operation ID conflict' }).kind).toBe('conflict');
    expect(classifyHttpError(422, { error: 'rejected' }).kind).toBe('rejected');
    expect(classifyHttpError(429, { error: 'rate' }).kind).toBe('rate-limited');
    const denied = classifyHttpError(403, { error: { code: 'permission_denied', message: 'permission denied', action: 'node:write' } });
    expect(denied.kind).toBe('forbidden');
    expect(denied.code).toBe('permission_denied');
    expect(denied.message).toContain('node:write');
  });
});

describe('canonical runtime protocol mapping', () => {
  it('maps display names and aliases for all four runtime protocols', () => {
    const cases: Array<[string, string]> = [
      ['Mieru', 'mieru'],
      ['mieru', 'mieru'],
      ['Hysteria 2', 'hy2'],
      ['hysteria2', 'hy2'],
      ['HY2', 'hy2'],
      ['AmneziaWG', 'awg'],
      ['awg', 'awg'],
      ['VLESS + REALITY', 'vless'],
      ['vless+reality', 'vless'],
      ['vless', 'vless'],
    ];
    for (const [input, expected] of cases) {
      expect(canonicalProtocol(input)).toBe(expected);
    }
    expect(canonicalProtocols(['AmneziaWG', 'Hysteria 2', 'Mieru', 'VLESS + REALITY'])).toEqual(['awg', 'hy2', 'mieru', 'vless']);
    expect(protocolDisplayName('awg')).toBe('AmneziaWG');
    expect(protocolDisplayName('hy2')).toBe('Hysteria 2');
    expect(protocolDisplayName('mieru')).toBe('Mieru');
    expect(protocolDisplayName('vless')).toBe('VLESS + REALITY');
  });

  it('exposes only enabled protocols and rejects disabled VLESS mutations', async () => {
    expect(ENABLED_RUNTIME_PROTOCOLS).toEqual(['awg', 'hy2', 'mieru']);
    expect(PROTOCOL_CHOICES).toEqual(['AmneziaWG', 'Hysteria 2', 'Mieru']);
    expect(isProtocolEnabled('AmneziaWG')).toBe(true);
    expect(isProtocolEnabled('VLESS + REALITY')).toBe(false);
    expect(isProtocolEnabled('vless')).toBe(false);

    const { client, fixture } = makeClient();
    await client.connect();
    await client.loginPassword('admin@avari', 'admin-pass');
    const before = fixture.controller.calls.length;
    await expect(client.api.createProfile({
      name: 'Disabled profile', ownerId: 'node-a', protocol: 'VLESS + REALITY', route: 'Direct',
    })).rejects.toMatchObject({ kind: 'invalid' });
    await expect(client.api.addNode({
      id: 'node-vless', role: 'Exit', address: 'exit-vless.synthetic.invalid', access: 'public',
      protocols: ['AmneziaWG', 'VLESS + REALITY'],
    })).rejects.toMatchObject({ kind: 'invalid' });
    await expect(client.api.saveCascade({
      id: 'cascade-vless', name: 'Disabled cascade', entry_id: 'node-a', exit_id: 'node-b',
      protocol: 'VLESS + REALITY',
    })).rejects.toMatchObject({ kind: 'invalid' });
    expect(fixture.controller.calls.length).toBe(before);
    await client.logout();
    await client.loginPassword('user@avari', 'user-pass');
    await expect(client.api.createOwnProfile({
      name: 'Disabled own profile', protocol: 'VLESS + REALITY', route: 'Direct', ownerId: 'node-a', serverId: 'node-a',
    })).rejects.toMatchObject({ kind: 'invalid' });
  });

  it('sends canonical protocol IDs when creating admin and own profiles', async () => {
    const { client, fixture } = makeClient();
    await client.connect();
    await client.loginPassword('admin@avari', 'admin-pass');
    const adminInputs = [
      ['AmneziaWG', 'awg'],
      ['Hysteria 2', 'hy2'],
      ['Mieru', 'mieru'],
    ] as const;
    for (const [display, canonical] of adminInputs) {
      const operation = await client.api.createProfile({
        name: `Синтетический ${display}`,
        ownerId: 'node-a',
        protocol: display,
        route: 'Direct',
      });
      expect(operation.operationId).toBeTruthy();
      const call = [...fixture.controller.calls]
        .reverse()
        .find((item) => item.method === 'POST' && item.url.endsWith('/api/v1/session/commands') && item.body?.includes(`Синтетический ${display}`));
      expect(call, `create call for ${display}`).toBeDefined();
      const payload = (JSON.parse(call!.body!) as { payload: { protocol: string } }).payload;
      expect(payload.protocol).toBe(canonical);
    }

    const nodeOp = await client.api.addNode({
      id: 'node-proto', role: 'Exit', address: 'exit-proto.synthetic.invalid', access: 'public',
      protocols: ['AmneziaWG', 'Hysteria 2', 'Mieru'],
    });
    expect(nodeOp.operationId).toBeTruthy();
    const nodeCall = [...fixture.controller.calls].reverse().find((item) => item.body?.includes('exit-proto.synthetic.invalid'));
    expect((JSON.parse(nodeCall!.body!) as { payload: { protocols: string[] } }).payload.protocols).toEqual(['awg', 'hy2', 'mieru']);

    await client.logout();
    await client.loginPassword('user@avari', 'user-pass');
    const ownInputs = [
      ['AmneziaWG', 'awg'],
      ['Hysteria 2', 'hy2'],
      ['Mieru', 'mieru'],
    ] as const;
    for (const [display, canonical] of ownInputs) {
      const operation = await client.api.createOwnProfile({
        name: `Свой ${display}`,
        protocol: display,
        route: 'Direct',
        ownerId: 'node-a',
        serverId: 'node-a',
      });
      expect(operation.operationId).toBeTruthy();
      const call = [...fixture.controller.calls]
        .reverse()
        .find((item) => item.method === 'POST' && item.url.endsWith('/api/v1/session/commands') && item.body?.includes(`Свой ${display}`));
      const payload = (JSON.parse(call!.body!) as { payload: { protocol: string } }).payload;
      expect(payload.protocol).toBe(canonical);
    }
  });
});

describe('AuthSession + Api (POC-010 P10-09/10/11/16)', () => {
  it('clears a cached local session when the Node rejects session info (401/403) on startup', async () => {
    for (const status of [401, 403]) {
      const fixture = createFixtureFetch({ persist: false });
      const sessionStorage = new MemoryStorage();
      sessionStorage.setItem('auth.v1.' + FIXTURE_CONFIG.cluster, JSON.stringify({
        actorId: 'admin-main',
        role: 'admin',
        csrfToken: 'x'.repeat(32),
        nodeId: 'node-a',
        cluster: FIXTURE_CONFIG.cluster,
        permissions: [],
        grants: [],
        authenticated: true,
      }));
      const fetchWithRejectedSession: typeof fixture.fetch = async (input, init) => {
        const url = typeof input === 'string' ? input : input.toString();
        if (url.endsWith('/api/v1/session')) return new Response(null, { status });
        return fixture.fetch(input, init);
      };
      const client = new AvariClient({
        cluster: FIXTURE_CONFIG.cluster,
        pinnedRegistryKeyHex: FIXTURE_CONFIG.pinnedRegistryKeyHex,
        seedUrls: FIXTURE_CONFIG.seedUrls,
        fetch: fetchWithRejectedSession,
        storage: new MemoryStorage(),
        sessionStorage,
      });
      await client.connect();
      expect(client.auth.session).toBeNull();
      expect(client.isSessionAccepted()).toBe(false);
      expect(sessionStorage.getItem('auth.v1.' + FIXTURE_CONFIG.cluster)).toBeNull();
    }
  });

  it('clears the session and notifies subscribers on 401 instead of keeping stale grants', async () => {
    const fixture = createFixtureFetch({ persist: false });
    const fetchWithExpiredSession: typeof fixture.fetch = async (input, init) => {
      const url = typeof input === 'string' ? input : input.toString();
      if (url.endsWith('/api/v1/self/profiles')) {
        return new Response(JSON.stringify({ error: { code: 'unauthenticated', message: 'authentication required' } }), {
          status: 401,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      return fixture.fetch(input, init);
    };
    const client = new AvariClient({
      cluster: FIXTURE_CONFIG.cluster,
      pinnedRegistryKeyHex: FIXTURE_CONFIG.pinnedRegistryKeyHex,
      seedUrls: FIXTURE_CONFIG.seedUrls,
      fetch: fetchWithExpiredSession,
      storage: new MemoryStorage(),
      sessionStorage: new MemoryStorage(),
    });
    await client.connect();
    await client.loginPassword('user@avari', 'user-pass');
    let authChanges = 0;
    client.subscribeAuth(() => { authChanges += 1; });
    await expect(client.api.listOwnProfiles()).rejects.toMatchObject({ kind: 'unauthorized' });
    expect(client.auth.session).toBeNull();
    expect(authChanges).toBe(1);
    // Pending local drafts/operations are preserved by design.
    client.tracker.saveDraft({ id: 'draft-401', kind: 'self', action: 'self:profile:create', payload: { name: 'keep me' } });
    expect(client.tracker.getDraft('draft-401')?.payload.name).toBe('keep me');
  });

  it('logs in by password, loads grants, sends CSRF on mutations and logs out', async () => {
    const { client, fixture } = makeClient();
    const snapshot = await client.connect();
    expect(snapshot.selected?.id).toBe('node-a');
    expect(client.isSessionAccepted()).toBe(false);

    // 401 surfaces as an error without leaking password/initData
    try {
      await client.loginPassword('admin@avari', 'wrong');
      throw new Error('expected failure');
    } catch (error) {
      expect(error).toBeInstanceOf(AvariError);
      expect((error as AvariError).kind).toBe('unauthorized');
      expect((error as AvariError).message).not.toContain('wrong');
    }
    await client.loginPassword('admin@avari', 'admin-pass');
    expect(client.isSessionAccepted()).toBe(true);
    expect(client.auth.session?.role).toBe('admin');
    expect(client.auth.session?.permissions).toContain('profile:read');
    expect(client.auth.session?.permissions).not.toContain('self:profile:create');
    expect(client.auth.csrfToken?.length).toBeGreaterThanOrEqual(32);

    const profiles = await client.api.listProfiles();
    expect(profiles.profiles.length).toBeGreaterThanOrEqual(5);
    const operation = await client.api.createProfile({
      name: 'Синтетический профиль',
      ownerId: 'node-a',
      protocol: 'AmneziaWG',
      route: 'Direct',
      userId: 'user-alexey',
    });
    expect(operation.status).toBe('AcceptedLocally');
    const commandCall = [...fixture.controller.calls].reverse().find((call) => call.method === 'POST' && call.url.endsWith('/api/v1/session/commands') && call.status === 202);
    expect(commandCall).toBeDefined();
    const commandBody = JSON.parse(commandCall!.body!) as { grant?: string; command: { role?: string } };
    expect(commandBody.grant).toBeUndefined();
    expect(commandBody.command.role).toBe('admin');
    await client.logout();
    expect(client.isSessionAccepted()).toBe(false);
    await expect(client.api.listProfiles()).rejects.toMatchObject({ kind: 'unauthorized' });
  });

  it('saves draft without secrets and resumes operation with the same OperationID after node switch and reauth', async () => {
    const { client, fixture } = makeClient();
    await client.connect();
    await client.loginPassword('admin@avari', 'admin-pass');
    client.tracker.saveDraft({
      id: 'draft-profile',
      kind: 'profile',
      action: 'create',
      payload: { name: 'Черновик', protocol: 'AmneziaWG', password: 'must-not-persist', init_data: 'secret', nested: { token: 'x', ok: 1 } },
    });
    const draft = client.tracker.getDraft('draft-profile');
    expect(draft?.payload).toEqual({ name: 'Черновик', protocol: 'AmneziaWG', nested: { ok: 1 } });

    const beforeCount = fixture.controller.state().profiles.length;
    const operation = await client.api.createProfile({
      name: 'Операция через смену Node',
      ownerId: 'node-a',
      protocol: 'AmneziaWG',
      route: 'Direct',
    });
    const operationId = operation.operationId;
    const polled = await client.tracker.poll(operationId);
    expect(polled.status).toBe('Applying');

    // Confirmed API Node failure; switch is offered only after user confirmation.
    fixture.controller.failNode('node-a', true);
    await client.reportFailure(new AvariError('network', 'lost'));
    await client.reportFailure(new AvariError('network', 'lost'));
    expect(client.snapshot.state).toBe('switch-offered');
    expect(client.snapshot.selected?.id).toBe('node-a');
    const switched = await client.confirmSwitch('node-b');
    expect(switched.ok).toBe(true);
    expect(switched.session).toBe('reauth-required');
    expect(client.isSessionAccepted()).toBe(false);

    // Draft and operation are still available in local storage.
    expect(client.tracker.getDraft('draft-profile')?.payload.name).toBe('Черновик');
    expect(client.tracker.get(operationId)?.status).toBe('Applying');

    // Reauthenticate on the new Node and continue the same operation ID.
    await client.loginPassword('admin@avari', 'admin-pass');
    expect(client.auth.session?.nodeId).toBe('node-b');
    const resumed = await client.resumePendingOperations();
    expect(resumed.some((item) => item.operationId === operationId)).toBe(true);
    expect(client.tracker.get(operationId)?.operationId).toBe(operationId);
    // Re-sending with the same stable OperationID stays idempotent.
    const resent = await client.tracker.resend(operationId);
    expect(resent.operationId).toBe(operationId);
    // No duplicate profile was created.
    expect(fixture.controller.state().profiles.length).toBe(beforeCount + 1);
    const final = await client.tracker.pollUntilTerminal(operationId, { intervalMs: 1, timeoutMs: 20 });
    expect(['Applying', 'Applied']).toContain(final.status);
    expect(client.tracker.list().every((item) => !JSON.stringify(item).includes('password'))).toBe(true);
    expect(fixture.controller.calls.some((call) => call.url.startsWith('https://node-b'))).toBe(true);
  });

  it('keeps draft autosave separate from operation notifications', () => {
    const { client } = makeClient();
    let operations = 0;
    let drafts = 0;
    const unsubOperations = client.subscribeOperations(() => { operations += 1; });
    const unsubDrafts = client.subscribeDrafts(() => { drafts += 1; });
    client.tracker.saveDraft({
      id: 'draft-only',
      kind: 'self',
      action: 'self:profile:create',
      payload: { name: 'Черновик без запроса' },
    });
    expect(operations).toBe(0);
    expect(drafts).toBe(1);
    client.tracker.deleteDraft('draft-only');
    expect(operations).toBe(0);
    expect(drafts).toBe(2);
    unsubOperations();
    unsubDrafts();
  });

  it('shows forbidden and stale trust without automatic retry (403)', async () => {
    const { client, fixture } = makeClient({ scenario: 'stale-trust' });
    await client.connect();
    await client.loginPassword('admin@avari', 'admin-pass');
    const target = fixture.controller.state().profiles.find((profile) => profile.id === 'p-laptop')!;
    const operation = await client.api.rotateProfile({ ...target });
    expect(operation.status).toBe('StaleTrust');
    const callsBefore = fixture.controller.calls.length;
    await client.tracker.poll(operation.operationId);
    // Poll is allowed, but the failed mutation was not automatically retried.
    expect(fixture.controller.calls.slice(callsBefore).every((call) => call.method === 'GET')).toBe(true);
  });

  it('bounds conflict_version errors visibly', async () => {
    const { client, fixture } = makeClient();
    await client.connect();
    await client.loginPassword('admin@avari', 'admin-pass');
    const target = fixture.controller.state().profiles.find((profile) => profile.id === 'p-laptop')!;
    const stale = { ...target, version: target.version - 1 };
    const operation = await client.api.rotateProfile(stale);
    expect(operation.status).toBe('Conflict');
    expect(operation.httpStatus).toBe(409);
  });

  it('enforces own profiles and returns forbidden for another user resource', async () => {
    const { client } = makeClient();
    await client.connect();
    await client.loginPassword('user@avari', 'user-pass');
    const own = await client.api.listOwnProfiles();
    expect(own.profiles.length).toBeGreaterThan(0);
    expect(own.profiles.every((profile) => profile.user_id === 'user-alexey')).toBe(true);
    await expect(client.api.getOwnProfile('p-work')).rejects.toMatchObject({ kind: 'forbidden' });
    await expect(client.api.listProfiles()).rejects.toMatchObject({ kind: 'forbidden' });
    await expect(client.api.createProfile({ name: 'admin action from user', ownerId: 'node-a', protocol: 'AmneziaWG', route: 'Direct' }))
      .rejects.toMatchObject({ kind: 'forbidden', code: 'permission_denied' });
  });

  it('manages limits, node metadata edits and cascades with operation tracking', async () => {
    const { client, fixture } = makeClient();
    await client.connect();
    await client.loginPassword('admin@avari', 'admin-pass');
    const limits = await client.api.listLimits();
    expect(limits.some((item) => item.role === 'user' && item.limit_key === 'profiles')).toBe(true);
    const tariffLimit = await client.api.writeLimit({ role: 'standard', limit_key: 'keys', value: 6 });
    const tariffLimitFinal = await client.tracker.pollUntilTerminal(tariffLimit.operationId, { intervalMs: 1, timeoutMs: 30 });
    expect(tariffLimitFinal.status).toBe('Applied');
    expect((await client.api.listLimits()).find((item) => item.role === 'standard')?.value).toBe(6);
    const adminLimit = await client.api.writeLimit({ role: 'admin', limit_key: 'keys', value: 100 });
    const adminLimitFinal = await client.tracker.pollUntilTerminal(adminLimit.operationId, { intervalMs: 1, timeoutMs: 30 });
    expect(adminLimitFinal.status).toBe('Applied');
    expect((await client.api.listLimits()).find((item) => item.role === 'admin')?.value).toBe(100);
    const limitOp = await client.api.writeLimit({ role: 'user', limit_key: 'profiles', value: 3, expectedVersion: limits.find((item) => item.role === 'user')?.version ?? 0 });
    const limitFinal = await client.tracker.pollUntilTerminal(limitOp.operationId, { intervalMs: 1, timeoutMs: 30 });
    expect(limitFinal.status).toBe('Applied');
    expect((await client.api.listLimits()).find((item) => item.role === 'user')?.value).toBe(3);

    const nodes = await client.api.listNodes();
    const nodeA = nodes.find((node) => node.id === 'node-a')!;
    const nodeOp = await client.api.addNode({ id: 'node-a', role: 'Entry', address: 'entry-a.synthetic.invalid', access: 'public', protocols: ['AmneziaWG'], expectedVersion: nodeA.version ?? 1 });
    await client.tracker.pollUntilTerminal(nodeOp.operationId, { intervalMs: 1, timeoutMs: 30 });
    expect((await client.api.listNodes()).find((node) => node.id === 'node-a')?.version).toBeGreaterThan(nodeA.version ?? 1);

    const cascadeOp = await client.api.saveCascade({ id: 'cascade-synthetic', name: 'Synthetic cascade', entry_id: 'node-a', exit_id: 'node-b', protocol: 'AmneziaWG', mode: 'Double Hop', policy: { version: 1, rules: [{ kind: 'domain-suffix', value: 'example.invalid', action: 'Direct' }] }, exits: [{ id: 'node-b', priority: 1 }, { id: 'node-a', priority: 2 }] });
    const cascadeFinal = await client.tracker.pollUntilTerminal(cascadeOp.operationId, { intervalMs: 1, timeoutMs: 30 });
    expect(cascadeFinal.status).toBe('Applied');
    expect((await client.api.listCascades()).some((item) => item.id === 'cascade-synthetic' && item.version === 1)).toBe(true);
    expect(fixture.controller.calls.some((call) => call.method === 'POST' && call.url.endsWith('/api/v1/session/commands'))).toBe(true);

    // v8 authority handoff: poll keeps the pending_authority payload for UI/operator.
    const membershipOp = await client.api.changeMembership({ subject: 'operator-1', role: 'operator', status: 'Pending', note: 'synthetic handoff' });
    const pendingAuthority = {
      type: 'membership', authority_required: true,
      signing_payload: { subject: 'operator-1', version: 1, role: 'operator', status: 'Pending', note: 'synthetic handoff' },
    };
    const fixtureOperation = fixture.controller.state().operations[membershipOp.operationId] as { result?: Record<string, unknown> };
    fixtureOperation.result = { pending_authority: pendingAuthority };
    const handoff = await client.tracker.poll(membershipOp.operationId);
    expect(handoff.status).toBe('Applying');
    expect((handoff.serverResult?.pending_authority as { signing_payload?: { subject?: string } } | undefined)?.signing_payload?.subject).toBe('operator-1');
    const settled = await client.tracker.poll(membershipOp.operationId);
    expect(settled.status).toBe('Applied');
    expect((settled.serverResult?.pending_authority as { authority_required?: boolean } | undefined)?.authority_required).toBe(true);
  });

  it('logs in TMA with synthetic initData and rejects invalid/expired without logging it', async () => {
    const { client } = makeClient();
    await client.connect();
    await expect(client.loginTma('expired-synthetic')).rejects.toMatchObject({ kind: 'unauthorized' });
    await expect(client.loginTma('invalid-synthetic')).rejects.toMatchObject({ kind: 'forbidden' });
    const session = await client.loginTma('query_id=synthetic-valid');
    expect(session.role).toBe('user');
    expect(session.actorId).toBe('user-alexey');
  });

  it('logs in web apps via Telegram Login Widget data in fixtures and maps errors', async () => {
    const { client } = makeClient();
    await client.connect();
    await expect(client.loginTelegramWeb({ id: '42', hash: 'invalid' })).rejects.toMatchObject({ kind: 'forbidden', code: 'invalid_telegram_data' });
    await expect(client.loginTelegramWeb({ id: '42', hash: 'expired' })).rejects.toMatchObject({ kind: 'unauthorized', code: 'invalid_telegram_data' });
    await expect(client.loginTelegramWeb({ id: '999', hash: 'ok' })).rejects.toMatchObject({ kind: 'forbidden', code: 'account_not_bound' });
    const user = await client.loginTelegramWeb({ id: '42', first_name: 'Alexey', auth_date: '1700000000', hash: 'synthetic' });
    expect(user.role).toBe('user');
    expect(user.actorId).toBe('user-alexey');
    const admin = await client.loginTelegramWeb({ id: '77', first_name: 'Admin', auth_date: '1700000000', hash: 'synthetic-admin' });
    expect(admin.role).toBe('admin');
    expect(admin.actorId).toBe('admin-main');
  });

  it('logs in web apps via Telegram bot deep link with pending poll, approval and one-time exchange', async () => {
    const { client, fixture } = makeClient();
    await client.connect();
    const started = await client.startTelegramLogin();
    expect(started.token).toBeTruthy();
    expect(started.poll_token).toBeTruthy();
    expect(started.expires_at).toBeTruthy();
    expect(await client.pollTelegramLogin(started.token, started.poll_token)).toBeNull();
    await expect(client.pollTelegramLogin(started.token, 'wrong-poll-token')).rejects.toMatchObject({ kind: 'not-found', code: 'telegram_login_invalid' });
    expect(fixture.controller.approveTelegramLogin(started.token, 42)).toBe(true);
    const session = await client.pollTelegramLogin(started.token, started.poll_token);
    expect(session?.role).toBe('user');
    expect(session?.actorId).toBe('user-alexey');
    await expect(client.pollTelegramLogin(started.token, started.poll_token)).rejects.toMatchObject({ kind: 'not-found', code: 'telegram_login_invalid' });

    const unbound = await client.startTelegramLogin();
    expect(fixture.controller.approveTelegramLogin(unbound.token, 999)).toBe(true);
    await expect(client.pollTelegramLogin(unbound.token, unbound.poll_token)).rejects.toMatchObject({ kind: 'forbidden', code: 'account_not_bound' });
    await expect(client.pollTelegramLogin('expired-token', 'expired-poll')).rejects.toMatchObject({ kind: 'unauthorized', code: 'telegram_login_expired' });

    await client.logout();
    const adminStarted = await client.startTelegramLogin();
    expect(fixture.controller.approveTelegramLogin(adminStarted.token, 77)).toBe(true);
    const admin = await client.pollTelegramLogin(adminStarted.token, adminStarted.poll_token);
    expect(admin?.role).toBe('admin');
    expect(admin?.actorId).toBe('admin-main');
  });

  it('links a Telegram account in settings and surfaces session status', async () => {
    const { client, fixture } = makeClient();
    await client.connect();
    await client.loginPassword('sergey@avari', 'synthetic-sergey-pass');
    expect(client.auth.session?.telegram_bound).toBe(false);
    let notifications = 0;
    const unsubscribe = client.subscribeAuth(() => { notifications += 1; });
    const linkToken = await client.createTelegramLinkToken();
    expect(linkToken.token).toContain('synthetic-link-');
    expect(linkToken.expires_at).toBeTruthy();
    await expect(client.linkTelegramAccount({ id: '12345' })).rejects.toMatchObject({ kind: 'invalid' });
    await expect(client.linkTelegramAccount({ id: '12345', hash: 'invalid' })).rejects.toMatchObject({ kind: 'forbidden', code: 'invalid_telegram_data' });
    await expect(client.linkTelegramAccount({ id: '12345', hash: 'expired' })).rejects.toMatchObject({ kind: 'unauthorized', code: 'invalid_telegram_data' });
    const linked = await client.linkTelegramAccount({ id: '12345', first_name: 'Sergey', auth_date: '1700000000', hash: 'synthetic' });
    expect(linked.telegram_bound).toBe(true);
    expect(client.auth.session?.telegram_bound).toBe(true);
    expect(notifications).toBeGreaterThan(0);
    const call = [...fixture.controller.calls].reverse().find((item) => item.method === 'POST' && item.url.endsWith('/api/v1/self/telegram/link'));
    expect(call?.body).toContain('"id":"12345"');
    expect(call?.body).not.toContain('X-Avari-CSRF');
    await expect(client.linkTelegramAccount({ id: '12346', hash: 'synthetic' })).rejects.toMatchObject({ kind: 'conflict', code: 'telegram_already_bound' });
    unsubscribe();
    await client.logout();
    await client.loginPassword('user@avari', 'user-pass');
    expect(client.auth.session?.telegram_bound).toBe(true);
  });

  it('updates the own display name in settings and persists it in session', async () => {
    const { client, fixture } = makeClient();
    await client.connect();
    await client.loginPassword('user@avari', 'user-pass');
    expect(client.auth.session?.name).toBe('Алексей');
    let notifications = 0;
    const unsubscribe = client.subscribeAuth(() => { notifications += 1; });
    await expect(client.updateAccountName('x'.repeat(129))).rejects.toMatchObject({ kind: 'invalid' });
    await expect(client.updateAccountName('Bad\nName')).rejects.toMatchObject({ kind: 'invalid' });
    const updated = await client.updateAccountName('  Алексей Новый  ');
    expect(updated).toEqual({ actor_id: 'user-alexey', name: 'Алексей Новый' });
    expect(client.auth.session?.name).toBe('Алексей Новый');
    expect(notifications).toBeGreaterThan(0);
    const call = [...fixture.controller.calls].reverse().find((item) => item.method === 'PATCH' && item.url.endsWith('/api/v1/self/account'));
    expect(call?.body).toContain('"name":"Алексей Новый"');
    expect(call?.body).not.toContain('user-alexey');
    const account = fixture.controller.state().roles.accounts?.find((item) => item.actor_id === 'user-alexey');
    expect(account?.name).toBe('Алексей Новый');
    unsubscribe();
    await client.logout();
    await client.loginPassword('user@avari', 'user-pass');
    expect(client.auth.session?.name).toBe('Алексей Новый');
    const cleared = await client.updateAccountName('   ');
    expect(cleared.name).toBe('');
    expect(client.auth.session?.name).toBe('');
  });

  it('runs the billing slice in fixtures: user status/pay/snooze, admin review/configure/manual', async () => {
    const { client, fixture } = makeClient();
    await client.connect();
    await client.loginPassword('user@avari', 'user-pass');
    const before = await client.api.getOwnBilling();
    expect(before.owner_id).toBe('node-a');
    expect(before.status).toBe('due');
    expect(before.recommended_amount_kopecks).toBe(20000);
    expect(before.requisites.sbp_phone).toContain('900');
    expect(before.history.every((payment) => payment.actor_id === 'user-alexey')).toBe(true);

    const snoozed = await client.api.snoozeOwnReminder({ days: 3 });
    expect(snoozed.status).toBe('Applied');
    expect((await client.api.getOwnBilling()).status).toBe('snoozed');

    const paid = await client.api.submitOwnPayment({ amountKopecks: 20050, note: '<script>alert(1)</script>' });
    expect(paid.status).toBe('Applied');
    const pending = await client.api.getOwnBilling();
    expect(pending.status).toBe('pending');
    expect(pending.history[0]?.note).toBe('<script>alert(1)</script>');
    const pendingId = pending.history[0]!.id;

    await client.logout();
    await client.loginPassword('admin@avari', 'admin-pass');
    const overview = await client.api.getBilling();
    expect(overview.owner_id).toBe('node-a');
    expect(overview.summary.pending_count).toBeGreaterThanOrEqual(1);
    expect(overview.settings.recommended_amount_kopecks).toBe(20000);

    const configured = await client.api.updateBillingSettings({
      currency: 'RUB',
      recommendedAmountKopecks: 25000,
      periodDays: 30,
      sbpPhone: '+7 (901) 111-22-33',
      sbpBank: 'Сбербанк',
      paymentNote: 'Комментарий',
    });
    expect(configured.status).toBe('Applied');
    const manual = await client.api.recordBillingPayment({ actorId: 'user-alexey', amountKopecks: 25000, note: 'наличные' });
    expect(manual.status).toBe('Applied');
    const approved = await client.api.reviewBillingPayment({ id: pendingId }, 'confirm');
    expect(approved.status).toBe('Applied');
    const audit = await client.api.getBillingAudit();
    expect(audit.some((entry) => entry.action === 'billing:configure')).toBe(true);
    expect(audit.some((entry) => entry.action === 'billing:review')).toBe(true);
    expect(fixture.controller.calls.some((call) => call.url.endsWith('/api/v1/billing') && call.status === 200)).toBe(true);
  });
});

describe('idempotent retry after ambiguous network failure', () => {
  it('retries a session command once with the same operation_id after a TLS/network error', async () => {
    const fixture = createFixtureFetch({ persist: false });
    let failed = false;
    const attempts: string[] = [];
    const retryFetch: typeof fixture.fetch = async (input, init) => {
      const url = typeof input === 'string' ? input : input.toString();
      if (url.endsWith('/api/v1/session/commands')) attempts.push(String(init?.body ?? ''));
      if (!failed && url.endsWith('/api/v1/session/commands')) {
        failed = true;
        throw new TypeError('SSL_read: bad record mac');
      }
      return fixture.fetch(input, init);
    };
    const client = new AvariClient({
      cluster: FIXTURE_CONFIG.cluster,
      pinnedRegistryKeyHex: FIXTURE_CONFIG.pinnedRegistryKeyHex,
      seedUrls: FIXTURE_CONFIG.seedUrls,
      fetch: retryFetch,
      storage: new MemoryStorage(),
      sessionStorage: new MemoryStorage(),
    });
    await client.connect();
    await client.loginPassword('admin@avari', 'admin-pass');
    const operation = await client.api.createProfile({
      name: 'Retry after TLS error',
      ownerId: 'node-a',
      protocol: 'Mieru',
      route: 'Direct',
    });
    expect(failed).toBe(true);
    expect(operation.status).toBe('AcceptedLocally');
    expect(attempts).toHaveLength(2);
    const bodies = attempts.map((body) => JSON.parse(body) as { command: { operation_id: string }; payload: { protocol: string } });
    expect(bodies[0]?.command.operation_id).toBe(bodies[1]?.command.operation_id);
    expect(bodies[0]?.payload.protocol).toBe('mieru');
    expect(bodies[1]?.payload.protocol).toBe('mieru');
  });
});

describe('Owner export (POC-010 P10-12/13)', () => {
  it('requests configuration directly from the Owner origin, never from non-Owner proxy', async () => {
    const { client, fixture } = makeClient();
    await client.connect();
    await client.loginPassword('admin@avari', 'admin-pass');
    // Active API Node is node-a, profile p-phone is owned by node-b.
    const target = fixture.controller.state().profiles.find((profile) => profile.id === 'p-phone')!;
    expect(client.snapshot.selected?.id).toBe('node-a');
    expect(target.owner_id).toBe('node-b');
    const beforeCalls = fixture.controller.calls.length;
    const exported = await client.exportProfileConfig(target);
    const newCalls = fixture.controller.calls.slice(beforeCalls);
    expect(newCalls.length).toBe(2);
    expect(newCalls.every((call) => call.url.startsWith('https://node-b.synthetic.invalid'))).toBe(true);
    expect(exported.owner.id).toBe('node-b');
    expect(exported.bytes.length).toBeGreaterThan(0);
    expect(new TextDecoder().decode(exported.bytes)).toContain('"synthetic":true');
  });

  it('surfaces Owner unavailable explicitly', async () => {
    const { client, fixture } = makeClient({ scenario: 'owner-unavailable' });
    await client.connect();
    await client.loginPassword('user@avari', 'user-pass');
    const target = fixture.controller.state().profiles.find((profile) => profile.id === 'p-laptop')!;
    await expect(client.exportProfileConfig(target)).rejects.toMatchObject({ kind: 'owner-unavailable' });
  });

  it('does not store exported bytes in local storage or operations', async () => {
    const { fixture } = makeClient();
    const storage = new MemoryStorage();
    const fixture2 = createFixtureFetch({ persist: false });
    const client2 = new AvariClient({
      cluster: FIXTURE_CONFIG.cluster,
      pinnedRegistryKeyHex: FIXTURE_PINNED_KEY_HEX,
      seedUrls: FIXTURE_CONFIG.seedUrls,
      fetch: fixture2.fetch,
      storage,
      sessionStorage: new MemoryStorage(),
    });
    await client2.connect();
    await client2.loginPassword('user@avari', 'user-pass');
    const target = fixture2.controller.state().profiles.find((profile) => profile.id === 'p-laptop')!;
    await client2.exportProfileConfig(target);
    const dump = JSON.stringify({
      clientState: storage.getItem('state.v1.cluster-synthetic'),
      operations: storage.getItem('operations.v1.cluster-synthetic'),
      drafts: storage.getItem('drafts.v1.cluster-synthetic'),
    });
    expect(dump).not.toContain('10.66.0.2');
    expect(fixture.controller.state()).toBeDefined();
  });
});

describe('v7 billing stale trust', () => {
  it('rejects critical billing review with stale_trust without state change and succeeds after trust refresh', async () => {
    const { client, fixture } = makeClient();
    await client.connect();
    await client.loginPassword('admin@avari', 'admin-pass');
    const pending = fixture.controller.state().billing.payments.find((item) => item.status === 'pending')!;
    fixture.controller.setScenario('stale-trust');
    const stale = await client.api.reviewBillingPayment(pending, 'confirm');
    expect(stale.status).toBe('StaleTrust');
    expect(stale.httpStatus).toBe(403);
    expect(stale.error).toMatch(/trust|довери/i);
    expect(fixture.controller.state().billing.payments.find((item) => item.id === pending.id)?.status).toBe('pending');
    fixture.controller.setScenario('normal');
    const confirmed = await client.api.reviewBillingPayment(pending, 'confirm');
    expect(confirmed.status).toBe('Applied');
    expect(fixture.controller.state().billing.payments.find((item) => item.id === pending.id)?.status).toBe('confirmed');
  });
});

describe('encoding helper', () => {
  it('round-trips base64', () => {
    const text = '{"a":1}';
    expect(new TextDecoder().decode(new Uint8Array(Array.from(atob(toBase64(utf8(text))), (c) => c.charCodeAt(0))))).toBe(text);
  });
});

describe('v6 self-registration, approval and role assignment', () => {
  it('registers public user, blocks pending login, allows admin approval and then self profile flow', async () => {
    const { client: userClient, fixture } = makeClient();
    await userClient.connect();
    const accepted = await userClient.register('new.user@lab.invalid', 'synthetic strong pass 2026', 'New User');
    expect(accepted.status).toBe('Pending');
    expect(userClient.isSessionAccepted()).toBe(false);

    await expect(userClient.loginPassword('new.user@lab.invalid', 'synthetic strong pass 2026')).rejects.toMatchObject({
      kind: 'registration-pending',
      code: 'registration_pending',
      status: 403,
    });
    expect(userClient.auth.session).toBeNull();

    // Duplicate valid registration returns the same generic Pending and does not create a second account.
    const duplicate = await userClient.register('new.user@lab.invalid', 'another strong pass 2026');
    expect(duplicate.status).toBe('Pending');
    const accountsBefore = fixture.controller.state().roles.accounts ?? [];
    expect(accountsBefore.filter((account) => account.login === 'new.user@lab.invalid')).toHaveLength(1);
    const requestsBefore = fixture.controller.state().requests.filter((request) => request.username === 'new.user@lab.invalid');
    expect(requestsBefore).toHaveLength(1);

    const adminClient = new AvariClient({
      cluster: FIXTURE_CONFIG.cluster,
      pinnedRegistryKeyHex: FIXTURE_CONFIG.pinnedRegistryKeyHex,
      seedUrls: FIXTURE_CONFIG.seedUrls,
      fetch: fixture.fetch,
      storage: new MemoryStorage(),
      sessionStorage: new MemoryStorage(),
    });
    await adminClient.connect();
    await adminClient.loginPassword('admin@avari', 'admin-pass');
    const requests = await adminClient.api.listRequests();
    const pending = requests.find((request) => request.username === 'new.user@lab.invalid');
    expect(pending?.kind).toBe('registration');
    expect(pending?.status).toBe('New');
    const operation = await adminClient.api.decideRequest(pending!, 'approve');
    expect(operation.status).toBe('Applied');
    expect(operation.result?.role).toBeUndefined();

    // User can log in after approval and create/export own profile.
    const userClient2 = new AvariClient({
      cluster: FIXTURE_CONFIG.cluster,
      pinnedRegistryKeyHex: FIXTURE_CONFIG.pinnedRegistryKeyHex,
      seedUrls: FIXTURE_CONFIG.seedUrls,
      fetch: fixture.fetch,
      storage: new MemoryStorage(),
      sessionStorage: new MemoryStorage(),
    });
    await userClient2.connect();
    await userClient2.loginPassword('new.user@lab.invalid', 'synthetic strong pass 2026');
    expect(userClient2.auth.session?.role).toBe('user');
    const created = await userClient2.api.createOwnProfile({
      name: 'v6 key', protocol: 'AmneziaWG', route: 'Direct', ownerId: 'node-a', serverId: 'node-a',
    });
    expect(created.operationId).toBeTruthy();
    const own = await userClient2.api.listOwnProfiles();
    expect(own.profiles.some((profile) => profile.name === 'v6 key')).toBe(true);
  });

  it('requests password reset, approves it, revokes sessions and enforces the 6+ letter+digit policy', async () => {
    const { client, fixture } = makeClient();
    await client.connect();
    const makeUser = async () => {
      const user = new AvariClient({
        cluster: FIXTURE_CONFIG.cluster, pinnedRegistryKeyHex: FIXTURE_CONFIG.pinnedRegistryKeyHex, seedUrls: FIXTURE_CONFIG.seedUrls,
        fetch: fixture.fetch, storage: new MemoryStorage(), sessionStorage: new MemoryStorage(),
      });
      await user.connect();
      return user;
    };
    const user = await makeUser();
    await user.loginPassword('user@avari', 'user-pass');
    expect(user.auth.session?.actorId).toBe('user-alexey');

    await expect(client.requestPasswordReset('user@avari', 'abcdef')).rejects.toMatchObject({ code: 'weak_password', kind: 'invalid' });
    await expect(client.requestPasswordReset('user@avari', '123456')).rejects.toMatchObject({ code: 'weak_password', kind: 'invalid' });
    await expect(client.requestPasswordReset('user@avari', 'short')).rejects.toMatchObject({ code: 'weak_password', kind: 'invalid' });
    const accepted = await client.requestPasswordReset('user@avari', 'newpass1');
    expect(accepted.status).toBe('Pending');
    expect(JSON.stringify(fixture.controller.state())).not.toContain('newpass1');
    // The old password still works before approval.
    const oldLogin = await makeUser();
    await oldLogin.loginPassword('user@avari', 'user-pass');

    const admin = new AvariClient({
      cluster: FIXTURE_CONFIG.cluster, pinnedRegistryKeyHex: FIXTURE_CONFIG.pinnedRegistryKeyHex, seedUrls: FIXTURE_CONFIG.seedUrls,
      fetch: fixture.fetch, storage: new MemoryStorage(), sessionStorage: new MemoryStorage(),
    });
    await admin.connect();
    await admin.loginPassword('admin@avari', 'admin-pass');
    const requests = await admin.api.listRequests();
    const reset = requests.find((request) => request.kind === 'password_reset' && request.status === 'New');
    expect(reset).toMatchObject({ username: 'user@avari', kind: 'password_reset', status: 'New' });
    expect(JSON.stringify(reset)).not.toContain('newpass1');
    await expect(admin.api.decideRequest(reset!, 'reject')).rejects.toMatchObject({ code: 'invalid_request' });
    const approved = await admin.api.decideRequest(reset!, 'approve');
    expect(approved.status).toBe('Applied');

    // The old password is invalid after approval; the new password works.
    await expect(oldLogin.loginPassword('user@avari', 'user-pass')).rejects.toMatchObject({ kind: 'unauthorized' });
    const relogin = await makeUser();
    await relogin.loginPassword('user@avari', 'newpass1');
    expect(relogin.auth.session?.actorId).toBe('user-alexey');

    // Rejected reset keeps the current password and requires a reason.
    await client.requestPasswordReset('user@avari', 'rejectpass2');
    await admin.loginPassword('admin@avari', 'admin-pass');
    const second = (await admin.api.listRequests()).find((request) => request.kind === 'password_reset' && request.status === 'New');
    expect(second).toBeTruthy();
    const rejected = await admin.api.decideRequest(second!, 'reject', { reason: 'synthetic reset reject' });
    expect(rejected.status).toBe('Applied');
    await expect(makeUser().then((u) => u.loginPassword('user@avari', 'rejectpass2'))).rejects.toMatchObject({ kind: 'unauthorized' });
    const relogin2 = await makeUser();
    await relogin2.loginPassword('user@avari', 'newpass1');
  });

  it('rejects with mandatory reason and reports weak password, rate limit and rejected login', async () => {
    const { client, fixture } = makeClient();
    await client.connect();
    await expect(client.register('weak.user@lab.invalid', 'short')).rejects.toMatchObject({ code: 'weak_password', kind: 'invalid' });

    fixture.controller.setScenario('registration-rate-limited');
    await expect(client.register('limited.user@lab.invalid', 'synthetic strong pass 2026')).rejects.toMatchObject({ kind: 'rate-limited' });
    fixture.controller.setScenario('normal');

    const admin = new AvariClient({
      cluster: FIXTURE_CONFIG.cluster, pinnedRegistryKeyHex: FIXTURE_CONFIG.pinnedRegistryKeyHex, seedUrls: FIXTURE_CONFIG.seedUrls,
      fetch: fixture.fetch, storage: new MemoryStorage(), sessionStorage: new MemoryStorage(),
    });
    await admin.connect();
    await admin.loginPassword('admin@avari', 'admin-pass');
    const requests = await admin.api.listRequests();
    const target = requests.find((request) => request.status === 'New')!;
    await expect(admin.api.decideRequest(target, 'reject')).rejects.toMatchObject({ kind: 'invalid' });
    const rejected = await admin.api.decideRequest(target, 'reject', { reason: 'synthetic reject reason' });
    expect(rejected.status).toBe('Applied');

    const user = new AvariClient({
      cluster: FIXTURE_CONFIG.cluster, pinnedRegistryKeyHex: FIXTURE_CONFIG.pinnedRegistryKeyHex, seedUrls: FIXTURE_CONFIG.seedUrls,
      fetch: fixture.fetch, storage: new MemoryStorage(), sessionStorage: new MemoryStorage(),
    });
    await user.connect();
    await expect(user.loginPassword('rejected@avari', 'synthetic-rejected-pass')).rejects.toMatchObject({
      kind: 'registration-rejected', code: 'registration_rejected', status: 403,
    });
  });

  it('assigns user ↔ admin roles with optimistic concurrency and self-change guard', async () => {
    const { client, fixture } = makeClient();
    await client.connect();
    await client.loginPassword('admin@avari', 'admin-pass');
    const matrix = await client.api.getRoleMatrix();
    expect(matrix.roles.filter((role) => role.id === 'admin')).toHaveLength(1);
    expect(matrix.roles.find((role) => role.id === 'admin')).toMatchObject({ name: 'Admin', kind: 'access', assignable: true });
    for (const [id, name, keys] of [['standard', 'Стандарт', 6], ['premium', 'Премиум', 20], ['exclusive', 'Эксклюзив', 0], ['test', 'Тест', 1]] as const) {
      expect(matrix.roles.find((role) => role.id === id)).toMatchObject({ name, kind: 'tariff', assignable: false, limits: { keys } });
    }
    const target = matrix.accounts!.find((account) => account.actor_id === 'user-alexey')!;
    expect(target.role).toBe('user');

    const promoted = await client.api.assignRole(target, 'admin');
    expect(promoted.status).toBe('Applied');
    expect(promoted.result).toMatchObject({ role: 'admin', version: target.version + 1 });

    const updated = (await client.api.getRoleMatrix()).accounts!.find((account) => account.actor_id === 'user-alexey')!;
    expect(updated.role).toBe('admin');
    expect(updated.version).toBe(target.version + 1);

    // Stale version is a 409 conflict operation, not an automatic retry.
    const stale = await client.api.assignRole(target, 'user');
    expect(stale.status).toBe('Conflict');
    expect(stale.httpStatus).toBe(409);

    // Demote with current version; then self-change guard returns 403 Forbidden.
    const demoted = await client.api.assignRole(updated, 'user');
    expect(demoted.status).toBe('Applied');
    expect(demoted.result).toMatchObject({ role: 'user', version: target.version + 2 });

    const selfAccount = (await client.api.getRoleMatrix()).accounts!.find((account) => account.actor_id === 'admin-main')!;
    const selfChange = await client.api.assignRole(selfAccount, 'user');
    expect(selfChange.status).toBe('Forbidden');
    expect(selfChange.httpStatus).toBe(403);
    expect(selfChange.error).toContain('собственную роль');

    await expect(client.api.assignRole(selfAccount, 'superadmin' as never)).rejects.toMatchObject({ code: 'invalid_role' });
    expect(fixture.controller.state().roles.accounts?.find((account) => account.actor_id === 'user-alexey')?.role).toBe('user');
  });
});

describe('MCP token management (W4)', () => {
  class RecordingStorage extends MemoryStorage {
    readonly writes: string[] = [];
    override setItem(key: string, value: string): void {
      this.writes.push(`${key}=${value}`);
      super.setItem(key, value);
    }
  }

  function makeTrackedClient(fixtureOptions: Parameters<typeof createFixtureFetch>[0] = {}) {
    const fixture = createFixtureFetch({ persist: false, ...fixtureOptions });
    const storage = new RecordingStorage();
    const sessionStorage = new RecordingStorage();
    const client = new AvariClient({
      cluster: FIXTURE_CONFIG.cluster,
      pinnedRegistryKeyHex: FIXTURE_CONFIG.pinnedRegistryKeyHex,
      seedUrls: FIXTURE_CONFIG.seedUrls,
      fetch: fixture.fetch,
      storage,
      sessionStorage,
    });
    return { client, fixture, storage, sessionStorage };
  }

  it('classifies 403 telegram_required without changing existing 403 codes', () => {
    const error = classifyHttpError(403, { error: { code: 'telegram_required', message: 'telegram binding required' } });
    expect(error.kind).toBe('forbidden');
    expect(error.code).toBe('telegram_required');
    expect(error.message).toContain('Привяжите Telegram');
    expect(error.retryable).toBe(false);
    expect(error.retryWithSameOperation).toBe(false);
    const denied = classifyHttpError(403, { error: { code: 'permission_denied', message: 'permission denied', action: 'node:write' } });
    expect(denied.kind).toBe('forbidden');
    expect(denied.code).toBe('permission_denied');
  });

  it('creates, lists and revokes a user MCP token, returning the raw token only once and never persisting it', async () => {
    const { client, fixture, storage, sessionStorage } = makeTrackedClient();
    await client.connect();
    await client.loginPassword('user@avari', 'user-pass');
    expect(await client.listMcpTokens()).toEqual([]);

    await expect(client.createMcpToken({ name: '   ', scopes: ['profiles:read'] })).rejects.toMatchObject({ kind: 'invalid' });
    await expect(client.createMcpToken({ name: 'x'.repeat(65), scopes: ['profiles:read'] })).rejects.toMatchObject({ kind: 'invalid' });
    await expect(client.createMcpToken({ name: 'Bad\nName', scopes: ['profiles:read'] })).rejects.toMatchObject({ kind: 'invalid' });
    await expect(client.createMcpToken({ name: 'No scopes', scopes: [] })).rejects.toMatchObject({ kind: 'invalid' });
    await expect(client.createMcpToken({ name: 'Dup scopes', scopes: ['profiles:read', 'profiles:read'] })).rejects.toMatchObject({ kind: 'invalid' });

    const created = await client.createMcpToken({ name: '  Claude Desktop  ', scopes: ['profiles:export', 'profiles:read'] });
    expect(created.id).toMatch(/^mcp-/);
    expect(created.name).toBe('Claude Desktop');
    expect(created.scopes).toEqual(['profiles:export', 'profiles:read']);
    expect(created.token).toMatch(/^fx-mcp-/);
    expect(created.expires_at).toBeTruthy();

    const list = await client.listMcpTokens();
    expect(list).toHaveLength(1);
    expect(list[0]).toMatchObject({ id: created.id, name: 'Claude Desktop', scopes: ['profiles:export', 'profiles:read'], active: true });
    expect(list[0]).not.toHaveProperty('token');
    expect(JSON.stringify(list)).not.toContain(created.token);

    // Raw token is never part of session state, client storage or fixture state/audit.
    expect(JSON.stringify(client.auth.session)).not.toContain(created.token);
    expect(JSON.stringify(storage.writes)).not.toContain(created.token);
    expect(JSON.stringify(sessionStorage.writes)).not.toContain(created.token);
    expect(JSON.stringify(fixture.controller.state())).not.toContain(created.token);
    expect(JSON.stringify(fixture.controller.state().mcpTokens)).not.toContain(created.token);
    const audits = fixture.controller.state().audits.map((entry) => entry.action);
    expect(audits).toContain('mcp_token_issue');
    const issueCall = [...fixture.controller.calls].reverse().find((call) => call.method === 'POST' && call.url.endsWith('/api/v1/self/mcp/tokens'));
    expect(issueCall?.body).toContain('"name":"Claude Desktop"');

    // Role-incompatible scopes are rejected by fixtures/backend validation.
    await expect(client.createMcpToken({ name: 'Admin scope', scopes: ['servers:read'] })).rejects.toMatchObject({ kind: 'invalid', code: 'invalid_request' });

    await client.revokeMcpToken(created.id);
    await client.revokeMcpToken(created.id);
    const revoked = await client.listMcpTokens();
    expect(revoked).toHaveLength(1);
    expect(revoked[0]!.active).toBe(false);
    expect(revoked[0]!.revoked_at).toBeTruthy();
    expect(fixture.controller.state().audits.map((entry) => entry.action)).toContain('mcp_token_revoke');
    await expect(client.revokeMcpToken('mcp-missing')).rejects.toMatchObject({ kind: 'not-found', code: 'not_found' });
    await expect(client.revokeMcpToken('')).rejects.toMatchObject({ kind: 'invalid' });
  });

  it('blocks MCP token creation for an unbound active account with telegram_required', async () => {
    const { client } = makeTrackedClient();
    await client.connect();
    await client.loginPassword('sergey@avari', 'synthetic-sergey-pass');
    expect(client.auth.session?.telegram_bound).toBe(false);
    await expect(client.createMcpToken({ name: 'Unbound', scopes: ['profiles:read'] })).rejects.toMatchObject({
      kind: 'forbidden',
      code: 'telegram_required',
      status: 403,
      message: 'Привяжите Telegram-аккаунт, чтобы создавать MCP-токены',
    });
    expect(await client.listMcpTokens()).toEqual([]);
  });

  it('supports admin scopes/presets backend validation and own-only revoke', async () => {
    const { client, fixture } = makeTrackedClient();
    await client.connect();
    await client.loginPassword('admin@avari', 'admin-pass');

    await expect(client.createMcpToken({ name: 'User scope on admin', scopes: ['profiles:read'] })).rejects.toMatchObject({ kind: 'invalid', code: 'invalid_request' });
    const serverToken = await client.createMcpToken({ name: 'Servers', scopes: ['operations:read', 'servers:read'] });
    expect(serverToken.scopes).toEqual(['operations:read', 'servers:read']);
    const requestToken = await client.createMcpToken({ name: 'Requests', scopes: ['requests:decide', 'requests:read'] });
    expect(requestToken.scopes).toEqual(['requests:decide', 'requests:read']);
    const adminList = await client.listMcpTokens();
    expect(adminList.map((token) => token.name)).toEqual(['Requests', 'Servers']);
    expect(adminList.every((token) => token.active && token.scopes.length === 2)).toBe(true);

    // Another actor cannot revoke the admin's token and cannot see it.
    await client.logout();
    await client.loginPassword('user@avari', 'user-pass');
    expect(await client.listMcpTokens()).toEqual([]);
    await expect(client.revokeMcpToken(serverToken.id)).rejects.toMatchObject({ kind: 'not-found', code: 'not_found' });
    expect(fixture.controller.state().mcpTokens.find((token) => token.id === serverToken.id)?.revoked_at).toBeUndefined();
  });

  it('persists only token metadata across fixture reload and keeps raw out of localStorage', async () => {
    const backing = new Map<string, string>();
    const fakeLocalStorage = {
      getItem: (key: string) => backing.get(key) ?? null,
      setItem: (key: string, value: string) => { backing.set(key, value); },
      removeItem: (key: string) => { backing.delete(key); },
      clear: () => backing.clear(),
      key: () => null,
      get length() { return backing.size; },
    };
    const globalRecord = globalThis as typeof globalThis & { localStorage?: unknown };
    const previous = globalRecord.localStorage;
    globalRecord.localStorage = fakeLocalStorage;
    try {
      const firstFixture = createFixtureFetch({ persist: true });
      const first = new AvariClient({
        cluster: FIXTURE_CONFIG.cluster, pinnedRegistryKeyHex: FIXTURE_CONFIG.pinnedRegistryKeyHex, seedUrls: FIXTURE_CONFIG.seedUrls,
        fetch: firstFixture.fetch, storage: new MemoryStorage(), sessionStorage: new MemoryStorage(),
      });
      await first.connect();
      await first.loginPassword('user@avari', 'user-pass');
      const created = await first.createMcpToken({ name: 'Persisted', scopes: ['profiles:read'] });
      const serialized = JSON.stringify([...backing.entries()]);
      expect(serialized).toContain(created.id);
      expect(serialized).not.toContain(created.token);

      const secondFixture = createFixtureFetch({ persist: true });
      const second = new AvariClient({
        cluster: FIXTURE_CONFIG.cluster, pinnedRegistryKeyHex: FIXTURE_CONFIG.pinnedRegistryKeyHex, seedUrls: FIXTURE_CONFIG.seedUrls,
        fetch: secondFixture.fetch, storage: new MemoryStorage(), sessionStorage: new MemoryStorage(),
      });
      await second.connect();
      await second.loginPassword('user@avari', 'user-pass');
      const list = await second.listMcpTokens();
      expect(list).toHaveLength(1);
      expect(list[0]).toMatchObject({ id: created.id, name: 'Persisted', active: true });
      expect(list[0]).not.toHaveProperty('token');
    } finally {
      if (previous === undefined) delete (globalRecord as { localStorage?: unknown }).localStorage;
      else globalRecord.localStorage = previous;
    }
  });
});
