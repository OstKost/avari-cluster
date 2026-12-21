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
const ADMIN = { actorId: 'admin-main', login: 'admin@lab.invalid', password: 'admin-synthetic-pass', role: 'web-admin' };
const USER = { actorId: 'user-main', login: 'user@lab.invalid', password: 'user-synthetic-pass', role: 'user', telegramId: 424242 };

const ADMIN_ACTIONS = [
  'profile:read', 'create', 'revoke', 'rotate', 'critical:rotate', 'block', 'unblock',
  'user:read', 'user:write',
  'membership:read', 'trust:read', 'grant:read',
  'membership:write', 'trust:checkpoint', 'grant:issue', 'grant:revoke',
  'node:read', 'node:write', 'cascade:read', 'cascade:write', 'request:read', 'request:decide',
  'audit:read', 'operation:read', 'role:assign',
  'billing:read', 'billing:adjust', 'limit:read', 'limit:write',
];
const USER_ACTIONS = ['self:profile:read', 'self:profile:create', 'self:profile:export', 'self:limit:read'];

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
          respond(200, { version: 1, protocols: ['awg', 'hy2', 'mieru', 'vless+reality'], export: true });
          return;
        case '/runtime/v1/profile-count':
          respond(200, profiles.size);
          return;
        case '/runtime/v1/ensure': {
          if (!body.profile || !body.profile.ID || !body.operation_id) { respond(400); return; }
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
        default:
          respond(404);
      }
    });
  });
  return new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(socketPath, () => resolve({ server, profiles }));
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
    ['/admin/', path.join(repoRoot, 'apps/web-admin/dist')],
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
  const issueGrant = (id, actorId, role, action) => {
    const owner = action === 'request:decide' || action === 'role:assign' ? 'cluster' : NODE_ID;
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
      Registration: { AuthorityKeyFile: path.join(certDir, 'root.key'), GrantTTL: '720h' },
      TMA: { BotID: BOT_ID, PublicKey: tmaPublicHex, MaxAge: '5m' },
      Passkey: { RPID: 'localhost', Origins: [FRONTEND_ORIGIN] },
    },
    Monitoring: { CollectorURL: collector.url, CollectorToken: collector.token },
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
    // v6 approval issues baseline grants directly into the Node trust registry;
    // sync those signed grant events into the offline issuer DB before signing
    // the next checkpoint (otherwise history digest cannot match).
    const trustDbPath = path.join(dataDir, 'trust.db');
    const offlineDbPath = path.join(tmpRoot, 'offline.db');
    const offlineMax = Number(run('sqlite3', [offlineDbPath, 'SELECT COALESCE(MAX(sequence),0) FROM trust_events;']) || '0');
    const rows = run('sqlite3', ['-separator', '\t', trustDbPath, `SELECT te.sequence, ge.event_jws FROM trust_events te JOIN grant_events ge ON ge.event_jws=te.event_jws WHERE te.sequence > ${offlineMax} ORDER BY te.sequence;`]);
    const pending = rows ? rows.split('\n').filter(Boolean) : [];
    for (const [index, line] of pending.entries()) {
      const parts = line.split('\t');
      const event = parts[parts.length - 1];
      const file = path.join(tmpRoot, `trust-event-${offlineMax + index + 1}.jws`);
      await writeFile(file, event);
      run(membershipBin, ['record-grant', ...membershipArgs, '-event', file]);
    }
    const challenge = await httpsRequest({ port: NODE_PORT, path: '/admin/v1/trust/challenge', certDir });
    assert.equal(challenge.status, 200, `trust challenge status ${challenge.status} ${challenge.body}`);
    const token = run(membershipBin, ['checkpoint', ...membershipArgs, '-node', NODE_ID, '-challenge', challenge.body.trim(), '-ttl', '5m']);
    const response = await httpsRequest({ port: NODE_PORT, path: '/admin/v1/trust/checkpoint', method: 'POST', certDir, body: token, contentType: 'application/jose' });
    assert.equal(response.status, 204, `trust checkpoint refresh status ${response.status} ${response.body}`);
    return response.status;
  };
  return {
    refreshTrustCheckpoint,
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
      assert.equal(unauthPublic.status, 403);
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

      await runner.run('P10-REAL-02', 'Web Admin через реальный API: вход, профиль Pending → Applied, Owner export, аудит', async (entry) => {
        adminErrors = attachPageDiagnostics(adminPage, entry, 'web-admin');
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
        await screenshot(adminPage, entry, 'real-web-admin');
        entry.evidence.push({ operationId, profileId, initialStatus, finalStatus, exportOwner: 'node-a', auditEntries: auditText.split('\n').length });
      });

      await runner.run('P10-REAL-03', 'Web Admin через реальный API: Conflict и отказ 403 без автоповтора', async (entry) => {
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

        // 403: mismatched grant/action must be rejected by the server without retry.
        const createGrant = serverState.session.grants.find((grant) => grant.action === 'create');
        const forbiddenOp = `real-forbidden-${Date.now()}`;
        const forbiddenCommand = { ...command, operation_id: forbiddenOp, grant_id: createGrant.grant_id, action: 'rotate', expected_version: profile.version };
        const forbidden = await adminPage.evaluate(async ({ nodeOrigin, csrfToken, body }) => {
          const response = await fetch(`${nodeOrigin}/api/v1/session/commands`, {
            method: 'POST',
            credentials: 'include',
            headers: { 'Content-Type': 'application/json', 'X-Avari-CSRF': csrfToken },
            body: JSON.stringify(body),
          });
          return { status: response.status, body: await response.json().catch(() => null) };
        }, { nodeOrigin: NODE_ORIGIN, csrfToken: csrf, body: { grant: createGrant.token, command: forbiddenCommand, payload } });
        assert.equal(forbidden.status, 403, `forbidden status ${forbidden.status}`);
        assert.equal(forbidden.body?.error?.code, 'forbidden');
        entry.evidence.push({ conflictOperation: externalOp, conflictStatus, forbiddenStatus: forbidden.status, forbiddenBody: forbidden.body });
      });

      await runner.run('P10-REAL-04', 'Web Admin через реальный API: каталог пользователей session-командой', async (entry) => {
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
        await screenshot(adminPage, entry, 'real-web-admin-users');
        entry.evidence.push({ operationId, catalogStatus });
      });

      await runner.run('P10-REAL-09', 'Web Admin реальный API v6: Заявки и Роли включены, read-only Trust/Nodes, Cascades/Billing ждут v7/v8', async (entry) => {
        const hiddenSections = ['cascades', 'billing'];
        const disabledSections = [];
        for (const id of hiddenSections) {
          const link = adminPage.locator(`.ad-nav a[href="#${id}"]`);
          assert.equal(await link.count(), 1, `nav item ${id} should be present in API mode`);
          assert.equal(await link.getAttribute('aria-disabled'), 'true', `nav item ${id} should be aria-disabled`);
          const text = await link.innerText();
          assert.match(text, /Вне 1-го релиза/, `nav item ${id} should be marked out of first release`);
          const title = await link.getAttribute('title');
          assert.match(title ?? '', /e06-v7|e06-v8|contracts\/e06-v6|unsupported_action/i, `nav item ${id} should explain scope`);
          disabledSections.push(id);
        }
        for (const id of ['monitoring', 'requests', 'trust', 'roles', 'nodes']) {
          const link = adminPage.locator(`.ad-nav a[href="#${id}"]`);
          assert.equal(await link.count(), 1, `nav item ${id} should be present`);
          assert.equal(await link.getAttribute('aria-disabled'), null, `nav item ${id} should be enabled in v6`);
        }

        await adminPage.locator('.ad-nav a[href="#monitoring"]').click();
        await adminPage.waitForSelector('#monitoring-title');
        await adminPage.waitForFunction(() => document.body.innerText.includes('probe-local-1'), null, { timeout: 10000 });
        assert.equal(await adminPage.locator('[data-testid="collector-unavailable"]').count(), 0, 'Collector proxy must report available');
        const monitoringText = await adminPage.locator('.ad-content').innerText();
        assert.match(monitoringText, /probe-local-1/);
        assert.match(monitoringText, /avari\.local\/healthz/);
        assert.doesNotMatch(monitoringText, /collector-synthetic-token-v5/);
        await screenshot(adminPage, entry, 'real-web-admin-monitoring');

        await adminPage.locator('.ad-nav a[href="#trust"]').click();
        await adminPage.waitForSelector('#trust-title');
        await adminPage.waitForSelector('[data-testid="readonly-trust"]');
        await adminPage.waitForFunction(() => document.body.innerText.includes('SHA256:'), null, { timeout: 10000 });
        const trustText = await adminPage.locator('.ad-content').innerText();
        assert.match(trustText, /node-a/);
        assert.match(trustText, /Trust checkpoint/);
        assert.match(trustText, /self:profile:read/);
        await adminPage.locator('.ad-nav a[href="#nodes"]').click();
        await adminPage.waitForSelector('#nodes-title');
        await adminPage.waitForSelector('[data-testid="readonly-nodes"]');
        await adminPage.waitForFunction(() => document.body.innerText.includes('node-a'), null, { timeout: 10000 });
        const nodesText = await adminPage.locator('.ad-content').innerText();
        assert.match(nodesText, /node-a/);
        assert.equal(await adminPage.getByRole('button', { name: 'Добавить узел' }).isDisabled(), true);

        await adminPage.locator('.ad-nav a[href="#roles"]').click();
        await adminPage.waitForSelector('#roles-title');
        await adminPage.waitForSelector('[data-testid="roles-scope-notice"]');
        await adminPage.waitForSelector('[data-testid="roles-accounts"]');
        await adminPage.waitForFunction(() => document.body.innerText.includes('admin@lab.invalid'), null, { timeout: 10000 });
        assert.equal(await adminPage.locator('[data-testid="readonly-roles"]').count(), 0, 'roles are no longer post-RC read-only');
        assert.equal(await adminPage.getByRole('button', { name: 'Редактировать' }).count(), 0, 'old matrix editor is not part of v6');
        const rolesText = await adminPage.locator('.ad-content').innerText();
        assert.match(rolesText, /Web Admin/);
        assert.match(rolesText, /desktop-admin/);
        assert.match(rolesText, /Только чтение/);

        await adminPage.locator('.ad-nav a[href="#requests"]').click();
        await adminPage.waitForSelector('#requests-title');
        await adminPage.waitForSelector('[data-testid="requests-scope-notice"]');
        await adminPage.waitForTimeout(300);
        assert.match(await adminPage.locator('.ad-content').innerText(), /Заявки на регистрацию/);

        await adminPage.evaluate(() => { location.hash = '#billing'; });
        await adminPage.waitForSelector('[data-testid="out-of-release-section"]');
        assert.match(await adminPage.locator('[data-testid="out-of-release-section"] h1').innerText(), /Биллинг: раздел недоступен в первом релизе/);
        assert.match(await adminPage.locator('[data-testid="out-of-release-notice"]').innerText(), /e06-v7|unsupported_action|contracts\/e06-v6/i);

        await adminPage.locator('.ad-nav a[href="#settings"]').click();
        await adminPage.waitForSelector('#settings-title');
        const limitations = adminPage.locator('[data-testid="backend-limitations"]');
        await limitations.waitFor();
        const limitationsText = await limitations.innerText();
        for (const label of ['contracts/e06-v6', 'contracts/e06-v7', 'contracts/e06-v8', 'Доступ и доверие', 'Узлы', 'Каскады', 'Биллинг', 'membership:write', 'limit:write']) {
          assert.match(limitationsText, new RegExp(label.replaceAll('/', '\\/')));
        }
        await screenshot(adminPage, entry, 'real-web-admin-backend-limits');
        entry.evidence.push({ disabledSections, disabledBadge: 'Вне 1-го релиза', ownerDecision: 'layered first release v6/v7/v8', readOnlySections: ['trust', 'nodes'], enabledSections: ['monitoring', 'requests', 'roles'], monitoringCollectorProxy: true, outOfReleaseSectionRendered: 'billing', settingsLimitationsPanel: true });
      });

      await runner.run('P10-REAL-10', 'Web Admin реальный API: block/unblock профиля (критический grant + fresh trust), Blocked без экспорта, затем разблокировка', async (entry) => {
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
        await screenshot(adminPage, entry, 'real-web-admin-blocked');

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

      await runner.run('P10-REAL-11', 'Web Admin реальный API: grant-проверки read-срезов, полные формы v5 и Collector proxy для monitoring/overview', async (entry) => {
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
        assert.ok(roles.body.roles.some((item) => item.id === 'web-admin' && item.assignable === true));
        assert.ok(roles.body.roles.some((item) => item.id === 'user' && item.assignable === true));
        assert.ok(roles.body.roles.some((item) => item.id === 'desktop-admin' && item.assignable === false));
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

      await runner.run('P10-REAL-12', 'Регистрация Web ЛК v6: register → pending login denied → admin approve → login → self create → Applied → Owner export; reject и ошибки', async (entry) => {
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
        assert.match(await v6LkPage.locator('[data-testid="register-error"]').innerText(), /12–256/);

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
        await v6LkPage.waitForSelector('.lk-api');
        assert.match(await v6LkPage.locator('.lk-api').innerText(), /node-a/);
        await v6LkPage.locator('.lk-sidebar a[href="#keys"]').click();
        await v6LkPage.waitForSelector('#lk-keys-title');
        await v6LkPage.getByRole('button', { name: 'Создать ключ' }).first().click();
        const createDialog = v6LkPage.getByRole('dialog');
        await createDialog.locator('#lk-create-name').fill('Registered User Key');
        await createDialog.getByRole('button', { name: 'Создать ключ' }).click();
        await v6LkPage.waitForTimeout(300);
        await v6LkPage.locator('.lk-sidebar a[href="#operations"]').click();
        await v6LkPage.waitForSelector('[data-testid="lk-operation-list"] .operation-card');
        const opCard = v6LkPage.locator('[data-testid="lk-operation-list"] .operation-card').first();
        const opId = (await opCard.getAttribute('data-testid'))?.replace('operation-', '') ?? '';
        const finalStatus = await pollOperationUi(v6LkPage, opCard, 30000);
        assert.equal(finalStatus, 'Applied', `registered user create status ${finalStatus}`);
        await v6LkPage.waitForTimeout(500);
        await v6LkPage.locator('.lk-sidebar a[href="#keys"]').click();
        await v6LkPage.waitForSelector('#lk-keys-title');
        const article = v6LkPage.locator('article.av-key-card', { hasText: 'Registered User Key' });
        await article.waitFor({ timeout: 10000 });
        v6State.profileId = (await article.getAttribute('data-testid'))?.replace('lk-profile-', '') ?? '';
        await article.getByRole('button', { name: 'Получить конфигурацию' }).click();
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

      await runner.run('P10-REAL-13', 'Роли v6: promote user→web-admin, stale version 409, revoke session, no old-role grants, demote web-admin→user, self-change 403', async (entry) => {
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
          await adminPage.locator(`#role-select-${actorId}`).selectOption('web-admin');
          await adminPage.locator(`[data-testid="role-assign-${actorId}"]`).click();
          const promoteDialog = adminPage.locator('[data-testid="confirm-dialog"]');
          await promoteDialog.waitFor();
          assert.match(await promoteDialog.innerText(), /web-admin/);
          assert.match(await promoteDialog.innerText(), /expected_version/i);
          await promoteDialog.locator('[data-testid="confirm-action"]').click();
          await adminPage.waitForSelector('[data-testid="confirm-dialog"]', { state: 'detached', timeout: 15000 });
          await adminPage.waitForSelector('.operation-card:has-text("Смена роли")', { timeout: 15000 });
          await adminPage.waitForFunction(() => {
            const notice = document.querySelector('[data-testid="result-notice"]')?.innerText ?? '';
            return notice.includes('Операция применена') && notice.includes('web-admin');
          }, null, { timeout: 10000 });
          const promoteNotice = await adminPage.locator('[data-testid="result-notice"]').innerText();
          assert.match(promoteNotice, /Операция применена/);
          assert.match(promoteNotice, /Audit ID/);
          assert.match(promoteNotice, /web-admin/);
          await adminPage.waitForFunction((id) => document.querySelector(`[data-testid="role-account-${id}"]`)?.textContent?.includes('web-admin'), actorId, { timeout: 10000 });
          const afterPromote = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/roles');
          const promotedAccount = afterPromote.body.accounts.find((item) => item.actor_id === actorId);
          assert.equal(promotedAccount?.role, 'web-admin');
          assert.equal(promotedAccount?.version, 2);

          await stalePage.locator(`#role-select-${actorId}`).selectOption('web-admin');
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
          return { loginStatus: loginResponse.status, role: loginBody?.role, sessionStatus: sessionResponse.status, grants: Array.isArray(sessionBody?.grants) ? sessionBody.grants.map((grant) => grant.action) : [] };
        }, { nodeOrigin: NODE_ORIGIN, login: v6State.login, password: v6State.password });
        assert.equal(promotedLogin.loginStatus, 200);
        assert.equal(promotedLogin.role, 'web-admin');
        assert.equal(promotedLogin.grants.includes('role:assign'), false, 'promotion must not auto-issue admin grants');
        assert.equal(promotedLogin.grants.includes('request:decide'), false, 'promotion must not auto-issue request:decide');
        assert.equal(promotedLogin.grants.includes('self:profile:create'), false, 'old user-role baseline grants must not be returned for web-admin role');
        await v6LkContext.clearCookies();

        await adminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
        await adminPage.waitForFunction((id) => document.querySelector(`[data-testid="role-account-${id}"]`)?.textContent?.includes('web-admin'), actorId, { timeout: 10000 });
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
        assert.match(selfNotice, /Отказ прав/);
        assert.match(selfNotice, /собственную роль/);
        const afterSelf = await fetchNodeJson(adminPage, NODE_ORIGIN, '/api/v1/roles');
        assert.equal(afterSelf.body.accounts.find((item) => item.actor_id === adminAccount.actor_id)?.role, 'web-admin');
        await screenshot(adminPage, entry, 'real-web-admin-roles');
        await screenshot(v6LkPage, entry, 'real-web-lk-after-role');

        assert.equal(v6LkErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `Web LK v6 console errors: ${v6LkErrors.join('; ')}`);
        await v6LkContext.close();
        entry.evidence.push({ promoted: { actorId, role: 'web-admin', version: 2 }, staleVersionConflict: 409, sessionRevoked: revoked.status, promotedLogin: { role: promotedLogin.role, grants: promotedLogin.grants }, demoted: { role: 'user', version: 3 }, selfChangeGuard: 403 });
      });

      await runner.run('P10-A11Y-REAL-ADMIN', 'Web Admin реальный API: доступность/консоль', async (entry) => {
        assert.equal(adminErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `Web Admin console errors: ${adminErrors.join('; ')}`);
        await adminPage.locator('.ad-nav a[href="#profiles"]').click();
        await adminPage.waitForSelector('#profiles-title');
        await auditPage(adminPage, entry, 'real-web-admin-profiles');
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
        await lkPage.waitForSelector('.lk-api');
        assert.match(await lkPage.locator('.lk-api').innerText(), /node-a/);
        // user page: keys list must not include admin profile
        await lkPage.locator('.lk-sidebar a[href="#keys"]').click();
        await lkPage.waitForSelector('#lk-keys-title');
        await lkPage.getByRole('button', { name: 'Создать ключ' }).first().click();
        const dialog = lkPage.getByRole('dialog');
        await dialog.locator('#lk-create-name').fill('Real LK Key');
        await dialog.getByRole('button', { name: 'Создать ключ' }).click();
        await lkPage.waitForTimeout(300);
        await lkPage.locator('.lk-sidebar a[href="#operations"]').click();
        await lkPage.waitForSelector('[data-testid="lk-operation-list"] .operation-card');
        const opCard = lkPage.locator('[data-testid="lk-operation-list"] .operation-card').first();
        const operationId = (await opCard.getAttribute('data-testid'))?.replace('operation-', '') ?? '';
        const finalStatus = await pollOperationUi(lkPage, opCard);
        assert.equal(finalStatus, 'Applied', `LK create status ${finalStatus}`);
        await lkPage.waitForTimeout(600);
        await lkPage.locator('.lk-sidebar a[href="#keys"]').click();
        await lkPage.waitForSelector('#lk-keys-title');
        const article = lkPage.locator('article.av-key-card', { hasText: 'Real LK Key' });
        await article.waitFor({ timeout: 10000 });
        lkProfileId = (await article.getAttribute('data-testid'))?.replace('lk-profile-', '') ?? '';
        assert.ok(lkProfileId.length > 0);
        await lkPage.waitForTimeout(300);
        const keysText = await lkPage.locator('.lk-feed').innerText();
        assert.match(keysText, /Real LK Key/);
        assert.doesNotMatch(keysText, /Real Admin Profile/);
        await article.getByRole('button', { name: 'Получить конфигурацию' }).click();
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
        assert.equal(foreign.membershipGrantCheck.body?.error?.message, 'grant required');
        assert.ok(Array.isArray(foreign.selfProfiles.profiles));
        assert.equal(foreign.selfProfiles.profiles.some((item) => item.name === 'Real Admin Profile'), false);
        // /api/v1/profiles requires admin role -> 403 for user.
        const adminListResponse = await lkPage.evaluate(async (nodeOrigin) => {
          const response = await fetch(`${nodeOrigin}/api/v1/profiles`, { credentials: 'include' });
          return { status: response.status, body: await response.json().catch(() => null) };
        }, NODE_ORIGIN);
        assert.equal(adminListResponse.status, 403);
        entry.evidence.push({ operationId, lkProfileId, foreignAdminListStatus: adminListResponse.status, userMembershipWithoutGrant: foreign.membershipGrantCheck });
        await screenshot(lkPage, entry, 'real-web-lk');
      });

      await runner.run('P10-A11Y-REAL-LK', 'Web ЛК реальный API: доступность/консоль', async (entry) => {
        assert.equal(lkErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `Web LK console errors: ${lkErrors.join('; ')}`);
        await lkPage.locator('.lk-sidebar .av-nav a[href="#overview"]').click();
        await auditPage(lkPage, entry, 'real-web-lk-overview');
        await lkPage.locator('.lk-sidebar a[href="#keys"]').click();
        await lkPage.waitForSelector('#lk-keys-title');
        await auditPage(lkPage, entry, 'real-web-lk-keys');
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
        await tmaPage.waitForSelector('[data-testid="tma-home"]', { timeout: 15000 });
        await tmaPage.waitForSelector('.tma-api');
        assert.match(await tmaPage.locator('.tma-api').innerText(), /node-a/);
        await tmaPage.waitForFunction(() => document.body.innerText.includes('Real LK Key'), null, { timeout: 10000 });
        const homeText = await tmaPage.locator('.tma-shell').innerText();
        assert.match(homeText, /Real LK Key/);
        assert.doesNotMatch(homeText, /Real Admin Profile/);
        await tmaPage.locator('.tma-tabbar a[href="#keys"]').click();
        await tmaPage.waitForSelector('#tma-keys-title');
        await tmaPage.getByRole('button', { name: 'Создать ключ' }).first().click();
        const dialog = tmaPage.getByRole('dialog');
        await dialog.locator('#tma-create-name').fill('Real TMA Key');
        await dialog.getByRole('button', { name: 'Создать ключ' }).click();
        await tmaPage.waitForTimeout(300);
        await tmaPage.locator('.tma-tabbar a[href="#home"]').click();
        await tmaPage.waitForSelector('[data-testid="tma-home"] .operation-card');
        const opCard = tmaPage.locator('[data-testid="tma-home"] .operation-card').first();
        const operationId = (await opCard.getAttribute('data-testid'))?.replace('operation-', '') ?? '';
        const finalStatus = await pollOperationUi(tmaPage, opCard);
        assert.equal(finalStatus, 'Applied', `TMA create status ${finalStatus}`);
        await tmaPage.waitForTimeout(600);
        await tmaPage.locator('.tma-tabbar a[href="#keys"]').click();
        await tmaPage.waitForSelector('#tma-keys-title');
        const article = tmaPage.locator('article.av-key-card', { hasText: 'Real TMA Key' });
        await article.waitFor({ timeout: 10000 });
        const tmaProfileId = (await article.getAttribute('data-testid'))?.replace('tma-profile-', '') ?? '';
        assert.ok(tmaProfileId.length > 0);
        const keysText = await tmaPage.locator('.tma-main').innerText();
        assert.match(keysText, /Real TMA Key/);
        assert.match(keysText, /Real LK Key/);
        assert.doesNotMatch(keysText, /Real Admin Profile/);
        await article.getByRole('button', { name: 'Конфигурация' }).click();
        await tmaPage.waitForSelector('[data-testid="export-ready"]', { timeout: 10000 });
        const exportText = await tmaPage.locator('[data-testid="config-export-sheet"]').innerText();
        assert.match(exportText, /node-a/);
        await tmaPage.getByRole('dialog').getByRole('button', { name: 'Закрыть' }).last().click();
        await screenshot(tmaPage, entry, 'real-tma');
        entry.evidence.push({ operationId, tmaProfileId, auth: 'Ed25519 Telegram initData verified on Node', exportOwner: 'node-a' });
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

      await runner.run('P10-REAL-08', 'Passkey WebAdmin/WebЛК: регистрация, вход и step-up критического действия (Chromium CDP virtual authenticator)', async (entry) => {
        const passkeyContext = await browser.newContext({ viewport: { width: 1440, height: 960 }, ignoreHTTPSErrors: true });
        const passkeyPage = await passkeyContext.newPage();
        const passkeyErrors = attachPageDiagnostics(passkeyPage, entry, 'passkey-web-admin');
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
        assert.equal(passkeyErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `passkey WebAdmin console errors: ${passkeyErrors.join('; ')}`);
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
        await lkPasskeyPage.locator('.lk-sidebar a[href="#keys"]').click();
        await lkPasskeyPage.waitForSelector('#lk-keys-title');
        const lkCardAfterRotate = lkPasskeyPage.locator(`[data-testid="lk-profile-${lkProfileId}"]`);
        await lkCardAfterRotate.waitFor({ timeout: 10000 });
        assert.match(await lkCardAfterRotate.innerText(), /Real LK Key/);
        await lkCardAfterRotate.getByRole('button', { name: 'Получить конфигурацию' }).click();
        await lkPasskeyPage.waitForSelector('[data-testid="export-ready"]', { timeout: 10000 });
        const lkExportAfterRotate = await lkPasskeyPage.locator('[data-testid="config-export-sheet"]').innerText();
        assert.match(lkExportAfterRotate, /node-a/);
        assert.match(lkExportAfterRotate, /Конфигурация готова/);
        await lkPasskeyPage.getByRole('dialog').getByRole('button', { name: 'Закрыть' }).last().click();
        await lkPasskeyPage.locator('.lk-sidebar .av-nav a[href="#settings"]').click();
        await lkPasskeyPage.waitForSelector('#lk-settings-title');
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

      await runner.run('P10-A11Y-REAL-TMA', 'TMA реальный API: доступность/консоль/ширина', async (entry) => {
        assert.equal(tmaErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `TMA console errors: ${tmaErrors.join('; ')}`);
        const overflow = await tmaPage.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(overflow <= 1, `TMA horizontal overflow ${overflow}px`);
        await tmaPage.locator('.tma-tabbar a[href="#home"]').click();
        await auditPage(tmaPage, entry, 'real-tma-home');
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
      contract_tag: 'contracts/e06-v6',
      contract_merge_sha: (() => { try { return run('git', ['rev-parse', 'contracts/e06-v6'], { cwd: repoRoot }); } catch { return '6d1d0f2'; } })(),
      environment: 'local macOS isolated real avari-node + fake Unix runtime + separate HTTPS static frontend origin; browser calls real node origin cross-origin via Node credentialed CORS (no API/CORS proxy); synthetic Auth.Accounts, TMA test key, Auth.Passkey (Chromium CDP virtual authenticator), grant v3/v4, signed discovery, synthetic profiles/config only',
      backend_dir: process.env.AVARI_BACKEND_DIR || path.join(repoRoot, 'backend'),
    },
    note: 'Real avari-node E2E on contracts/e06-v6: trusted-origin CORS and untrusted 403 preflight, password login, cookie+CSRF, grant v3/v5 session commands, Grant-checked read slices and full read forms (membership/trust/grants/roles/nodes), Collector proxy for monitoring/overview (available and Collector-down 200 without token leak), block/unblock profile with critical grant/fresh trust, Blocked export 403 and unblock, rotate metadata and self-list/export after admin rotate, TMA Ed25519 initData, passkey WebAuthn register/login/step-up, v6 self-registration -> pending login denied -> admin approve/reject -> login -> self create/Applied/Owner export, role:assign promote/demote with optimistic concurrency, stale 409, self-change 403, session revocation and no old-role/admin grant escalation; Cascades/Billing remain hidden until v7/v8; real Telegram QA is release-time and not an RC blocker.',
  });
  if (report.summary.fail > 0) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(1);
});
