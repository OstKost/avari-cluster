import assert from 'node:assert/strict';
import { execFileSync, spawn, spawnSync } from 'node:child_process';
import crypto from 'node:crypto';
import { existsSync } from 'node:fs';
import { mkdir, readFile, rm, writeFile } from 'node:fs/promises';
import http from 'node:http';
import https from 'node:https';
import path from 'node:path';
import {
  TestRunner,
  artifactsDir,
  attachPageDiagnostics,
  auditPage,
  ensureArtifacts,
  launchBrowser,
  repoRoot,
  screenshot,
} from './helpers.mjs';
import {
  buildGrantEvent,
  buildGrantToken,
  pollUiForHandoff,
  sendAdminSessionCommand,
  waitRecentOperationCard,
} from './admin-v8-helpers.mjs';

const tmpRoot = path.join(repoRoot, 'tests/e2e/.tmp/real-node');
const CLUSTER = 'lab';
const NODE_ID = 'node-a';
const NODE_PORT = 28443;
const GRPC_PORT = 28444;
const FRONTEND_PORT = 29443;
const NODE_ORIGIN = `https://localhost:${NODE_PORT}`;
const FRONTEND_ORIGIN = `https://localhost:${FRONTEND_PORT}`;
const BOT_ID = 424242;
const COLLECTOR_TOKEN = 'collector-synthetic-token-v5';
const ADMIN = { actorId: 'admin-main', login: 'admin@lab.invalid', password: 'admin-synthetic-pass', role: 'admin' };
const USER = { actorId: 'user-main', login: 'user@lab.invalid', password: 'user-synthetic-pass', role: 'user', telegramId: 424242 };

const ADMIN_ACTIONS = [
  'profile:read', 'create', 'revoke', 'rotate', 'critical:rotate', 'block', 'unblock',
  'user:read', 'user:write',
  'membership:read', 'trust:read', 'grant:read',
  'membership:write', 'trust:checkpoint', 'grant:issue', 'grant:revoke',
  'node:read', 'node:write', 'cascade:read', 'cascade:write', 'request:read', 'request:decide',
  'audit:read', 'operation:read', 'role:assign',
  'billing:read', 'billing:adjust', 'billing:review', 'billing:configure', 'limit:read', 'limit:write',
];
const USER_ACTIONS = [
  'self:profile:read', 'self:profile:create', 'self:profile:export',
  'self:limit:read', 'self:balance:read', 'self:billing:pay', 'self:billing:snooze',
];

function run(cmd, args, options = {}) {
  return execFileSync(cmd, args, { encoding: 'utf8', ...options }).trim();
}

function sha256Hex(text) {
  return crypto.createHash('sha256').update(text).digest('hex');
}

function httpsRequest({ port, path: requestPath, method = 'GET', certDir, body, headers = {}, contentType, withClientCert = true }) {
  return new Promise((resolve, reject) => {
    const options = {
      host: '127.0.0.1',
      port,
      path: requestPath,
      method,
      rejectUnauthorized: false,
      timeout: 8000,
      headers: { ...(contentType ? { 'Content-Type': contentType } : {}), ...headers },
    };
    if (withClientCert) {
      options.ca = execFileSync('cat', [path.join(certDir, 'ca.crt')]);
      options.cert = execFileSync('cat', [path.join(certDir, 'operator.crt')]);
      options.key = execFileSync('cat', [path.join(certDir, 'operator.key')]);
      options.servername = 'localhost';
    }
    const req = https.request(options, (res) => {
      const chunks = [];
      res.on('data', (chunk) => chunks.push(chunk));
      res.on('end', () => resolve({ status: res.statusCode ?? 0, headers: res.headers, body: Buffer.concat(chunks).toString('utf8') }));
    });
    req.on('timeout', () => req.destroy(new Error('timeout')));
    req.on('error', reject);
    if (body) req.write(body);
    req.end();
  });
}

async function waitForNode(port, check) {
  const started = Date.now();
  while (Date.now() - started < 15000) {
    try {
      const result = await check();
      if (result) return;
    } catch {
      // still starting
    }
    await new Promise((resolve) => setTimeout(resolve, 200));
  }
  throw new Error('avari-node did not become ready');
}

function startFakeRuntime(socketPath) {
  const profiles = new Map();
  const cascades = new Map();
  const server = http.createServer((req, res) => {
    const chunks = [];
    req.on('data', (chunk) => chunks.push(chunk));
    req.on('end', () => {
      let body = {};
      try { body = chunks.length ? JSON.parse(Buffer.concat(chunks).toString('utf8')) : {}; } catch { body = {}; }
      const respond = (status, value) => {
        res.statusCode = status;
        res.setHeader('Cache-Control', 'no-store');
        if (value !== undefined) {
          res.setHeader('Content-Type', 'application/json');
          res.end(JSON.stringify(value));
        } else {
          res.end();
        }
      };
      switch (req.url) {
        case '/runtime/v1/capabilities':
          respond(200, { version: 1, protocols: ['awg', 'hy2', 'mieru'], export: true });
          return;
        case '/runtime/v1/profile-count':
          respond(200, profiles.size);
          return;
        case '/runtime/v1/ensure': {
          if (!body.profile || !body.profile.ID || !body.operation_id) { respond(400); return; }
          // Real runtime adapters accept only canonical protocol IDs.
          if (!['awg', 'hy2', 'mieru'].includes(body.profile.Protocol)) { respond(400); return; }
          profiles.set(body.profile.ID, body.profile);
          respond(204);
          return;
        }
        case '/runtime/v1/observe': {
          if (!body.profile_id) { respond(400); return; }
          respond(200, profiles.get(body.profile_id) ?? null);
          return;
        }
        case '/runtime/v1/export': {
          if (!body.ID || !profiles.has(body.ID)) { respond(503); return; }
          const payload = Buffer.from(JSON.stringify({ synthetic: true, profile_id: body.ID, protocol: body.Protocol, version: body.Version, config: 'avari://synthetic/real-e2e' })).toString('base64');
          respond(200, payload);
          return;
        }
        case '/runtime/v1/cascade/apply': {
          if (!body.cascade_id || !body.operation_id || !body.version || !Array.isArray(body.exits) || body.exits.length === 0) { respond(400); return; }
          const activeExit = body.manual_exit || body.exits.find((exit) => exit.enabled !== false)?.id || '';
          const now = new Date().toISOString();
          cascades.set(body.cascade_id, {
            cascade_id: body.cascade_id, version: body.version, policy_version: body.policy_version,
            active_exit: activeExit, status: activeExit ? 'active' : 'unavailable',
            operation_id: body.operation_id,
            exits: body.exits.map((exit) => ({ id: exit.id, priority: exit.priority, enabled: exit.enabled !== false, healthy: exit.enabled !== false, last_checked: now, consecutive_failures: 0, consecutive_successes: 1 })),
            last_switch_at: now, observed_at: now,
          });
          respond(204);
          return;
        }
        case '/runtime/v1/cascade/observe': {
          const observation = cascades.get(body.cascade_id);
          if (!observation) { respond(404); return; }
          respond(200, observation);
          return;
        }
        default:
          respond(404);
      }
    });
  });
  return new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(socketPath, () => resolve({ server, profiles, cascades }));
  });
}

function makeTmaInitData(privateKey, fields) {
  const pairs = Object.keys(fields).sort().map((key) => `${key}=${fields[key]}`).join('\n');
  const check = `${BOT_ID}:WebAppData\n${pairs}`;
  const signature = crypto.sign(null, Buffer.from(check), privateKey).toString('base64url');
  const params = new URLSearchParams(fields);
  params.set('hash', 'unauthenticated');
  params.set('signature', signature);
  return params.toString();
}

async function startFrontendServer({ certDir, pinnedKeyHex }) {
  const appDirs = [
    ['/admin/', path.join(repoRoot, 'apps/admin/dist')],
    ['/lk/', path.join(repoRoot, 'apps/web-lk/dist')],
    ['/tma/', path.join(repoRoot, 'apps/tma/dist')],
  ];
  const mime = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript; charset=utf-8', '.css': 'text/css; charset=utf-8', '.json': 'application/json', '.svg': 'image/svg+xml', '.png': 'image/png', '.ico': 'image/x-icon' };
  const key = await readFile(path.join(certDir, 'proxy.key'));
  const cert = await readFile(path.join(certDir, 'proxy.crt'));
  const server = https.createServer({ key, cert }, async (req, res) => {
    try {
      const url = new URL(req.url ?? '/', FRONTEND_ORIGIN);
      if (url.pathname === '/avari-config.json') {
        res.writeHead(200, { 'Content-Type': 'application/json', 'Cache-Control': 'no-store' });
        res.end(JSON.stringify({ cluster: CLUSTER, pinnedRegistryKeyHex: pinnedKeyHex, seedUrls: [NODE_ORIGIN], passkeyEnabled: true }));
        return;
      }
      for (const [prefix, dir] of appDirs) {
        if (url.pathname === prefix.slice(0, -1)) {
          res.writeHead(302, { Location: prefix });
          res.end();
          return;
        }
        if (url.pathname.startsWith(prefix)) {
          const relative = url.pathname.slice(prefix.length) || 'index.html';
          if (relative.includes('..')) { res.writeHead(403); res.end(); return; }
          const file = path.join(dir, relative);
          if (!existsSync(file)) { res.writeHead(404); res.end('not found'); return; }
          const data = await readFile(file);
          res.writeHead(200, { 'Content-Type': mime[path.extname(file)] ?? 'application/octet-stream', 'Cache-Control': 'no-store' });
          res.end(data);
          return;
        }
      }
      res.writeHead(404, { 'Content-Type': 'text/plain' });
      res.end('not found');
    } catch (error) {
      res.writeHead(500, { 'Content-Type': 'text/plain' });
      res.end(String(error));
    }
  });
  await new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(FRONTEND_PORT, '127.0.0.1', resolve);
  });
  return { server };
}

function startFakeCollector() {
  const state = { requests: 0, unauthorized: 0, closed: false };
  const server = http.createServer((req, res) => {
    state.requests += 1;
    if (req.headers.authorization !== `Bearer ${COLLECTOR_TOKEN}`) {
      state.unauthorized += 1;
      res.writeHead(403, { 'Content-Type': 'application/json' });
      res.end(JSON.stringify({ error: 'forbidden' }));
      return;
    }
    const now = new Date().toISOString();
    res.setHeader('Content-Type', 'application/json');
    res.setHeader('Cache-Control', 'no-store');
    if (req.url === '/api/v1/monitoring/status') {
      res.end(JSON.stringify({
        probes: [{
          probe_id: 'probe-local-1', node_id: NODE_ID, point: 'local', status: 'Up', freshness: 'Fresh',
          last_seen: now, last_observed: now,
          checks: [{ point: 'local', type: 'Connectivity', target: 'avari.local/healthz', status: 'Up', freshness: 'Fresh', observed_at: now, detail: 'synthetic Collector check' }],
        }],
      }));
      return;
    }
    if (req.url === '/api/v1/monitoring/connectivity') {
      res.end(JSON.stringify({ cells: [] }));
      return;
    }
    res.writeHead(404);
    res.end();
  });
  return new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', () => {
      const address = server.address();
      resolve({
        server,
        token: COLLECTOR_TOKEN,
        url: `http://127.0.0.1:${address.port}`,
        state,
        async close() {
          if (state.closed) return;
          state.closed = true;
          server.closeAllConnections?.();
          await new Promise((done) => server.close(() => done()));
        },
      });
    });
  });
}

async function startRealStack() {
  await mkdir(path.join(repoRoot, 'tests/e2e/.tmp'), { recursive: true });
  await rm(tmpRoot, { recursive: true, force: true });
  await mkdir(tmpRoot, { recursive: true });
  const certDir = path.join(tmpRoot, 'pki');
  const dataDir = path.join(tmpRoot, 'data');
  await mkdir(dataDir, { recursive: true, mode: 0o700 });
  const backendDir = process.env.AVARI_BACKEND_DIR || path.join(repoRoot, 'backend');
  const nodeBin = path.join(tmpRoot, 'avari-node');
  const membershipBin = path.join(tmpRoot, 'avari-membership');
  const authBin = path.join(tmpRoot, 'avari-auth');
  run('go', ['build', '-o', nodeBin, './cmd/avari-node'], { cwd: backendDir });
  run('go', ['build', '-o', membershipBin, './cmd/avari-membership'], { cwd: backendDir });
  run('go', ['build', '-o', authBin, './cmd/avari-auth'], { cwd: backendDir });
  run('go', ['run', '.', certDir, NODE_ID], { cwd: path.join(repoRoot, 'tests/e2e/fixturegen') });

  const membershipArgs = ['-cluster', CLUSTER, '-db', path.join(tmpRoot, 'offline.db'), '-authority', path.join(certDir, 'root.key')];
  run(membershipBin, ['init', ...membershipArgs]);
  const enroll = run(membershipBin, ['enroll', ...membershipArgs, '-node', NODE_ID, '-version', '1', '-cert', path.join(certDir, 'node.crt'), '-result', path.join(certDir, 'result.pub')]);
  const catalogEpoch = run(membershipBin, ['assign-catalog', ...membershipArgs, '-node', NODE_ID, '-version', '1']);

  const hashPassword = (password) => spawnSync(authBin, ['-hash-password'], { input: `${password}\n`, encoding: 'utf8' }).stdout.trim();
  const adminHash = hashPassword(ADMIN.password);
  const userHash = hashPassword(USER.password);
  assert.ok(adminHash.startsWith('$argon2id$') && userHash.startsWith('$argon2id$'));

  const tma = crypto.generateKeyPairSync('ed25519');
  const tmaPublicRaw = tma.publicKey.export({ type: 'spki', format: 'der' }).subarray(-32);
  const tmaPublicHex = tmaPublicRaw.toString('hex');

  const grantEvents = [];
  const CLUSTER_ADMIN_ACTIONS = new Set([
    'request:decide', 'role:assign',
    'membership:write', 'trust:checkpoint', 'grant:issue', 'grant:revoke',
    'node:write', 'cascade:write', 'limit:write',
  ]);
  const issueGrant = (id, actorId, role, action) => {
    // Cluster-scoped admin mutations use command owner_id "cluster" and require
    // a grant allowing owner "cluster" or wildcard "*".
    const owner = CLUSTER_ADMIN_ACTIONS.has(action) ? 'cluster' : NODE_ID;
    const output = run(membershipBin, ['issue-session-grant', ...membershipArgs, '-grant', id, '-actor', actorId, '-role', role, '-node', owner, '-profile', '*', '-scope', action, '-ttl', '1h']);
    const parsed = JSON.parse(output);
    grantEvents.push(parsed.event);
  };
  for (const action of ADMIN_ACTIONS) issueGrant(`g-admin-${action.replaceAll(':', '-')}`, ADMIN.actorId, ADMIN.role, action);
  for (const action of USER_ACTIONS) issueGrant(`g-user-${action.replaceAll(':', '-')}`, USER.actorId, USER.role, action);

  const rootRaw = (await readFile(path.join(certDir, 'root_raw.b64'), 'utf8')).trim();
  const pinnedKeyHex = Buffer.from(rootRaw, 'base64').toString('hex');
  const rootKey = crypto.createPrivateKey(await readFile(path.join(certDir, 'root.key')));
  const discoveryPayload = Buffer.from(JSON.stringify({
    cluster: CLUSTER,
    version: 1,
    expires: Math.floor(Date.now() / 1000) + 86400,
    nodes: [{ id: NODE_ID, url: NODE_ORIGIN }],
  }));
  const discoverySignature = crypto.sign(null, Buffer.concat([Buffer.from('avari.discovery.v1\0'), discoveryPayload]), rootKey);

  const collector = await startFakeCollector();
  const config = {
    TrustMaxAge: '5m',
    Cluster: CLUSTER,
    Node: NODE_ID,
    Root: rootRaw,
    DataDir: dataDir,
    HTTPS: `127.0.0.1:${NODE_PORT}`,
    GRPC: `127.0.0.1:${GRPC_PORT}`,
    Socket: path.join(tmpRoot, 'runtime.sock'),
    PeerCA: path.join(certDir, 'ca.crt'),
    OperatorCA: path.join(certDir, 'ca.crt'),
    OperatorCert: path.join(certDir, 'operator.crt'),
    Certificate: path.join(certDir, 'node.crt'),
    TLSKey: path.join(certDir, 'node.key'),
    SigningKey: path.join(certDir, 'result.key'),
    Membership: [enroll],
    Grants: grantEvents,
    Peers: [],
    Discovery: {
      Payload: discoveryPayload.toString('base64'),
      Signature: discoverySignature.toString('base64'),
    },
    Auth: {
      Accounts: [
        { ActorID: ADMIN.actorId, Login: ADMIN.login, PasswordHash: adminHash, Role: ADMIN.role },
        { ActorID: USER.actorId, Login: USER.login, PasswordHash: userHash, Role: USER.role, TelegramUserID: USER.telegramId },
      ],
      TrustedOrigins: [FRONTEND_ORIGIN],
      TMA: { BotID: BOT_ID, PublicKey: tmaPublicHex, MaxAge: '5m' },
      Passkey: { RPID: 'localhost', Origins: [FRONTEND_ORIGIN] },
    },
    Monitoring: { CollectorURL: collector.url, CollectorToken: collector.token },
    MCP: { enabled: true, token_ttl_days: 90 },
  };
  const configPath = path.join(tmpRoot, 'node.json');
  await writeFile(configPath, JSON.stringify(config, null, 2));

  const fakeRuntime = await startFakeRuntime(path.join(tmpRoot, 'runtime.sock'));
  const logStream = [];
  const child = spawn(nodeBin, ['-config', configPath], { cwd: tmpRoot, stdio: ['ignore', 'pipe', 'pipe'] });
  child.stdout.on('data', (chunk) => logStream.push(chunk.toString()));
  child.stderr.on('data', (chunk) => logStream.push(chunk.toString()));
  await waitForNode(NODE_PORT, async () => (await httpsRequest({ port: NODE_PORT, path: '/live', certDir })).status === 204);
  const epoch = await httpsRequest({ port: NODE_PORT, path: '/admin/v1/catalog/epoch', method: 'POST', certDir, body: catalogEpoch, contentType: 'application/jose' });
  const challengeRes = await httpsRequest({ port: NODE_PORT, path: '/admin/v1/trust/challenge', certDir });
  assert.equal(challengeRes.status, 200);
  const challenge = challengeRes.body.trim();
  const checkpointToken = run(membershipBin, ['checkpoint', ...membershipArgs, '-node', NODE_ID, '-challenge', challenge, '-ttl', '5m']);
  const checkpointRes = await httpsRequest({ port: NODE_PORT, path: '/admin/v1/trust/checkpoint', method: 'POST', certDir, body: checkpointToken, contentType: 'application/jose' });
  assert.equal(checkpointRes.status, 204, `trust checkpoint status ${checkpointRes.status} ${checkpointRes.body}`);
  const frontend = await startFrontendServer({ certDir, pinnedKeyHex });
  const logPath = path.join(artifactsDir, 'real-node.log');
  await writeFile(logPath, logStream.join(''));
  const refreshTrustCheckpoint = async () => {
    // Export any signed grant events present in the Node trust registry and
    // sync the offline issuer journal before signing the next checkpoint.
    const exported = await httpsRequest({ port: NODE_PORT, path: '/admin/v1/trust/grants/export', certDir });
    assert.equal(exported.status, 200, `trust grants export status ${exported.status} ${exported.body}`);
    const eventsFile = path.join(tmpRoot, 'node-grant-events.json');
    await writeFile(eventsFile, exported.body);
    run(membershipBin, ['sync-grants', ...membershipArgs, '-events', eventsFile]);
    const challenge = await httpsRequest({ port: NODE_PORT, path: '/admin/v1/trust/challenge', certDir });
    assert.equal(challenge.status, 200, `trust challenge status ${challenge.status} ${challenge.body}`);
    const token = run(membershipBin, ['checkpoint', ...membershipArgs, '-node', NODE_ID, '-challenge', challenge.body.trim(), '-ttl', '5m']);
    const response = await httpsRequest({ port: NODE_PORT, path: '/admin/v1/trust/checkpoint', method: 'POST', certDir, body: token, contentType: 'application/jose' });
    assert.equal(response.status, 204, `trust checkpoint refresh status ${response.status} ${response.body}`);
    return response.status;
  };
  const signJson = async (recordType, payload) => {
    const file = path.join(tmpRoot, `sign-${Date.now()}-${Math.random().toString(16).slice(2)}.json`);
    await writeFile(file, JSON.stringify(payload));
    return run(membershipBin, ['sign-json', ...membershipArgs, '-record-type', recordType, '-record-file', file]);
  };
  const deliverAdminEvent = async (nodeIdOrToken, maybeToken, maybePort = NODE_PORT) => {
    const token = maybeToken === undefined ? nodeIdOrToken : maybeToken;
    const port = maybePort;
    const response = await httpsRequest({ port, path: '/admin/v1/admin/events', method: 'POST', certDir, body: token, contentType: 'application/jose' });
    assert.equal(response.status, 204, `admin authority event delivery status ${response.status} ${response.body}`);
    return response.status;
  };
  const signCheckpoint = async (nodeId, challenge, ttl = '5m') => run(membershipBin, ['checkpoint', ...membershipArgs, '-node', nodeId, '-challenge', challenge, '-ttl', ttl]);
  const freshCheckpointToken = async (nodeId = NODE_ID) => {
    const challenge = await httpsRequest({ port: NODE_PORT, path: '/admin/v1/trust/challenge', certDir });
    assert.equal(challenge.status, 200, `trust challenge status ${challenge.status} ${challenge.body}`);
    return run(membershipBin, ['checkpoint', ...membershipArgs, '-node', nodeId, '-challenge', challenge.body.trim(), '-ttl', '5m']);
  };
  return {
    refreshTrustCheckpoint,
    signJson,
    deliverAdminEvent,
    signCheckpoint,
    freshCheckpointToken,
    rootKey,
    child,
    fakeRuntime,
    collector,
    frontend,
    certDir,
    port: NODE_PORT,
    pinnedKeyHex,
    discoveryPayload,
    discoverySignature,
    tmaPrivateKey: tma.privateKey,
    epoch,
    logPath,
    stop: async () => {
      try { frontend.server.close(); } catch { /* ignore */ }
      try { await collector.close(); } catch { /* ignore */ }
      try { fakeRuntime.server.close(); } catch { /* ignore */ }
      try { child.kill('SIGTERM'); } catch { /* ignore */ }
      await new Promise((resolve) => setTimeout(resolve, 300));
    },
  };
}

async function fetchNodeJson(page, nodeOrigin, requestPath, options = {}) {
  return page.evaluate(async ({ url, hasBody, method, body, headers }) => {
    const init = { method, credentials: 'include', headers };
    if (hasBody) init.body = body;
    const response = await fetch(url, init);
    const text = await response.text();
    let parsed = null;
    try { parsed = JSON.parse(text); } catch { parsed = text; }
    return { status: response.status, body: parsed, text };
  }, {
    url: `${nodeOrigin}${requestPath}`,
    method: options.method ?? 'GET',
    hasBody: options.body !== undefined,
    body: options.body === undefined ? undefined : JSON.stringify(options.body),
    headers: options.headers ?? {},
  });
}

async function pollOperationApi(page, nodeOrigin, operationId, timeoutMs = 15000) {
  const started = Date.now();
  let last = null;
  while (Date.now() - started < timeoutMs) {
    const result = await fetchNodeJson(page, nodeOrigin, `/api/v1/operations/${operationId}`);
    last = result;
    if (result.status === 200 && ['Applied', 'Conflict', 'Rejected', 'Failed'].includes(result.body?.status)) return result;
    await page.waitForTimeout(200);
  }
  throw new Error(`api operation ${operationId} did not reach terminal status: ${JSON.stringify(last)}`);
}

async function waitForProfileStatus(page, nodeOrigin, profileId, expectedStatus, timeoutMs = 15000) {
  const started = Date.now();
  let last = null;
  while (Date.now() - started < timeoutMs) {
    const result = await fetchNodeJson(page, nodeOrigin, '/api/v1/profiles');
    if (result.status === 200) {
      const profile = result.body.profiles.find((item) => item.id === profileId);
      last = profile ?? null;
      if (profile?.status === expectedStatus) return profile;
    }
    await page.waitForTimeout(300);
  }
  throw new Error(`profile ${profileId} did not reach ${expectedStatus}; last=${JSON.stringify(last)}`);
}

async function pollOperationUi(page, locator, timeoutMs = 20000) {
  const terminal = new Set(['Applied', 'Conflict', 'Rejected', 'Failed', 'Forbidden', 'StaleTrust']);
  const started = Date.now();
  let last = null;
  while (Date.now() - started < timeoutMs) {
    last = await locator.getAttribute('data-status').catch(() => null);
    if (last && terminal.has(last)) return last;
    const button = locator.locator('[data-testid="poll-operation"]');
    if (await button.count()) await button.first().click().catch(() => undefined);
    await page.waitForTimeout(500);
  }
  throw new Error(`operation did not reach terminal status in UI; last=${last}`);
}

async function waitForProfileRow(page, selector, timeoutMs = 15000) {
  await page.waitForSelector(selector, { timeout: timeoutMs });
}

async function readStoredOperations(page, cluster = CLUSTER) {
  return page.evaluate((clusterId) => {
    const raw = localStorage.getItem(`avari.operations.v1.${clusterId}`);
    return raw ? JSON.parse(raw) : [];
  }, cluster);
}

async function waitForCreateServer(page, selector, timeout = 15000) {
  await page.waitForFunction((sel) => {
    const select = document.querySelector(sel);
    return !!(select && select.value);
  }, selector, { timeout });
}

async function waitForProfileCardActive(page, testId, timeout = 30000) {
  await page.waitForFunction((id) => document.querySelector(`[data-testid="${id}"]`)?.getAttribute('data-key-state') === 'active', testId, { timeout });
}

async function waitForSelectedNode(page, nodeId, cluster = CLUSTER, timeout = 15000) {
  await page.waitForFunction(({ clusterId, expected }) => {
    try {
      const raw = localStorage.getItem(`avari.selector.v1.${clusterId}`);
      return !!(raw && JSON.parse(raw).selectedNodeId === expected);
    } catch {
      return false;
    }
  }, { clusterId: cluster, expected: nodeId }, { timeout });
}

async function openDetails(page, testId) {
  const details = page.locator(`details[data-testid="${testId}"]`);
  await details.waitFor({ state: 'visible' });
  if ((await details.getAttribute('open')) === null) {
    await details.locator('summary').click();
  }
  await page.waitForFunction((id) => document.querySelector(`details[data-testid="${id}"]`)?.hasAttribute('open'), testId);
}

async function readBrowserSessionInfo(page, cluster = CLUSTER) {
  return page.evaluate((clusterId) => {
    const raw = sessionStorage.getItem(`avari-session.auth.v1.${clusterId}`);
    const parsed = raw ? JSON.parse(raw) : null;
    return { csrf: parsed?.csrfToken ?? null, actorId: parsed?.actorId ?? null };
  }, cluster);
}

async function main() {
  await ensureArtifacts();
  const runner = new TestRunner('real-api');
  let stack;
  let adminProfileId = '';
  const v6State = { login: 'new.user@lab.invalid', password: 'synthetic strong pass 2026', name: 'New User', actorId: '', profileId: '', rejectLogin: 'reject.user@lab.invalid', rejectPassword: 'synthetic rejected pass 2026' };
  let v6LkContext;
  let v6LkPage;
  let v6LkErrors = [];

  try {
    await runner.run('P10-REAL-01', 'Реальный avari-node + discovery + auth-маршруты + session-probe', async (entry) => {
      stack = await startRealStack();
      assert.equal(stack.epoch.status, 204, `catalog epoch delivery status ${stack.epoch.status}`);
      const nodeIdentity = await httpsRequest({ port: stack.port, path: '/api/v1/node', certDir: stack.certDir, withClientCert: false });
      assert.equal(nodeIdentity.status, 200);
      assert.match(nodeIdentity.body, /"node_id":"node-a"/);
      const discovery = await httpsRequest({ port: stack.port, path: '/api/v1/discovery', certDir: stack.certDir, withClientCert: false });
      assert.equal(discovery.status, 200);
      const discoveryBody = JSON.parse(discovery.body);
      const payloadBytes = Buffer.from(discoveryBody.payload, 'base64');
      const signatureBytes = Buffer.from(discoveryBody.signature, 'base64');
      assert.equal(payloadBytes.toString(), stack.discoveryPayload.toString());
      const rootKey = crypto.createPublicKey(crypto.createPrivateKey(await readFile(path.join(stack.certDir, 'root.key'))));
      assert.equal(crypto.verify(null, Buffer.concat([Buffer.from('avari.discovery.v1\0'), payloadBytes]), rootKey, signatureBytes), true);
      const live = await httpsRequest({ port: stack.port, path: '/live', certDir: stack.certDir, withClientCert: false });
      assert.equal(live.status, 204);
      const probe = await httpsRequest({ port: stack.port, path: '/api/v1/operations/session-probe', certDir: stack.certDir });
      assert.equal(probe.status, 404);
      const unauthOperator = await httpsRequest({ port: stack.port, path: '/api/v1/session', certDir: stack.certDir });
      assert.equal(unauthOperator.status, 401);
      const unauthPublic = await httpsRequest({ port: stack.port, path: '/api/v1/session', certDir: stack.certDir, withClientCert: false });
      assert.equal(unauthPublic.status, 401);
      assert.match(unauthPublic.body, /"code":"unauthenticated"/);
      const preflight = await httpsRequest({
        port: stack.port,
        path: '/api/v1/session/commands',
        method: 'OPTIONS',
        certDir: stack.certDir,
        withClientCert: false,
        headers: {
          Origin: FRONTEND_ORIGIN,
          'Access-Control-Request-Method': 'POST',
          'Access-Control-Request-Headers': 'content-type, x-avari-csrf, x-avari-request',
        },
      });
      assert.equal(preflight.status, 204, `trusted CORS preflight status ${preflight.status}`);
      assert.equal(preflight.headers['access-control-allow-origin'], FRONTEND_ORIGIN);
      assert.equal(preflight.headers['access-control-allow-credentials'], 'true');
      assert.match(preflight.headers['access-control-allow-headers'] ?? '', /X-Avari-CSRF/);
      assert.match(preflight.headers.vary ?? '', /Origin/);
      const untrustedPreflight = await httpsRequest({
        port: stack.port,
        path: '/api/v1/session/commands',
        method: 'OPTIONS',
        certDir: stack.certDir,
        withClientCert: false,
        headers: { Origin: 'https://evil.invalid', 'Access-Control-Request-Method': 'POST' },
      });
      assert.equal(untrustedPreflight.status, 403, `untrusted CORS preflight status ${untrustedPreflight.status}`);
      assert.equal(untrustedPreflight.headers['access-control-allow-origin'], undefined);
      const corsDiscovery = await httpsRequest({ port: stack.port, path: '/api/v1/discovery', certDir: stack.certDir, withClientCert: false, headers: { Origin: FRONTEND_ORIGIN } });
      assert.equal(corsDiscovery.status, 200);
      assert.equal(corsDiscovery.headers['access-control-allow-origin'], FRONTEND_ORIGIN);
      assert.equal(corsDiscovery.headers['access-control-allow-credentials'], 'true');
      entry.evidence.push({ nodeLog: path.relative(repoRoot, stack.logPath), nodeIdentity: nodeIdentity.status, discovery: discovery.status, discoverySignatureVerified: true, sessionProbe: probe.status, unauthenticatedSession: unauthOperator.status, noCredentialsSession: unauthPublic.status, cors: { trustedPreflight: preflight.status, untrustedPreflight: untrustedPreflight.status, allowedOrigin: corsDiscovery.headers['access-control-allow-origin'] } });
    });

    const browser = await launchBrowser();
    try {
      // ============================== WEB ADMIN ==============================
      const adminContext = await browser.newContext({ viewport: { width: 1440, height: 960 }, ignoreHTTPSErrors: true });
      const adminPage = await adminContext.newPage();
      const adminNetwork = [];
      adminPage.on('response', (response) => {
        if (response.url().includes('/api/')) adminNetwork.push({ method: response.request().method(), url: response.url().replace(NODE_ORIGIN, ''), status: response.status() });
      });
      let adminErrors = [];

      await runner.run('P10-REAL-02', 'Admin через реальный API: вход, профиль Pending → Applied, Owner export, аудит', async (entry) => {
        adminErrors = attachPageDiagnostics(adminPage, entry, 'admin');
        await adminPage.goto(`${FRONTEND_ORIGIN}/admin/`);
        await adminPage.waitForSelector('[data-testid="login-screen"]');
        await adminPage.fill('#login-name', ADMIN.login);
        await adminPage.fill('#login-password', ADMIN.password);
        await adminPage.click('[data-testid="login-submit"]');
        await adminPage.waitForSelector('.ad-shell', { timeout: 15000 });
        await adminPage.waitForSelector('.ad-api');
        assert.match(await adminPage.locator('.ad-api').innerText(), /node-a/);
        await adminPage.locator('.ad-nav a[href="#profiles"]').click();
        await adminPage.waitForSelector('#profiles-title');
        await adminPage.getByRole('button', { name: 'Создать профиль' }).click();
        const dialog = adminPage.getByRole('dialog');
        await dialog.locator('#profile-name').fill('Real Admin Profile');
        await dialog.getByRole('button', { name: 'Создать', exact: true }).click();
        await adminPage.waitForSelector('.operation-card');
        const opCard = adminPage.locator('.operation-card').first();
        const operationId = (await opCard.getAttribute('data-testid'))?.replace('operation-', '') ?? '';
        assert.ok(operationId.length > 8, 'operation id');
        const initialStatus = await opCard.getAttribute('data-status');
        assert.ok(['AcceptedLocally', 'Applying', 'Applied'].includes(initialStatus ?? ''), `initial status ${initialStatus}`);
        const finalStatus = await pollOperationUi(adminPage, opCard);
        assert.equal(finalStatus, 'Applied', `create operation final status ${finalStatus}`);
        await waitForProfileRow(adminPage, '[data-testid^="profile-row-"]');
        await adminPage.waitForTimeout(300);
        const rowsText = await adminPage.locator('table.ad-table').innerText();
        assert.match(rowsText, /Real Admin Profile/);
        assert.match(rowsText, /Применено/);
        const row = adminPage.locator('tr', { hasText: 'Real Admin Profile' });
        const profileId = (await row.getAttribute('data-testid'))?.replace('profile-row-', '') ?? '';
        assert.ok(profileId.length > 0);
        adminProfileId = profileId;
        await row.getByRole('button', { name: 'Экспорт' }).click();
        await adminPage.waitForSelector('[data-testid="export-ready"]', { timeout: 10000 });
        const exportText = await adminPage.locator('[data-testid="config-export-sheet"]').innerText();
        assert.match(exportText, /node-a/);
        assert.match(exportText, /Конфигурация готова/);
        await adminPage.getByRole('dialog').getByRole('button', { name: 'Закрыть' }).last().click();
        await adminPage.locator('.ad-nav a[href="#operations"]').click();
        await adminPage.waitForSelector(`[data-testid="operation-${operationId}"]`);
        const opOnPage = adminPage.locator(`[data-testid="operation-${operationId}"]`);
        await opOnPage.getByRole('button', { name: 'Аудит' }).click();
        await opOnPage.locator('.operation-audit').waitFor();
        const auditText = await opOnPage.locator('.operation-audit').innerText();
        assert.match(auditText, /create|session_command|admission/i);
        await screenshot(adminPage, entry, 'real-admin');
        entry.evidence.push({ operationId, profileId, initialStatus, finalStatus, exportOwner: 'node-a', auditEntries: auditText.split('\n').length });
      });

      await runner.run('P10-REAL-03', 'Admin через реальный API: Conflict и отказ 403 без автоповтора', async (entry) => {
        const session = await readBrowserSessionInfo(adminPage);
        assert.ok(session.csrf, 'csrf token in sessionStorage');
        // Load the UI row first so it keeps version 2 while an external rotate bumps backend to 3.
        await adminPage.locator('.ad-nav a[href="#profiles"]').click();
        await adminPage.waitForSelector('#profiles-title');
        await adminPage.waitForSelector('tr', { hasText: 'Real Admin Profile' });
        const serverState = await adminPage.evaluate(async (nodeOrigin) => {
          const [profilesRes, sessionRes] = await Promise.all([
            fetch(`${nodeOrigin}/api/v1/profiles`, { credentials: 'include' }),
            fetch(`${nodeOrigin}/api/v1/session`, { credentials: 'include' }),
          ]);
          return { profiles: await profilesRes.json(), session: await sessionRes.json() };
        }, NODE_ORIGIN);
        const profile = serverState.profiles.profiles.find((item) => item.name === 'Real Admin Profile');
        assert.ok(profile, 'created profile visible via real GET /api/v1/profiles');
        const rotateGrant = serverState.session.grants.find((grant) => grant.action === 'rotate');
        assert.ok(rotateGrant?.token, 'rotate grant token returned by GET /api/v1/session');
        const csrf = session.csrf;
        const payload = {};
        const payloadText = JSON.stringify(payload);
        const externalOp = `real-external-rotate-${Date.now()}`;
        const command = {
          v: 'avari-session-command-v1',
          cluster: CLUSTER,
          operation_id: externalOp,
          actor_id: ADMIN.actorId,
          grant_id: rotateGrant.grant_id,
          action: 'rotate',
          owner_id: NODE_ID,
          profile_id: profile.id,
          expected_version: profile.version,
          payload_sha256: sha256Hex(payloadText),
        };
        const externalResult = await adminPage.evaluate(async ({ nodeOrigin, commandBody }) => {
          const response = await fetch(`${nodeOrigin}/api/v1/session/commands`, {
            method: 'POST',
            credentials: 'include',
            headers: { 'Content-Type': 'application/json', 'X-Avari-CSRF': commandBody.csrf },
            body: JSON.stringify(commandBody.body),
          });
          return { status: response.status, body: await response.text() };
        }, { nodeOrigin: NODE_ORIGIN, commandBody: { csrf, body: { grant: rotateGrant.token, command, payload } } });
        assert.equal(externalResult.status, 202, `external rotate status ${externalResult.status} ${externalResult.body}`);

        // Wait until the external rotate is Applied so the UI still holds the stale version 1 row.
        const started = Date.now();
        let applied = false;
        while (Date.now() - started < 15000) {
          const statusRes = await adminPage.evaluate(async ({ nodeOrigin, id }) => {
            const response = await fetch(`${nodeOrigin}/api/v1/operations/${id}`, { credentials: 'include' });
            return { status: response.status, body: await response.json() };
          }, { nodeOrigin: NODE_ORIGIN, id: externalOp });
          if (statusRes.body.status === 'Applied') { applied = true; break; }
          await adminPage.waitForTimeout(300);
        }
        assert.equal(applied, true, 'external rotate applied');

        // UI still has stale version from before the external rotate: backend Owner decision must yield Conflict.
        const staleRow = adminPage.locator(`[data-testid="profile-row-${profile.id}"]`);
        await staleRow.getByRole('button', { name: 'Ротация' }).click();
        await adminPage.locator('[data-testid="confirm-action"]').click();
        await adminPage.waitForSelector('.operation-card:has-text("Ротация credentials")');
        const conflictCard = adminPage.locator('.operation-card', { hasText: 'Ротация credentials' }).first();
        const conflictStatus = await pollOperationUi(adminPage, conflictCard, 20000);
        assert.equal(conflictStatus, 'Conflict', `expected Conflict, got ${conflictStatus}`);
        await adminPage.waitForTimeout(200);
        assert.match(await conflictCard.innerText(), /Конфликт версии/);

        // 403: an action outside the session role policy is rejected by the server without retry.
        const forbiddenOp = `real-forbidden-${Date.now()}`;
        const forbiddenPayload = { name: 'forbidden-self-action', protocol: 'awg', route: 'Direct', owner_id: NODE_ID, profile_id: 'p-forbidden', user_id: ADMIN.actorId };
        const forbiddenCommand = { ...command, operation_id: forbiddenOp, action: 'self:profile:create', expected_version: 0, payload_sha256: sha256Hex(JSON.stringify(forbiddenPayload)) };
        const forbidden = await adminPage.evaluate(async ({ nodeOrigin, csrfToken, body }) => {
          const response = await fetch(`${nodeOrigin}/api/v1/session/commands`, {
            method: 'POST',
            credentials: 'include',
            headers: { 'Content-Type': 'application/json', 'X-Avari-CSRF': csrfToken },
            body: JSON.stringify(body),
          });
          return { status: response.status, body: await response.json().catch(() => null) };
        }, { nodeOrigin: NODE_ORIGIN, csrfToken: csrf, body: { command: forbiddenCommand, payload: forbiddenPayload } });
        assert.equal(forbidden.status, 403, `forbidden status ${forbidden.status}`);
        assert.equal(forbidden.body?.error?.code, 'permission_denied');
        entry.evidence.push({ conflictOperation: externalOp, conflictStatus, forbiddenStatus: forbidden.status, forbiddenBody: forbidden.body });
      });

      await runner.run('P10-REAL-04', 'Admin через реальный API: каталог пользователей session-командой', async (entry) => {
        await adminPage.locator('.ad-nav a[href="#users"]').click();
        await adminPage.waitForSelector('#users-title');
        await adminPage.getByRole('button', { name: 'Создать пользователя' }).click();
        await adminPage.getByRole('dialog').locator('#create-user-name').fill('Real Catalog User');
        await adminPage.getByRole('dialog').getByRole('button', { name: 'Создать', exact: true }).click();
        await adminPage.waitForSelector('.operation-card:has-text("Real Catalog User")');
        const opCard = adminPage.locator('.operation-card', { hasText: 'Real Catalog User' }).first();
        const operationId = (await opCard.getAttribute('data-testid'))?.replace('operation-', '') ?? '';
        const status = await pollOperationUi(adminPage, opCard);
        assert.ok(['Applied', 'Applying', 'AcceptedLocally'].includes(status), `catalog op status ${status}`);
        // Catalog operation is visible via ?kind=catalog endpoint.
        const catalogStatus = await adminPage.evaluate(async ({ nodeOrigin, id }) => {
          const response = await fetch(`${nodeOrigin}/api/v1/operations/${id}?kind=catalog`, { credentials: 'include' });
          return { status: response.status, body: await response.json().catch(() => null) };
        }, { nodeOrigin: NODE_ORIGIN, id: operationId });
        assert.ok([200, 202].includes(catalogStatus.status), `catalog operation status HTTP ${catalogStatus.status}`);
        assert.ok(['AcceptedLocally', 'Applying', 'Applied'].includes(catalogStatus.body?.status), `catalog status ${JSON.stringify(catalogStatus.body)}`);
        await adminPage.waitForTimeout(600);
        await adminPage.locator('.ad-nav a[href="#users"]').click();
        await adminPage.waitForTimeout(600);
        const usersText = await adminPage.locator('.ad-content').innerText();
        assert.match(usersText, /Real Catalog User/);
        await screenshot(adminPage, entry, 'real-admin-users');
        entry.evidence.push({ operationId, catalogStatus });
      });

      await runner.run('P10-REAL-09', 'Admin реальный API v8: все разделы v6/v7/v8 включены, Trust/Nodes формы, Роли accounts, Заявки, Биллинг/Каскады/Лимиты', async (entry) => {
        const disabledSections = [];
        for (const id of ['monitoring', 'requests', 'users', 'trust', 'roles', 'profiles', 'nodes', 'cascades', 'limits', 'billing', 'operations', 'settings']) {
          const link = adminPage.locator(`.ad-nav a[href="#${id}"]`);
          assert.equal(await link.count(), 1, `nav item ${id} should be present`);
          assert.equal(await link.getAttribute('aria-disabled'), null, `nav item ${id} should be enabled in full v6/v7/v8`);
          const text = await link.innerText();
          assert.doesNotMatch(text, /Вне 1-го релиза/, `nav item ${id} should not be marked out of release`);
        }

        await adminPage.locator('.ad-nav a[href="#monitoring"]').click();
        await adminPage.waitForSelector('#monitoring-title');
        await adminPage.waitForFunction(() => document.body.innerText.includes('probe-local-1'), null, { timeout: 10000 });
        assert.equal(await adminPage.locator('[data-testid="collector-unavailable"]').count(), 0, 'Collector proxy must report available');
        const monitoringText = await adminPage.locator('.ad-content').innerText();
        assert.match(monitoringText, /probe-local-1/);
        assert.match(monitoringText, /avari\.local\/healthz/);
        assert.doesNotMatch(monitoringText, /collector-synthetic-token-v5/);
        await screenshot(adminPage, entry, 'real-admin-monitoring');

        // v8: Trust/grants membership mutations are enabled in real UI (no read-only banner).
        await adminPage.locator('.ad-nav a[href="#trust"]').click();
        await adminPage.waitForSelector('#trust-title');
        await adminPage.waitForFunction(() => document.body.innerText.includes('SHA256:'), null, { timeout: 10000 });
        assert.equal(await adminPage.locator('[data-testid="readonly-trust"]').count(), 0, 'Trust mutations are enabled in v8');
        const trustText = await adminPage.locator('.ad-content').innerText();
        assert.match(trustText, /node-a/);
        assert.match(trustText, /Trust checkpoint/);
        assert.match(trustText, /self:profile:read/);
        assert.equal(await adminPage.getByRole('button', { name: 'Выдать grant' }).isDisabled(), false);
        assert.equal(await adminPage.getByRole('button', { name: 'Обновить checkpoint' }).isDisabled(), false);

        // v6: Roles accounts UI with role:assign; matrix read-only reference.
        await adminPage.locator('.ad-nav a[href="#roles"]').click();
        await adminPage.waitForSelector('#roles-title');
        await adminPage.waitForSelector('[data-testid="roles-scope-notice"]');
        await adminPage.waitForSelector('[data-testid="roles-accounts"]');
        await adminPage.waitForFunction(() => document.body.innerText.includes('admin@lab.invalid'), null, { timeout: 10000 });
        assert.equal(await adminPage.locator('[data-testid="readonly-roles"]').count(), 0, 'roles assignment is enabled in v6 UI');
        assert.equal(await adminPage.getByRole('button', { name: 'Редактировать' }).count(), 0, 'old matrix editor replaced by accounts role assignment');
        const rolesText = await adminPage.locator('.ad-content').innerText();
        assert.match(rolesText, /Admin/);
        assert.doesNotMatch(rolesText, /desktop/i);
        assert.match(rolesText, /Только чтение/);

        // v8: Nodes metadata mutations are enabled; read-only banner is gone.
        await adminPage.locator('.ad-nav a[href="#nodes"]').click();
        await adminPage.waitForSelector('#nodes-title');
        await adminPage.waitForFunction(() => document.body.innerText.includes('node-a'), null, { timeout: 10000 });
        assert.equal(await adminPage.locator('[data-testid="readonly-nodes"]').count(), 0, 'Nodes mutations are enabled in v8');
        const nodesText = await adminPage.locator('.ad-content').innerText();
        assert.match(nodesText, /node-a/);
        assert.equal(await adminPage.getByRole('button', { name: 'Добавить узел' }).isDisabled(), false);

        // v6: Requests page enabled and readable.
        await adminPage.locator('.ad-nav a[href="#requests"]').click();
        await adminPage.waitForSelector('#requests-title');
        await adminPage.waitForSelector('[data-testid="requests-scope-notice"]');
        await adminPage.waitForTimeout(300);
        assert.match(await adminPage.locator('.ad-content').innerText(), /Заявки на доступ|Заявки на регистрацию/);

        // v7/v8: Billing, Cascades and Limits are enabled sections (no out-of-release page).
        for (const [id, titleId, pattern] of [
          ['cascades', '#cascades-title', /Каскад/],
          ['limits', '#limits-title', /Лимит/],
          ['billing', '#billing-title', /Биллинг|Оплата/],
        ]) {
          await adminPage.locator(`.ad-nav a[href="#${id}"]`).click();
          await adminPage.waitForSelector(titleId);
          assert.equal(await adminPage.locator('[data-testid="out-of-release-section"]').count(), 0, `${id} must not render out-of-release page`);
          assert.match(await adminPage.locator('.ad-content').innerText(), pattern);
        }

        await adminPage.locator('.ad-nav a[href="#settings"]').click();
        await adminPage.waitForSelector('#settings-title');
        const limitations = adminPage.locator('[data-testid="backend-limitations"]');
        await limitations.waitFor();
        const limitationsText = await limitations.innerText();
        for (const label of ['contracts/e06-v6', 'contracts/e06-v7', 'contracts/e06-v8', 'Реализовано в v6', 'Биллинг v7', 'billing:review', 'self:billing:pay', 'expires_at / длительная изоляция']) {
          assert.match(limitationsText, new RegExp(label.replaceAll('/', '\\/')));
        }
        await screenshot(adminPage, entry, 'real-admin-backend-limits');
        entry.evidence.push({ disabledSections, enabledSections: ['monitoring', 'requests', 'users', 'trust', 'roles', 'profiles', 'nodes', 'cascades', 'limits', 'billing', 'operations', 'settings'], rolesAccountsUi: true, trustMutationsEnabledV8: true, nodesMutationsEnabledV8: true, billingEnabledV7: true, monitoringCollectorProxy: true, settingsLimitationsPanel: true });
      });

      await runner.run('P10-REAL-10', 'Admin реальный API: block/unblock профиля (критический grant + fresh trust), Blocked без экспорта, затем разблокировка', async (entry) => {
        await adminPage.locator('.ad-nav a[href="#profiles"]').click();
        await adminPage.waitForSelector('#profiles-title');
        await adminPage.getByRole('button', { name: 'Создать профиль' }).click();
        const createDialog = adminPage.getByRole('dialog');
        await createDialog.locator('#profile-name').fill('Block Target Profile');
        await createDialog.locator('#profile-owner').selectOption('node-a');
        await createDialog.getByRole('button', { name: 'Создать', exact: true }).click();
        await adminPage.waitForSelector('.operation-card:has-text("Block Target Profile")');
        const createCard = adminPage.locator('.operation-card', { hasText: 'Block Target Profile' }).first();
        const createStatus = await pollOperationUi(adminPage, createCard, 25000);
        assert.equal(createStatus, 'Applied', `create block target status ${createStatus}`);
        const createdRecord = (await readStoredOperations(adminPage)).find((item) => item.title?.includes('Block Target Profile'));
        assert.ok(createdRecord?.targetId, 'block target profile id stored');
        const blockProfileId = createdRecord.targetId;
        const before = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/profiles');
        const beforeProfile = before.body.profiles.find((item) => item.id === blockProfileId);
        assert.equal(beforeProfile?.status, 'Applied');
        assert.equal(beforeProfile?.version, 1);
        await adminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
        await adminPage.waitForSelector(`[data-testid="profile-row-${blockProfileId}"]`);
        let row = adminPage.locator(`[data-testid="profile-row-${blockProfileId}"]`);
        const blockButton = row.getByRole('button', { name: 'Заблокировать' });
        assert.equal(await blockButton.isEnabled(), true, 'block button must be enabled with block grant');
        await blockButton.click();
        const confirm = adminPage.locator('[data-testid="confirm-dialog"]');
        await confirm.waitFor();
        assert.match(await confirm.innerText(), /Блокировка|Заблокировать профиль/);
        await confirm.locator('[data-testid="confirm-action"]').click();
        await adminPage.waitForSelector('.operation-card:has-text("Блокировка профиля Block Target Profile")');
        const blockCard = adminPage.locator('.operation-card', { hasText: 'Блокировка профиля Block Target Profile' }).first();
        const blockStatus = await pollOperationUi(adminPage, blockCard, 25000);
        assert.equal(blockStatus, 'Applied', `block operation status ${blockStatus}; beforeVersion=${beforeProfile.version}; card=${await blockCard.innerText()}`);
        const blockedProfile = await waitForProfileStatus(adminPage, NODE_ORIGIN, blockProfileId, 'Blocked');
        assert.ok(blockedProfile.version > beforeProfile.version, 'block increments profile version');
        await adminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
        await adminPage.waitForSelector(`[data-testid="profile-row-${blockProfileId}"]`);
        row = adminPage.locator(`[data-testid="profile-row-${blockProfileId}"]`);
        await row.getByRole('button', { name: 'Разблокировать' }).waitFor({ timeout: 10000 });
        assert.equal(await row.getByRole('button', { name: 'Экспорт' }).isDisabled(), true, 'Blocked profile must not offer export');
        const session = await readBrowserSessionInfo(adminPage);
        const challenge = await fetchNodeJson(adminPage, NODE_ORIGIN, `/api/v1/profiles/${blockProfileId}/config/challenge`, {
          method: 'POST',
          headers: { 'X-Avari-Owner': NODE_ID, 'X-Avari-CSRF': session.csrf ?? '' },
        });
        assert.equal(challenge.status, 403, `blocked profile export challenge status ${challenge.status}`);
        await screenshot(adminPage, entry, 'real-admin-blocked');

        await row.getByRole('button', { name: 'Разблокировать' }).click();
        const unblockConfirm = adminPage.locator('[data-testid="confirm-dialog"]');
        await unblockConfirm.waitFor();
        assert.match(await unblockConfirm.innerText(), /Разблокировать профиль/);
        await unblockConfirm.locator('[data-testid="confirm-action"]').click();
        await adminPage.waitForSelector('.operation-card:has-text("Разблокировка профиля Block Target Profile")');
        const unblockCard = adminPage.locator('.operation-card', { hasText: 'Разблокировка профиля Block Target Profile' }).first();
        const unblockStatus = await pollOperationUi(adminPage, unblockCard, 25000);
        assert.equal(unblockStatus, 'Applied', `unblock operation status ${unblockStatus}; blockedVersion=${blockedProfile.version}; card=${await unblockCard.innerText()}`);
        const unblockedProfile = await waitForProfileStatus(adminPage, NODE_ORIGIN, blockProfileId, 'Applied');
        assert.ok(unblockedProfile.version > blockedProfile.version, 'unblock increments profile version');
        await adminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
        await adminPage.waitForSelector(`[data-testid="profile-row-${blockProfileId}"]`);
        row = adminPage.locator(`[data-testid="profile-row-${blockProfileId}"]`);
        const exportButton = row.getByRole('button', { name: 'Экспорт' });
        assert.equal(await exportButton.isEnabled(), true, 'export enabled after unblock');
        await exportButton.click();
        await adminPage.waitForSelector('[data-testid="export-ready"]', { timeout: 10000 });
        const exportText = await adminPage.locator('[data-testid="config-export-sheet"]').innerText();
        assert.match(exportText, /node-a/);
        assert.match(exportText, /Конфигурация готова/);
        await adminPage.getByRole('dialog').getByRole('button', { name: 'Закрыть' }).last().click();
        entry.evidence.push({ profileId: blockProfileId, blockStatus, blockedStatus: blockedProfile.status, blockedVersion: blockedProfile.version, blockedExportChallengeStatus: challenge.status, unblockStatus, unblockedStatus: unblockedProfile.status, unblockedVersion: unblockedProfile.version, exportAfterUnblock: 'node-a' });
      });

      await runner.run('P10-REAL-11', 'Admin реальный API: grant-проверки read-срезов, полные формы v5 и Collector proxy для monitoring/overview', async (entry) => {
        const membership = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/membership');
        assert.equal(membership.status, 200);
        const memberA = membership.body.memberships.find((item) => (item.node_id ?? item.subject) === 'node-a');
        assert.ok(memberA, 'membership includes node-a');
        assert.match(memberA.key_fingerprint ?? '', /^SHA256:[0-9a-f]+$/, 'membership key fingerprint shape');
        assert.equal(memberA.status, 'Active');

        const trust = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/trust');
        assert.equal(trust.status, 200);
        assert.equal(trust.body.cluster, CLUSTER);
        assert.equal(trust.body.authority, CLUSTER);
        assert.equal(trust.body.fresh, true);
        assert.ok(Number(trust.body.checkpoint_version) > 0, 'trust checkpoint_version present');
        assert.ok(!Number.isNaN(Date.parse(trust.body.valid_until)), 'trust valid_until present');

        const grants = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/grants');
        assert.equal(grants.status, 200);
        assert.ok(Array.isArray(grants.body.grants));
        assert.ok(grants.body.grants.some((item) => item.action === 'create'));
        assert.ok(grants.body.grants.some((item) => item.action === 'self:profile:read'), 'admin sees all grants (including user grants)');
        assert.ok(grants.body.grants.some((item) => item.action === 'billing:read'), 'billing:read grant visible');

        const roles = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/roles');
        assert.equal(roles.status, 200);
        assert.equal(roles.body.roles.filter((item) => item.id === 'admin').length, 1, 'single admin role expected');
        assert.ok(roles.body.roles.some((item) => item.id === 'admin' && item.kind === 'access' && item.assignable === true));
        assert.ok(roles.body.roles.some((item) => item.id === 'user' && item.assignable === true));
        assert.ok(!roles.body.roles.some((item) => item.id.includes('desktop')), 'desktop admin role must not be present');
        for (const [id, name, keys] of [['standard', 'Стандарт', 6], ['premium', 'Премиум', 20], ['exclusive', 'Эксклюзив', 0], ['test', 'Тест', 1]]) {
          assert.ok(roles.body.roles.some((item) => item.id === id && item.name === name && item.kind === 'tariff' && item.assignable === false && item.limits?.keys === keys), `tariff role ${id} missing`);
        }
        assert.equal(roles.body.roles.filter((item) => item.kind === 'tariff').length, 4, 'only four tariff roles expected');
        assert.ok(roles.body.servers.some((item) => item.id === 'node-a'));
        assert.ok(Array.isArray(roles.body.accounts) && roles.body.accounts.some((item) => item.login === ADMIN.login && Number(item.version) >= 1));

        const nodes = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/nodes');
        assert.equal(nodes.status, 200);
        const nodeA = nodes.body.nodes.find((item) => item.id === 'node-a');
        assert.equal(nodeA?.role, 'Owner');
        assert.equal(nodeA?.online, true);
        assert.ok(nodeA?.profiles >= 1, 'nodes reports current node profile count');
        assert.ok(Array.isArray(nodeA?.protocols) && nodeA.protocols.includes('awg'));

        const cascades = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/cascades');
        assert.equal(cascades.status, 200);
        assert.deepEqual(cascades.body.cascades, []);
        const requests = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/requests');
        assert.equal(requests.status, 200);
        assert.deepEqual(requests.body.requests, []);
        const billing = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/billing');
        assert.equal(billing.status, 200);
        assert.equal(billing.body.summary.currency, 'RUB');
        assert.deepEqual(billing.body.topups, []);
        assert.ok(Array.isArray(billing.body.payments));
        assert.equal(typeof billing.body.settings.recommended_amount_kopecks, 'number');
        assert.ok(billing.body.payments.every((payment) => Number.isInteger(payment.amount_kopecks) && payment.amount_kopecks > 0), 'billing money is integer kopecks');

        const overview = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/monitoring/overview');
        assert.equal(overview.status, 200);
        assert.equal(overview.body.collector_available, true);
        assert.equal(overview.body.collector_error, null);
        assert.ok(overview.body.sources.some((item) => item.id === 'probe-local-1'));
        const healthyZone = overview.body.zones.find((zone) => zone.id === 'healthy');
        assert.ok(healthyZone?.checks.some((check) => check.target === 'avari.local/healthz' && check.result === 'ok'));
        assert.equal(overview.text.includes(stack.collector.token), false, 'Collector bearer token must not leak to browser');
        assert.equal(stack.collector.state.unauthorized, 0, 'Node must authenticate to Collector with internal token');
        assert.ok(stack.collector.state.requests >= 2, 'Node proxies status and connectivity');

        await stack.collector.close();
        const down = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/monitoring/overview');
        assert.equal(down.status, 200, 'Collector down must keep overview 200');
        assert.equal(down.body.collector_available, false);
        assert.ok(typeof down.body.collector_error === 'string' && down.body.collector_error.length > 0);
        assert.equal(down.text.includes(stack.collector.token), false, 'Collector token must not leak when Collector is down');
        entry.evidence.push({ membership: memberA, trust: trust.body, grantsVisible: grants.body.grants.length, nodeProfiles: nodeA.profiles, roles: roles.body.roles.map((item) => item.id), emptyReadSlices: ['cascades', 'billing'], rolesAccounts: roles.body.accounts.length, collectorProxy: { available: overview.body.collector_available, sources: overview.body.sources, zones: overview.body.zones.map((zone) => ({ id: zone.id, checks: zone.checks.length })), collectorRequests: stack.collector.state.requests }, collectorDown: { available: down.body.collector_available, error: down.body.collector_error, tokenLeaked: false } });
      });

      await runner.run('P10-REAL-14', 'Регистрация Web ЛК v6: register → pending login denied → admin approve → login → self create → Applied → Owner export; reject и ошибки', async (entry) => {
        v6LkContext = await browser.newContext({ viewport: { width: 1280, height: 900 }, ignoreHTTPSErrors: true });
        v6LkPage = await v6LkContext.newPage();
        v6LkErrors = attachPageDiagnostics(v6LkPage, entry, 'web-lk-v6');
        await v6LkPage.goto(`${FRONTEND_ORIGIN}/lk/`);
        await v6LkPage.waitForSelector('[data-testid="login-screen"]');
        assert.equal(await v6LkPage.locator('[data-testid="show-register"]').count(), 1, 'Web LK must expose public registration');
        await v6LkPage.click('[data-testid="show-register"]');
        await v6LkPage.fill('[data-testid="register-login"]', v6State.login);
        await v6LkPage.fill('[data-testid="register-password"]', 'short');
        await v6LkPage.fill('[data-testid="register-name"]', v6State.name);
        await v6LkPage.click('[data-testid="register-submit"]');
        await v6LkPage.waitForSelector('[data-testid="register-error"]');
        assert.match(await v6LkPage.locator('[data-testid="register-error"]').innerText(), /6–256/);

        await v6LkPage.fill('[data-testid="register-password"]', v6State.password);
        await v6LkPage.click('[data-testid="register-submit"]');
        await v6LkPage.waitForSelector('[data-testid="registration-pending"]');
        assert.match(await v6LkPage.locator('[data-testid="registration-pending"]').innerText(), /Ожидает одобрения|new\.user@lab\.invalid/);
        await screenshot(v6LkPage, entry, 'real-web-lk-registration-pending');

        await v6LkPage.click('[data-testid="pending-back"]');
        await v6LkPage.fill('#login-name', v6State.login);
        await v6LkPage.fill('#login-password', v6State.password);
        await v6LkPage.click('[data-testid="login-submit"]');
        await v6LkPage.waitForSelector('[data-testid="login-error"]');
        assert.match(await v6LkPage.locator('[data-testid="login-error"]').innerText(), /Ожидает одобрения|ожидает одобрения/);
        assert.equal(await v6LkPage.locator('[data-lk-shell]').count(), 0, 'pending account must not get a session shell');
        const cookiesPending = await v6LkContext.cookies();
        assert.equal(cookiesPending.some((cookie) => cookie.name === '__Host-avari_session' && cookie.value), false, 'pending login must not set session cookie');

        const apiChecks = await v6LkPage.evaluate(async ({ nodeOrigin, login, password }) => {
          const post = (path, body) => fetch(`${nodeOrigin}${path}`, { method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
          const weak = await post('/api/v1/auth/register', { login: 'weak.check@lab.invalid', password: 'short' });
          const weakBody = await weak.json().catch(() => null);
          const dup = await post('/api/v1/auth/register', { login, password });
          const dupBody = await dup.json().catch(() => null);
          let rate = { status: 0, body: null };
          for (let i = 0; i < 7; i += 1) {
            const response = await post('/api/v1/auth/register', { login: 'rate.limit@lab.invalid', password: 'short' });
            rate = { status: response.status, body: await response.json().catch(() => null) };
            if (response.status === 429) break;
          }
          const pending = await post('/api/v1/auth/password/login', { login, password });
          const pendingBody = await pending.json().catch(() => null);
          return { weak: { status: weak.status, body: weakBody }, duplicate: { status: dup.status, body: dupBody }, rate, pending: { status: pending.status, body: pendingBody } };
        }, { nodeOrigin: NODE_ORIGIN, login: v6State.login, password: v6State.password });
        assert.equal(apiChecks.weak.status, 400);
        assert.equal(apiChecks.weak.body?.error?.code, 'weak_password');
        assert.equal(apiChecks.duplicate.status, 202);
        assert.equal(apiChecks.duplicate.body?.status, 'Pending');
        assert.equal(apiChecks.rate.status, 429);
        assert.equal(apiChecks.rate.body?.error?.code, 'rate_limited');
        assert.equal(apiChecks.pending.status, 403);
        assert.equal(apiChecks.pending.body?.error?.code, 'registration_pending');
        const cookiesAfterApiPending = await v6LkContext.cookies();
        assert.equal(cookiesAfterApiPending.some((cookie) => cookie.name === '__Host-avari_session' && cookie.value), false, 'direct pending login must not set cookie');

        await adminPage.locator('.ad-nav a[href="#requests"]').click();
        await adminPage.waitForSelector('#requests-title');
        await adminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
        await adminPage.waitForFunction((login) => document.querySelectorAll('.ad-request').length >= 1 && [...document.querySelectorAll('.ad-request')].some((el) => el.textContent?.includes(login)), v6State.login, { timeout: 10000 });
        const matchingCards = adminPage.locator('.ad-request', { hasText: v6State.login });
        assert.equal(await matchingCards.count(), 1, 'duplicate registration must not create a second request');
        const card = matchingCards.first();
        assert.match(await card.innerText(), /Регистрация/);
        assert.match(await card.innerText(), /user/);
        await card.getByRole('button', { name: 'Одобрить' }).click();
        const approveDialog = adminPage.locator('[data-testid="confirm-dialog"]');
        await approveDialog.waitFor();
        assert.equal(await approveDialog.locator('#approve-role').count(), 0, 'v6 approve role is fixed to user');
        await approveDialog.locator('[data-testid="confirm-action"]').click();
        await adminPage.waitForSelector('[data-testid="confirm-dialog"]', { state: 'detached', timeout: 15000 });
        await adminPage.waitForSelector('.operation-card:has-text("Одобрение регистрации")', { timeout: 15000 });
        await adminPage.waitForFunction(() => document.querySelector('[data-testid="result-notice"]')?.innerText.includes('Операция применена'), null, { timeout: 10000 });
        await adminPage.waitForFunction((login) => document.getElementById('requests-title') && [...document.querySelectorAll('.ad-history-row')].some((el) => el.textContent?.includes(login) && /Одобрена/.test(el.textContent ?? '')), v6State.login, { timeout: 10000 });
        await stack.refreshTrustCheckpoint();
        const rolesAfterApprove = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/roles');
        const newAccount = rolesAfterApprove.body.accounts.find((item) => item.login === v6State.login);
        assert.ok(newAccount, 'approved account listed in roles accounts');
        assert.equal(newAccount.role, 'user');
        assert.equal(newAccount.status, 'active');
        v6State.actorId = newAccount.actor_id;

        await v6LkPage.fill('#login-name', v6State.login);
        await v6LkPage.fill('#login-password', v6State.password);
        await v6LkPage.click('[data-testid="login-submit"]');
        await v6LkPage.waitForSelector('[data-lk-shell]', { timeout: 15000 });
        await waitForSelectedNode(v6LkPage, 'node-a');
        await v6LkPage.waitForSelector('#lk-keys-title');
        await v6LkPage.waitForTimeout(200);
        assert.equal(await v6LkPage.locator('[data-testid="telegram-link-prompt"]').count(), 0, 'Telegram auto modal must be gone');
        assert.equal(await v6LkPage.locator('[role="dialog"]').count(), 0, 'no automatic modal after login');
        await v6LkPage.locator('.lk-sidebar .av-nav a[href="#keys"]').click();
        await v6LkPage.waitForSelector('#lk-keys-title');
        await v6LkPage.getByRole('button', { name: 'Создать ключ' }).first().click();
        const createDialog = v6LkPage.getByRole('dialog');
        await createDialog.locator('[data-testid="create-key-name"]').fill('Registered User Key');
        await waitForCreateServer(v6LkPage, '#lk-create-server');
        const registeredAutoName = await createDialog.locator('[data-testid="create-key-auto-name"]').inputValue();
        assert.match(registeredAutoName, /· Прямой · AmneziaWG · /, `registered user auto name: ${registeredAutoName}`);
        await createDialog.locator('[data-testid="create-key-submit"]').click();
        await v6LkPage.waitForSelector('[role="dialog"]', { state: 'detached', timeout: 10000 });
        const storedAfterCreate = await readStoredOperations(v6LkPage);
        const createRecord = storedAfterCreate.find((item) => item.action === 'self:profile:create' && item.title?.includes('Registered User Key'));
        assert.ok(createRecord?.operationId, 'registered user create operation saved');
        const opId = createRecord.operationId;
        v6State.profileId = createRecord.targetId ?? '';
        assert.ok(v6State.profileId.length > 8, 'registered user profile id');
        await waitForProfileCardActive(v6LkPage, `lk-profile-${v6State.profileId}`, 30000);
        const storedFinal = (await readStoredOperations(v6LkPage)).find((item) => item.operationId === opId);
        const finalStatus = storedFinal?.status ?? '';
        assert.equal(finalStatus, 'Applied', `registered user create status ${finalStatus}`);
        const article = v6LkPage.locator(`[data-testid="lk-profile-${v6State.profileId}"]`);
        await article.waitFor({ timeout: 10000 });
        assert.match(await article.innerText(), /Registered User Key/);
        await article.getByRole('button', { name: 'Подключиться' }).click();
        await v6LkPage.waitForSelector('[data-testid="export-ready"]', { timeout: 10000 });
        const exportText = await v6LkPage.locator('[data-testid="config-export-sheet"]').innerText();
        assert.match(exportText, /node-a/);
        assert.match(exportText, /Конфигурация готова/);
        await v6LkPage.getByRole('dialog').getByRole('button', { name: 'Закрыть' }).last().click();
        const storageDump = await v6LkPage.evaluate(() => JSON.stringify({ local: { ...localStorage }, session: { ...sessionStorage } }));
        assert.equal(storageDump.includes(v6State.password), false, 'password must not be persisted in browser storage');
        await screenshot(v6LkPage, entry, 'real-web-lk-registered');

        const rejectRegister = await v6LkPage.evaluate(async ({ nodeOrigin, login, password }) => {
          const response = await fetch(`${nodeOrigin}/api/v1/auth/register`, { method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ login, password, name: 'Rejected User' }) });
          return { status: response.status, body: await response.json().catch(() => null) };
        }, { nodeOrigin: NODE_ORIGIN, login: v6State.rejectLogin, password: v6State.rejectPassword });
        assert.equal(rejectRegister.status, 202);
        assert.equal(rejectRegister.body?.status, 'Pending');
        await adminPage.locator('.ad-nav a[href="#requests"]').click();
        await adminPage.waitForSelector('#requests-title');
        await adminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
        await adminPage.waitForFunction((login) => [...document.querySelectorAll('.ad-request')].some((el) => el.textContent?.includes(login)), v6State.rejectLogin, { timeout: 10000 });
        const rejectCard = adminPage.locator('.ad-request', { hasText: v6State.rejectLogin }).first();
        await rejectCard.getByRole('button', { name: 'Отклонить' }).click();
        const rejectDialog = adminPage.locator('[data-testid="confirm-dialog"]');
        await rejectDialog.waitFor();
        await rejectDialog.locator('[data-testid="confirm-action"]').click();
        await adminPage.waitForFunction(() => document.querySelector('[data-testid="confirm-dialog"]')?.innerText.includes('Укажите причину отклонения'));
        await rejectDialog.locator('#reject-reason').fill('synthetic reject reason');
        await rejectDialog.locator('[data-testid="confirm-action"]').click();
        await adminPage.waitForSelector('[data-testid="confirm-dialog"]', { state: 'detached', timeout: 15000 });
        await adminPage.waitForFunction((login) => [...document.querySelectorAll('.ad-history-row')].some((el) => el.textContent?.includes(login) && /Отклонена/.test(el.textContent ?? '') && /synthetic reject reason/.test(el.textContent ?? '')), v6State.rejectLogin, { timeout: 10000 });
        const rejectCtx = await browser.newContext({ viewport: { width: 1280, height: 900 }, ignoreHTTPSErrors: true });
        try {
          const rejectPage = await rejectCtx.newPage();
          await rejectPage.goto(`${FRONTEND_ORIGIN}/lk/`);
          await rejectPage.waitForSelector('[data-testid="login-screen"]');
          await rejectPage.fill('#login-name', v6State.rejectLogin);
          await rejectPage.fill('#login-password', v6State.rejectPassword);
          await rejectPage.click('[data-testid="login-submit"]');
          await rejectPage.waitForSelector('[data-testid="login-error"]');
          assert.match(await rejectPage.locator('[data-testid="login-error"]').innerText(), /Регистрация отклонена/);
          assert.equal(await rejectPage.locator('[data-lk-shell]').count(), 0);
          const rejectCookies = await rejectCtx.cookies();
          assert.equal(rejectCookies.some((cookie) => cookie.name === '__Host-avari_session' && cookie.value), false);
        } finally {
          await rejectCtx.close();
        }
        entry.evidence.push({ registered: v6State.login, weak: apiChecks.weak.status, duplicate: apiChecks.duplicate.status, rateLimit: apiChecks.rate.status, pendingLogin: apiChecks.pending.status, approvedAccount: v6State.actorId, createOperationId: opId, createStatus: finalStatus, profileId: v6State.profileId, rejected: v6State.rejectLogin, audit: 'no password in storage' });
      });

      await runner.run('P10-REAL-15', 'Роли v6: promote user→admin, stale version 409, revoke session, no old-role grants, demote admin→user, self-change 403', async (entry) => {
        const actorId = v6State.actorId;
        assert.ok(actorId, 'approved account actor id');
        await stack.refreshTrustCheckpoint();

        const staleContext = await browser.newContext({ viewport: { width: 1440, height: 960 }, ignoreHTTPSErrors: true });
        try {
          const stalePage = await staleContext.newPage();
          await stalePage.goto(`${FRONTEND_ORIGIN}/admin/`);
          await stalePage.waitForSelector('[data-testid="login-screen"]');
          await stalePage.fill('#login-name', ADMIN.login);
          await stalePage.fill('#login-password', ADMIN.password);
          await stalePage.click('[data-testid="login-submit"]');
          await stalePage.waitForSelector('.ad-shell', { timeout: 15000 });
          await stalePage.locator('.ad-nav a[href="#roles"]').click();
          await stalePage.waitForSelector('#roles-title');
          await stalePage.waitForSelector(`[data-testid="role-account-${actorId}"]`);
          assert.match(await stalePage.locator(`[data-testid="role-account-${actorId}"]`).innerText(), /user/);

          await adminPage.locator('.ad-nav a[href="#roles"]').click();
          await adminPage.waitForSelector('#roles-title');
          await adminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
          await adminPage.waitForSelector(`[data-testid="role-account-${actorId}"]`);
          const accountRow = adminPage.locator(`[data-testid="role-account-${actorId}"]`);
          assert.match(await accountRow.innerText(), /user/);
          assert.match(await accountRow.innerText(), /active/);
          await adminPage.locator(`#role-select-${actorId}`).selectOption('admin');
          await adminPage.locator(`[data-testid="role-assign-${actorId}"]`).click();
          const promoteDialog = adminPage.locator('[data-testid="confirm-dialog"]');
          await promoteDialog.waitFor();
          assert.match(await promoteDialog.innerText(), /admin/);
          assert.match(await promoteDialog.innerText(), /expected_version/i);
          await promoteDialog.locator('[data-testid="confirm-action"]').click();
          await adminPage.waitForSelector('[data-testid="confirm-dialog"]', { state: 'detached', timeout: 15000 });
          await adminPage.waitForSelector('.operation-card:has-text("Смена роли")', { timeout: 15000 });
          await adminPage.waitForFunction(() => {
            const notice = document.querySelector('[data-testid="result-notice"]')?.innerText ?? '';
            return notice.includes('Операция применена') && notice.includes('admin');
          }, null, { timeout: 10000 });
          const promoteNotice = await adminPage.locator('[data-testid="result-notice"]').innerText();
          assert.match(promoteNotice, /Операция применена/);
          assert.match(promoteNotice, /Audit ID/);
          assert.match(promoteNotice, /admin/);
          await adminPage.waitForFunction((id) => document.querySelector(`[data-testid="role-account-${id}"]`)?.textContent?.includes('admin'), actorId, { timeout: 10000 });
          const afterPromote = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/roles');
          const promotedAccount = afterPromote.body.accounts.find((item) => item.actor_id === actorId);
          assert.equal(promotedAccount?.role, 'admin');
          assert.equal(promotedAccount?.version, 2);

          await stalePage.locator(`#role-select-${actorId}`).selectOption('admin');
          await stalePage.locator(`[data-testid="role-assign-${actorId}"]`).click();
          const staleDialog = stalePage.locator('[data-testid="confirm-dialog"]');
          await staleDialog.waitFor();
          await staleDialog.locator('[data-testid="confirm-action"]').click();
          await stalePage.waitForFunction(() => document.querySelector('[data-testid="result-notice"]')?.innerText.includes('Конфликт'), null, { timeout: 10000 });
          const staleNotice = await stalePage.locator('[data-testid="result-notice"]').innerText();
          assert.match(staleNotice, /Конфликт/);
          assert.match(staleNotice, /Обновите данные|уже изменились|version/i);
        } finally {
          await staleContext.close();
        }

        const revoked = await v6LkPage.evaluate(async (nodeOrigin) => {
          const response = await fetch(`${nodeOrigin}/api/v1/session`, { credentials: 'include' });
          return { status: response.status, body: await response.json().catch(() => null) };
        }, NODE_ORIGIN);
        assert.ok(revoked.status === 401 || revoked.status === 403, `target session must be revoked after role change, got ${revoked.status}`);
        await v6LkContext.clearCookies();
        const promotedLogin = await v6LkPage.evaluate(async ({ nodeOrigin, login, password }) => {
          const loginResponse = await fetch(`${nodeOrigin}/api/v1/auth/password/login`, { method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ login, password }) });
          const loginBody = await loginResponse.json().catch(() => null);
          const sessionResponse = await fetch(`${nodeOrigin}/api/v1/session`, { credentials: 'include' });
          const sessionBody = await sessionResponse.json().catch(() => null);
          return { loginStatus: loginResponse.status, role: loginBody?.role, sessionStatus: sessionResponse.status, permissions: Array.isArray(sessionBody?.permissions) ? sessionBody.permissions : [] };
        }, { nodeOrigin: NODE_ORIGIN, login: v6State.login, password: v6State.password });
        assert.equal(promotedLogin.loginStatus, 200);
        assert.equal(promotedLogin.role, 'admin');
        assert.equal(promotedLogin.permissions.includes('role:assign'), true, 'admin role includes admin permissions');
        assert.equal(promotedLogin.permissions.includes('request:decide'), true, 'admin role includes request:decide');
        assert.equal(promotedLogin.permissions.includes('self:profile:create'), false, 'admin role does not include user-only actions');
        await v6LkContext.clearCookies();

        await adminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
        await adminPage.waitForFunction((id) => document.querySelector(`[data-testid="role-account-${id}"]`)?.textContent?.includes('admin'), actorId, { timeout: 10000 });
        await adminPage.locator(`#role-select-${actorId}`).selectOption('user');
        await adminPage.locator(`[data-testid="role-assign-${actorId}"]`).click();
        const demoteDialog = adminPage.locator('[data-testid="confirm-dialog"]');
        await demoteDialog.waitFor();
        await demoteDialog.locator('[data-testid="confirm-action"]').click();
        await adminPage.waitForSelector('[data-testid="confirm-dialog"]', { state: 'detached', timeout: 15000 });
        await adminPage.waitForFunction((id) => document.querySelector(`[data-testid="role-account-${id}"]`)?.textContent?.includes('user'), actorId, { timeout: 10000 });
        const afterDemote = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/roles');
        const demotedAccount = afterDemote.body.accounts.find((item) => item.actor_id === actorId);
        assert.equal(demotedAccount?.role, 'user');
        assert.equal(demotedAccount?.version, 3);

        const adminAccount = afterDemote.body.accounts.find((item) => item.login === ADMIN.login);
        const adminIdSuffix = adminAccount.actor_id.replace(/[^A-Za-z0-9_-]/g, '-');
        await adminPage.locator(`#role-select-${adminIdSuffix}`).selectOption('user');
        await adminPage.locator(`[data-testid="role-assign-${adminIdSuffix}"]`).click();
        const selfDialog = adminPage.locator('[data-testid="confirm-dialog"]');
        await selfDialog.waitFor();
        await selfDialog.locator('[data-testid="confirm-action"]').click();
        await adminPage.waitForSelector('[data-testid="confirm-dialog"]', { state: 'detached', timeout: 15000 });
        await adminPage.waitForFunction(() => document.querySelector('[data-testid="result-notice"]')?.innerText.includes('собственную роль'), null, { timeout: 10000 });
        const selfNotice = await adminPage.locator('[data-testid="result-notice"]').innerText();
        assert.match(selfNotice, /Недостаточно прав/);
        assert.match(selfNotice, /собственную роль/);
        const afterSelf = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/roles');
        assert.equal(afterSelf.body.accounts.find((item) => item.actor_id === adminAccount.actor_id)?.role, 'admin');
        await screenshot(adminPage, entry, 'real-admin-roles');
        await screenshot(v6LkPage, entry, 'real-web-lk-after-role');

        assert.equal(v6LkErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `Web LK v6 console errors: ${v6LkErrors.join('; ')}`);
        await v6LkContext.close();
        entry.evidence.push({ promoted: { actorId, role: 'admin', version: 2 }, staleVersionConflict: 409, sessionRevoked: revoked.status, promotedLogin: { role: promotedLogin.role, permissions: promotedLogin.permissions }, demoted: { role: 'user', version: 3 }, selfChangeGuard: 403 });
      });


      await runner.run('P10-REAL-16', 'v8 admin-мутации на реальном API: membership/trust checkpoint/grant/node/limit/cascade, handoff, stale 403, conflict 409, invalid 400, аудит', async (entry) => {
        const v8Ctx = await browser.newContext({ viewport: { width: 1440, height: 960 }, ignoreHTTPSErrors: true });
        const v8Page = await v8Ctx.newPage();
        const v8Errors = attachPageDiagnostics(v8Page, entry, 'admin-v8');
        try {
          await v8Page.goto(`${FRONTEND_ORIGIN}/admin/`);
          await v8Page.waitForSelector('[data-testid="login-screen"]');
          await v8Page.fill('#login-name', ADMIN.login);
          await v8Page.fill('#login-password', ADMIN.password);
          await v8Page.click('[data-testid="login-submit"]');
          await v8Page.waitForSelector('.ad-shell', { timeout: 15000 });
          const csrf = (await readBrowserSessionInfo(v8Page)).csrf;
          assert.ok(csrf, 'v8 admin CSRF token');

          // 1. limit:write + read /limits through real UI; 409 stale version and 400 invalid payload.
          await v8Page.locator('.ad-nav a[href="#limits"]').click();
          await v8Page.waitForSelector('#limits-title');
          const limitsSection = v8Page.locator('section[aria-labelledby="limits-title"]');
          await limitsSection.getByRole('button', { name: 'Добавить лимит' }).click();
          const limitDialog = v8Page.getByRole('dialog');
          await limitDialog.locator('#limit-subject').fill('user');
          await limitDialog.locator('#limit-key').selectOption('profiles');
          await limitDialog.locator('#limit-value').fill('5');
          await limitDialog.getByRole('button', { name: 'Продолжить' }).click();
          const limitConfirm = v8Page.locator('[data-testid="confirm-dialog"]');
          await limitConfirm.waitFor();
          assert.match(await limitConfirm.innerText(), /user · profiles = 5/);
          await limitConfirm.locator('[data-testid="confirm-action"]').click();
          const limitOp = await waitRecentOperationCard(v8Page);
          assert.equal(await pollOperationUi(v8Page, limitOp.card), 'Applied');
          await limitsSection.getByRole('button', { name: 'Обновить', exact: true }).click();
          await v8Page.waitForFunction(() => [...document.querySelectorAll('table.ad-table tr')].some((row) => row.textContent?.includes('user') && row.textContent?.includes('profiles') && row.textContent?.includes('5')));
          const limitsRead = await fetchNodeJson(v8Page, NODE_ORIGIN, '/api/v1/limits');
          assert.equal(limitsRead.status, 200);
          assert.equal(limitsRead.body.limits.find((item) => item.role === 'user' && item.limit_key === 'profiles')?.value, 5);

          const conflictOpId = `op-limit-conflict-${Date.now()}`;
          const conflict = await sendAdminSessionCommand(v8Page, {
            nodeOrigin: NODE_ORIGIN, cluster: CLUSTER, csrf, action: 'limit:write',
            payload: { role: 'user', limit_key: 'profiles', value: 7 }, expectedVersion: 0, operationId: conflictOpId,
          });
          assert.equal(conflict.status, 409, `limit stale version ${conflict.status} ${JSON.stringify(conflict.body)}`);
          assert.equal(conflict.body?.error?.code, 'conflict');
          const invalidLimit = await sendAdminSessionCommand(v8Page, {
            nodeOrigin: NODE_ORIGIN, cluster: CLUSTER, csrf, action: 'limit:write',
            payload: { role: 'user', limit_key: 'profiles', value: -1 }, expectedVersion: 1, operationId: `op-limit-invalid-${Date.now()}`,
          });
          assert.equal(invalidLimit.status, 400, `invalid limit ${invalidLimit.status} ${JSON.stringify(invalidLimit.body)}`);
          assert.equal(invalidLimit.body?.error?.code, 'invalid_request');

          // 2. membership form: pending handoff -> offline CLI sign-json -> signed delivery -> Applied;
          // then activate from UI (version 2) through another pending handoff.
          await v8Page.locator('.ad-nav a[href="#trust"]').click();
          await v8Page.waitForSelector('#trust-title');
          const trustSection = v8Page.locator('section[aria-labelledby="trust-title"]');
          await trustSection.getByRole('button', { name: 'Добавить участника' }).click();
          const memberDialog = v8Page.getByRole('dialog');
          await memberDialog.locator('#membership-subject').fill('operator-1');
          await memberDialog.locator('#membership-role').selectOption('operator');
          await memberDialog.locator('#membership-status').selectOption('Pending');
          await memberDialog.locator('#membership-note').fill('synthetic handoff');
          await memberDialog.getByRole('button', { name: 'Продолжить' }).click();
          const memberConfirm = v8Page.locator('[data-testid="confirm-dialog"]');
          await memberConfirm.waitFor();
          assert.match(await memberConfirm.innerText(), /operator-1/);
          await memberConfirm.locator('[data-testid="confirm-action"]').click();
          const memberOp = await waitRecentOperationCard(v8Page);
          const memberHandoff = await pollUiForHandoff(v8Page, memberOp.card);
          assert.equal(memberHandoff.type, 'membership');
          assert.equal(memberHandoff.signing_payload.typ, 'avari-membership-record-v1');
          assert.equal(memberHandoff.signing_payload.subject, 'operator-1');
          assert.equal(memberHandoff.signing_payload.version, 1);
          const memberToken = await stack.signJson('avari-membership-record-v1', memberHandoff.signing_payload);
          await stack.deliverAdminEvent(memberToken);
          assert.equal(await pollOperationUi(v8Page, memberOp.card), 'Applied');
          await trustSection.getByRole('button', { name: 'Обновить', exact: true }).click();
          const memberRow = v8Page.locator('tr', { hasText: 'operator-1' });
          await memberRow.waitFor();
          await memberRow.getByRole('button', { name: 'Активировать' }).click();
          const activateConfirm = v8Page.locator('[data-testid="confirm-dialog"]');
          await activateConfirm.waitFor();
          assert.match(await activateConfirm.innerText(), /operator-1/);
          await activateConfirm.locator('[data-testid="confirm-action"]').click();
          const activateOp = await waitRecentOperationCard(v8Page);
          const activateHandoff = await pollUiForHandoff(v8Page, activateOp.card);
          assert.equal(activateHandoff.signing_payload.version, 2);
          assert.equal(activateHandoff.signing_payload.status, 'Active');
          const activateToken = await stack.signJson('avari-membership-record-v1', activateHandoff.signing_payload);
          await stack.deliverAdminEvent(activateToken);
          assert.equal(await pollOperationUi(v8Page, activateOp.card), 'Applied');
          await trustSection.getByRole('button', { name: 'Обновить', exact: true }).click();
          await v8Page.waitForFunction(() => [...document.querySelectorAll('table.ad-table tr')].some((row) => row.textContent?.includes('operator-1') && row.textContent?.includes('Активен')));
          const membershipRead = await fetchNodeJson(v8Page, NODE_ORIGIN, '/api/v1/membership');
          const operatorMember = membershipRead.body.memberships.find((item) => item.subject === 'operator-1');
          assert.equal(operatorMember?.status, 'Active');
          assert.equal(operatorMember?.version, 2);

          // 3. trust:checkpoint challenge handoff via UI -> offline CLI checkpoint -> signed delivery -> Applied.
          await trustSection.getByRole('button', { name: 'Обновить checkpoint' }).click();
          const checkpointConfirm = v8Page.locator('[data-testid="confirm-dialog"]');
          await checkpointConfirm.waitFor();
          await checkpointConfirm.locator('[data-testid="confirm-action"]').click();
          const checkpointOp = await waitRecentOperationCard(v8Page);
          const checkpointHandoff = await pollUiForHandoff(v8Page, checkpointOp.card);
          assert.equal(checkpointHandoff.type, 'trust:checkpoint');
          assert.ok(checkpointHandoff.challenge, 'trust checkpoint challenge handoff');
          const checkpointToken = await stack.signCheckpoint(NODE_ID, checkpointHandoff.challenge, '5m');
          await stack.deliverAdminEvent(checkpointToken);
          assert.equal(await pollOperationUi(v8Page, checkpointOp.card), 'Applied');
          const trustAfterHandoff = await fetchNodeJson(v8Page, NODE_ORIGIN, '/api/v1/trust');
          assert.equal(trustAfterHandoff.body.fresh, true);
          const checkpointVersionHandoff = trustAfterHandoff.body.checkpoint_version;

          // 4. signed checkpoint form applies an already-signed JWS directly.
          const signedCheckpoint = await stack.freshCheckpointToken();
          await trustSection.locator('#trust-checkpoint-token').fill(signedCheckpoint);
          await trustSection.getByRole('button', { name: 'Применить checkpoint' }).click();
          const signedCpConfirm = v8Page.locator('[data-testid="confirm-dialog"]');
          await signedCpConfirm.waitFor();
          await signedCpConfirm.locator('[data-testid="confirm-action"]').click();
          const signedCpOp = await waitRecentOperationCard(v8Page);
          assert.equal(await pollOperationUi(v8Page, signedCpOp.card), 'Applied');
          const trustAfterSigned = await fetchNodeJson(v8Page, NODE_ORIGIN, '/api/v1/trust');
          assert.equal(trustAfterSigned.body.fresh, true);
          assert.equal(signedCpOp.card ? (await signedCpOp.card.getAttribute('data-status')) : null, 'Applied');
          const signedCpRecord = await fetchNodeJson(v8Page, NODE_ORIGIN, `/api/v1/operations/${signedCpOp.id}`);
          assert.equal(signedCpRecord.body?.result?.fresh, true);

          // 5. grant:issue via UI: pending signing_request -> authority grant + event -> Applied -> visible.
          await trustSection.getByRole('button', { name: 'Выдать grant' }).click();
          const grantDialog = v8Page.getByRole('dialog');
          await grantDialog.locator('#grant-actor').fill(ADMIN.actorId);
          await grantDialog.locator('#grant-action').selectOption('self:limit:read');
          await grantDialog.locator('#grant-role').selectOption('user');
          await grantDialog.getByRole('button', { name: 'Продолжить' }).click();
          const grantConfirm = v8Page.locator('[data-testid="confirm-dialog"]');
          await grantConfirm.waitFor();
          assert.match(await grantConfirm.innerText(), /self:limit:read/);
          await grantConfirm.locator('[data-testid="confirm-action"]').click();
          const grantOp = await waitRecentOperationCard(v8Page);
          const grantHandoff = await pollUiForHandoff(v8Page, grantOp.card);
          assert.equal(grantHandoff.type, 'grant:issue');
          const grantRequest = grantHandoff.signing_request;
          assert.ok(grantRequest?.grant_id && grantRequest?.not_after, 'grant issue signing request');
          const grantToken = buildGrantToken(stack.rootKey, {
            cluster: CLUSTER, grantId: grantRequest.grant_id, actorId: grantRequest.actor_id,
            action: grantRequest.action, role: grantRequest.role, ownerId: grantRequest.owner_id,
            profileId: grantRequest.profile_id, notBefore: Math.floor(Date.now() / 1000) - 60, notAfter: grantRequest.not_after,
          });
          const issueEvent = buildGrantEvent(stack.rootKey, {
            cluster: CLUSTER, grantId: grantRequest.grant_id, version: 1, action: 'issue', grantToken,
          });
          await stack.deliverAdminEvent(issueEvent);
          assert.equal(await pollOperationUi(v8Page, grantOp.card), 'Applied');
          await trustSection.getByRole('button', { name: 'Обновить', exact: true }).click();
          await v8Page.waitForFunction((grantId) => [...document.querySelectorAll('table.ad-table tr')].some((row) => row.textContent?.includes(grantId)), grantRequest.grant_id);
          const grantsAfterIssue = await fetchNodeJson(v8Page, NODE_ORIGIN, '/api/v1/grants');
          const issuedGrant = grantsAfterIssue.body.grants.find((item) => item.grant_id === grantRequest.grant_id);
          assert.ok(issuedGrant && !issuedGrant.revoked, 'issued grant visible and active in /grants');

          // 6. Grant event made history stale: limit:write is rejected 403 stale_trust without state change,
          // then refreshed trust checkpoint allows the exact same OperationID retry.
          const updateOpId = `op-limit-update-${Date.now()}`;
          const updatePayload = { role: 'user', limit_key: 'profiles', value: 7 };
          const staleLimit = await sendAdminSessionCommand(v8Page, {
            nodeOrigin: NODE_ORIGIN, cluster: CLUSTER, csrf, action: 'limit:write',
            payload: updatePayload, expectedVersion: 1, operationId: updateOpId,
          });
          assert.equal(staleLimit.status, 403, `stale limit write ${staleLimit.status} ${JSON.stringify(staleLimit.body)}`);
          assert.equal(staleLimit.body?.error?.code, 'stale_trust');
          const limitsAfterStale = await fetchNodeJson(v8Page, NODE_ORIGIN, '/api/v1/limits');
          assert.equal(limitsAfterStale.body.limits.find((item) => item.role === 'user' && item.limit_key === 'profiles')?.value, 5, 'stale trust mutates nothing');
          await stack.refreshTrustCheckpoint();
          const retriedLimit = await sendAdminSessionCommand(v8Page, {
            nodeOrigin: NODE_ORIGIN, cluster: CLUSTER, csrf, action: 'limit:write',
            payload: updatePayload, expectedVersion: 1, operationId: updateOpId,
          });
          assert.ok([200, 202].includes(retriedLimit.status), `retried limit write ${retriedLimit.status} ${JSON.stringify(retriedLimit.body)}`);
          const retriedOp = await pollOperationApi(v8Page, NODE_ORIGIN, updateOpId);
          assert.equal(retriedOp.body?.status, 'Applied');
          const limitsAfterRetry = await fetchNodeJson(v8Page, NODE_ORIGIN, '/api/v1/limits');
          const updatedLimit = limitsAfterRetry.body.limits.find((item) => item.role === 'user' && item.limit_key === 'profiles');
          assert.equal(updatedLimit?.value, 7);
          assert.equal(updatedLimit?.version, 2);

          // 7. grant:revoke via UI: pending handoff -> signed revoke event -> Applied -> revoked in /grants.
          await trustSection.getByRole('button', { name: 'Обновить', exact: true }).click();
          const grantRow = trustSection.locator('table.ad-table tr', { hasText: grantRequest.grant_id }).first();
          await grantRow.waitFor();
          await grantRow.getByRole('button', { name: 'Отозвать' }).click();
          const revokeConfirm = v8Page.locator('[data-testid="confirm-dialog"]');
          await revokeConfirm.waitFor();
          assert.match(await revokeConfirm.innerText(), /grant/i);
          await revokeConfirm.locator('[data-testid="confirm-action"]').click();
          const revokeOp = await waitRecentOperationCard(v8Page);
          const revokeHandoff = await pollUiForHandoff(v8Page, revokeOp.card);
          assert.equal(revokeHandoff.type, 'grant:revoke');
          assert.equal(revokeHandoff.grant_id, grantRequest.grant_id);
          const revokeEvent = buildGrantEvent(stack.rootKey, {
            cluster: CLUSTER, grantId: grantRequest.grant_id, version: 2, action: 'revoke', grantToken,
          });
          await stack.deliverAdminEvent(revokeEvent);
          assert.equal(await pollOperationUi(v8Page, revokeOp.card), 'Applied');
          const grantsAfterRevoke = await fetchNodeJson(v8Page, NODE_ORIGIN, '/api/v1/grants');
          assert.equal(grantsAfterRevoke.body.grants.find((item) => item.grant_id === grantRequest.grant_id)?.revoked, true);
          await stack.refreshTrustCheckpoint();

          // 8. node:write via UI: pending avari-node-record-v1 handoff -> CLI sign-json -> Applied -> /nodes read.
          await v8Page.locator('.ad-nav a[href="#nodes"]').click();
          await v8Page.waitForSelector('#nodes-title');
          const nodesSection = v8Page.locator('section[aria-labelledby="nodes-title"]');
          await nodesSection.getByRole('button', { name: 'Добавить узел' }).click();
          const nodeDialog = v8Page.getByRole('dialog');
          await nodeDialog.locator('#node-id').fill('node-e2e');
          await nodeDialog.locator('#node-role').selectOption('Exit');
          await nodeDialog.locator('#node-address').fill('exit-e2e.lab.invalid');
          await nodeDialog.locator('#node-access').selectOption('public');
          await nodeDialog.locator('#node-protocols').fill('AmneziaWG');
          await nodeDialog.getByRole('button', { name: 'Продолжить' }).click();
          const nodeConfirm = v8Page.locator('[data-testid="confirm-dialog"]');
          await nodeConfirm.waitFor();
          assert.match(await nodeConfirm.innerText(), /node-e2e/);
          await nodeConfirm.locator('[data-testid="confirm-action"]').click();
          const nodeOp = await waitRecentOperationCard(v8Page);
          const nodeHandoff = await pollUiForHandoff(v8Page, nodeOp.card);
          assert.equal(nodeHandoff.type, 'node');
          assert.equal(nodeHandoff.signing_payload.typ, 'avari-node-record-v1');
          assert.equal(nodeHandoff.signing_payload.node_id, 'node-e2e');
          const nodeToken = await stack.signJson('avari-node-record-v1', nodeHandoff.signing_payload);
          await stack.deliverAdminEvent(nodeToken);
          assert.equal(await pollOperationUi(v8Page, nodeOp.card), 'Applied');
          await nodesSection.getByRole('button', { name: 'Обновить', exact: true }).click();
          await v8Page.waitForFunction(() => [...document.querySelectorAll('table.ad-table tr')].some((row) => row.textContent?.includes('node-e2e') && row.textContent?.includes('exit-e2e.lab.invalid')));
          const nodesRead = await fetchNodeJson(v8Page, NODE_ORIGIN, '/api/v1/nodes');
          const nodeMeta = nodesRead.body.nodes.find((item) => item.id === 'node-e2e');
          assert.equal(nodeMeta?.role, 'Exit');
          assert.equal(nodeMeta?.address, 'exit-e2e.lab.invalid');
          assert.equal(nodeMeta?.version, 1);
          const invalidNode = await sendAdminSessionCommand(v8Page, {
            nodeOrigin: NODE_ORIGIN, cluster: CLUSTER, csrf, action: 'node:write',
            payload: { id: 'node-bad', role: 'Entry', address: 'https://user@host/path', access: 'public', protocols: ['awg'] },
            profileId: 'node-bad', operationId: `op-node-invalid-${Date.now()}`,
          });
          assert.equal(invalidNode.status, 400, `invalid node metadata ${invalidNode.status} ${JSON.stringify(invalidNode.body)}`);

          // 9. cascade:write via UI: create + ApplyCascade/ObserveCascade + audit; switch Exit; invalid policy 400.
          await v8Page.locator('.ad-nav a[href="#cascades"]').click();
          await v8Page.waitForSelector('#cascades-title');
          const cascadesSection = v8Page.locator('section[aria-labelledby="cascades-title"]');
          await cascadesSection.getByRole('button', { name: 'Создать каскад' }).click();
          const cascadeDialog = v8Page.getByRole('dialog');
          await cascadeDialog.locator('#cascade-id').fill('cascade-e2e');
          await cascadeDialog.locator('#cascade-name').fill('E2E Cascade');
          await cascadeDialog.locator('#cascade-entry').fill('node-a');
          await cascadeDialog.locator('#cascade-exit').fill('node-b');
          await cascadeDialog.locator('#cascade-exits').fill('node-b:1, node-a:2');
          await cascadeDialog.getByRole('button', { name: 'Добавить правило' }).click();
      await cascadeDialog.locator('#rule-value-0').fill('example.invalid');
          await cascadeDialog.getByRole('button', { name: 'Продолжить' }).click();
          const cascadeConfirm = v8Page.locator('[data-testid="confirm-dialog"]');
          await cascadeConfirm.waitFor();
          assert.match(await cascadeConfirm.innerText(), /E2E Cascade/);
          await cascadeConfirm.locator('[data-testid="confirm-action"]').click();
          const cascadeOp = await waitRecentOperationCard(v8Page);
          assert.equal(await pollOperationUi(v8Page, cascadeOp.card), 'Applied');
          await cascadesSection.locator('.ad-page-head').getByRole('button', { name: 'Обновить', exact: true }).click();
          await v8Page.waitForFunction(() => [...document.querySelectorAll('article')].some((item) => item.textContent?.includes('E2E Cascade')));
          const cascadeArticle = cascadesSection.locator('article', { hasText: 'E2E Cascade' });
          assert.match(await cascadeArticle.innerText(), /node-b/);
          assert.match(await cascadeArticle.innerText(), /v1/);
          await cascadeOp.card.getByRole('button', { name: 'Аудит' }).click();
          await cascadeOp.card.locator('.operation-audit').waitFor();
          assert.match(await cascadeOp.card.locator('.operation-audit').innerText(), /cascade:write/);
          await cascadeArticle.getByRole('button', { name: 'Переключить Exit' }).click();
          const switchConfirm = v8Page.locator('[data-testid="confirm-dialog"]');
          await switchConfirm.waitFor();
          await switchConfirm.locator('#switch-exit-cascade-e2e').selectOption('node-a');
          await switchConfirm.locator('[data-testid="confirm-action"]').click();
          const switchOp = await waitRecentOperationCard(v8Page);
          assert.equal(await pollOperationUi(v8Page, switchOp.card), 'Applied');
          await cascadesSection.locator('.ad-page-head').getByRole('button', { name: 'Обновить', exact: true }).click();
          await v8Page.waitForFunction(() => [...document.querySelectorAll('article')].some((item) => item.textContent?.includes('E2E Cascade') && item.textContent?.includes('v2')));
          const cascadesRead = await fetchNodeJson(v8Page, NODE_ORIGIN, '/api/v1/cascades');
          const cascadeRecord = cascadesRead.body.cascades.find((item) => item.id === 'cascade-e2e');
          assert.equal(cascadeRecord?.exit_id, 'node-a');
          assert.equal(cascadeRecord?.version, 2);
          assert.equal(cascadeRecord?.status, 'Active');
          assert.equal(stack.fakeRuntime.cascades.get('cascade-e2e')?.active_exit, 'node-a');
          const invalidCascade = await sendAdminSessionCommand(v8Page, {
            nodeOrigin: NODE_ORIGIN, cluster: CLUSTER, csrf, action: 'cascade:write',
            payload: { name: 'Bad cascade', entry_id: 'node-a', exit_id: 'node-b', protocol: 'AmneziaWG', mode: 'Double Hop', policy: { version: 1, rules: [{ kind: 'process', value: 'curl', action: 'Direct' }] } },
            profileId: 'cascade-bad', operationId: `op-cascade-invalid-${Date.now()}`,
          });
          assert.equal(invalidCascade.status, 400, `invalid cascade policy ${invalidCascade.status} ${JSON.stringify(invalidCascade.body)}`);

          const consoleErrors = v8Errors.filter((error) => !error.includes('Failed to load resource'));
          assert.equal(consoleErrors.length, 0, `v8 admin console errors: ${consoleErrors.join('; ')}`);
          await screenshot(v8Page, entry, 'real-admin-v8');
          entry.evidence.push({
            limit: { initial: 5, updated: 7, version: 2, staleTrustStatus: staleLimit.status, staleTrustCode: staleLimit.body?.error?.code, retryStatus: retriedLimit.status, conflictStatus: conflict.status, invalidStatus: invalidLimit.status },
            membership: { subject: 'operator-1', handoffVersion: 1, appliedVersion: 2, status: operatorMember?.status },
            trustCheckpoint: { handoffVersion: checkpointVersionHandoff, signedVersion: trustAfterSigned.body.checkpoint_version },
            grant: { grantId: grantRequest.grant_id, action: grantRequest.action, revoked: true },
            node: { id: 'node-e2e', role: nodeMeta?.role, address: nodeMeta?.address, version: nodeMeta?.version, invalidStatus: invalidNode.status },
            cascade: { id: cascadeRecord?.id, version: cascadeRecord?.version, exit: cascadeRecord?.exit_id, runtimeActiveExit: stack.fakeRuntime.cascades.get('cascade-e2e')?.active_exit, invalidStatus: invalidCascade.status },
          });
        } finally {
          await v8Ctx.close();
        }
      });

      await runner.run('P10-A11Y-REAL-ADMIN', 'Admin реальный API: доступность/консоль', async (entry) => {
        assert.equal(adminErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `Admin console errors: ${adminErrors.join('; ')}`);
        await adminPage.locator('.ad-nav a[href="#profiles"]').click();
        await adminPage.waitForSelector('#profiles-title');
        await auditPage(adminPage, entry, 'real-admin-profiles');
        entry.evidence.push({ apiResponses: adminNetwork.slice(-30) });
      });
      await adminContext.close();

      // ============================== WEB LK ==============================
      const lkContext = await browser.newContext({ viewport: { width: 1280, height: 900 }, ignoreHTTPSErrors: true });
      const lkPage = await lkContext.newPage();
      let lkErrors = [];
      let lkProfileId = '';

      await runner.run('P10-REAL-05', 'Web ЛК через реальный API: вход, только свои профили, создание → Applied, Owner export, чужой профиль 403', async (entry) => {
        lkErrors = attachPageDiagnostics(lkPage, entry, 'web-lk');
        await lkPage.goto(`${FRONTEND_ORIGIN}/lk/`);
        await lkPage.waitForSelector('[data-testid="login-screen"]');
        await lkPage.fill('#login-name', USER.login);
        await lkPage.fill('#login-password', USER.password);
        await lkPage.click('[data-testid="login-submit"]');
        await lkPage.waitForSelector('[data-lk-shell]', { timeout: 15000 });
        await waitForSelectedNode(lkPage, 'node-a');
        await lkPage.waitForSelector('#lk-keys-title');
        assert.equal(await lkPage.locator('[data-testid="telegram-link-prompt"]').count(), 0, 'Telegram auto prompt must be gone');
        // user page: keys list must not include admin profile
        await lkPage.locator('.lk-sidebar .av-nav a[href="#keys"]').click();
        await lkPage.waitForSelector('#lk-keys-title');
        await lkPage.getByRole('button', { name: 'Создать ключ' }).first().click();
        const dialog = lkPage.getByRole('dialog');
        await dialog.locator('[data-testid="create-key-name"]').fill('Real LK Key');
        await waitForCreateServer(lkPage, '#lk-create-server');
        assert.equal(await dialog.locator('[data-testid="create-key-server"]').inputValue(), 'node-a', 'real availability auto-selects local node');
        const realLkAutoName = await dialog.locator('[data-testid="create-key-auto-name"]').inputValue();
        assert.match(realLkAutoName, /· Прямой · AmneziaWG · /, `real LK auto name: ${realLkAutoName}`);
        await dialog.locator('[data-testid="create-key-submit"]').click();
        await lkPage.waitForSelector('[role="dialog"]', { state: 'detached', timeout: 10000 });
        const storedAfterCreate = await readStoredOperations(lkPage);
        const createRecord = storedAfterCreate.find((item) => item.action === 'self:profile:create' && item.title?.includes('Real LK Key'));
        assert.ok(createRecord?.operationId, 'LK create operation saved');
        const operationId = createRecord.operationId;
        lkProfileId = createRecord.targetId ?? '';
        assert.ok(lkProfileId.length > 8, 'LK profile id');
        await waitForProfileCardActive(lkPage, `lk-profile-${lkProfileId}`, 30000);
        const storedFinal = (await readStoredOperations(lkPage)).find((item) => item.operationId === operationId);
        const finalStatus = storedFinal?.status ?? '';
        assert.equal(finalStatus, 'Applied', `LK create status ${finalStatus}`);
        const article = lkPage.locator(`[data-testid="lk-profile-${lkProfileId}"]`);
        await article.waitFor({ timeout: 10000 });
        await lkPage.waitForTimeout(300);
        const keysText = await lkPage.locator('.lk-feed').innerText();
        assert.match(keysText, /Real LK Key/);
        assert.doesNotMatch(keysText, /Real Admin Profile/);
        await article.getByRole('button', { name: 'Подключиться' }).click();
        await lkPage.waitForSelector('[data-testid="export-ready"]', { timeout: 10000 });
        const exportText = await lkPage.locator('[data-testid="config-export-sheet"]').innerText();
        assert.match(exportText, /node-a/);
        await lkPage.getByRole('dialog').getByRole('button', { name: 'Закрыть' }).last().click();

        // Foreign profile (admin-owned, user_id empty) must be forbidden by the real server.
        const foreign = await lkPage.evaluate(async (nodeOrigin) => {
          const profiles = await (await fetch(`${nodeOrigin}/api/v1/profiles`, { credentials: 'include' })).json().catch(() => null);
          const session = await (await fetch(`${nodeOrigin}/api/v1/session`, { credentials: 'include' })).json();
          const list = await (await fetch(`${nodeOrigin}/api/v1/self/profiles`, { credentials: 'include' })).json();
          const membershipResponse = await fetch(`${nodeOrigin}/api/v1/membership`, { credentials: 'include' });
          const membershipBody = await membershipResponse.json().catch(() => null);
          return { profiles, session, selfProfiles: list, membershipGrantCheck: { status: membershipResponse.status, body: membershipBody } };
        }, NODE_ORIGIN);
        assert.equal(foreign.membershipGrantCheck.status, 403, 'v5: user without membership:read must get 403 grant required');
        assert.equal(foreign.membershipGrantCheck.body?.error?.code, 'permission_denied');
        assert.equal(foreign.session?.telegram_bound, true, 'bound Telegram account is reported in session');
        assert.ok(Array.isArray(foreign.selfProfiles.profiles));
        assert.equal(foreign.selfProfiles.profiles.some((item) => item.name === 'Real Admin Profile'), false);
        // /api/v1/profiles requires admin role -> 403 for user.
        const adminListResponse = await lkPage.evaluate(async (nodeOrigin) => {
          const response = await fetch(`${nodeOrigin}/api/v1/profiles`, { credentials: 'include' });
          return { status: response.status, body: await response.json().catch(() => null) };
        }, NODE_ORIGIN);
        assert.equal(adminListResponse.status, 403);
        await lkPage.locator('.lk-sidebar .av-nav a[href="#settings"]').click();
        await lkPage.waitForSelector('#lk-settings-title');
        const accountNameInput = lkPage.locator('[data-testid="account-name-input"]');
        assert.equal(await accountNameInput.inputValue(), '');
        await accountNameInput.fill('Real LK User');
        await lkPage.locator('[data-testid="account-name-save"]').click();
        await lkPage.waitForFunction(() => document.querySelector('[data-testid="lk-profile-name"]')?.textContent?.includes('Real LK User'), null, { timeout: 10000 });
        const renamedSession = await lkPage.evaluate(async (nodeOrigin) => (await fetch(`${nodeOrigin}/api/v1/session`, { credentials: 'include' })).json(), NODE_ORIGIN);
        assert.equal(renamedSession.name, 'Real LK User', 'PATCH /api/v1/self/account updates session name');
        entry.evidence.push({ operationId, lkProfileId, foreignAdminListStatus: adminListResponse.status, userMembershipWithoutGrant: foreign.membershipGrantCheck, accountName: renamedSession.name });
        await screenshot(lkPage, entry, 'real-web-lk');
      });

      await runner.run('P10-REAL-17', 'MCP реальный API: токен из Web ЛК, /mcp/v1 Streamable HTTP, prepare create/export с подтверждением оператора, QR/файл, resources/read один раз, отзыв токена', async (entry) => {
        await lkPage.locator('.lk-sidebar .av-nav a[href="#settings"]').click();
        await lkPage.waitForSelector('#lk-settings-title');
        await openDetails(lkPage, 'lk-profile-advanced');
        await lkPage.waitForSelector('[data-testid="mcp-tokens-card"]');
        assert.equal(await lkPage.locator('[data-testid="mcp-tokens-card"]').getAttribute('data-role'), 'user');
        assert.equal(await lkPage.locator('[data-testid="mcp-telegram-required"]').count(), 0, 'bound Telegram account must not show telegram-required notice');
        const mcpSession = await fetchNodeJson(lkPage, NODE_ORIGIN, '/api/v1/session');
        assert.equal(mcpSession.status, 200);
        assert.equal(mcpSession.body?.telegram_bound, true, 'session reports bound Telegram');
        await lkPage.locator('[data-testid="mcp-preset-keys"]').click();
        for (const scope of ['profiles:read', 'profiles:write', 'profiles:export']) {
          assert.equal(await lkPage.locator(`[data-testid="mcp-scope-${scope.replaceAll(':', '-')}"]`).isChecked(), true, `${scope} selected by keys preset`);
        }

        const tokenName = 'Real E2E MCP';
        await lkPage.locator('[data-testid="mcp-token-name"]').fill(tokenName);
        await lkPage.locator('[data-testid="mcp-token-create"]').click();
        await lkPage.waitForSelector('[data-testid="mcp-token-created"]', { timeout: 10000 });
        const rawToken = await lkPage.locator('[data-testid="mcp-token-value"]').inputValue();
        assert.ok(rawToken.length >= 40 && !rawToken.startsWith('fx-mcp-'), 'raw token comes from the real backend');
        const storedAfterCreate = await lkPage.evaluate(() => JSON.stringify({ local: { ...localStorage }, session: { ...sessionStorage } }));
        assert.equal(storedAfterCreate.includes(rawToken), false, 'raw MCP token must not be stored in localStorage/sessionStorage');
        await lkPage.waitForSelector('.mcp-token-row', { timeout: 10000 });
        const tokenRow = lkPage.locator('.mcp-token-row', { hasText: tokenName }).first();
        await tokenRow.waitFor({ timeout: 10000 });
        const tokenId = (await tokenRow.getAttribute('data-testid'))?.replace('mcp-token-', '') ?? '';
        assert.ok(tokenId.startsWith('mcp-'), `token id ${tokenId}`);
        assert.equal(await tokenRow.getAttribute('data-status'), 'active');
        const tokenRowText = await tokenRow.innerText();
        assert.match(tokenRowText, /Real E2E MCP/);
        for (const scope of ['profiles:read', 'profiles:write', 'profiles:export']) {
          assert.equal(tokenRowText.includes(scope), true, `token row lists ${scope}`);
        }
        assert.equal(tokenRowText.includes(rawToken), false, 'token list must not render the raw token');

        let rpcSeq = 0;
        const mcpRpc = async (token, method, params, id = ++rpcSeq) => {
          const response = await httpsRequest({
            port: stack.port, path: '/mcp/v1', method: 'POST', certDir: stack.certDir, withClientCert: false,
            contentType: 'application/json',
            headers: { Authorization: `Bearer ${token}` },
            body: JSON.stringify({ jsonrpc: '2.0', id, method, params }),
          });
          let json = null;
          try { json = response.body ? JSON.parse(response.body) : null; } catch { json = null; }
          return { status: response.status, headers: response.headers, body: response.body, json };
        };
        const mcpNotify = async (token, method) => {
          const response = await httpsRequest({
            port: stack.port, path: '/mcp/v1', method: 'POST', certDir: stack.certDir, withClientCert: false,
            contentType: 'application/json',
            headers: { Authorization: `Bearer ${token}` },
            body: JSON.stringify({ jsonrpc: '2.0', method }),
          });
          return { status: response.status, headers: response.headers, body: response.body };
        };
        const mcpTool = async (token, name, args = {}) => {
          const response = await mcpRpc(token, 'tools/call', { name, arguments: args });
          assert.equal(response.status, 200, `${name} HTTP ${response.status}: ${response.body}`);
          assert.ok(response.json?.result, `${name} result: ${response.body}`);
          const result = response.json.result;
          assert.equal(result.isError, false, `${name} tool error: ${response.body}`);
          const text = Array.isArray(result.content) ? result.content.map((item) => item.text ?? '').join('\n') : '';
          let data = result.structuredContent;
          if (!data) data = text ? JSON.parse(text) : {};
          return { data, text, result };
        };

        const init = await mcpRpc(rawToken, 'initialize', { protocolVersion: '2025-03-26', capabilities: {}, clientInfo: { name: 'real-e2e', version: '1' } });
        assert.equal(init.status, 200, `initialize HTTP ${init.status}: ${init.body}`);
        assert.equal(init.json?.jsonrpc, '2.0');
        assert.ok(init.json?.result?.protocolVersion);
        assert.ok(init.json.result.capabilities && Object.prototype.hasOwnProperty.call(init.json.result.capabilities, 'tools'));
        assert.ok(Object.prototype.hasOwnProperty.call(init.json.result.capabilities, 'resources'));
        const notified = await mcpNotify(rawToken, 'notifications/initialized');
        assert.equal(notified.status, 202, `initialized notification HTTP ${notified.status}`);

        const listed = await mcpRpc(rawToken, 'tools/list', {});
        assert.equal(listed.status, 200, `tools/list HTTP ${listed.status}: ${listed.body}`);
        const toolNames = (listed.json?.result?.tools ?? []).map((tool) => tool.name);
        for (const expected of ['get_me', 'list_profiles', 'get_operation', 'prepare_create_profile', 'prepare_export_profile']) {
          assert.ok(toolNames.includes(expected), `tools/list missing ${expected}: ${toolNames.join(',')}`);
        }
        assert.equal(toolNames.includes('check_servers'), false, 'user token must not see admin tools');
        assert.equal(toolNames.includes('list_requests'), false, 'user token must not see admin request tools');

        const me = await mcpTool(rawToken, 'get_me');
        assert.equal(me.data.actor_id, USER.actorId);
        assert.equal(me.data.role, 'user');
        assert.equal(me.data.telegram_bound, true);
        assert.ok(Array.isArray(me.data.scopes) && me.data.scopes.includes('profiles:read'));

        const profilesBefore = await mcpTool(rawToken, 'list_profiles');
        assert.equal(profilesBefore.data.owner_id, NODE_ID);
        assert.ok(Array.isArray(profilesBefore.data.profiles));
        assert.equal(profilesBefore.text.includes(rawToken), false, 'list_profiles must not leak raw token');
        assert.equal(profilesBefore.text.includes('avari://synthetic'), false, 'list_profiles must not expose config');
        for (const profile of profilesBefore.data.profiles) {
          assert.equal('config' in profile || 'private_key' in profile || 'privateKey' in profile || 'payload' in profile, false, 'profile view must be safe');
        }

        const createOp = 'e2e-mcp-op-create';
        const profileId = 'p-real-mcp-e2e';
        const profileName = 'Real MCP Profile';
        const createPrepared = await mcpTool(rawToken, 'prepare_create_profile', {
          operation_id: createOp, name: profileName, protocol: 'awg', route: 'Direct', profile_id: profileId,
        });
        assert.equal(createPrepared.data.status, 'pending');
        assert.equal(createPrepared.data.operation_id, createOp);
        assert.equal(createPrepared.data.tool, 'prepare_create_profile');
        assert.ok(createPrepared.data.action_id);
        assert.match(createPrepared.data.summary, /Real MCP Profile/);
        assert.equal(createPrepared.text.includes(rawToken), false, 'prepare_create_profile must not leak raw token');

        const pendingCreateRes = await httpsRequest({ port: stack.port, path: '/admin/v1/mcp/confirmations/pending', certDir: stack.certDir });
        assert.equal(pendingCreateRes.status, 200, `pending confirmations HTTP ${pendingCreateRes.status}: ${pendingCreateRes.body}`);
        const pendingCreateBody = JSON.parse(pendingCreateRes.body);
        assert.ok(Array.isArray(pendingCreateBody.confirmations));
        const createConfirmation = pendingCreateBody.confirmations.find((item) => item.id === createPrepared.data.action_id);
        assert.ok(createConfirmation, 'operator pending list includes prepared create confirmation');
        assert.equal(createConfirmation.tool, 'prepare_create_profile');
        assert.equal(createConfirmation.telegram_user_id, USER.telegramId);
        assert.match(createConfirmation.summary, /Real MCP Profile/);
        assert.deepEqual(Object.keys(createConfirmation).sort(), ['created_at', 'expires_at', 'id', 'summary', 'telegram_user_id', 'tool']);
        assert.equal(pendingCreateRes.body.includes(rawToken), false, 'pending confirmation must not leak raw token');
        assert.equal(pendingCreateRes.body.includes('config_base64'), false, 'pending confirmation must not include config');

        const notifiedCreateRes = await httpsRequest({
          port: stack.port, path: `/admin/v1/mcp/confirmations/${encodeURIComponent(createPrepared.data.action_id)}/notified`,
          method: 'POST', certDir: stack.certDir,
        });
        assert.equal(notifiedCreateRes.status, 204, `notified HTTP ${notifiedCreateRes.status}: ${notifiedCreateRes.body}`);
        const createDecisionRes = await httpsRequest({
          port: stack.port, path: `/admin/v1/mcp/confirmations/${encodeURIComponent(createPrepared.data.action_id)}/decision`,
          method: 'POST', certDir: stack.certDir, contentType: 'application/json',
          body: JSON.stringify({ decision: 'approve', telegram_user_id: USER.telegramId }),
        });
        assert.equal(createDecisionRes.status, 200, `create decision HTTP ${createDecisionRes.status}: ${createDecisionRes.body}`);
        const createDecision = JSON.parse(createDecisionRes.body);
        assert.equal(createDecision.operation_id, createOp);
        assert.ok(['accepted', 'applied'].includes(createDecision.status), `create decision status ${createDecision.status}`);
        assert.equal(createDecisionRes.body.includes(rawToken), false, 'create decision must not leak raw token');

        const createOpResult = await pollOperationApi(lkPage, NODE_ORIGIN, createOp, 20000);
        assert.equal(createOpResult.body?.status, 'Applied', `MCP create operation status ${createOpResult.body?.status}`);
        const createSummary = await mcpTool(rawToken, 'get_operation', { operation_id: createOp });
        assert.equal(createSummary.data.operation_id, createOp);
        assert.equal(createSummary.data.status, 'Applied');
        assert.equal(createSummary.data.profile_id, profileId);
        assert.equal(createSummary.text.includes('avari://synthetic'), false, 'get_operation must not expose config');

        const profilesAfterCreate = await mcpTool(rawToken, 'list_profiles');
        const createdProfile = profilesAfterCreate.data.profiles?.find((item) => item.id === profileId);
        assert.ok(createdProfile, `MCP list_profiles includes ${profileId}`);
        assert.equal(createdProfile.name, profileName);
        assert.equal(createdProfile.status, 'Applied');
        assert.equal(createdProfile.protocol, 'awg');
        assert.equal(createdProfile.user_id, USER.actorId);

        const exportOp = 'e2e-mcp-op-export';
        const exportPrepared = await mcpTool(rawToken, 'prepare_export_profile', { profile_id: profileId, operation_id: exportOp });
        assert.equal(exportPrepared.data.status, 'pending');
        assert.equal(exportPrepared.data.operation_id, exportOp);
        assert.equal(exportPrepared.data.tool, 'prepare_export_profile');
        assert.ok(exportPrepared.data.action_id);
        assert.match(exportPrepared.data.summary, /Real MCP Profile/);
        assert.equal(exportPrepared.text.includes('config_base64'), false, 'prepare_export_profile must not return config');
        assert.equal(exportPrepared.text.includes('avari://'), false, 'prepare_export_profile must not return a connection link');

        const pendingExportRes = await httpsRequest({ port: stack.port, path: '/admin/v1/mcp/confirmations/pending', certDir: stack.certDir });
        assert.equal(pendingExportRes.status, 200, `pending export confirmations HTTP ${pendingExportRes.status}: ${pendingExportRes.body}`);
        const pendingExportBody = JSON.parse(pendingExportRes.body);
        const exportConfirmation = pendingExportBody.confirmations.find((item) => item.id === exportPrepared.data.action_id);
        assert.ok(exportConfirmation, 'operator pending list includes prepared export confirmation');
        assert.equal(exportConfirmation.tool, 'prepare_export_profile');
        assert.equal(exportConfirmation.telegram_user_id, USER.telegramId);
        assert.match(exportConfirmation.summary, /Real MCP Profile/);
        assert.deepEqual(Object.keys(exportConfirmation).sort(), ['created_at', 'expires_at', 'id', 'summary', 'telegram_user_id', 'tool']);
        assert.equal(pendingExportRes.body.includes(rawToken), false, 'pending export confirmation must not leak raw token');
        assert.equal(pendingExportRes.body.includes('config_base64'), false, 'pending export confirmation must not include config');

        const notifiedExportRes = await httpsRequest({
          port: stack.port, path: `/admin/v1/mcp/confirmations/${encodeURIComponent(exportPrepared.data.action_id)}/notified`,
          method: 'POST', certDir: stack.certDir,
        });
        assert.equal(notifiedExportRes.status, 204, `export notified HTTP ${notifiedExportRes.status}: ${notifiedExportRes.body}`);
        const exportDecisionRes = await httpsRequest({
          port: stack.port, path: `/admin/v1/mcp/confirmations/${encodeURIComponent(exportPrepared.data.action_id)}/decision`,
          method: 'POST', certDir: stack.certDir, contentType: 'application/json',
          body: JSON.stringify({ decision: 'approve', telegram_user_id: USER.telegramId }),
        });
        assert.equal(exportDecisionRes.status, 200, `export decision HTTP ${exportDecisionRes.status}: ${exportDecisionRes.body}`);
        const exportDecision = JSON.parse(exportDecisionRes.body);
        assert.equal(exportDecision.operation_id, exportOp);
        assert.equal(exportDecision.status, 'applied');
        assert.equal(exportDecision.result?.status, 'Applied');
        assert.equal(exportDecision.result?.operation_id, exportOp);
        const artifact = exportDecision.artifact;
        assert.ok(artifact && typeof artifact.config_base64 === 'string' && artifact.config_base64.length > 0, 'decision returns export artifact');
        const configBytes = Buffer.from(artifact.config_base64, 'base64');
        assert.ok(configBytes.length > 0 && configBytes.length <= 12000, `config bytes ${configBytes.length}`);
        assert.equal(configBytes.length, artifact.size);
        assert.equal(crypto.createHash('sha256').update(configBytes).digest('hex'), artifact.sha256);
        const configText = configBytes.toString('utf8');
        assert.equal(artifact.qr_available, true, 'synthetic config must produce QR');
        assert.ok(typeof artifact.qr_png_base64 === 'string' && artifact.qr_png_base64.length > 0, 'QR PNG base64 present');
        const qrBytes = Buffer.from(artifact.qr_png_base64, 'base64');
        assert.deepEqual([...qrBytes.subarray(0, 8)], [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a], 'QR PNG magic bytes');

        const artifactId = exportDecision.result?.artifact_id;
        assert.ok(artifactId, 'export result has artifact_id');
        const decisionWithoutArtifact = JSON.stringify({
          action_id: exportDecision.action_id, operation_id: exportDecision.operation_id,
          status: exportDecision.status, result: exportDecision.result, artifact_meta: {
            filename: artifact.filename, size: artifact.size, sha256: artifact.sha256, qr_available: artifact.qr_available,
          },
        });
        for (const [label, text] of [['prepare export', exportPrepared.text], ['decision result', decisionWithoutArtifact], ['pending confirmation', pendingExportRes.body]]) {
          assert.equal(text.includes(artifact.config_base64), false, `${label} must not include config base64`);
          assert.equal(text.includes(configText), false, `${label} must not include plaintext config`);
          assert.equal(text.includes('avari://synthetic'), false, `${label} must not include connection link`);
          assert.equal(text.includes('vless://'), false, `${label} must not include VLESS link`);
        }

        const resourceUri = `avari://exports/${artifactId}`;
        const resourcesList = await mcpRpc(rawToken, 'resources/list', {});
        assert.equal(resourcesList.status, 200, `resources/list HTTP ${resourcesList.status}: ${resourcesList.body}`);
        assert.ok(Array.isArray(resourcesList.json?.result?.resources));
        assert.ok(resourcesList.json.result.resources.some((resource) => resource.uri === resourceUri), 'resources/list includes export artifact');
        const resourceRead = await mcpRpc(rawToken, 'resources/read', { uri: resourceUri });
        assert.equal(resourceRead.status, 200, `resources/read HTTP ${resourceRead.status}: ${resourceRead.body}`);
        const contents = resourceRead.json?.result?.contents;
        assert.ok(Array.isArray(contents) && contents.length >= 1, 'resources/read returns contents');
        const fileContent = contents.find((item) => item.uri === resourceUri);
        assert.ok(fileContent, 'resources/read returns config entry');
        assert.equal(fileContent.mimeType, 'application/octet-stream');
        assert.equal(fileContent.blob, artifact.config_base64);
        const qrContent = contents.find((item) => item.uri === `${resourceUri}#qr`);
        assert.ok(qrContent, 'resources/read returns QR entry');
        assert.equal(qrContent.mimeType, 'image/png');
        assert.equal(qrContent.blob, artifact.qr_png_base64);
        const resourceReadAgain = await mcpRpc(rawToken, 'resources/read', { uri: resourceUri });
        assert.equal(resourceReadAgain.status, 200);
        assert.equal(resourceReadAgain.json?.result, undefined, 'second resources/read must not return content');
        assert.equal(resourceReadAgain.json?.error?.code, -32002, 'second resources/read returns resource not found');

        let auditCounts = { create: 0, export: 0 };
        const auditCtx = await browser.newContext({ viewport: { width: 1440, height: 960 }, ignoreHTTPSErrors: true });
        try {
          const auditPage = await auditCtx.newPage();
          await auditPage.goto(`${FRONTEND_ORIGIN}/admin/`);
          await auditPage.waitForSelector('[data-testid="login-screen"]');
          await auditPage.fill('#login-name', ADMIN.login);
          await auditPage.fill('#login-password', ADMIN.password);
          await auditPage.click('[data-testid="login-submit"]');
          await auditPage.waitForSelector('.ad-shell', { timeout: 15000 });
          const auditCreate = await fetchNodeJson(auditPage, NODE_ORIGIN, `/api/v1/audit?operation_id=${encodeURIComponent(createOp)}`);
          assert.equal(auditCreate.status, 200, `create audit HTTP ${auditCreate.status}: ${auditCreate.text}`);
          assert.ok(Array.isArray(auditCreate.body?.entries) && auditCreate.body.entries.length > 0, 'create operation audit entries');
          const auditExport = await fetchNodeJson(auditPage, NODE_ORIGIN, `/api/v1/audit?operation_id=${encodeURIComponent(exportOp)}`);
          assert.equal(auditExport.status, 200, `export audit HTTP ${auditExport.status}: ${auditExport.text}`);
          // MCP export confirmation produces a one-time artifact without a
          // domain operation row; the operation-scoped audit slice may be
          // empty. Its auth audit (`mcp_export_artifact`) is covered by
          // backend HTTP tests and never contains config bytes.
          assert.ok(Array.isArray(auditExport.body?.entries), 'export audit response shape');
          auditCounts = { create: auditCreate.body.entries.length, export: auditExport.body.entries.length };
          for (const [label, text] of [['create audit', auditCreate.text], ['export audit', auditExport.text]]) {
            assert.equal(text.includes(rawToken), false, `${label} must not include raw token`);
            assert.equal(text.includes(artifact.config_base64), false, `${label} must not include config base64`);
            assert.equal(text.includes(configText), false, `${label} must not include plaintext config`);
            assert.equal(text.includes('avari://synthetic'), false, `${label} must not include connection link`);
            assert.equal(text.includes('vless://'), false, `${label} must not include VLESS link`);
          }
        } finally {
          await auditCtx.close();
        }

        await lkPage.locator(`[data-testid="mcp-token-revoke-${tokenId}"]`).click();
        await lkPage.waitForSelector(`[data-testid="mcp-token-${tokenId}"][data-status="revoked"]`, { timeout: 10000 });
        const revokedRow = lkPage.locator(`[data-testid="mcp-token-${tokenId}"]`);
        assert.match(await revokedRow.innerText(), /Отозван/);
        assert.equal(await revokedRow.locator(`[data-testid="mcp-token-revoke-${tokenId}"]`).count(), 0, 'revoked token must not offer revoke');
        assert.equal(await lkPage.locator('[data-testid="mcp-token-created"]').count(), 0, 'revoking created token clears one-time panel');
        const tokenList = await fetchNodeJson(lkPage, NODE_ORIGIN, '/api/v1/self/mcp/tokens');
        assert.equal(tokenList.status, 200);
        const tokenView = tokenList.body.tokens?.find((item) => item.id === tokenId);
        assert.ok(tokenView && tokenView.revoked_at && tokenView.active === false, 'revoked token metadata persisted');
        const revokedCall = await mcpRpc(rawToken, 'initialize', {});
        assert.equal(revokedCall.status, 401, `revoked token HTTP ${revokedCall.status}: ${revokedCall.body}`);
        assert.equal(revokedCall.json?.error?.code, 'unauthenticated');
        const storedAfterRevoke = await lkPage.evaluate(() => JSON.stringify({ local: { ...localStorage }, session: { ...sessionStorage } }));
        assert.equal(storedAfterRevoke.includes(rawToken), false, 'raw MCP token must never enter browser storage');
        await screenshot(lkPage, entry, 'real-web-lk-mcp-revoked');
        entry.evidence.push({
          tokenId, tokenName, createOperationId: createOp, profileId, profileName,
          createActionId: createPrepared.data.action_id, createDecisionStatus: createDecision.status,
          exportOperationId: exportOp, exportActionId: exportPrepared.data.action_id,
          artifactId, artifactSize: artifact.size, qrAvailable: artifact.qr_available,
          resourceReadOnce: true, revokedStatus: revokedCall.status, mcpRpcCount: rpcSeq, auditCounts,
        });
      });

      await runner.run('P10-A11Y-REAL-LK', 'Web ЛК реальный API: доступность/консоль, архитектура и ключи', async (entry) => {
        assert.equal(lkErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `Web LK console errors: ${lkErrors.join('; ')}`);
        await lkPage.locator('.lk-sidebar .av-nav a[href="#architecture"]').click();
        await lkPage.waitForSelector('#lk-architecture-title');
        await lkPage.waitForSelector('[data-testid="lk-architecture"]');
        const architectureText = await lkPage.locator('[data-testid="lk-architecture"]').innerText();
        assert.match(architectureText, /node-a/);
        assert.match(architectureText, /Доступен/);
        assert.doesNotMatch(architectureText, /address|hidden\.lab\.invalid/i);
        await auditPage(lkPage, entry, 'real-web-lk-architecture');
        await lkPage.locator('.lk-sidebar .av-nav a[href="#keys"]').click();
        await lkPage.waitForSelector('#lk-keys-title');
        await auditPage(lkPage, entry, 'real-web-lk-keys');
      });
      await runner.run('P10-REAL-12', 'Биллинг реальный API: реквизиты admin → статус/реквизиты user → pending → confirm/reject → история/аудит/повтор/чужой 403/XSS', async (entry) => {
        const billingAdminCtx = await browser.newContext({ viewport: { width: 1440, height: 960 }, ignoreHTTPSErrors: true });
        const billingAdminPage = await billingAdminCtx.newPage();
        const billingAdminErrors = [];
        billingAdminPage.on('pageerror', (error) => billingAdminErrors.push(`pageerror: ${error.message}`));
        billingAdminPage.on('console', (message) => {
          if (message.type() === 'error' && !message.text().includes('Failed to load resource')) billingAdminErrors.push(`console: ${message.text()}`);
        });
        try {
          await billingAdminPage.goto(`${FRONTEND_ORIGIN}/admin/`);
          await billingAdminPage.waitForSelector('[data-testid="login-screen"]');
          await billingAdminPage.fill('#login-name', ADMIN.login);
          await billingAdminPage.fill('#login-password', ADMIN.password);
          await billingAdminPage.click('[data-testid="login-submit"]');
          await billingAdminPage.waitForSelector('.ad-shell', { timeout: 15000 });

          // Admin configures requisites/pricing through the real session command (critical grant + fresh trust).
          await billingAdminPage.locator('.ad-nav a[href="#billing"]').click();
          await billingAdminPage.waitForSelector('#billing-title');
          await billingAdminPage.locator('#billing-config-phone').fill('+7 (919) 000-00-01');
          await billingAdminPage.locator('#billing-config-bank').fill('Т-Банк');
          await billingAdminPage.locator('#billing-config-amount').fill('250');
          await billingAdminPage.locator('#billing-config-period').fill('30');
          await billingAdminPage.locator('#billing-config-note').fill('Переведите сумму и отправьте подтверждение');
          await billingAdminPage.getByRole('button', { name: 'Сохранить настройки' }).click();
          const configDialog = billingAdminPage.locator('[data-testid="confirm-dialog"]');
          await configDialog.waitFor();
          await configDialog.locator('[data-testid="confirm-action"]').click();
          await billingAdminPage.waitForSelector('[data-testid="result-notice"]');
          await billingAdminPage.waitForFunction(() => document.querySelector('#billing-config-phone')?.value === '+7 (919) 000-00-01', null, { timeout: 10000 });
          const configured = await fetchNodeJson(billingAdminPage, NODE_ORIGIN, '/api/v1/billing');
          assert.equal(configured.status, 200);
          assert.equal(configured.body.settings.recommended_amount_kopecks, 25000);
          assert.equal(configured.body.settings.period_days, 30);
          assert.equal(configured.body.settings.requisites.sbp_phone, '+7 (919) 000-00-01');
          assert.equal(configured.body.settings.requisites.sbp_bank, 'Т-Банк');

          // User sees own status/requisites and empty history.
          await lkPage.locator('.lk-sidebar .av-nav a[href="#billing"]').click();
          await lkPage.waitForSelector('#lk-billing-title');
          await lkPage.waitForSelector('[data-testid="lk-billing-due"]');
          await lkPage.waitForSelector('[data-testid="lk-billing-balance"]');
          const balanceText = await lkPage.locator('[data-testid="lk-billing-balance"]').innerText();
          assert.match(balanceText, /К оплате 250,00 ₽/);
          const lkInitial = await fetchNodeJson(lkPage, NODE_ORIGIN, '/api/v1/self/billing');
          assert.equal(lkInitial.status, 200);
          assert.equal(lkInitial.body.status, 'due');
          assert.equal(lkInitial.body.actor_id, USER.actorId);
          assert.equal(lkInitial.body.recommended_amount_kopecks, 25000);
          assert.equal(lkInitial.body.requisites.sbp_phone, '+7 (919) 000-00-01');
          assert.deepEqual(lkInitial.body.history, []);
          await openDetails(lkPage, 'lk-billing-details');
          const lkBillingText = await lkPage.locator('.lk-feed').innerText();
          assert.match(lkBillingText, /250,00 ₽/);
          assert.match(lkBillingText, /\+7 \(919\) 000-00-01/);
          assert.match(lkBillingText, /Т-Банк/);
          assert.match(lkBillingText, /Платежей пока нет/);

          // Snooze reminder.
          await lkPage.getByRole('button', { name: 'Отложить напоминание на 3 дня' }).click();
          await lkPage.waitForSelector('[data-testid="lk-billing-snoozed"]');
          const snoozed = await fetchNodeJson(lkPage, NODE_ORIGIN, '/api/v1/self/billing');
          assert.equal(snoozed.body.status, 'snoozed');
          assert.ok(snoozed.body.snoozed_until);

          // User submits payment confirmation -> pending.
          await lkPage.locator('#lk-billing-amount').fill('250');
          await lkPage.locator('#lk-billing-note').fill('<script>window.__avariXss=1</script> перевод');
          await lkPage.getByRole('button', { name: 'Отправить подтверждение оплаты' }).click();
          await lkPage.waitForSelector('[data-testid="lk-billing-pending"]');
          await openDetails(lkPage, 'lk-billing-details');
          await lkPage.waitForFunction(() => document.body.innerText.includes('<script>window.__avariXss=1</script> перевод'), null, { timeout: 8000 });
          const pendingBody = await lkPage.locator('.lk-feed').innerText();
          assert.match(pendingBody, /Оплата|На проверке/);
          assert.equal(await lkPage.evaluate(() => typeof window.__avariXss), 'undefined', 'note is not executed as HTML');
          assert.equal(await lkPage.evaluate(() => document.querySelectorAll('.lk-feed script').length), 0, 'no injected script nodes');
          const afterPending = await fetchNodeJson(lkPage, NODE_ORIGIN, '/api/v1/self/billing');
          assert.equal(afterPending.status, 200);
          assert.equal(afterPending.body.status, 'pending');
          assert.equal(afterPending.body.history.length, 1);
          const pendingPayment = afterPending.body.history[0];
          assert.equal(pendingPayment.status, 'pending');
          assert.equal(pendingPayment.amount_kopecks, 25000);
          assert.equal(pendingPayment.note, '<script>window.__avariXss=1</script> перевод');
          assert.equal(pendingPayment.actor_id, USER.actorId);
          assert.equal(pendingPayment.owner_id, NODE_ID);

          // Repeat exact session command body -> 200 Applied same payment; different payload under same operation -> 409.
          const storedOps = await readStoredOperations(lkPage);
          const payOp = storedOps.find((item) => item.action === 'self:billing:pay');
          assert.ok(payOp?.request?.body, 'billing request saved with stable OperationID');
          const sendBody = async (page, body) => page.evaluate(async ({ nodeOrigin, body }) => {
            const raw = sessionStorage.getItem('avari-session.auth.v1.lab');
            const csrf = raw ? JSON.parse(raw).csrfToken : '';
            const response = await fetch(`${nodeOrigin}/api/v1/session/commands`, {
              method: 'POST', credentials: 'include',
              headers: { 'Content-Type': 'application/json', 'X-Avari-CSRF': csrf },
              body: JSON.stringify(body),
            });
            return { status: response.status, body: await response.json().catch(() => null) };
          }, { nodeOrigin: NODE_ORIGIN, body });
          const replay = await sendBody(lkPage, payOp.request.body);
          assert.equal(replay.status, 200, `replay status ${replay.status} ${JSON.stringify(replay.body)}`);
          assert.equal(replay.body?.status, 'Applied');
          assert.equal(replay.body?.payment_id, pendingPayment.id);
          const afterReplay = await fetchNodeJson(lkPage, NODE_ORIGIN, '/api/v1/self/billing');
          assert.equal(afterReplay.body.history.length, 1, 'idempotent replay created no duplicate payment');
          const alteredBody = JSON.parse(JSON.stringify(payOp.request.body));
          alteredBody.payload.amount_kopecks = 25100;
          alteredBody.command.payload_sha256 = sha256Hex(JSON.stringify(alteredBody.payload));
          const conflict = await sendBody(lkPage, alteredBody);
          assert.equal(conflict.status, 409, `conflict status ${conflict.status} ${JSON.stringify(conflict.body)}`);

          // Admin confirms the pending payment.
          await billingAdminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
          await billingAdminPage.waitForSelector(`[data-testid="billing-payment-${pendingPayment.id}"]`, { timeout: 10000 });
          const pendingRow = billingAdminPage.locator(`[data-testid="billing-payment-${pendingPayment.id}"]`);
          assert.match(await pendingRow.innerText(), /user-main/);
          await pendingRow.getByRole('button', { name: 'Подтвердить' }).click();
          const confirmDialog = billingAdminPage.locator('[data-testid="confirm-dialog"]');
          await confirmDialog.waitFor();
          await confirmDialog.locator('[data-testid="confirm-action"]').click();
          await billingAdminPage.waitForSelector(`[data-testid="billing-history-${pendingPayment.id}"]`, { timeout: 10000 });
          assert.match(await billingAdminPage.locator(`[data-testid="billing-history-${pendingPayment.id}"]`).innerText(), /Подтверждён/);

          // User sees paid status, 30 days remaining and confirmed history.
          await lkPage.getByRole('button', { name: 'Обновить', exact: true }).click();
          await lkPage.waitForSelector('[data-testid="lk-billing-paid"]');
          const paidStatus = await fetchNodeJson(lkPage, NODE_ORIGIN, '/api/v1/self/billing');
          assert.equal(paidStatus.body.status, 'paid');
          assert.equal(paidStatus.body.is_due, false);
          assert.equal(paidStatus.body.days_remaining, 30);
          assert.equal(paidStatus.body.history[0].status, 'confirmed');
          assert.ok(paidStatus.body.history[0].period_start && paidStatus.body.history[0].period_end);
          assert.equal(paidStatus.body.snoozed_until, null);

          // User submits a second payment; admin rejects with reason.
          await lkPage.locator('#lk-billing-amount').fill('100');
          await lkPage.locator('#lk-billing-note').fill('ошибочный перевод');
          await lkPage.getByRole('button', { name: 'Отправить подтверждение оплаты' }).click();
          await lkPage.waitForSelector('[data-testid="lk-billing-pending"]');
          const afterSecondPending = await fetchNodeJson(lkPage, NODE_ORIGIN, '/api/v1/self/billing');
          const rejectPayment = afterSecondPending.body.history[0];
          assert.equal(rejectPayment.status, 'pending');
          assert.equal(rejectPayment.amount_kopecks, 10000);
          await billingAdminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
          await billingAdminPage.waitForSelector(`[data-testid="billing-payment-${rejectPayment.id}"]`, { timeout: 10000 });
          const rejectRow = billingAdminPage.locator(`[data-testid="billing-payment-${rejectPayment.id}"]`);
          await rejectRow.getByRole('button', { name: 'Отклонить' }).click();
          const rejectDialog = billingAdminPage.locator('[data-testid="confirm-dialog"]');
          await rejectDialog.waitFor();
          await rejectDialog.locator(`#billing-reject-reason-${rejectPayment.id}`).fill('Не найден перевод');
          await rejectDialog.locator('[data-testid="confirm-action"]').click();
          await billingAdminPage.waitForSelector(`[data-testid="billing-history-${rejectPayment.id}"]`, { timeout: 10000 });
          assert.match(await billingAdminPage.locator(`[data-testid="billing-history-${rejectPayment.id}"]`).innerText(), /Не найден перевод/);
          await lkPage.getByRole('button', { name: 'Обновить', exact: true }).click();
          await lkPage.waitForSelector(`[data-testid="lk-payment-reason-${rejectPayment.id}"]`, { timeout: 10000 });
          const afterReject = await fetchNodeJson(lkPage, NODE_ORIGIN, '/api/v1/self/billing');
          assert.equal(afterReject.body.status, 'paid', 'rejected payment does not revoke confirmed period');
          assert.equal(afterReject.body.history[0].status, 'rejected');
          assert.equal(afterReject.body.history[0].rejection_reason, 'Не найден перевод');
          assert.match(await lkPage.locator('.lk-feed').innerText(), /Не найден перевод/);

          // Admin manual payment (critical billing:adjust) for another actor, then user foreign 403 checks.
          await billingAdminPage.locator('#billing-manual-actor').fill(ADMIN.actorId);
          await billingAdminPage.locator('#billing-manual-amount').fill('100');
          await billingAdminPage.locator('#billing-manual-note').fill('ручная запись');
          await billingAdminPage.getByRole('button', { name: 'Записать платёж' }).click();
          const manualDialog = billingAdminPage.locator('[data-testid="confirm-dialog"]');
          await manualDialog.waitFor();
          await manualDialog.locator('[data-testid="confirm-action"]').click();
          await billingAdminPage.waitForSelector('[data-testid="result-notice"]');
          let manualPayment = null;
          for (let i = 0; i < 20 && !manualPayment; i += 1) {
            const overview = await fetchNodeJson(billingAdminPage, NODE_ORIGIN, '/api/v1/billing');
            manualPayment = overview.body.payments.find((payment) => payment.source === 'admin' && payment.actor_id === ADMIN.actorId) ?? null;
            if (!manualPayment) await billingAdminPage.waitForTimeout(150);
          }
          assert.ok(manualPayment, 'manual admin payment recorded');
          assert.equal(manualPayment.amount_kopecks, 10000);
          assert.equal(manualPayment.status, 'confirmed');

          const userForeign = await lkPage.evaluate(async ({ nodeOrigin, foreignId, ownId }) => {
            const get = async (path) => {
              const response = await fetch(`${nodeOrigin}${path}`, { credentials: 'include' });
              return { status: response.status, body: await response.json().catch(() => null) };
            };
            return {
              foreignPayment: await get(`/api/v1/billing/payments/${foreignId}`),
              ownPayment: await get(`/api/v1/billing/payments/${ownId}`),
              adminOverview: await get('/api/v1/billing'),
              adminAudit: await get('/api/v1/billing/audit'),
            };
          }, { nodeOrigin: NODE_ORIGIN, foreignId: manualPayment.id, ownId: pendingPayment.id });
          assert.equal(userForeign.foreignPayment.status, 403);
          assert.equal(userForeign.ownPayment.status, 200);
          assert.equal(userForeign.ownPayment.body.id, pendingPayment.id);
          assert.equal(userForeign.adminOverview.status, 403);
          assert.equal(userForeign.adminAudit.status, 403);

          // Admin audit endpoint contains action trail without notes/CSRF tokens.
          const auditRes = await fetchNodeJson(billingAdminPage, NODE_ORIGIN, '/api/v1/billing/audit');
          assert.equal(auditRes.status, 200);
          const auditActions = new Set(auditRes.body.entries.map((item) => item.action));
          for (const action of ['settings_updated', 'payment_submitted', 'payment_confirmed', 'payment_rejected', 'payment_recorded_admin']) {
            assert.equal(auditActions.has(action), true, `audit missing ${action}`);
          }
          const sessionInfo = await readBrowserSessionInfo(lkPage);
          const auditRaw = JSON.stringify(auditRes.body);
          for (const secret of [sessionInfo.csrf ?? '', '<script>', 'ошибочный перевод', 'ручная запись']) {
            if (secret) assert.equal(auditRaw.includes(secret), false, `billing audit leaked ${secret}`);
          }

          // Accessibility checks on both real billing views.
          await auditPage(lkPage, entry, 'real-web-lk-billing');
          await auditPage(billingAdminPage, entry, 'real-admin-billing');
          await screenshot(lkPage, entry, 'real-web-lk-billing');
          await screenshot(billingAdminPage, entry, 'real-admin-billing');
          assert.equal(lkErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `Web LK billing console errors: ${lkErrors.join('; ')}`);
          assert.equal(billingAdminErrors.length, 0, `Admin billing console errors: ${billingAdminErrors.join('; ')}`);
          entry.evidence.push({
            configured: { recommended_amount_kopecks: 25000, period_days: 30, sbp_phone: '+7 (919) 000-00-01' },
            pendingPaymentId: pendingPayment.id,
            replayStatus: replay.status,
            conflictStatus: conflict.status,
            rejectedPaymentId: rejectPayment.id,
            rejectionReason: 'Не найден перевод',
            manualPaymentId: manualPayment.id,
            foreignPaymentStatus: userForeign.foreignPayment.status,
            ownPaymentStatus: userForeign.ownPayment.status,
            userAdminOverviewStatus: userForeign.adminOverview.status,
            auditActions: [...auditActions],
            auditNoSecrets: true,
            xssRenderedAsText: true,
          });
        } finally {
          await billingAdminCtx.close();
        }
      });
      await lkContext.close();

      // ============================== TMA ==============================
      const tmaContext = await browser.newContext({ viewport: { width: 390, height: 844 }, ignoreHTTPSErrors: true });
      await tmaContext.route('https://telegram.org/**', (route) => route.fulfill({ status: 200, contentType: 'application/javascript', body: '/* isolated test stub */' }));
      const tmaPage = await tmaContext.newPage();
      let tmaErrors = [];

      await runner.run('P10-REAL-06', 'TMA через реальный API: Telegram initData (Ed25519), свои профили, создание → Applied, Owner export', async (entry) => {
        tmaErrors = attachPageDiagnostics(tmaPage, entry, 'tma');
        const initData = makeTmaInitData(stack.tmaPrivateKey, {
          auth_date: String(Math.floor(Date.now() / 1000)),
          query_id: `real-tma-${Date.now()}`,
          user: JSON.stringify({ id: USER.telegramId, username: 'tma-user' }),
        });
        await tmaPage.addInitScript((rawInitData) => {
          Object.defineProperty(window, 'Telegram', {
            configurable: true,
            value: { WebApp: { initData: rawInitData, colorScheme: 'dark', ready() {}, expand() {}, disableVerticalSwipes() {} } },
          });
        }, initData);
        await tmaPage.goto(`${FRONTEND_ORIGIN}/tma/`);
        await tmaPage.waitForSelector('[data-testid="tma-profiles"]', { timeout: 15000 });
        await tmaPage.waitForSelector('.tma-api');
        assert.match(await tmaPage.locator('.tma-api').innerText(), /node-a/);
        const tabItems = await tmaPage.locator('.tma-tabbar a').evaluateAll((links) => links.map((link) => link.getAttribute('href')));
        assert.deepEqual(tabItems, ['#profiles', '#monitor', '#billing']);
        await tmaPage.waitForFunction(() => document.body.innerText.includes('Real LK Key'), null, { timeout: 10000 });
        const profilesText = await tmaPage.locator('.tma-shell').innerText();
        assert.match(profilesText, /Real LK Key/);
        assert.doesNotMatch(profilesText, /Real Admin Profile/);
        await tmaPage.locator('[data-testid="tma-create-key"]').click();
        const dialog = tmaPage.getByTestId('create-key-sheet');
        await dialog.waitFor();
        await dialog.locator('[data-testid="create-key-name"]').fill('Real TMA Key');
        await waitForCreateServer(tmaPage, '#tma-create-server');
        assert.equal(await dialog.locator('[data-testid="create-key-server"]').inputValue(), 'node-a', 'real TMA availability auto-selects local node');
        const realTmaAutoName = await dialog.locator('[data-testid="create-key-auto-name"]').inputValue();
        assert.match(realTmaAutoName, /· Прямой · AmneziaWG · node-a/, `real TMA auto name: ${realTmaAutoName}`);
        await dialog.locator('[data-testid="create-key-submit"]').click();
        await tmaPage.waitForSelector('[data-testid="create-key-sheet"]', { state: 'detached', timeout: 10000 });
        const storedAfterCreate = await readStoredOperations(tmaPage);
        const createRecord = storedAfterCreate.find((item) => item.action === 'self:profile:create' && item.title?.includes('Real TMA Key'));
        assert.ok(createRecord?.operationId, 'TMA create operation saved');
        const operationId = createRecord.operationId;
        const tmaProfileId = createRecord.targetId ?? '';
        assert.ok(tmaProfileId.length > 8, 'TMA profile id');
        await waitForProfileCardActive(tmaPage, `tma-profile-${tmaProfileId}`, 30000);
        const storedFinal = (await readStoredOperations(tmaPage)).find((item) => item.operationId === operationId);
        const finalStatus = storedFinal?.status ?? '';
        assert.equal(finalStatus, 'Applied', `TMA create status ${finalStatus}`);
        const article = tmaPage.locator(`[data-testid="tma-profile-${tmaProfileId}"]`);
        await article.waitFor({ timeout: 10000 });
        assert.match(await article.innerText(), /Real TMA Key/);
        const keysText = await tmaPage.locator('.tma-main').innerText();
        assert.match(keysText, /Real TMA Key/);
        assert.match(keysText, /Real LK Key/);
        assert.doesNotMatch(keysText, /Real Admin Profile/);
        await article.getByRole('button', { name: 'Подключиться' }).click();
        await tmaPage.waitForSelector('[data-testid="export-ready"]', { timeout: 10000 });
        const exportText = await tmaPage.locator('[data-testid="config-export-sheet"]').innerText();
        assert.match(exportText, /node-a/);
        await tmaPage.getByRole('dialog').getByRole('button', { name: 'Закрыть' }).last().click();
        await screenshot(tmaPage, entry, 'real-tma');
        entry.evidence.push({ operationId, tmaProfileId, auth: 'Ed25519 Telegram initData verified on Node', exportOwner: 'node-a', autoName: realTmaAutoName });
      });

      await runner.run('P10-REAL-07', 'TMA через реальный API: неверная подпись initData → 403 без downgrade, recovery-экран', async (entry) => {
        const badPage = await tmaContext.newPage();
        attachPageDiagnostics(badPage, entry, 'tma-invalid-initdata');
        const invalidInitData = makeTmaInitData(stack.tmaPrivateKey, {
          auth_date: String(Math.floor(Date.now() / 1000)),
          query_id: `real-tma-bad-${Date.now()}`,
          user: JSON.stringify({ id: USER.telegramId, username: 'tma-user' }),
        }).replace(/signature=[^&]+/, 'signature=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA');
        await badPage.addInitScript((rawInitData) => {
          Object.defineProperty(window, 'Telegram', {
            configurable: true,
            value: { WebApp: { initData: rawInitData, colorScheme: 'dark', ready() {}, expand() {}, disableVerticalSwipes() {} } },
          });
        }, invalidInitData);
        const tmaResponses = [];
        badPage.on('response', (response) => {
          if (response.url().includes('/api/v1/auth/tma')) tmaResponses.push(response.status());
        });
        await badPage.goto(`${FRONTEND_ORIGIN}/tma/`);
        await badPage.waitForSelector('[data-testid="tma-recovery"]', { timeout: 10000 });
        const text = await badPage.locator('[data-testid="tma-recovery"]').innerText();
        assert.match(text, /Telegram initData отклонён|Нужно подтвердить вход/);
        assert.equal(tmaResponses.includes(403), true, `expected 403 from /api/v1/auth/tma, got ${tmaResponses}`);
        entry.evidence.push({ authTmaStatuses: tmaResponses });
        await badPage.close();
      });

      await runner.run('P10-REAL-08', 'Passkey Admin/WebЛК: регистрация, вход и step-up критического действия (Chromium CDP virtual authenticator)', async (entry) => {
        const passkeyContext = await browser.newContext({ viewport: { width: 1440, height: 960 }, ignoreHTTPSErrors: true });
        const passkeyPage = await passkeyContext.newPage();
        const passkeyErrors = attachPageDiagnostics(passkeyPage, entry, 'passkey-admin');
        const passkeyResponses = [];
        passkeyPage.on('response', (response) => {
          if (response.url().includes('/api/v1/auth/passkey')) passkeyResponses.push({ url: new URL(response.url()).pathname, status: response.status() });
        });
        const cdp = await passkeyContext.newCDPSession(passkeyPage);
        await cdp.send('WebAuthn.enable');
        await cdp.send('WebAuthn.addVirtualAuthenticator', {
          options: { protocol: 'ctap2', transport: 'internal', hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true },
        });
        await passkeyPage.goto(`${FRONTEND_ORIGIN}/admin/`);
        await passkeyPage.waitForSelector('[data-testid="login-screen"]');
        await passkeyPage.fill('#login-name', ADMIN.login);
        await passkeyPage.fill('#login-password', ADMIN.password);
        await passkeyPage.click('[data-testid="login-submit"]');
        await passkeyPage.waitForSelector('.ad-shell', { timeout: 15000 });
        await passkeyPage.locator('.ad-nav a[href="#settings"]').click();
        await passkeyPage.waitForSelector('#settings-title');
        await passkeyPage.locator('[data-testid="register-passkey"]').click();
        await passkeyPage.waitForFunction(() => document.body.innerText.includes('Passkey зарегистрирован'), null, { timeout: 10000 });
        const registered = await passkeyPage.evaluate(() => {
          const raw = sessionStorage.getItem('avari-session.auth.v1.lab');
          return raw ? JSON.parse(raw).passkey_enrolled === true : false;
        });
        assert.equal(registered, true, 'passkey enrollment flag in session state');
        // Logout and sign in with passkey as the additional login method.
        await passkeyPage.getByRole('button', { name: 'Выйти' }).click();
        await passkeyPage.waitForSelector('[data-testid="login-screen"]');
        await passkeyPage.fill('#login-name', ADMIN.login);
        await passkeyPage.click('[data-testid="passkey-login"]');
        await passkeyPage.waitForSelector('.ad-shell', { timeout: 15000 });
        // Critical action with passkey step-up: rotate uses critical:rotate grant and fresh checkpoint.
        await passkeyPage.locator('.ad-nav a[href="#profiles"]').click();
        await passkeyPage.waitForSelector('#profiles-title');
        await passkeyPage.waitForSelector(`[data-testid="profile-row-${adminProfileId}"]`);
        const row = passkeyPage.locator(`[data-testid="profile-row-${adminProfileId}"]`);
        await row.getByRole('button', { name: 'Ротация' }).click();
        const confirm = passkeyPage.locator('[data-testid="confirm-dialog"]');
        await confirm.waitFor();
        await confirm.locator('[data-testid="confirm-action"]').click();
        await passkeyPage.waitForSelector('.operation-card:has-text("Ротация credentials")');
        const opCard = passkeyPage.locator('.operation-card', { hasText: 'Ротация credentials' }).first();
        const finalStatus = await pollOperationUi(passkeyPage, opCard, 25000);
        assert.equal(finalStatus, 'Applied', `passkey-confirmed rotate status ${finalStatus}`);
        const adminRotatedView = await passkeyPage.evaluate(async ({ nodeOrigin, id }) => {
          const response = await fetch(`${nodeOrigin}/api/v1/profiles`, { credentials: 'include' });
          const body = await response.json();
          return body.profiles.find((profile) => profile.id === id) ?? null;
        }, { nodeOrigin: NODE_ORIGIN, id: adminProfileId });
        assert.equal(adminRotatedView?.name, 'Real Admin Profile', 'v4: profile name preserved after rotate for admin list');
        assert.equal(adminRotatedView?.route, 'Direct', 'v4: profile route preserved after rotate');
        assert.ok(adminRotatedView?.version >= 2, 'profile version advanced after rotate');

        // v4 regression: rotate a user-owned profile and verify metadata + self list/export.
        assert.ok(lkProfileId.length > 8, 'LK profile id available for rotate regression');
        const lkRow = passkeyPage.locator(`[data-testid="profile-row-${lkProfileId}"]`);
        await lkRow.waitFor({ timeout: 10000 });
        await lkRow.getByRole('button', { name: 'Ротация' }).click();
        const lkConfirm = passkeyPage.locator('[data-testid="confirm-dialog"]');
        await lkConfirm.waitFor();
        await lkConfirm.locator('[data-testid="confirm-action"]').click();
        await passkeyPage.waitForSelector('.operation-card:has-text("Real LK Key")');
        const lkRotateCard = passkeyPage.locator('.operation-card', { hasText: 'Real LK Key' }).first();
        const lkRotateStatus = await pollOperationUi(passkeyPage, lkRotateCard, 25000);
        assert.equal(lkRotateStatus, 'Applied', `passkey-confirmed LK rotate status ${lkRotateStatus}`);
        const lkRotatedView = await passkeyPage.evaluate(async ({ nodeOrigin, id }) => {
          const response = await fetch(`${nodeOrigin}/api/v1/profiles`, { credentials: 'include' });
          const body = await response.json();
          return body.profiles.find((profile) => profile.id === id) ?? null;
        }, { nodeOrigin: NODE_ORIGIN, id: lkProfileId });
        assert.equal(lkRotatedView?.name, 'Real LK Key', 'v4: profile name preserved after rotate');
        assert.equal(lkRotatedView?.user_id, USER.actorId, 'v4: profile user_id preserved after rotate');
        assert.equal(lkRotatedView?.route, 'Direct', 'v4: profile route preserved after rotate');
        assert.equal(lkRotatedView?.server_id, NODE_ID, 'v4: profile server_id preserved after rotate');
        assert.equal(passkeyErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `passkey Admin console errors: ${passkeyErrors.join('; ')}`);
        await screenshot(passkeyPage, entry, 'real-passkey-admin');
        await passkeyContext.close();

        // Web ЛК: register and login with passkey as well.
        const lkPasskeyContext = await browser.newContext({ viewport: { width: 1280, height: 900 }, ignoreHTTPSErrors: true });
        const lkPasskeyPage = await lkPasskeyContext.newPage();
        const lkPasskeyErrors = attachPageDiagnostics(lkPasskeyPage, entry, 'passkey-web-lk');
        const lkPasskeyResponses = [];
        lkPasskeyPage.on('response', (response) => {
          if (response.url().includes('/api/v1/auth/passkey')) lkPasskeyResponses.push({ url: new URL(response.url()).pathname, status: response.status() });
        });
        const lkCdp = await lkPasskeyContext.newCDPSession(lkPasskeyPage);
        await lkCdp.send('WebAuthn.enable');
        await lkCdp.send('WebAuthn.addVirtualAuthenticator', {
          options: { protocol: 'ctap2', transport: 'internal', hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true },
        });
        await lkPasskeyPage.goto(`${FRONTEND_ORIGIN}/lk/`);
        await lkPasskeyPage.waitForSelector('[data-testid="login-screen"]');
        await lkPasskeyPage.fill('#login-name', USER.login);
        await lkPasskeyPage.fill('#login-password', USER.password);
        await lkPasskeyPage.click('[data-testid="login-submit"]');
        await lkPasskeyPage.waitForSelector('[data-lk-shell]', { timeout: 15000 });
        // v4 regression: self list/export still works after the user profile was rotated by admin.
        await lkPasskeyPage.locator('.lk-sidebar .av-nav a[href="#keys"]').click();
        await lkPasskeyPage.waitForSelector('#lk-keys-title');
        const lkCardAfterRotate = lkPasskeyPage.locator(`[data-testid="lk-profile-${lkProfileId}"]`);
        await lkCardAfterRotate.waitFor({ timeout: 10000 });
        assert.match(await lkCardAfterRotate.innerText(), /Real LK Key/);
        await lkCardAfterRotate.getByRole('button', { name: 'Подключиться' }).click();
        await lkPasskeyPage.waitForSelector('[data-testid="export-ready"]', { timeout: 10000 });
        const lkExportAfterRotate = await lkPasskeyPage.locator('[data-testid="config-export-sheet"]').innerText();
        assert.match(lkExportAfterRotate, /node-a/);
        assert.match(lkExportAfterRotate, /Конфигурация готова/);
        await lkPasskeyPage.getByRole('dialog').getByRole('button', { name: 'Закрыть' }).last().click();
        await lkPasskeyPage.locator('.lk-sidebar .av-nav a[href="#settings"]').click();
        await lkPasskeyPage.waitForSelector('#lk-settings-title');
        await openDetails(lkPasskeyPage, 'lk-profile-advanced');
        await lkPasskeyPage.locator('[data-testid="register-passkey"]').click();
        await lkPasskeyPage.waitForFunction(() => document.body.innerText.includes('Passkey зарегистрирован'), null, { timeout: 10000 });
        await lkPasskeyPage.getByRole('button', { name: 'Выйти' }).click();
        await lkPasskeyPage.waitForSelector('[data-testid="login-screen"]');
        await lkPasskeyPage.fill('#login-name', USER.login);
        await lkPasskeyPage.click('[data-testid="passkey-login"]');
        await lkPasskeyPage.waitForSelector('[data-lk-shell]', { timeout: 15000 });
        assert.equal(lkPasskeyErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `passkey WebLK console errors: ${lkPasskeyErrors.join('; ')}`);
        await screenshot(lkPasskeyPage, entry, 'real-passkey-lk');
        await lkPasskeyContext.close();
        entry.evidence.push({ adminPasskeyResponses: passkeyResponses, lkPasskeyResponses, adminRotateStatus: finalStatus, lkRotateStatus, metadataAfterRotate: { admin: adminRotatedView, lk: lkRotatedView }, selfListAndExportAfterRotate: true });
      });

      await runner.run('P10-REAL-13', 'Регистрация v6 → одобрение admin → вход → биллинг v7: права роли user и pending-заявка', async (entry) => {
        const regAdminCtx = await browser.newContext({ viewport: { width: 1280, height: 900 }, ignoreHTTPSErrors: true });
        const regUserCtx = await browser.newContext({ viewport: { width: 1280, height: 900 }, ignoreHTTPSErrors: true });
        const regAdminPage = await regAdminCtx.newPage();
        const regUserPage = await regUserCtx.newPage();
        try {
          await regAdminPage.goto(`${FRONTEND_ORIGIN}/admin/`);
          await regAdminPage.waitForSelector('[data-testid="login-screen"]');
          await regAdminPage.fill('#login-name', ADMIN.login);
          await regAdminPage.fill('#login-password', ADMIN.password);
          await regAdminPage.click('[data-testid="login-submit"]');
          await regAdminPage.waitForSelector('.ad-shell', { timeout: 15000 });

          const newLogin = `new.user.${Date.now()}@lab.invalid`;
          const newPassword = 'synthetic strong pass 2026';
          const displayName = 'New Billing User';
          await regUserPage.goto(`${FRONTEND_ORIGIN}/lk/`);
          await regUserPage.waitForSelector('[data-testid="login-screen"]');
          const register = await regUserPage.evaluate(async ({ nodeOrigin, login, password, name }) => {
            const response = await fetch(`${nodeOrigin}/api/v1/auth/register`, {
              method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ login, password, name }),
            });
            return { status: response.status, body: await response.json().catch(() => null), setCookie: response.headers.get('set-cookie') };
          }, { nodeOrigin: NODE_ORIGIN, login: newLogin, password: newPassword, name: displayName });
          assert.equal(register.status, 202, `register status ${register.status} ${JSON.stringify(register.body)}`);
          assert.equal(register.body?.status, 'Pending');
          assert.equal(register.setCookie, null, 'registration must not issue a session cookie');

          const pendingLogin = await regUserPage.evaluate(async ({ nodeOrigin, login, password }) => {
            const response = await fetch(`${nodeOrigin}/api/v1/auth/password/login`, {
              method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ login, password }),
            });
            return { status: response.status, body: await response.json().catch(() => null) };
          }, { nodeOrigin: NODE_ORIGIN, login: newLogin, password: newPassword });
          assert.equal(pendingLogin.status, 403);
          assert.equal(pendingLogin.body?.error?.code, 'registration_pending');

          const adminRequests = await regAdminPage.evaluate(async (nodeOrigin) => {
            const response = await fetch(`${nodeOrigin}/api/v1/requests`, { credentials: 'include' });
            return { status: response.status, body: await response.json().catch(() => null) };
          }, NODE_ORIGIN);
          assert.equal(adminRequests.status, 200);
          const registration = adminRequests.body.requests.find((item) => item.username === newLogin);
          assert.ok(registration, 'registered request visible to admin');
          assert.equal(registration.status, 'New');
          assert.equal(registration.kind, 'registration');
          assert.equal(registration.requested_role, 'user');
          assert.equal(JSON.stringify(registration).includes(newPassword), false, 'registration list has no password/hash');

          const approvePayload = { decision: 'approve' };
          const approveBody = {
            command: {
              v: 'avari-session-command-v1', cluster: CLUSTER, operation_id: `op-reg-approve-${Date.now()}`,
              actor_id: ADMIN.actorId, role: 'admin', action: 'request:decide',
              owner_id: 'cluster', profile_id: registration.id, expected_version: 0,
              payload_sha256: sha256Hex(JSON.stringify(approvePayload)),
            },
            payload: approvePayload,
          };
          const approve = await regAdminPage.evaluate(async ({ nodeOrigin, body }) => {
            const raw = sessionStorage.getItem('avari-session.auth.v1.lab');
            const csrf = raw ? JSON.parse(raw).csrfToken : '';
            const response = await fetch(`${nodeOrigin}/api/v1/session/commands`, {
              method: 'POST', credentials: 'include',
              headers: { 'Content-Type': 'application/json', 'X-Avari-CSRF': csrf },
              body: JSON.stringify(body),
            });
            return { status: response.status, body: await response.json().catch(() => null) };
          }, { nodeOrigin: NODE_ORIGIN, body: approveBody });
          assert.equal(approve.status, 202, `approve status ${approve.status} ${JSON.stringify(approve.body)}`);
          assert.equal(approve.body?.status, 'Applied');

          const userLogin = await regUserPage.evaluate(async ({ nodeOrigin, login, password }) => {
            const response = await fetch(`${nodeOrigin}/api/v1/auth/password/login`, {
              method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ login, password }),
            });
            return { status: response.status, body: await response.json().catch(() => null) };
          }, { nodeOrigin: NODE_ORIGIN, login: newLogin, password: newPassword });
          assert.equal(userLogin.status, 200, `approved login ${userLogin.status} ${JSON.stringify(userLogin.body)}`);
          assert.equal(userLogin.body?.role, 'user');
          assert.ok(userLogin.body?.csrf_token);
          const userCsrf = userLogin.body.csrf_token;

          const userSession = await regUserPage.evaluate(async (nodeOrigin) => {
            const response = await fetch(`${nodeOrigin}/api/v1/session`, { credentials: 'include' });
            return await response.json();
          }, NODE_ORIGIN);
          for (const action of ['self:profile:read', 'self:profile:create', 'self:profile:export', 'self:limit:read', 'self:balance:read', 'self:billing:pay', 'self:billing:snooze']) {
            assert.ok(Array.isArray(userSession.permissions) && userSession.permissions.includes(action), `approved user missing role permission ${action}`);
          }

          const beforeBilling = await regUserPage.evaluate(async (nodeOrigin) => {
            const response = await fetch(`${nodeOrigin}/api/v1/self/billing`, { credentials: 'include' });
            return { status: response.status, body: await response.json().catch(() => null) };
          }, NODE_ORIGIN);
          assert.equal(beforeBilling.status, 200, `new user self billing ${beforeBilling.status} ${JSON.stringify(beforeBilling.body)}`);
          assert.equal(beforeBilling.body.actor_id, registration.id);
          assert.equal(beforeBilling.body.status, 'due');
          assert.ok(Number.isInteger(beforeBilling.body.recommended_amount_kopecks) && beforeBilling.body.recommended_amount_kopecks > 0);

          const payPayload = { amount_kopecks: beforeBilling.body.recommended_amount_kopecks, note: 'первый взнос после одобрения' };
          const payBody = {
            command: {
              v: 'avari-session-command-v1', cluster: CLUSTER, operation_id: `op-new-user-pay-${Date.now()}`,
              actor_id: registration.id, role: 'user', action: 'self:billing:pay',
              owner_id: NODE_ID, profile_id: '-', expected_version: 0,
              payload_sha256: sha256Hex(JSON.stringify(payPayload)),
            },
            payload: payPayload,
          };
          const pay = await regUserPage.evaluate(async ({ nodeOrigin, body, csrf }) => {
            const response = await fetch(`${nodeOrigin}/api/v1/session/commands`, {
              method: 'POST', credentials: 'include',
              headers: { 'Content-Type': 'application/json', 'X-Avari-CSRF': csrf },
              body: JSON.stringify(body),
            });
            return { status: response.status, body: await response.json().catch(() => null) };
          }, { nodeOrigin: NODE_ORIGIN, body: payBody, csrf: userCsrf });
          assert.equal(pay.status, 200, `new user pay ${pay.status} ${JSON.stringify(pay.body)}`);
          assert.equal(pay.body?.status, 'Applied');
          const afterPay = await regUserPage.evaluate(async (nodeOrigin) => {
            const response = await fetch(`${nodeOrigin}/api/v1/self/billing`, { credentials: 'include' });
            return await response.json();
          }, NODE_ORIGIN);
          assert.equal(afterPay.status, 'pending');
          assert.equal(afterPay.history[0].status, 'pending');
          assert.equal(afterPay.history[0].amount_kopecks, beforeBilling.body.recommended_amount_kopecks);

          const adminOverview = await regAdminPage.evaluate(async (nodeOrigin) => {
            const response = await fetch(`${nodeOrigin}/api/v1/billing`, { credentials: 'include' });
            return await response.json();
          }, NODE_ORIGIN);
          const newPending = adminOverview.payments.find((payment) => payment.actor_id === registration.id && payment.status === 'pending');
          assert.ok(newPending, 'new registered user payment visible in admin billing');

          const adminCsrf = (await readBrowserSessionInfo(regAdminPage)).csrf;
          const sendBillingReview = async (operationId) => {
            const payload = { payment_id: newPending.id, decision: 'confirm', reason: '' };
            const body = {
              command: {
                v: 'avari-session-command-v1', cluster: CLUSTER, operation_id: operationId,
                actor_id: ADMIN.actorId, role: 'admin', action: 'billing:review',
                owner_id: NODE_ID, profile_id: String(newPending.id), expected_version: 0,
                payload_sha256: sha256Hex(JSON.stringify(payload)),
              },
              payload,
            };
            return regAdminPage.evaluate(async ({ nodeOrigin, body, csrf }) => {
              const response = await fetch(`${nodeOrigin}/api/v1/session/commands`, {
                method: 'POST', credentials: 'include',
                headers: { 'Content-Type': 'application/json', 'X-Avari-CSRF': csrf },
                body: JSON.stringify(body),
              });
              return { status: response.status, body: await response.json().catch(() => null) };
            }, { nodeOrigin: NODE_ORIGIN, body, csrf: adminCsrf });
          };
          await stack.refreshTrustCheckpoint();
          const confirmedReview = await sendBillingReview(`op-review-confirm-${Date.now()}`);
          assert.equal(confirmedReview.status, 200, `confirmed billing review status ${confirmedReview.status} ${JSON.stringify(confirmedReview.body)}`);
          assert.equal(confirmedReview.body?.status, 'Applied');
          const confirmedPayment = (await regAdminPage.evaluate(async (nodeOrigin) => (await fetch(`${nodeOrigin}/api/v1/billing`, { credentials: 'include' })).json(), NODE_ORIGIN)).payments.find((payment) => payment.id === newPending.id);
          assert.equal(confirmedPayment?.status, 'confirmed', 'retry after fresh trust confirms payment');
          entry.evidence.push({
            confirmedReviewStatus: confirmedReview.status,
            confirmedPaymentStatus: confirmedPayment?.status,
            registrationRequestId: registration.id,
            pendingLoginStatus: pendingLogin.status,
            approveStatus: approve.status,
            rolePermissions: ['self:balance:read', 'self:billing:pay', 'self:billing:snooze'],
            selfBillingStatusAfterApprove: beforeBilling.body.status,
            paymentId: newPending.id,
            paymentStatus: afterPay.status,
          });
        } finally {
          await regAdminCtx.close();
          await regUserCtx.close();
        }
      });

      await runner.run('P10-A11Y-REAL-TMA', 'TMA реальный API: доступность/консоль/ширина на всех вкладках', async (entry) => {
        assert.equal(tmaErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `TMA console errors: ${tmaErrors.join('; ')}`);
        let overflow = await tmaPage.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(overflow <= 1, `TMA horizontal overflow profiles ${overflow}px`);
        await tmaPage.locator('.tma-tabbar a[href="#profiles"]').click();
        await tmaPage.waitForSelector('[data-testid="tma-profiles"]');
        await auditPage(tmaPage, entry, 'real-tma-profiles');
        await tmaPage.locator('.tma-tabbar a[href="#monitor"]').click();
        await tmaPage.waitForSelector('[data-testid="tma-monitor"]');
        await tmaPage.waitForSelector('[data-testid="tma-monitor-server-node-a"]');
        const monitorText = await tmaPage.locator('[data-testid="tma-monitor"]').innerText();
        assert.match(monitorText, /node-a/);
        assert.match(monitorText, /Доступен/);
        assert.doesNotMatch(monitorText, /address|hidden\.lab\.invalid/i);
        overflow = await tmaPage.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(overflow <= 1, `TMA horizontal overflow monitor ${overflow}px`);
        await auditPage(tmaPage, entry, 'real-tma-monitor');
        await tmaPage.locator('.tma-tabbar a[href="#billing"]').click();
        await tmaPage.waitForSelector('[data-testid="tma-billing"]');
        await tmaPage.waitForSelector('[data-testid="tma-billing-headline"]', { timeout: 10000 });
        overflow = await tmaPage.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(overflow <= 1, `TMA horizontal overflow billing ${overflow}px`);
        await auditPage(tmaPage, entry, 'real-tma-billing');
      });
      await tmaContext.close();
    } finally {
      await browser.close();
    }
  } finally {
    if (stack) await stack.stop();
  }

  const report = await runner.writeReport({
    build: {
      commit: (() => { try { return run('git', ['rev-parse', 'HEAD'], { cwd: repoRoot }); } catch { return 'unknown'; } })(),
      contract_tag: 'contracts/e06-v8',
      contract_merge_sha: (() => { try { return run('git', ['rev-parse', 'contracts/e06-v8'], { cwd: repoRoot }); } catch { return 'unknown'; } })(),
      environment: 'local macOS isolated real avari-node + fake Unix runtime + separate HTTPS static frontend origin; browser calls real node origin cross-origin via Node credentialed CORS (no API/CORS proxy); synthetic Auth.Accounts, TMA test key, Auth.Passkey (Chromium CDP virtual authenticator), grant v3/v5/v6/v7/v8, signed discovery, synthetic profiles/config/billing only',
      backend_dir: process.env.AVARI_BACKEND_DIR || path.join(repoRoot, 'backend'),
    },
    note: 'Real avari-node E2E on contracts/e06-v8 (full v6+v7+v8+MCP): trusted-origin CORS, password login/cookie/CSRF, grant v3/v5/v6/v7/v8 session commands, read slices/read forms, Collector proxy, block/unblock, rotate metadata/self-export, v6 self-registration/pending denied/approve/reject/self create/Owner export, role:assign promote/demote/stale 409/self 403/revoke session/no escalation, billing v7 (admin settings/requisites, user due/snooze/pending, confirm/reject with reason, manual payment, history/audit/no secrets, foreign 403, XSS text), v8 admin mutations (membership/trust checkpoint handoff + signed checkpoint/grant issue+revoke handoff/node:write/limit:write/cascade:write) with authority signing, stale_trust 403/conflict 409/invalid 400/audit, MCP real node E2E (UI token issue/revoke without browser storage leak, /mcp/v1 initialize/notifications/tools/list/tools/call get_me/list_profiles/get_operation/prepare_create_profile/prepare_export_profile, operator mTLS pending/notified/decision, create Applied via fake runtime, export artifact config+QR and one-time MCP resources/list/read, audit without secrets, revoked bearer 401); TMA Ed25519/403 and passkey WebAuthn; real Telegram QA is release-time and not an RC blocker.',
  });
  if (report.summary.fail > 0) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(1);
});
