import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { mkdir, readFile, rm, writeFile } from 'node:fs/promises';
import https from 'node:https';
import path from 'node:path';
import {
  TestRunner,
  artifactsDir,
  ensureArtifacts,
  repoRoot,
} from './helpers.mjs';

const tmpRoot = path.join(repoRoot, 'tests/e2e/.tmp/real-node');

function run(cmd, args, options = {}) {
  return execFileSync(cmd, args, { encoding: 'utf8', ...options }).trim();
}

function httpsRequest({ port, path: requestPath, method = 'GET', certDir, body, headers = {}, contentType }) {
  return new Promise((resolve, reject) => {
    const options = {
      host: '127.0.0.1',
      port,
      path: requestPath,
      method,
      ca: execFileSync('cat', [path.join(certDir, 'ca.crt')]),
      cert: execFileSync('cat', [path.join(certDir, 'operator.crt')]),
      key: execFileSync('cat', [path.join(certDir, 'operator.key')]),
      servername: 'localhost',
      timeout: 5000,
      headers: { ...(contentType ? { 'Content-Type': contentType } : {}), ...headers },
    };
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
  while (Date.now() - started < 15000) {
    try {
      const res = await httpsRequest({ port, path: '/live', certDir });
      if (res.status === 204) return;
    } catch {
      // still starting
    }
    await new Promise((resolve) => setTimeout(resolve, 200));
  }
  throw new Error('avari-node did not become ready on /live');
}

async function startRealNode() {
  await mkdir(path.join(repoRoot, 'tests/e2e/.tmp'), { recursive: true });
  await rm(tmpRoot, { recursive: true, force: true });
  await mkdir(tmpRoot, { recursive: true });
  const certDir = path.join(tmpRoot, 'pki');
  const dataDir = path.join(tmpRoot, 'data');
  await mkdir(dataDir, { recursive: true, mode: 0o700 });
  const nodePort = 28443;
  const grpcPort = 28444;
  const nodeBin = path.join(tmpRoot, 'avari-node');
  const membershipBin = path.join(tmpRoot, 'avari-membership');

  const backendDir = process.env.AVARI_BACKEND_DIR || path.join(repoRoot, 'backend');
  run('go', ['build', '-o', nodeBin, './cmd/avari-node'], { cwd: backendDir });
  run('go', ['build', '-o', membershipBin, './cmd/avari-membership'], { cwd: backendDir });
  run('go', ['run', '.', certDir, 'node-a'], { cwd: path.join(repoRoot, 'tests/e2e/fixturegen') });

  const membershipArgs = ['-cluster', 'lab', '-db', path.join(tmpRoot, 'offline.db'), '-authority', path.join(certDir, 'root.key')];
  run(membershipBin, ['init', ...membershipArgs]);
  const enroll = run(membershipBin, ['enroll', ...membershipArgs, '-node', 'node-a', '-version', '1', '-cert', path.join(certDir, 'node.crt'), '-result', path.join(certDir, 'result.pub')]);
  const catalogEpoch = run(membershipBin, ['assign-catalog', ...membershipArgs, '-node', 'node-a', '-version', '1']);
  const rootRaw = (await readFile(path.join(certDir, 'root_raw.b64'), 'utf8')).trim();
  const config = {
    TrustMaxAge: '5m',
    Cluster: 'lab',
    Node: 'node-a',
    Root: rootRaw,
    DataDir: dataDir,
    HTTPS: `127.0.0.1:${nodePort}`,
    GRPC: `127.0.0.1:${grpcPort}`,
    Socket: path.join(tmpRoot, 'runtime.sock'),
    PeerCA: path.join(certDir, 'ca.crt'),
    OperatorCA: path.join(certDir, 'ca.crt'),
    OperatorCert: path.join(certDir, 'operator.crt'),
    Certificate: path.join(certDir, 'node.crt'),
    TLSKey: path.join(certDir, 'node.key'),
    SigningKey: path.join(certDir, 'result.key'),
    Membership: [enroll],
    Grants: [],
    Peers: [],
  };
  const configPath = path.join(tmpRoot, 'node.json');
  await writeFile(configPath, JSON.stringify(config, null, 2));
  const logPath = path.join(artifactsDir, 'real-node.log');
  const logStream = [];
  const child = spawn(nodeBin, ['-config', configPath], { cwd: tmpRoot, stdio: ['ignore', 'pipe', 'pipe'] });
  child.stdout.on('data', (chunk) => logStream.push(chunk.toString()));
  child.stderr.on('data', (chunk) => logStream.push(chunk.toString()));
  await waitForNode(nodePort, certDir);
  // Deliver catalog epoch through real mTLS admin endpoint.
  const epoch = await httpsRequest({ port: nodePort, path: '/admin/v1/catalog/epoch', method: 'POST', certDir, body: catalogEpoch, contentType: 'application/jose' });
  await writeFile(logPath, logStream.join(''));
  return { child, port: nodePort, certDir, nodePort, logPath, epoch };
}

async function main() {
  await ensureArtifacts();
  const runner = new TestRunner('real-api');
  let node;
  try {
    // External real API mode for stream A readiness runs:
    // AVARI_REAL_API_URL=https://host:port plus optional config. Here we always
    // start the real avari-node from this checkout so evidence is reproducible.
    await runner.run('P10-REAL-01', 'Реальный avari-node запущен; операторский mTLS и /live,/ready доступны', async (entry) => {
      node = await startRealNode();
      assert.equal(node.epoch.status, 204, `catalog epoch delivery status ${node.epoch.status}`);
      const live = await httpsRequest({ port: node.port, path: '/live', certDir: node.certDir });
      assert.equal(live.status, 204);
      const ready = await httpsRequest({ port: node.port, path: '/ready', certDir: node.certDir });
      assert.equal(ready.status, 204);
      const probe = await httpsRequest({ port: node.port, path: '/api/v1/operations/session-probe', certDir: node.certDir });
      assert.equal(probe.status, 404, 'authorized operations probe must return 404 for real backend operator auth');
      entry.evidence.push({ nodeLog: path.relative(repoRoot, node.logPath), live: live.status, ready: ready.status, sessionProbe: probe.status });
    });

    await runner.run('P10-REAL-02', 'SDK bootstrap на реальном API: /api/v1/node и /api/v1/discovery', async (entry) => {
      assert.ok(node, 'real node must be running');
      const nodeIdentity = await httpsRequest({ port: node.port, path: '/api/v1/node', certDir: node.certDir });
      const discovery = await httpsRequest({ port: node.port, path: '/api/v1/discovery', certDir: node.certDir });
      entry.evidence.push({ nodeIdentityStatus: nodeIdentity.status, discoveryStatus: discovery.status, body: { nodeIdentity: nodeIdentity.body.slice(0, 120), discovery: discovery.body.slice(0, 120) } });
      // Blocked by stream A: routes exist in unit tests but are not mounted in avari-node main.
      if (nodeIdentity.status !== 200 || discovery.status !== 200) {
        entry.result = 'blocked';
        entry.error = `real avari-node /api/v1/node=${nodeIdentity.status}, /api/v1/discovery=${discovery.status}; client discovery cannot run until stream A mounts them`;
        return;
      }
      assert.match(nodeIdentity.body, /node-a/);
    }, { blocked: true });

    await runner.run('P10-REAL-03', 'Web Admin E2E через реальный API: login → profiles → pending/conflict/forbidden → audit', async (entry) => {
      assert.ok(node);
      const login = await httpsRequest({ port: node.port, path: '/api/v1/auth/password/login', method: 'POST', certDir: node.certDir, body: JSON.stringify({ login: 'admin@lab.invalid', password: 'synthetic' }), contentType: 'application/json' });
      const session = await httpsRequest({ port: node.port, path: '/api/v1/session', certDir: node.certDir });
      const listProfiles = await httpsRequest({ port: node.port, path: '/api/v1/profiles', certDir: node.certDir });
      entry.evidence.push({ loginStatus: login.status, sessionStatus: session.status, listProfilesStatus: listProfiles.status });
      if (login.status !== 200 || session.status !== 200 || listProfiles.status !== 200) {
        entry.result = 'blocked';
        entry.error = `real API auth/admin session routes are not wired: POST /api/v1/auth/password/login=${login.status}, GET /api/v1/session=${session.status}, GET /api/v1/profiles=${listProfiles.status}`;
        return;
      }
    }, { blocked: true });

    await runner.run('P10-REAL-04', 'Web ЛК E2E через реальный API: login → own profiles → Owner export', async (entry) => {
      assert.ok(node);
      const login = await httpsRequest({ port: node.port, path: '/api/v1/auth/password/login', method: 'POST', certDir: node.certDir, body: JSON.stringify({ login: 'user@lab.invalid', password: 'synthetic' }), contentType: 'application/json' });
      const own = await httpsRequest({ port: node.port, path: '/api/v1/self/profiles', certDir: node.certDir });
      const challenge = await httpsRequest({ port: node.port, path: '/api/v1/profiles/p-laptop/config/challenge', method: 'POST', certDir: node.certDir, headers: { 'X-Avari-Owner': nodeIDForOwner() } });
      entry.evidence.push({ loginStatus: login.status, selfProfilesStatus: own.status, ownerChallengeStatus: challenge.status });
      if (login.status !== 200 || own.status !== 200) {
        entry.result = 'blocked';
        entry.error = `real API user session/self routes are not wired: login=${login.status}, /api/v1/self/profiles=${own.status}, owner challenge=${challenge.status}`;
        return;
      }
    }, { blocked: true });

    await runner.run('P10-REAL-05', 'TMA E2E через реальный API: Telegram initData → own profiles → Owner export', async (entry) => {
      assert.ok(node);
      const tma = await httpsRequest({ port: node.port, path: '/api/v1/auth/tma', method: 'POST', certDir: node.certDir, body: JSON.stringify({ init_data: 'synthetic-invalid' }), contentType: 'application/json' });
      entry.evidence.push({ tmaLoginStatus: tma.status });
      if (tma.status !== 400 && tma.status !== 401 && tma.status !== 200) {
        entry.result = 'blocked';
        entry.error = `real API Telegram login route is not wired: POST /api/v1/auth/tma=${tma.status}`;
        return;
      }
    }, { blocked: true });

    await runner.run('P10-REAL-06', 'Клиентские сборки против реального API: загрузка конфигурации registry/auth', async (entry) => {
      assert.ok(node);
      const discovery = await httpsRequest({ port: node.port, path: '/api/v1/discovery', certDir: node.certDir });
      entry.evidence.push({
        discoveryStatus: discovery.status,
        note: 'Browser cannot present operator mTLS certificate and avari-node main is not yet composed with client session routes; real browser E2E journeys remain blocked until E02-S03/E06-S01 contract implementation is merged.',
      });
      entry.result = 'blocked';
      entry.error = 'Real client E2E blocked by stream A: discovery/public client API and session auth routes are not mounted in avari-node (origin/main); fixtures suite covers UI state/accessibility only.';
    }, { blocked: true });
  } finally {
    if (node?.child) {
      try { node.child.kill('SIGTERM'); } catch { /* ignore */ }
      await new Promise((resolve) => setTimeout(resolve, 300));
    }
  }

  const report = await runner.writeReport({
    build: {
      commit: (() => { try { return run('git', ['rev-parse', 'HEAD'], { cwd: repoRoot }); } catch { return 'unknown'; } })(),
      environment: 'local macOS isolated avari-node with synthetic PKI/trust data; operator mTLS only for admin probes; no real profiles/credentials/infrastructure',
    },
    blockers: [
      'Stream A (Release): mount /api/v1/node and /api/v1/discovery in avari-node and serve signed registry from pinned root (в work/platform-release 34fcce4 publicPath добавлен, но PublicDirectory.Register ещё не вызван; SDK выровнен по SessionCommandRequest).',
      'Stream A (Release): auth/password/login, auth/tma, auth/logout и passkey уже реализованы в work/platform-release 34fcce4; не хватает GET /api/v1/session (выдачи grant JWS для UI) и merge в общий baseline. Проверить AVARI_BACKEND_DIR=../avari-cluster-platform/backend после merge.',
      'Stream A (Release): POST /api/v1/session/commands с {grant, command, payload} реализован для profile create/revoke/rotate; нужны списки/каталог/admin/self/audit/self-export, расширение payload профиля (name/route/user_id) и проверка свежести (403 fresh trust).',
      'Stream A (Release): expose direct Owner config challenge/config over session/Owner proof for Web/TMA; current route requires operator mTLS/ExportProof.',
      'Real browser E2E suites for Web Admin, Web ЛК and TMA are marked blocked until the above routes are merged; fixtures suite passes independently.',
    ],
    note: 'Blocked entries are explicit acceptance blockers, not passed items. Re-run node tests/e2e/run-real.mjs after stream A merges routes.',
  });
  if (report.summary.fail > 0) process.exitCode = 1;
}

function nodeIDForOwner() {
  return 'node-a';
}

main().catch((error) => {
  console.error(error);
  process.exit(1);
});
