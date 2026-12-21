import crypto from 'node:crypto';

function base64Url(value) {
  return Buffer.from(value).toString('base64url');
}

export function sha256Hex(text) {
  return crypto.createHash('sha256').update(text).digest('hex');
}

/** Signs a compact JWS with the synthetic authority root key used by real E2E. */
export function signCompactJws(rootKey, typ, payload) {
  const header = base64Url(JSON.stringify({ alg: 'EdDSA', typ }));
  const body = base64Url(typeof payload === 'string' ? payload : JSON.stringify(payload));
  const input = `${header}.${body}`;
  const signature = crypto.sign(null, Buffer.from(input), rootKey).toString('base64url');
  return `${input}.${signature}`;
}

export function buildGrantToken(rootKey, fields) {
  return signCompactJws(rootKey, 'avari-grant-v3', {
    typ: 'avari-grant-v3',
    cluster: fields.cluster,
    grant_id: fields.grantId,
    actor_id: fields.actorId,
    owner_id: fields.ownerId ?? '*',
    profile_id: fields.profileId ?? '*',
    action: fields.action,
    role: fields.role,
    not_before: fields.notBefore,
    not_after: fields.notAfter,
  });
}

export function buildGrantEvent(rootKey, fields) {
  return signCompactJws(rootKey, 'avari-grant-event-v1', [
    'avari-grant-event-v1',
    fields.cluster,
    fields.grantId,
    fields.version,
    fields.action,
    fields.grantToken,
  ]);
}

export async function waitRecentOperationCard(page) {
  const handle = await page.waitForFunction(() => {
    const keys = Object.keys(localStorage).filter((key) => key.startsWith('avari.operations.v1.'));
    const operations = keys.flatMap((key) => {
      try { return JSON.parse(localStorage.getItem(key) ?? '[]'); } catch { return []; }
    });
    if (!operations.length) return null;
    operations.sort((a, b) => String(b.updatedAt ?? '').localeCompare(String(a.updatedAt ?? '')) || String(b.createdAt ?? '').localeCompare(String(a.createdAt ?? '')));
    const latest = operations[0];
    const notice = document.querySelector('[data-testid="result-notice"]');
    if (!latest?.operationId || !notice || !notice.innerText.includes(latest.operationId)) return null;
    if (!document.querySelector(`[data-testid="operation-${latest.operationId}"]`)) return null;
    return latest.operationId;
  }, null, { timeout: 15000 });
  const id = await handle.jsonValue();
  return { id, card: page.locator(`[data-testid="operation-${id}"]`) };
}

export async function pollUiForHandoff(page, card, timeoutMs = 20000) {
  const started = Date.now();
  while (Date.now() - started < timeoutMs) {
    if (await card.locator('[data-testid="authority-handoff"]').count()) {
      const raw = (await card.locator('[data-testid="authority-handoff"]').innerText()).trim();
      return JSON.parse(raw);
    }
    const button = card.locator('[data-testid="poll-operation"]');
    if (await button.count()) await button.click().catch(() => undefined);
    await page.waitForTimeout(300);
  }
  throw new Error(`authority handoff did not appear; card=${await card.innerText().catch(() => '')}`);
}

export async function sendAdminSessionCommand(page, {
  nodeOrigin,
  cluster,
  csrf,
  action,
  payload,
  ownerId = 'cluster',
  profileId = '-',
  expectedVersion = 0,
  operationId,
  grantId,
}) {
  const payloadText = JSON.stringify(payload);
  const digest = sha256Hex(payloadText);
  return page.evaluate(async ({
    nodeOrigin, cluster, csrf, action, payload, digest, ownerId, profileId, expectedVersion, operationId, grantId,
  }) => {
    const sessionRes = await fetch(`${nodeOrigin}/api/v1/session`, { credentials: 'include' });
    const session = await sessionRes.json();
    const grant = session.grants?.find((item) => (!grantId || item.grant_id === grantId) && item.action === action && !item.revoked && (!item.owner_id || item.owner_id === '*' || item.owner_id === ownerId));
    if (!grant) return { status: 0, body: { error: { code: 'grant_not_found', message: 'grant not found' } } };
    const body = {
      grant: grant.token,
      command: {
        v: 'avari-session-command-v1', cluster, operation_id: operationId,
        actor_id: session.actor_id, grant_id: grant.grant_id, action,
        owner_id: ownerId, profile_id: profileId, expected_version: expectedVersion,
        payload_sha256: digest,
      },
      payload,
    };
    const response = await fetch(`${nodeOrigin}/api/v1/session/commands`, {
      method: 'POST', credentials: 'include',
      headers: { 'Content-Type': 'application/json', 'X-Avari-CSRF': csrf },
      body: JSON.stringify(body),
    });
    return { status: response.status, body: await response.json().catch(() => null) };
  }, {
    nodeOrigin, cluster, csrf, action, payload, digest, ownerId, profileId, expectedVersion, operationId, grantId,
  });
}
