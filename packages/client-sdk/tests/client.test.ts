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
    expect(client.auth.session?.role).toBe('web-admin');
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
    expect(fixture.controller.calls.some((call) => call.method === 'POST' && call.url.endsWith('/api/v1/session/commands') && call.status === 202)).toBe(true);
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
  });

  it('manages limits, node metadata edits and cascades with operation tracking', async () => {
    const { client, fixture } = makeClient();
    await client.connect();
    await client.loginPassword('admin@avari', 'admin-pass');
    const limits = await client.api.listLimits();
    expect(limits.some((item) => item.role === 'user' && item.limit_key === 'profiles')).toBe(true);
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
    expect(admin.role).toBe('web-admin');
    expect(admin.actorId).toBe('admin-main');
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

  it('assigns user ↔ web-admin roles with optimistic concurrency and self-change guard', async () => {
    const { client, fixture } = makeClient();
    await client.connect();
    await client.loginPassword('admin@avari', 'admin-pass');
    const matrix = await client.api.getRoleMatrix();
    expect(matrix.roles.find((role) => role.id === 'desktop-admin')?.assignable).toBe(false);
    const target = matrix.accounts!.find((account) => account.actor_id === 'user-alexey')!;
    expect(target.role).toBe('user');

    const promoted = await client.api.assignRole(target, 'web-admin');
    expect(promoted.status).toBe('Applied');
    expect(promoted.result).toMatchObject({ role: 'web-admin', version: target.version + 1 });

    const updated = (await client.api.getRoleMatrix()).accounts!.find((account) => account.actor_id === 'user-alexey')!;
    expect(updated.role).toBe('web-admin');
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

    await expect(client.api.assignRole(selfAccount, 'desktop-admin' as never)).rejects.toMatchObject({ code: 'invalid_role' });
    expect(fixture.controller.state().roles.accounts?.find((account) => account.actor_id === 'user-alexey')?.role).toBe('user');
  });
});
