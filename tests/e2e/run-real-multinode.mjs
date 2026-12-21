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
  ensureArtifacts,
  launchBrowser,
  repoRoot,
  screenshot,
} from './helpers.mjs';

const tmpRoot = path.join(repoRoot, 'tests/e2e/.tmp/real-multinode');
const CLUSTER = 'lab';
const BOT_ID = 424242;
const ADMIN = { actorId: 'admin-main', login: 'admin@lab.invalid', password: 'admin-synthetic-pass', role: 'web-admin' };
const USER = { actorId: 'user-main', login: 'user@lab.invalid', password: 'user-synthetic-pass', role: 'user' };
const NODES = [
  { id: 'node-a', port: 28643, grpc: 28644 },
  { id: 'node-b', port: 28743, grpc: 28744 },
];
const ORIGINS = {
  'node-a': `https://localhost:${NODES[0].port}`,
  'node-b': `https://localhost:${NODES[1].port}`,
};
const FRONTEND_PORT = 29643;
const FRONTEND_ORIGIN = `https://localhost:${FRONTEND_PORT}`;
const PROBE_DELAY_MS = 220;

const ADMIN_ACTIONS = [
  'profile:read', 'create', 'revoke', 'rotate', 'critical:rotate', 'block', 'unblock',
  'user:read', 'user:write',
  'membership:read', 'trust:read', 'grant:read',
  'node:read', 'cascade:read', 'request:read', 'request:decide', 'role:assign',
  'audit:read', 'operation:read',
  'billing:read', 'billing:adjust', 'billing:review', 'billing:configure', 'limit:read', 'limit:write',
];
const USER_ACTIONS = ['self:profile:read', 'self:profile:create', 'self:profile:export', 'self:limit:read', 'self:balance:read', 'self:billing:pay', 'self:billing:snooze'];

function run(cmd, args, options = {}) {
  return execFileSync(cmd, args, { encoding: 'utf8', ...options }).trim();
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

async function waitForNode(port, certDir) {
  const started = Date.now();
  while (Date.now() - started < 20000) {
    try {
      const result = await httpsRequest({ port, path: '/live', certDir });
      if (result.status === 204) return;
    } catch {
      // still starting
    }
    await new Promise((resolve) => setTimeout(resolve, 200));
  }
  throw new Error(`avari-node on ${port} did not become ready`);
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
          const payload = Buffer.from(JSON.stringify({
            synthetic: true,
            owner_node: body.OwnerID,
            profile_id: body.ID,
            protocol: body.Protocol,
            version: body.Version,
            config: `avari://synthetic/multinode/${body.OwnerID}/${body.ID}`,
          })).toString('base64');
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

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

async function startFrontendServer({ certDir, config }) {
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
        res.end(JSON.stringify(config));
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

async function installProbeDelay(context) {
  await context.route(`${ORIGINS['node-b']}/api/v1/node`, async (route) => {
    await sleep(PROBE_DELAY_MS);
    await route.continue();
  });
}

async function startMultiNodeStack() {
  await mkdir(path.join(repoRoot, 'tests/e2e/.tmp'), { recursive: true });
  await rm(tmpRoot, { recursive: true, force: true });
  await mkdir(tmpRoot, { recursive: true });
  const certDir = path.join(tmpRoot, 'pki');
  const backendDir = process.env.AVARI_BACKEND_DIR || path.join(repoRoot, 'backend');
  const nodeBin = path.join(tmpRoot, 'avari-node');
  const membershipBin = path.join(tmpRoot, 'avari-membership');
  const authBin = path.join(tmpRoot, 'avari-auth');
  run('go', ['build', '-o', nodeBin, './cmd/avari-node'], { cwd: backendDir });
  run('go', ['build', '-o', membershipBin, './cmd/avari-membership'], { cwd: backendDir });
  run('go', ['build', '-o', authBin, './cmd/avari-auth'], { cwd: backendDir });
  run('go', ['run', '.', certDir, ...NODES.map((node) => node.id)], { cwd: path.join(repoRoot, 'tests/e2e/fixturegen') });

  const membershipArgs = ['-cluster', CLUSTER, '-db', path.join(tmpRoot, 'offline.db'), '-authority', path.join(certDir, 'root.key')];
  run(membershipBin, ['init', ...membershipArgs]);
  const membershipEvents = [];
  for (const node of NODES) {
    const event = run(membershipBin, [
      'enroll', ...membershipArgs,
      '-node', node.id, '-version', '1',
      '-cert', path.join(certDir, `node-${node.id}.crt`),
      '-result', path.join(certDir, `result-${node.id}.pub`),
    ]);
    membershipEvents.push(event);
  }
  const catalogEpoch = run(membershipBin, ['assign-catalog', ...membershipArgs, '-node', NODES[0].id, '-version', '1']);

  const hashPassword = (password) => spawnSync(authBin, ['-hash-password'], { input: `${password}\n`, encoding: 'utf8' }).stdout.trim();
  const adminHash = hashPassword(ADMIN.password);
  const userHash = hashPassword(USER.password);
  assert.ok(adminHash.startsWith('$argon2id$') && userHash.startsWith('$argon2id$'));

  const grantEvents = [];
  const issueGrant = (nodeId, id, actorId, role, action) => {
    const owner = action === 'request:decide' || action === 'role:assign' ? 'cluster' : nodeId;
    const output = run(membershipBin, [
      'issue-session-grant', ...membershipArgs,
      '-grant', id, '-actor', actorId, '-role', role, '-node', owner,
      '-profile', '*', '-scope', action, '-ttl', '1h',
    ]);
    grantEvents.push(JSON.parse(output).event);
  };
  for (const node of NODES) {
    for (const action of ADMIN_ACTIONS) issueGrant(node.id, `g-admin-${node.id}-${action.replaceAll(':', '-')}`, ADMIN.actorId, ADMIN.role, action);
    for (const action of USER_ACTIONS) issueGrant(node.id, `g-user-${node.id}-${action.replaceAll(':', '-')}`, USER.actorId, USER.role, action);
  }

  const rootRaw = (await readFile(path.join(certDir, 'root_raw.b64'), 'utf8')).trim();
  const pinnedKeyHex = Buffer.from(rootRaw, 'base64').toString('hex');
  const rootKey = crypto.createPrivateKey(await readFile(path.join(certDir, 'root.key')));
  const discoveryPayload = Buffer.from(JSON.stringify({
    cluster: CLUSTER,
    version: 1,
    expires: Math.floor(Date.now() / 1000) + 86400,
    nodes: NODES.map((node) => ({ id: node.id, url: ORIGINS[node.id] })),
  }));
  const discoverySignature = crypto.sign(null, Buffer.concat([Buffer.from('avari.discovery.v1\0'), discoveryPayload]), rootKey);

  const runtimes = {};
  const nodes = {};
  const children = [];
  for (const node of NODES) {
    const dataDir = path.join(tmpRoot, 'data', node.id);
    await mkdir(dataDir, { recursive: true, mode: 0o700 });
    const socketPath = path.join(tmpRoot, `runtime-${node.id}.sock`);
    runtimes[node.id] = await startFakeRuntime(socketPath);
    const other = NODES.find((item) => item.id !== node.id);
    const config = {
      TrustMaxAge: '5m',
      Cluster: CLUSTER,
      Node: node.id,
      Root: rootRaw,
      DataDir: dataDir,
      HTTPS: `127.0.0.1:${node.port}`,
      GRPC: `127.0.0.1:${node.grpc}`,
      Socket: socketPath,
      PeerCA: path.join(certDir, 'ca.crt'),
      OperatorCA: path.join(certDir, 'ca.crt'),
      OperatorCert: path.join(certDir, 'operator.crt'),
      Certificate: path.join(certDir, `node-${node.id}.crt`),
      TLSKey: path.join(certDir, `node-${node.id}.key`),
      SigningKey: path.join(certDir, `result-${node.id}.key`),
      Membership: membershipEvents,
      Grants: grantEvents,
      Peers: [{ ID: other.id, Address: `127.0.0.1:${other.grpc}`, ServerName: 'localhost' }],
      Discovery: {
        Payload: discoveryPayload.toString('base64'),
        Signature: discoverySignature.toString('base64'),
      },
      Auth: {
        Accounts: [
          { ActorID: ADMIN.actorId, Login: ADMIN.login, PasswordHash: adminHash, Role: ADMIN.role },
          { ActorID: USER.actorId, Login: USER.login, PasswordHash: userHash, Role: USER.role, TelegramUserID: BOT_ID },
        ],
        TrustedOrigins: [FRONTEND_ORIGIN],
        Registration: { AuthorityKeyFile: path.join(certDir, 'root.key'), GrantTTL: '720h' },
      },
    };
    const configPath = path.join(tmpRoot, `${node.id}.json`);
    await writeFile(configPath, JSON.stringify(config, null, 2));
    const logs = [];
    const child = spawn(nodeBin, ['-config', configPath], { cwd: tmpRoot, stdio: ['ignore', 'pipe', 'pipe'] });
    child.stdout.on('data', (chunk) => logs.push(chunk.toString()));
    child.stderr.on('data', (chunk) => logs.push(chunk.toString()));
    const exited = new Promise((resolve) => child.once('exit', (code, signal) => resolve({ code, signal })));
    children.push(child);
    nodes[node.id] = { ...node, config, configPath, child, logs, exited, dataDir, stopped: false };
  }
  await Promise.all(NODES.map((node) => waitForNode(node.port, certDir)));

  for (const node of NODES) {
    const epochRes = await httpsRequest({ port: node.port, path: '/admin/v1/catalog/epoch', method: 'POST', certDir, body: catalogEpoch, contentType: 'application/jose' });
    assert.equal(epochRes.status, 204, `${node.id} catalog epoch status ${epochRes.status} ${epochRes.body}`);
  }
  for (const node of NODES) {
    const challengeRes = await httpsRequest({ port: node.port, path: '/admin/v1/trust/challenge', certDir });
    assert.equal(challengeRes.status, 200, `${node.id} trust challenge status ${challengeRes.status}`);
    const checkpointToken = run(membershipBin, ['checkpoint', ...membershipArgs, '-node', node.id, '-challenge', challengeRes.body.trim(), '-ttl', '5m']);
    const checkpointRes = await httpsRequest({ port: node.port, path: '/admin/v1/trust/checkpoint', method: 'POST', certDir, body: checkpointToken, contentType: 'application/jose' });
    assert.equal(checkpointRes.status, 204, `${node.id} trust checkpoint status ${checkpointRes.status} ${checkpointRes.body}`);
  }

  const config = {
    cluster: CLUSTER,
    pinnedRegistryKeyHex: pinnedKeyHex,
    seedUrls: NODES.map((node) => ORIGINS[node.id]),
    passkeyEnabled: false,
  };
  const frontend = await startFrontendServer({ certDir, config });
  const refreshTrustCheckpoint = async (nodeId) => {
    const node = nodes[nodeId];
    const trustDbPath = path.join(node.dataDir, 'trust.db');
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
    const challenge = await httpsRequest({ port: node.port, path: '/admin/v1/trust/challenge', certDir });
    assert.equal(challenge.status, 200, `${nodeId} trust challenge status ${challenge.status} ${challenge.body}`);
    const token = run(membershipBin, ['checkpoint', ...membershipArgs, '-node', nodeId, '-challenge', challenge.body.trim(), '-ttl', '5m']);
    const response = await httpsRequest({ port: node.port, path: '/admin/v1/trust/checkpoint', method: 'POST', certDir, body: token, contentType: 'application/jose' });
    assert.equal(response.status, 204, `${nodeId} trust checkpoint refresh status ${response.status} ${response.body}`);
    return response.status;
  };

  return {
    refreshTrustCheckpoint,
    certDir,
    pinnedKeyHex,
    discoveryPayload,
    discoverySignature,
    nodes,
    runtimes,
    frontend,
    origins: ORIGINS,
    frontendOrigin: FRONTEND_ORIGIN,
    async killNode(id, signal = 'SIGKILL') {
      const node = nodes[id];
      if (node.stopped) return;
      node.stopped = true;
      node.child.kill(signal);
      await Promise.race([node.exited, sleep(5000)]);
    },
    async writeLogs() {
      for (const node of NODES) {
        await writeFile(path.join(artifactsDir, `real-multinode-${node.id}.log`), nodes[node.id].logs.join(''));
      }
    },
    async stop() {
      try { frontend.server.close(); } catch { /* ignore */ }
      for (const node of NODES) {
        try { runtimes[node.id].server.close(); } catch { /* ignore */ }
        if (!nodes[node.id].stopped) {
          nodes[node.id].stopped = true;
          try { nodes[node.id].child.kill('SIGTERM'); } catch { /* ignore */ }
        }
      }
      for (const child of children) {
        try { child.kill('SIGKILL'); } catch { /* ignore */ }
      }
      await sleep(300);
      try { await this.writeLogs(); } catch { /* ignore */ }
    },
  };
}

async function pollOperationUi(page, locator, timeoutMs = 25000) {
  const terminal = new Set(['Applied', 'Conflict', 'Rejected', 'Failed', 'Forbidden', 'StaleTrust']);
  const started = Date.now();
  let last = null;
  while (Date.now() - started < timeoutMs) {
    last = await locator.getAttribute('data-status').catch(() => null);
    if (last && terminal.has(last)) return last;
    const button = locator.locator('[data-testid="poll-operation"]');
    if (await button.count()) await button.first().click().catch(() => undefined);
    await page.waitForTimeout(400);
  }
  throw new Error(`operation did not reach terminal status in UI; last=${last}`);
}

async function login(page, loginName, password) {
  await page.waitForSelector('[data-testid="login-screen"]');
  await page.fill('#login-name', loginName);
  await page.fill('#login-password', password);
  await page.click('[data-testid="login-submit"]');
}

async function triggerSwitchOffer(page) {
  for (let attempt = 0; attempt < 2; attempt += 1) {
    const refresh = page.getByRole('button', { name: 'Обновить', exact: true }).first();
    await refresh.click();
    await page.waitForTimeout(450);
  }
  await page.waitForSelector('[data-testid="offer-switch"]', { timeout: 8000 });
}

async function confirmSwitchToNodeB(page) {
  await page.waitForSelector('[data-testid="offer-switch"]');
  const banner = await page.locator('[data-testid="offline-banner"]').innerText();
  assert.match(banner, /Соединение с API-узлом потеряно/);
  assert.match(banner, /устаревшими/);
  const offerText = await page.locator('[data-testid="offer-switch"]').innerText();
  assert.match(offerText, /node-b/);
  await page.locator('[data-testid="offer-switch"]').click();
  const dialog = page.locator('[data-testid="confirm-dialog"]');
  await dialog.waitFor();
  const dialogText = await dialog.innerText();
  assert.match(dialogText, /VPN-подключение/);
  assert.match(dialogText, /node-a → node-b/);
  await dialog.locator('[data-testid="confirm-action"]').click();
  await page.waitForSelector('[data-testid="login-screen"]', { timeout: 10000 });
  const loginText = await page.locator('[data-testid="login-screen"]').innerText();
  assert.match(loginText, /Сессия не принята новым API Node|Сохранён контекст/);
}

async function readStoredOperations(page, cluster = CLUSTER) {
  return page.evaluate((clusterId) => {
    const raw = localStorage.getItem(`avari.operations.v1.${clusterId}`);
    return raw ? JSON.parse(raw) : [];
  }, cluster);
}

async function readStoredDrafts(page, cluster = CLUSTER) {
  return page.evaluate((clusterId) => {
    const raw = localStorage.getItem(`avari.drafts.v1.${clusterId}`);
    return raw ? JSON.parse(raw) : [];
  }, cluster);
}

async function closeExport(page) {
  await page.getByRole('dialog').getByRole('button', { name: 'Закрыть' }).last().click();
  await page.waitForSelector('[data-testid="config-export-sheet"]', { state: 'detached' }).catch(() => undefined);
}

function attachApiLog(page) {
  const entries = [];
  page.on('response', (response) => {
    const url = response.url();
    if (!url.includes('/api/')) return;
    entries.push({
      method: response.request().method(),
      origin: Object.entries(ORIGINS).find(([, origin]) => url.startsWith(origin))?.[0] ?? 'unknown',
      path: new URL(url).pathname,
      status: response.status(),
    });
  });
  return entries;
}

async function main() {
  await ensureArtifacts();
  const runner = new TestRunner('real-multinode');
  let stack;
  let browser;

  try {
    browser = await launchBrowser();
    const adminContext = await browser.newContext({ viewport: { width: 1440, height: 960 }, ignoreHTTPSErrors: true });
    await installProbeDelay(adminContext);
    const adminPage = await adminContext.newPage();
    const adminApi = attachApiLog(adminPage);
    const adminErrors = attachPageDiagnostics(adminPage, { evidence: [] }, 'multinode-admin');
    const state = {
      adminProfileId: '',
      peerProfileId: '',
      peerOperationId: '',
      peerStatusBeforeFailover: '',
      adminOperationId: '',
      adminProfileBId: '',
      adminProfileBOperationId: '',
      lkProfileId: '',
      lkOperationId: '',
      lkProfileBId: '',
      lkProfileBOperationId: '',
      lkContext: null,
      lkPage: null,
      lkApi: null,
      lkErrors: [],
    };

    await runner.run('P10-MULTI-REAL-01', 'Два реальных avari-node: подписанный discovery/registry на два узла, Peers, выбор API Node по RTT', async (entry) => {
      stack = await startMultiNodeStack();
      for (const node of NODES) {
        const discovery = await httpsRequest({ port: node.port, path: '/api/v1/discovery', certDir: stack.certDir });
        assert.equal(discovery.status, 200, `${node.id} discovery status ${discovery.status}`);
        const body = JSON.parse(discovery.body);
        const payloadBytes = Buffer.from(body.payload, 'base64');
        const signatureBytes = Buffer.from(body.signature, 'base64');
        assert.equal(payloadBytes.toString(), stack.discoveryPayload.toString());
        const rootKey = crypto.createPrivateKey(await readFile(path.join(stack.certDir, 'root.key')));
        assert.equal(crypto.verify(null, Buffer.concat([Buffer.from('avari.discovery.v1\0'), payloadBytes]), rootKey, signatureBytes), true);
        const parsed = JSON.parse(payloadBytes.toString());
        assert.deepEqual(parsed.nodes.map((item) => item.id).sort(), ['node-a', 'node-b']);
        const nodeId = await httpsRequest({ port: node.port, path: '/api/v1/node', certDir: stack.certDir });
        assert.equal(nodeId.status, 200);
        assert.match(nodeId.body, new RegExp(`"node_id":"${node.id}"`));
        const ready = await httpsRequest({ port: node.port, path: '/ready', certDir: stack.certDir });
        assert.equal(ready.status, 204, `${node.id} ready status ${ready.status}`);
        const preflight = await httpsRequest({
          port: node.port,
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
        assert.equal(preflight.status, 204, `${node.id} trusted CORS preflight status ${preflight.status}`);
        assert.equal(preflight.headers['access-control-allow-origin'], FRONTEND_ORIGIN);
        assert.equal(preflight.headers['access-control-allow-credentials'], 'true');
        const untrusted = await httpsRequest({
          port: node.port,
          path: '/api/v1/session/commands',
          method: 'OPTIONS',
          certDir: stack.certDir,
          withClientCert: false,
          headers: { Origin: 'https://evil.invalid', 'Access-Control-Request-Method': 'POST' },
        });
        assert.equal(untrusted.status, 403, `${node.id} untrusted CORS preflight status ${untrusted.status}`);
        assert.equal(untrusted.headers['access-control-allow-origin'], undefined);
      }
      const probeRequests = [];
      adminPage.on('request', (request) => {
        if (request.url().endsWith('/api/v1/node')) probeRequests.push(request.url());
      });
      await adminPage.goto(`${FRONTEND_ORIGIN}/admin/`);
      await adminPage.waitForSelector('[data-testid="login-screen"]');
      const loginStatus = await adminPage.locator('[data-testid="login-screen"]').innerText();
      assert.match(loginStatus, /API Node:\s*node-a/);
      await login(adminPage, ADMIN.login, ADMIN.password);
      await adminPage.waitForSelector('.ad-shell', { timeout: 15000 });
      assert.match(await adminPage.locator('.ad-api').innerText(), /node-a/);
      await adminPage.locator('.ad-nav a[href="#settings"]').click();
      await adminPage.waitForSelector('#settings-title');
      const probes = await adminPage.evaluate(() => {
        const table = [...document.querySelectorAll('table')].find((item) => item.textContent?.includes('Origin') && item.textContent?.includes('RTT'));
        if (!table) return null;
        return [...table.querySelectorAll('tbody tr')].map((row) => [...row.querySelectorAll('td')].map((cell) => cell.innerText.trim()));
      });
      assert.ok(probes, 'probes table on settings page');
      const parsedProbes = Object.fromEntries(probes.map((cells) => {
        const rttCell = cells.find((cell) => cell.includes('мс')) ?? '';
        const match = rttCell.match(/(\d+)\s*мс/);
        return [cells[0], { cells, rttMs: match ? Number(match[1]) : null }];
      }));
      assert.ok(parsedProbes['node-a'] && parsedProbes['node-b'], `probes ${JSON.stringify(parsedProbes)}`);
      assert.match(parsedProbes['node-a'].cells.join(' '), /Доступен/);
      assert.match(parsedProbes['node-b'].cells.join(' '), /Доступен/);
      assert.ok(parsedProbes['node-a'].rttMs != null && parsedProbes['node-b'].rttMs != null, 'both probes measured RTT');
      assert.ok(parsedProbes['node-a'].rttMs < parsedProbes['node-b'].rttMs, `expected node-a RTT < node-b RTT: ${JSON.stringify(parsedProbes)}`);
      assert.ok(parsedProbes['node-b'].rttMs >= 150, `expected delayed node-b probe >= 150ms, got ${parsedProbes['node-b'].rttMs}`);
      assert.ok(probeRequests.some((url) => url === `${ORIGINS['node-a']}/api/v1/node`), 'probed node-a');
      assert.ok(probeRequests.some((url) => url === `${ORIGINS['node-b']}/api/v1/node`), 'probed node-b');
      await screenshot(adminPage, entry, 'real-multinode-probes');
      entry.evidence.push({
        nodes: NODES.map((node) => ({ id: node.id, httpsPort: node.port, grpcPort: node.grpc, origin: ORIGINS[node.id] })),
        probes: parsedProbes,
        selectedNode: 'node-a',
        discoverySignedFor: ['node-a', 'node-b'],
        peersConfigured: true,
        cors: { frontendOrigin: FRONTEND_ORIGIN, trustedPreflight: 204, untrustedPreflight: 403 },
        rttDelayMethod: 'Playwright route delay for node-b /api/v1/node only; browser requests go directly to real node origins (no CORS proxy)',
      });
    });

    await runner.run('P10-MULTI-REAL-02', 'Web Admin на node-a: межузловая команда owner node-b автоматически доставлена через Peers → Applied; профиль node-a и Owner export', async (entry) => {
      await adminPage.locator('.ad-nav a[href="#profiles"]').click();
      await adminPage.waitForSelector('#profiles-title');
      await adminPage.getByRole('button', { name: 'Создать профиль' }).click();
      let dialog = adminPage.getByRole('dialog');
      await dialog.locator('#profile-name').fill('Peer Coordinated Profile');
      await dialog.locator('#profile-owner').selectOption('node-b');
      await dialog.getByRole('button', { name: 'Создать', exact: true }).click();
      await adminPage.waitForSelector('.operation-card:has-text("Peer Coordinated Profile")');
      const peerCard = adminPage.locator('.operation-card', { hasText: 'Peer Coordinated Profile' }).first();
      state.peerOperationId = (await peerCard.getAttribute('data-testid'))?.replace('operation-', '') ?? '';
      assert.ok(state.peerOperationId.length > 8, 'peer operation id');
      // v4: owner node-b receives Name/Route/UserID/ServerID in gRPC PendingCommand and applies
      // the command automatically; client must not resend it to the Owner.
      const peerStatus = await pollOperationUi(adminPage, peerCard, 30000);
      assert.equal(peerStatus, 'Applied', `peer operation should be Applied automatically via Peers, got ${peerStatus}`);
      const peerRecord = (await readStoredOperations(adminPage)).find((item) => item.operationId === state.peerOperationId);
      assert.ok(peerRecord?.targetId, 'peer operation target profile id');
      assert.equal(peerRecord?.lastNodeId, 'node-a', 'operation submitted to node-a only');
      state.peerProfileId = peerRecord.targetId;
      state.peerStatusBeforeFailover = peerStatus;
      const confirmed = await httpsRequest({ port: NODES[1].port, path: `/admin/v1/confirmed/node-b/${state.peerProfileId}`, certDir: stack.certDir });
      assert.equal(confirmed.status, 200, `confirmed profile on owner node-b status ${confirmed.status} ${confirmed.body}`);
      const confirmedProfile = JSON.parse(confirmed.body);
      assert.equal(confirmedProfile.ID, state.peerProfileId);
      assert.equal(confirmedProfile.OwnerID, 'node-b');
      assert.equal(confirmedProfile.Protocol, 'AmneziaWG');
      const ownerAudit = await httpsRequest({ port: NODES[1].port, path: `/admin/v1/audit/${state.peerOperationId}`, certDir: stack.certDir });
      assert.equal(ownerAudit.status, 200, `node-b audit status ${ownerAudit.status} ${ownerAudit.body}`);
      const auditEntries = JSON.parse(ownerAudit.body);
      const denied = Array.isArray(auditEntries) ? auditEntries.filter((item) => item.stage === 'admission' && item.outcome === 'Denied') : [];
      assert.equal(denied.length, 0, `owner node-b must not deny peer-replicated command: ${ownerAudit.body.slice(0, 600)}`);
      const appliedOnOwner = Array.isArray(auditEntries) && auditEntries.some((item) => item.outcome === 'Applied');
      assert.ok(appliedOnOwner, `owner node-b audit must show Applied: ${ownerAudit.body.slice(0, 600)}`);

      await adminPage.getByRole('button', { name: 'Создать профиль' }).click();
      dialog = adminPage.getByRole('dialog');
      await dialog.locator('#profile-name').fill('Multi Admin Profile A');
      await dialog.locator('#profile-owner').selectOption('node-a');
      await dialog.getByRole('button', { name: 'Создать', exact: true }).click();
      await adminPage.waitForSelector('.operation-card:has-text("Multi Admin Profile A")');
      const adminCard = adminPage.locator('.operation-card', { hasText: 'Multi Admin Profile A' }).first();
      state.adminOperationId = (await adminCard.getAttribute('data-testid'))?.replace('operation-', '') ?? '';
      const adminStatus = await pollOperationUi(adminPage, adminCard, 30000);
      assert.equal(adminStatus, 'Applied', `admin profile A operation status ${adminStatus}`);
      const adminRecord = (await readStoredOperations(adminPage)).find((item) => item.operationId === state.adminOperationId);
      state.adminProfileId = adminRecord?.targetId ?? '';
      assert.ok(state.adminProfileId.length > 8, 'admin profile A id');
      await adminPage.locator('.ad-nav a[href="#profiles"]').click();
      await adminPage.waitForSelector(`[data-testid="profile-row-${state.adminProfileId}"]`);
      const row = adminPage.locator(`[data-testid="profile-row-${state.adminProfileId}"]`);
      assert.match(await row.innerText(), /Multi Admin Profile A/);
      await row.getByRole('button', { name: 'Экспорт' }).click();
      await adminPage.waitForSelector('[data-testid="export-ready"]', { timeout: 10000 });
      const exportText = await adminPage.locator('[data-testid="config-export-sheet"]').innerText();
      assert.match(exportText, /node-a/);
      assert.match(exportText, /Конфигурация готова/);
      await closeExport(adminPage);
      entry.evidence.push({
        peerOperationId: state.peerOperationId,
        peerProfileId: state.peerProfileId,
        peerStatus,
        peerAutoDeliveredViaPeers: true,
        peerAdmissionDeniedOnOwnerB: denied.length,
        peerConfirmedOnOwner: 'node-b',
        adminOperationId: state.adminOperationId,
        adminProfileId: state.adminProfileId,
        adminStatus,
        exportOwnerA: 'node-a',
      });
    });

    await runner.run('P10-MULTI-REAL-03', 'Web ЛК на node-a: профиль → Applied, Owner export и сохранённый черновик формы', async (entry) => {
      state.lkContext = await browser.newContext({ viewport: { width: 1280, height: 900 }, ignoreHTTPSErrors: true });
      await installProbeDelay(state.lkContext);
      state.lkPage = await state.lkContext.newPage();
      state.lkApi = attachApiLog(state.lkPage);
      state.lkErrors = attachPageDiagnostics(state.lkPage, { evidence: [] }, 'multinode-lk');
      await state.lkPage.goto(`${FRONTEND_ORIGIN}/lk/`);
      await login(state.lkPage, USER.login, USER.password);
      await state.lkPage.waitForSelector('[data-lk-shell]', { timeout: 15000 });
      assert.match(await state.lkPage.locator('.lk-api').innerText(), /node-a/);
      await state.lkPage.locator('.lk-sidebar a[href="#keys"]').click();
      await state.lkPage.waitForSelector('#lk-keys-title');
      await state.lkPage.getByRole('button', { name: 'Создать ключ' }).first().click();
      let dialog = state.lkPage.getByRole('dialog');
      await dialog.locator('#lk-create-name').fill('Multi LK Key A');
      await dialog.locator('#lk-create-server').selectOption('node-a');
      await dialog.getByRole('button', { name: 'Создать ключ' }).click();
      await state.lkPage.waitForSelector('[role="dialog"]', { state: 'detached', timeout: 10000 }).catch(() => undefined);
      await state.lkPage.waitForTimeout(400);
      await state.lkPage.locator('.lk-sidebar a[href="#operations"]').click();
      await state.lkPage.waitForSelector('[data-testid="lk-operation-list"] .operation-card');
      const opCard = state.lkPage.locator('[data-testid="lk-operation-list"] .operation-card').first();
      state.lkOperationId = (await opCard.getAttribute('data-testid'))?.replace('operation-', '') ?? '';
      const lkStatus = await pollOperationUi(state.lkPage, opCard, 30000);
      assert.equal(lkStatus, 'Applied', `LK profile A status ${lkStatus}`);
      const lkRecord = (await readStoredOperations(state.lkPage)).find((item) => item.operationId === state.lkOperationId);
      state.lkProfileId = lkRecord?.targetId ?? '';
      assert.ok(state.lkProfileId.length > 8, 'LK profile A id');
      await state.lkPage.locator('.lk-sidebar a[href="#keys"]').click();
      await state.lkPage.waitForSelector(`[data-testid="lk-profile-${state.lkProfileId}"]`, { timeout: 10000 });
      const article = state.lkPage.locator(`[data-testid="lk-profile-${state.lkProfileId}"]`);
      assert.match(await article.innerText(), /Multi LK Key A/);
      await article.getByRole('button', { name: 'Получить конфигурацию' }).click();
      await state.lkPage.waitForSelector('[data-testid="export-ready"]', { timeout: 10000 });
      assert.match(await state.lkPage.locator('[data-testid="config-export-sheet"]').innerText(), /node-a/);
      await closeExport(state.lkPage);

      await state.lkPage.getByRole('button', { name: 'Создать ключ' }).first().click();
      dialog = state.lkPage.getByRole('dialog');
      await dialog.locator('#lk-create-name').fill('Черновик через переключение');
      await dialog.locator('#lk-create-route').selectOption('Double Hop');
      await dialog.getByRole('button', { name: 'Отмена' }).click();
      await state.lkPage.waitForSelector('[role="dialog"]', { state: 'detached' }).catch(() => undefined);
      const drafts = await readStoredDrafts(state.lkPage);
      assert.equal(drafts.find((item) => item.id === 'lk-create-profile')?.payload?.name, 'Черновик через переключение');
      assert.equal(drafts.find((item) => item.id === 'lk-create-profile')?.payload?.route, 'Double Hop');
      entry.evidence.push({ lkOperationId: state.lkOperationId, lkProfileId: state.lkProfileId, lkStatus, draftSaved: true, exportOwnerA: 'node-a' });
    });

    await runner.run('P10-MULTI-REAL-04', 'Failover Web Admin: остановка node-a → подтверждаемое переключение на node-b → 401/повторный вход → OperationID/статус, Owner export и VPN-профиль', async (entry) => {
      await stack.killNode('node-a', 'SIGKILL');
      await assert.rejects(() => httpsRequest({ port: NODES[0].port, path: '/live', certDir: stack.certDir, withClientCert: false }));
      await adminPage.locator('.ad-nav a[href="#profiles"]').click();
      await adminPage.waitForSelector('#profiles-title');
      await triggerSwitchOffer(adminPage);
      await confirmSwitchToNodeB(adminPage);
      const probe401 = adminApi.find((item) => item.origin === 'node-b' && item.path === '/api/v1/operations/session-probe' && item.method === 'GET' && item.status === 401);
      assert.ok(probe401, `expected GET session-probe 401 on node-b, got ${JSON.stringify(adminApi.slice(-20))}`);
      await login(adminPage, ADMIN.login, ADMIN.password);
      await adminPage.waitForSelector('.ad-shell', { timeout: 15000 });
      await adminPage.waitForSelector('.ad-api');
      assert.match(await adminPage.locator('.ad-api').innerText(), /node-b/);
      const storedAfterLogin = await readStoredOperations(adminPage);
      const peerOp = storedAfterLogin.find((item) => item.operationId === state.peerOperationId);
      const adminOp = storedAfterLogin.find((item) => item.operationId === state.adminOperationId);
      assert.equal(adminOp?.status, 'Applied', 'admin operation status retained after failover');
      assert.equal(peerOp?.operationId, state.peerOperationId);
      assert.equal(peerOp?.status, 'Applied', 'peer operation was already Applied via Peers and retained after failover');
      await adminPage.locator('.ad-nav a[href="#operations"]').click();
      await adminPage.waitForSelector(`[data-testid="operation-${state.peerOperationId}"]`);
      await adminPage.waitForSelector(`[data-testid="operation-${state.adminOperationId}"]`);
      assert.match(await adminPage.locator(`[data-testid="operation-${state.peerOperationId}"]`).innerText(), /Applied|Применено/);
      assert.match(await adminPage.locator(`[data-testid="operation-${state.adminOperationId}"]`).innerText(), /Applied|Применено/);
      const storedAfterResume = await readStoredOperations(adminPage);
      assert.equal(storedAfterResume.find((item) => item.operationId === state.peerOperationId)?.status, 'Applied');

      await adminPage.locator('.ad-nav a[href="#profiles"]').click();
      await adminPage.waitForSelector(`[data-testid="profile-row-${state.peerProfileId}"]`, { timeout: 15000 });
      const peerRow = adminPage.locator(`[data-testid="profile-row-${state.peerProfileId}"]`);
      assert.match(await peerRow.innerText(), /Peer Coordinated Profile/);
      assert.match(await peerRow.innerText(), /node-b/);
      await peerRow.getByRole('button', { name: 'Экспорт' }).click();
      await adminPage.waitForSelector('[data-testid="export-ready"]', { timeout: 10000 });
      const peerExport = await adminPage.locator('[data-testid="config-export-sheet"]').innerText();
      assert.match(peerExport, /node-b/);
      assert.match(peerExport, /Конфигурация готова/);
      await closeExport(adminPage);

      await adminPage.getByRole('button', { name: 'Создать профиль' }).click();
      const dialog = adminPage.getByRole('dialog');
      await dialog.locator('#profile-name').fill('Multi Admin Profile B');
      await dialog.locator('#profile-owner').selectOption('node-b');
      await dialog.getByRole('button', { name: 'Создать', exact: true }).click();
      await adminPage.waitForSelector('.operation-card:has-text("Multi Admin Profile B")');
      const newCard = adminPage.locator('.operation-card', { hasText: 'Multi Admin Profile B' }).first();
      state.adminProfileBOperationId = (await newCard.getAttribute('data-testid'))?.replace('operation-', '') ?? '';
      const newStatus = await pollOperationUi(adminPage, newCard, 30000);
      assert.equal(newStatus, 'Applied', `admin profile B status ${newStatus}`);
      const newRecord = (await readStoredOperations(adminPage)).find((item) => item.operationId === state.adminProfileBOperationId);
      state.adminProfileBId = newRecord?.targetId ?? '';
      assert.ok(state.adminProfileBId.length > 8);
      await adminPage.locator('.ad-nav a[href="#profiles"]').click();
      await adminPage.waitForSelector(`[data-testid="profile-row-${state.adminProfileBId}"]`, { timeout: 15000 });
      const newRow = adminPage.locator(`[data-testid="profile-row-${state.adminProfileBId}"]`);
      assert.match(await newRow.innerText(), /Multi Admin Profile B/);
      await newRow.getByRole('button', { name: 'Экспорт' }).click();
      await adminPage.waitForSelector('[data-testid="export-ready"]', { timeout: 10000 });
      assert.match(await adminPage.locator('[data-testid="config-export-sheet"]').innerText(), /node-b/);
      await closeExport(adminPage);

      assert.equal(stack.runtimes['node-a'].profiles.has(state.adminProfileId), true, 'owner node-a VPN profile state retained in runtime');
      assert.equal(stack.runtimes['node-a'].profiles.has(state.lkProfileId), true, 'owner node-a LK VPN profile state retained in runtime');
      assert.equal(stack.runtimes['node-b'].profiles.has(state.peerProfileId), true, 'owner node-b peer profile present in runtime');
      assert.equal(existsSync(path.join(stack.nodes['node-a'].dataDir, 'operations.db')), true, 'node-a data dir retained');
      assert.equal(existsSync(path.join(stack.nodes['node-a'].dataDir, 'auth.db')), true, 'node-a auth db retained');
      await screenshot(adminPage, entry, 'real-multinode-admin-node-b');
      entry.evidence.push({
        killedNode: 'node-a',
        sessionProbe401: probe401,
        selectedNode: 'node-b',
        retainedOperationIds: [state.peerOperationId, state.adminOperationId],
        peerOperationAutoAppliedBeforeFailover: state.peerStatusBeforeFailover,
        peerOperationStatusAfterFailover: 'Applied',
        exportPeerProfileOwner: 'node-b',
        newProfileOperationId: state.adminProfileBOperationId,
        newProfileId: state.adminProfileBId,
        vpnRuntimeProfilesRetained: {
          nodeA: [state.adminProfileId, state.lkProfileId],
          nodeB: [state.peerProfileId, state.adminProfileBId],
        },
      });
    });

    await runner.run('P10-MULTI-REAL-05', 'Failover Web ЛК: 401/повторный вход с сохранением OperationID, черновика и статуса; новый профиль node-b и Owner export', async (entry) => {
      const lkPage = state.lkPage;
      await lkPage.locator('.lk-sidebar a[href="#keys"]').click();
      await lkPage.waitForSelector('#lk-keys-title');
      await triggerSwitchOffer(lkPage);
      await confirmSwitchToNodeB(lkPage);
      const loginText = await lkPage.locator('[data-testid="login-screen"]').innerText();
      assert.match(loginText, /Черновик и операции сохранены|Сохранён контекст/);
      const probe401 = state.lkApi.find((item) => item.origin === 'node-b' && item.path === '/api/v1/operations/session-probe' && item.method === 'GET' && item.status === 401);
      assert.ok(probe401, `expected GET session-probe 401 on node-b for Web LK, got ${JSON.stringify(state.lkApi.slice(-20))}`);
      const draftsBefore = await readStoredDrafts(lkPage);
      assert.equal(draftsBefore.find((item) => item.id === 'lk-create-profile')?.payload?.name, 'Черновик через переключение');
      await login(lkPage, USER.login, USER.password);
      await lkPage.waitForSelector('[data-lk-shell]', { timeout: 15000 });
      assert.match(await lkPage.locator('.lk-api').innerText(), /node-b/);
      const retained = (await readStoredOperations(lkPage)).find((item) => item.operationId === state.lkOperationId);
      assert.equal(retained?.status, 'Applied', 'LK operation status retained after failover');
      await lkPage.locator('.lk-sidebar a[href="#operations"]').click();
      await lkPage.waitForSelector(`[data-testid="lk-operation-list"] [data-testid="operation-${state.lkOperationId}"]`);
      assert.match(await lkPage.locator(`[data-testid="operation-${state.lkOperationId}"]`).innerText(), /Applied|Применено/);

      await lkPage.locator('.lk-sidebar a[href="#keys"]').click();
      await lkPage.waitForSelector('#lk-keys-title');
      await lkPage.getByRole('button', { name: 'Создать ключ' }).first().click();
      const dialog = lkPage.getByRole('dialog');
      assert.equal(await dialog.locator('#lk-create-name').inputValue(), 'Черновик через переключение');
      assert.equal(await dialog.locator('#lk-create-route').inputValue(), 'Double Hop');
      await dialog.locator('#lk-create-name').fill('Multi LK Key B');
      await dialog.locator('#lk-create-server').selectOption('node-b');
      await dialog.locator('#lk-create-route').selectOption('Direct');
      await dialog.getByRole('button', { name: 'Создать ключ' }).click();
      await lkPage.waitForTimeout(400);
      await lkPage.locator('.lk-sidebar a[href="#operations"]').click();
      await lkPage.waitForSelector('[data-testid="lk-operation-list"] .operation-card');
      const allOps = await readStoredOperations(lkPage);
      const createdB = allOps.find((item) => item.title?.includes('Multi LK Key B'));
      assert.ok(createdB, 'new LK operation record stored');
      state.lkProfileBOperationId = createdB.operationId;
      state.lkProfileBId = createdB.targetId;
      const cardB = lkPage.locator(`[data-testid="lk-operation-list"] [data-testid="operation-${state.lkProfileBOperationId}"]`);
      await cardB.waitFor();
      const statusB = await pollOperationUi(lkPage, cardB, 30000);
      assert.equal(statusB, 'Applied', `LK profile B status ${statusB}`);
      await lkPage.locator('.lk-sidebar a[href="#keys"]').click();
      await lkPage.waitForSelector(`[data-testid="lk-profile-${state.lkProfileBId}"]`, { timeout: 10000 });
      const articleB = lkPage.locator(`[data-testid="lk-profile-${state.lkProfileBId}"]`);
      assert.match(await articleB.innerText(), /Multi LK Key B/);
      await articleB.getByRole('button', { name: 'Получить конфигурацию' }).click();
      await lkPage.waitForSelector('[data-testid="export-ready"]', { timeout: 10000 });
      const exportB = await lkPage.locator('[data-testid="config-export-sheet"]').innerText();
      assert.match(exportB, /node-b/);
      assert.match(exportB, /Конфигурация готова/);
      await closeExport(lkPage);
      const draftsAfter = await readStoredDrafts(lkPage);
      assert.equal(draftsAfter.some((item) => item.id === 'lk-create-profile'), false, 'draft cleared after submit');
      assert.equal(stack.runtimes['node-b'].profiles.has(state.lkProfileBId), true, 'owner node-b LK profile present in runtime');
      await screenshot(lkPage, entry, 'real-multinode-lk-node-b');
      entry.evidence.push({
        sessionProbe401: probe401,
        draftRestored: true,
        retainedOperationId: state.lkOperationId,
        newOperationId: state.lkProfileBOperationId,
        newProfileId: state.lkProfileBId,
        exportOwner: 'node-b',
      });
    });

    await runner.run('P10-MULTI-REAL-06', 'Двухузловой v6: регистрация → pending login denied → approve на node-b → login → create → Applied → Owner export → role:assign', async (entry) => {
      const v6 = { login: 'multi.user@lab.invalid', password: 'synthetic strong pass 2026', name: 'Multi User', actorId: '', profileId: '' };
      const v6Context = await browser.newContext({ viewport: { width: 1280, height: 900 }, ignoreHTTPSErrors: true });
      const v6Page = await v6Context.newPage();
      const v6Errors = attachPageDiagnostics(v6Page, { evidence: [] }, 'multinode-lk-v6');
      try {
        await v6Page.goto(`${FRONTEND_ORIGIN}/lk/`);
        await v6Page.waitForSelector('[data-testid="login-screen"]');
        await v6Page.click('[data-testid="show-register"]');
        await v6Page.fill('[data-testid="register-login"]', v6.login);
        await v6Page.fill('[data-testid="register-password"]', v6.password);
        await v6Page.fill('[data-testid="register-name"]', v6.name);
        await v6Page.click('[data-testid="register-submit"]');
        await v6Page.waitForSelector('[data-testid="registration-pending"]');
        await v6Page.click('[data-testid="pending-back"]');
        await v6Page.fill('#login-name', v6.login);
        await v6Page.fill('#login-password', v6.password);
        await v6Page.click('[data-testid="login-submit"]');
        await v6Page.waitForSelector('[data-testid="login-error"]');
        assert.match(await v6Page.locator('[data-testid="login-error"]').innerText(), /Ожидает одобрения|ожидает одобрения/);
        const pendingCookies = await v6Context.cookies();
        assert.equal(pendingCookies.some((cookie) => cookie.name === '__Host-avari_session' && cookie.value), false);

        await adminPage.locator('.ad-nav a[href="#requests"]').click();
        await adminPage.waitForSelector('#requests-title');
        await adminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
        await adminPage.waitForFunction((login) => [...document.querySelectorAll('.ad-request')].some((el) => el.textContent?.includes(login)), v6.login, { timeout: 10000 });
        await adminPage.locator('.ad-request', { hasText: v6.login }).first().getByRole('button', { name: 'Одобрить' }).click();
        const approveDialog = adminPage.locator('[data-testid="confirm-dialog"]');
        await approveDialog.waitFor();
        await approveDialog.locator('[data-testid="confirm-action"]').click();
        await adminPage.waitForSelector('[data-testid="confirm-dialog"]', { state: 'detached', timeout: 15000 });
        await adminPage.waitForFunction(() => document.querySelector('[data-testid="result-notice"]')?.innerText.includes('Операция применена'), null, { timeout: 10000 });
        await adminPage.waitForFunction((login) => [...document.querySelectorAll('.ad-history-row')].some((el) => el.textContent?.includes(login) && /Одобрена/.test(el.textContent ?? '')), v6.login, { timeout: 10000 });
        await stack.refreshTrustCheckpoint('node-b');
        const rolesAfterApprove = await adminPage.evaluate(async (nodeOrigin) => (await fetch(`${nodeOrigin}/api/v1/roles`, { credentials: 'include' })).json(), ORIGINS['node-b']);
        const account = rolesAfterApprove.accounts.find((item) => item.login === v6.login);
        assert.ok(account, 'registered account visible on node-b');
        v6.actorId = account.actor_id;

        await v6Page.fill('#login-name', v6.login);
        await v6Page.fill('#login-password', v6.password);
        await v6Page.click('[data-testid="login-submit"]');
        await v6Page.waitForSelector('[data-lk-shell]', { timeout: 15000 });
        await v6Page.waitForSelector('.lk-api');
        assert.match(await v6Page.locator('.lk-api').innerText(), /node-b/);
        await v6Page.locator('.lk-sidebar a[href="#keys"]').click();
        await v6Page.waitForSelector('#lk-keys-title');
        await v6Page.getByRole('button', { name: 'Создать ключ' }).first().click();
        const dialog = v6Page.getByRole('dialog');
        await dialog.locator('#lk-create-name').fill('Multi Registered Key');
        await dialog.locator('#lk-create-server').selectOption('node-b');
        await dialog.getByRole('button', { name: 'Создать ключ' }).click();
        await v6Page.waitForTimeout(400);
        await v6Page.locator('.lk-sidebar a[href="#operations"]').click();
        await v6Page.waitForSelector('[data-testid="lk-operation-list"] .operation-card');
        const opCard = v6Page.locator('[data-testid="lk-operation-list"] .operation-card').first();
        const opId = (await opCard.getAttribute('data-testid'))?.replace('operation-', '') ?? '';
        const finalStatus = await pollOperationUi(v6Page, opCard, 30000);
        assert.equal(finalStatus, 'Applied', `multi v6 create status ${finalStatus}`);
        const stored = await readStoredOperations(v6Page);
        v6.profileId = stored.find((item) => item.operationId === opId)?.targetId ?? '';
        await v6Page.locator('.lk-sidebar a[href="#keys"]').click();
        await v6Page.waitForSelector(`[data-testid="lk-profile-${v6.profileId}"]`, { timeout: 10000 });
        const article = v6Page.locator(`[data-testid="lk-profile-${v6.profileId}"]`);
        await article.getByRole('button', { name: 'Получить конфигурацию' }).click();
        await v6Page.waitForSelector('[data-testid="export-ready"]', { timeout: 10000 });
        assert.match(await v6Page.locator('[data-testid="config-export-sheet"]').innerText(), /node-b/);
        await closeExport(v6Page);

        await adminPage.locator('.ad-nav a[href="#roles"]').click();
        await adminPage.waitForSelector('#roles-title');
        await adminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
        await adminPage.waitForSelector(`[data-testid="role-account-${v6.actorId}"]`);
        await adminPage.locator(`#role-select-${v6.actorId}`).selectOption('web-admin');
        await adminPage.locator(`[data-testid="role-assign-${v6.actorId}"]`).click();
        const roleDialog = adminPage.locator('[data-testid="confirm-dialog"]');
        await roleDialog.waitFor();
        await roleDialog.locator('[data-testid="confirm-action"]').click();
        await adminPage.waitForSelector('[data-testid="confirm-dialog"]', { state: 'detached', timeout: 15000 });
        await adminPage.waitForFunction((id) => document.querySelector(`[data-testid="role-account-${id}"]`)?.textContent?.includes('web-admin'), v6.actorId, { timeout: 10000 });
        const afterRole = await adminPage.evaluate(async (nodeOrigin) => (await fetch(`${nodeOrigin}/api/v1/roles`, { credentials: 'include' })).json(), ORIGINS['node-b']);
        const promoted = afterRole.accounts.find((item) => item.actor_id === v6.actorId);
        assert.equal(promoted?.role, 'web-admin');
        assert.equal(promoted?.version, 2);
        assert.ok(v6Errors.filter((error) => !error.includes('Failed to load resource')).length === 0);
        await screenshot(v6Page, entry, 'real-multinode-lk-registered');
        await screenshot(adminPage, entry, 'real-multinode-roles');
        entry.evidence.push({ registered: v6.login, approvedAccount: v6.actorId, createOperationId: opId, createStatus: finalStatus, profileId: v6.profileId, exportOwner: 'node-b', promoted: { role: promoted.role, version: promoted.version } });
      } finally {
        await v6Context.close();
      }
    });

    assert.deepEqual(adminErrors, [], `Web Admin console errors: ${adminErrors.join('; ')}`);
    assert.deepEqual(state.lkErrors, [], `Web LK console errors: ${state.lkErrors.join('; ')}`);
    await state.lkContext.close();
    await adminContext.close();
  } finally {
    if (browser) await browser.close().catch(() => undefined);
    if (stack) await stack.stop();
  }

  const report = await runner.writeReport({
    build: {
      commit: (() => { try { return run('git', ['rev-parse', 'HEAD'], { cwd: repoRoot }); } catch { return 'unknown'; } })(),
      contract_tag: 'contracts/e06-v8',
      contract_merge_sha: (() => { try { return run('git', ['rev-parse', 'contracts/e06-v8'], { cwd: repoRoot }); } catch { return 'unknown'; } })(),
      environment: 'local macOS isolated two real avari-node processes (shared synthetic PKI, mTLS Peers, signed discovery for two real node HTTPS origins, per-node fake Unix runtime, separate HTTPS static frontend origin; browser calls real node origins cross-origin via Node credentialed CORS, no CORS/API proxy; RTT determinism via Playwright route delay on node-b /api/v1/node only; synthetic accounts, Auth.Registration, grant v3/v5/v6/v7/v8, profiles/config/billing only)',
      backend_dir: process.env.AVARI_BACKEND_DIR || path.join(repoRoot, 'backend'),
    },
    note: 'Real two-node failover E2E on contracts/e06-v8 (full v6+v7+v8): signed discovery for two real node origins with Node CORS, RTT selection, automatic cross-node create delivery via Peers metadata, confirmable switch after node-a SIGKILL, 401 session probe on node-b, password reauthentication, preserved OperationID/status/draft, Owner export and VPN profile state, plus v6 self-registration -> pending login denied -> admin approve on node-b -> login -> create -> Applied -> Owner export -> role:assign promote. No test-only CORS proxy; browser talks directly to real node origins.',
  });
  if (report.summary.fail > 0) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(1);
});
