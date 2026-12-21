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
const ADMIN = { actorId: 'admin-main', login: 'admin@lab.invalid', password: 'admin-synthetic-pass', role: 'web-admin' };
const USER = { actorId: 'user-main', login: 'user@lab.invalid', password: 'user-synthetic-pass', role: 'user', telegramId: 424242 };

const ADMIN_ACTIONS = [
  'profile:read', 'create', 'revoke', 'rotate', 'critical:rotate',
  'user:read', 'user:write',
  'membership:read', 'trust:read', 'grant:read',
  'node:read', 'cascade:read', 'request:read',
  'audit:read', 'operation:read',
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
    const output = run(membershipBin, ['issue-session-grant', ...membershipArgs, '-grant', id, '-actor', actorId, '-role', role, '-node', NODE_ID, '-profile', '*', '-scope', action, '-ttl', '1h']);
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
  return {
    child,
    fakeRuntime,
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
      try { fakeRuntime.server.close(); } catch { /* ignore */ }
      try { child.kill('SIGTERM'); } catch { /* ignore */ }
      await new Promise((resolve) => setTimeout(resolve, 300));
    },
  };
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

      await runner.run('P10-REAL-09', 'Web Admin реальный API: незавершённые backend-срезы отключены/помечены и не показывают заглушки', async (entry) => {
        const limitedSections = ['monitoring', 'requests', 'trust', 'roles', 'nodes', 'cascades', 'billing'];
        const disabledSections = [];
        for (const id of limitedSections) {
          const link = adminPage.locator(`.ad-nav a[href="#${id}"]`);
          assert.equal(await link.count(), 1, `nav item ${id} should be present in API mode`);
          assert.equal(await link.getAttribute('aria-disabled'), 'true', `nav item ${id} should be aria-disabled`);
          const text = await link.innerText();
          assert.match(text, /Недоступно/, `nav item ${id} should carry unavailable badge`);
          const title = await link.getAttribute('title');
          assert.match(title ?? '', /contracts\/e06-v4|не реализован/i, `nav item ${id} should explain backend limitation`);
          disabledSections.push(id);
        }
        await adminPage.locator('.ad-nav a[href="#monitoring"]').evaluate((element) => element.click());
        await adminPage.waitForSelector('[data-testid="result-notice"]');
        const noticeText = await adminPage.locator('[data-testid="result-notice"]').innerText();
        assert.match(noticeText, /Мониторинг/);
        assert.match(noticeText, /Collector/);
        assert.match(noticeText, /contracts\/e06-v4/);
        await adminPage.evaluate(() => { location.hash = '#billing'; });
        await adminPage.waitForSelector('[data-testid="backend-unavailable-section"]');
        assert.match(await adminPage.locator('[data-testid="backend-unavailable-section"] h1').innerText(), /Биллинг: раздел недоступен/);
        assert.match(await adminPage.locator('[data-testid="backend-unavailable-notice"]').innerText(), /backend-срез|заглушку/i);

        await adminPage.locator('.ad-nav a[href="#profiles"]').click();
        await adminPage.waitForSelector('#profiles-title');
        await adminPage.waitForSelector(`[data-testid="profile-row-${adminProfileId}"]`);
        const blockNotice = adminPage.locator('[data-testid="backend-unavailable-block"]');
        await blockNotice.waitFor();
        assert.match(await blockNotice.innerText(), /block\/unblock/);
        assert.match(await blockNotice.innerText(), /400 unsupported_action/);
        const blockButton = adminPage.locator(`[data-testid="profile-row-${adminProfileId}"]`).getByRole('button', { name: 'Заблокировать' });
        assert.equal(await blockButton.isDisabled(), true, 'block/unblock button must be disabled on real API');
        assert.match((await blockButton.getAttribute('title')) ?? '', /400 unsupported_action/);

        await adminPage.locator('.ad-nav a[href="#settings"]').click();
        await adminPage.waitForSelector('#settings-title');
        const limitations = adminPage.locator('[data-testid="backend-limitations"]');
        await limitations.waitFor();
        const limitationsText = await limitations.innerText();
        for (const label of ['Мониторинг', 'Заявки', 'Доступ и доверие', 'Роли', 'Узлы', 'Каскады', 'Биллинг', 'Блокировка/разблокировка профиля']) {
          assert.match(limitationsText, new RegExp(label.replace('/', '\\/')));
        }
        assert.match(limitationsText, /contracts\/e06-v4/);
        await screenshot(adminPage, entry, 'real-web-admin-backend-limits');
        entry.evidence.push({ disabledSections, disabledBadge: 'Недоступно', unavailableSectionRendered: 'billing', blockUnblockDisabledWithReason: true, settingsLimitationsPanel: true });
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
          return { profiles, session, selfProfiles: list };
        }, NODE_ORIGIN);
        assert.ok(Array.isArray(foreign.selfProfiles.profiles));
        assert.equal(foreign.selfProfiles.profiles.some((item) => item.name === 'Real Admin Profile'), false);
        // /api/v1/profiles requires admin role -> 403 for user.
        const adminListResponse = await lkPage.evaluate(async (nodeOrigin) => {
          const response = await fetch(`${nodeOrigin}/api/v1/profiles`, { credentials: 'include' });
          return { status: response.status, body: await response.json().catch(() => null) };
        }, NODE_ORIGIN);
        assert.equal(adminListResponse.status, 403);
        entry.evidence.push({ operationId, lkProfileId, foreignAdminListStatus: adminListResponse.status });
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
      contract_tag: 'contracts/e06-v4',
      contract_merge_sha: (() => { try { return run('git', ['rev-parse', 'contracts/e06-v4'], { cwd: repoRoot }); } catch { return '656a306'; } })(),
      environment: 'local macOS isolated real avari-node + fake Unix runtime + separate HTTPS static frontend origin; browser calls real node origin cross-origin via Node credentialed CORS (no API/CORS proxy); synthetic Auth.Accounts, TMA test key, Auth.Passkey (Chromium CDP virtual authenticator), grant v3/v4, signed discovery, synthetic profiles/config only',
      backend_dir: process.env.AVARI_BACKEND_DIR || path.join(repoRoot, 'backend'),
    },
    note: 'Real avari-node E2E on contracts/e06-v4: trusted-origin CORS and untrusted 403 preflight, password login, cookie+CSRF, grant v3/v4 session commands (billing/limit grants), discovery, Owner export (session), audit, Conflict/403, rotate metadata preserved (name/route/user_id/server_id) and user self-list/export after admin rotate, TMA Ed25519 initData, passkey WebAuthn register/login/step-up; unfinished backend sections are disabled/marked with explicit reason in Web Admin (no stub pages). Remaining backend gaps: block/unblock handler, session mutations/read forms for admin domains, Collector proxy, owner export across nodes, real Telegram clients.',
  });
  if (report.summary.fail > 0) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(1);
});
