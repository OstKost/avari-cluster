import assert from 'node:assert/strict';
import { execSync } from 'node:child_process';
import { writeFile } from 'node:fs/promises';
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
  startPreviewServers,
} from './helpers.mjs';

async function login(page, email, password, testId = 'login-screen') {
  await page.waitForSelector(`[data-testid="${testId}"]`, { state: 'visible' });
  await page.fill('#login-name', email);
  await page.fill('#login-password', password);
  await page.click('[data-testid="login-submit"]');
}

async function pollUntilApplied(page, operationLocator) {
  for (let i = 0; i < 4; i += 1) {
    const status = await operationLocator.getAttribute('data-status').catch(() => null);
    if (status === 'Applied') return;
    const pollButton = operationLocator.locator('[data-testid="poll-operation"]');
    if ((await pollButton.count()) === 0) break;
    await pollButton.click();
    await page.waitForTimeout(120);
  }
}

function webNav(page, section) {
  return page.locator(`.lk-sidebar .av-nav a[href="#${section}"]`);
}

async function openDetails(page, testId) {
  const details = page.locator(`details[data-testid="${testId}"]`);
  await details.waitFor({ state: 'visible' });
  if ((await details.getAttribute('open')) === null) {
    await details.locator('summary').click();
  }
  await page.waitForFunction((id) => document.querySelector(`details[data-testid="${id}"]`)?.hasAttribute('open'), testId);
}

async function readStoredOperations(page, cluster = 'cluster-synthetic') {
  return page.evaluate((clusterId) => {
    const raw = localStorage.getItem(`avari.operations.v1.${clusterId}`);
    return raw ? JSON.parse(raw) : [];
  }, cluster);
}

async function waitForCardState(page, testId, state, timeout = 15000) {
  await page.waitForFunction(({ id, expected }) => document.querySelector(`[data-testid="${id}"]`)?.getAttribute('data-key-state') === expected, { id: testId, expected: state }, { timeout });
}

async function main() {
  await ensureArtifacts();
  const servers = await startPreviewServers();
  const browser = await launchBrowser();
  const runner = new TestRunner('fixtures');
  const buildMeta = {
    commit: (() => { try { return execSync('git rev-parse HEAD', { cwd: repoRoot }).toString().trim(); } catch { return 'unknown'; } })(),
    environment: 'macOS local isolated preview servers + fixtures; synthetic data only',
    chrome: process.env.CHROME_PATH ?? 'auto-detected Google Chrome',
  };

  try {
    // ============================== WEB ADMIN ==============================
    const adminContext = await browser.newContext({ viewport: { width: 1440, height: 960 } });
    const adminPage = await adminContext.newPage();
    let adminErrors = [];

    await runner.run('P10-S02-01', 'Admin: вход по логину/паролю, состояния ошибок и passkey-заглушка', async (entry) => {
      adminErrors = attachPageDiagnostics(adminPage, entry, 'admin');
      await adminPage.goto(`${servers.admin}/?fixtures=1`);
      await adminPage.waitForSelector('[data-testid="login-screen"]');
      await adminPage.fill('#login-name', 'admin@avari');
      await adminPage.fill('#login-password', 'wrong');
      await adminPage.click('[data-testid="login-submit"]');
      await adminPage.waitForSelector('.av-notice--danger');
      assert.match(await adminPage.locator('.av-notice--danger').first().innerText(), /Вход не выполнен/);
      assert.match(await adminPage.locator('[data-testid="login-screen"]').innerText(), /Режим fixtures/);
      const passkeyDisabled = await adminPage.locator('[data-testid="passkey-login"]').isDisabled();
      assert.equal(passkeyDisabled, true, 'passkey must be visibly disabled in fixture mode without server contract');
      const telegramDisabled = await adminPage.locator('[data-testid="telegram-login-button"]').isDisabled();
      assert.equal(telegramDisabled, true, 'telegram login must be visibly disabled in fixture mode');
      const telegramOnSameRow = await adminPage.evaluate(() => {
        const telegram = document.querySelector('[data-testid="telegram-login-button"]')?.getBoundingClientRect();
        const passkey = document.querySelector('[data-testid="passkey-login"]')?.getBoundingClientRect();
        if (!telegram || !passkey) return false;
        return Math.abs(telegram.top - passkey.top) <= 2 && telegram.right <= passkey.left + 1;
      });
      assert.equal(telegramOnSameRow, true, 'telegram and passkey login buttons must be on one row');
      await auditPage(adminPage, entry, 'admin-login');
      await screenshot(adminPage, entry, 'admin-login');
      await login(adminPage, 'admin@avari', 'admin-pass');
      await adminPage.waitForSelector('.ad-shell');
      await adminPage.waitForSelector('#monitoring-title, h1');
      assert.match(await adminPage.locator('h1').first().innerText(), /Мониторинг/);
    });

    await runner.run('P10-S02-02', 'Admin: профили — создание, Pending → Applied, Conflict/Forbidden видны, критические подтверждения и аудит', async (entry) => {
      await adminPage.locator('.ad-nav a[href="#profiles"]').click();
      await adminPage.waitForSelector('[data-testid="profile-row-p-laptop"]');
      const tableText = await adminPage.locator('table.ad-table').innerText();
      assert.match(tableText, /Ожидает узел-владелец/);
      assert.match(tableText, /Конфликт версии/);
      assert.match(tableText, /Архив|Отозван/);
      await auditPage(adminPage, entry, 'admin-profiles');

      // Create profile
      await adminPage.getByRole('button', { name: 'Создать профиль' }).click();
      const dialog = adminPage.getByRole('dialog');
      await dialog.locator('#profile-name').fill('E2E профиль');
      await dialog.getByRole('button', { name: 'Создать', exact: true }).click();
      await adminPage.waitForSelector('[data-testid="result-notice"]');
      assert.match(await adminPage.locator('[data-testid="result-notice"]').innerText(), /Команда принята локально|Ожидает/);
      await adminPage.waitForSelector('.operation-card');
      const operationId = (await adminPage.locator('.operation-card').first().getAttribute('data-testid'))?.replace('operation-', '') ?? '';
      assert.ok(operationId.length > 8, 'operation id shown');
      await pollUntilApplied(adminPage, adminPage.locator('.operation-card').first());
      await adminPage.waitForTimeout(200);
      assert.match(await adminPage.locator('.operation-card').first().innerText(), /Применено/);
      // Profile appears with Applied status after reload via opsTick
      await adminPage.waitForSelector('[data-testid="profile-row-p-laptop"]');
      const profileText = await adminPage.locator('table.ad-table').innerText();
      assert.match(profileText, /E2E профиль/);
      entry.evidence.push({ operationId, result: 'pending→applied verified in UI' });

      // Rotate p-laptop requires confirmation + audit; cancel focused first
      const laptopRow = adminPage.locator('[data-testid="profile-row-p-laptop"]');
      await laptopRow.getByRole('button', { name: 'Ротация' }).click();
      const confirm = adminPage.locator('[data-testid="confirm-dialog"]');
      await confirm.waitFor();
      assert.match(await confirm.innerText(), /MacBook Pro/);
      assert.equal(await adminPage.evaluate(() => document.activeElement?.getAttribute('data-testid')), 'cancel-action');
      await adminPage.keyboard.press('Escape');
      await adminPage.waitForSelector('[data-testid="confirm-dialog"]', { state: 'detached' });
      await laptopRow.getByRole('button', { name: 'Ротация' }).click();
      await adminPage.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForSelector('[data-testid="result-notice"]');
      await adminPage.waitForTimeout(150);
      await adminPage.locator('.ad-nav a[href="#operations"]').click();
      await adminPage.waitForSelector('[data-testid="operation-list"]');
      const firstOp = adminPage.locator('[data-testid="operation-list"] .operation-card').first();
      assert.match(await firstOp.innerText(), /Ротация credentials|Audit ID/);
      await firstOp.getByRole('button', { name: 'Аудит' }).click();
      await adminPage.waitForSelector('.operation-audit');
      assert.match(await firstOp.locator('.operation-audit').innerText(), /rotate|critical:rotate/);
      await screenshot(adminPage, entry, 'admin-operations');
    });

    await runner.run('P10-S02-03', 'Admin: каталог пользователей — создание/переименование/удаление с подтверждением и Pending', async (entry) => {
      await adminPage.locator('.ad-nav a[href="#users"]').click();
      await adminPage.waitForSelector('[data-testid="user-row-u-alexey"]');
      await auditPage(adminPage, entry, 'admin-users');
      await adminPage.getByRole('button', { name: 'Создать пользователя' }).click();
      await adminPage.getByRole('dialog').locator('#create-user-name').fill('E2E Пользователь');
      await adminPage.getByRole('dialog').getByRole('button', { name: 'Создать', exact: true }).click();
      await adminPage.waitForSelector('[data-testid="result-notice"]');
      await adminPage.waitForTimeout(200);
      const row = adminPage.locator('tr', { hasText: 'E2E Пользователь' });
      await row.waitFor();
      await row.getByRole('button', { name: 'Переименовать' }).click();
      await adminPage.getByRole('dialog').locator('#edit-user-name').fill('E2E Пользователь 2');
      await adminPage.getByRole('dialog').getByRole('button', { name: 'Сохранить' }).click();
      await adminPage.waitForTimeout(250);
      const renamed = adminPage.locator('tr', { hasText: 'E2E Пользователь 2' });
      await renamed.waitFor();
      await renamed.getByRole('button', { name: 'Удалить' }).click();
      await adminPage.locator('[data-testid="confirm-dialog"]').waitFor();
      assert.match(await adminPage.locator('[data-testid="confirm-dialog"]').innerText(), /Удалить пользователя/);
      await adminPage.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForTimeout(250);
      assert.equal(await adminPage.locator('tr', { hasText: 'E2E Пользователь 2' }).count(), 0);
      // Catalog operations poll with kind=catalog
      await adminPage.locator('.ad-nav a[href="#operations"]').click();
      await adminPage.waitForSelector('[data-testid="operation-list"] .operation-card');
      const catalogOp = adminPage.locator('[data-testid="operation-list"] .operation-card').first();
      await pollUntilApplied(adminPage, catalogOp);
      await adminPage.waitForTimeout(150);
      assert.match(await catalogOp.innerText(), /Применено/);
    });

    await runner.run('P10-S02-04', 'Admin: membership/trust — stale trust, критический checkpoint, отказ 403 без автоповтора', async (entry) => {
      await adminPage.locator('.ad-nav a[href="#trust"]').click();
      await adminPage.waitForSelector('[data-testid="stale-trust-banner"], #trust-title, h1');
      await auditPage(adminPage, entry, 'admin-trust');
      // Stale trust scenario
      await adminPage.evaluate(() => { window.__avariFixture.setScenario('stale-trust'); });
      await adminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
      await adminPage.waitForSelector('[data-testid="stale-trust-banner"]');
      await adminPage.getByRole('button', { name: 'Обновить checkpoint' }).click();
      await adminPage.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForSelector('[data-testid="result-notice"]');
      await adminPage.waitForTimeout(200);
      assert.match(await adminPage.locator('[data-testid="result-notice"]').innerText(), /актуальное доверие|доверие/i);
      // Reset scenario; verify fresh and membership activation/revoke confirmation
      await adminPage.evaluate(() => { window.__avariFixture.setScenario('normal'); });
      await adminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
      await adminPage.waitForTimeout(200);
      const pageText = await adminPage.locator('.ad-content').innerText();
      assert.match(pageText, /Доверие актуально/);
      const membershipRow = adminPage.locator('tr', { hasText: 'operator-1' });
      await membershipRow.getByRole('button', { name: 'Активировать' }).click();
      await adminPage.locator('[data-testid="confirm-dialog"]').waitFor();
      assert.match(await adminPage.locator('[data-testid="confirm-dialog"]').innerText(), /operator-1/);
      await adminPage.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForSelector('[data-testid="result-notice"]');
      await adminPage.waitForTimeout(200);
      const issued = await adminPage.evaluate(() => window.__avariFixture.state().memberships.find((m) => m.subject === 'operator-1')?.status);
      assert.equal(issued, 'Active');

      // v8 handoff UI: operation card shows pending_authority signing payload.
      await adminPage.locator('.ad-nav a[href="#operations"]').click();
      await adminPage.waitForSelector('[data-testid="operation-list"] .operation-card');
      const handoffCard = adminPage.locator('[data-testid="operation-list"] .operation-card').first();
      const handoffOpId = (await handoffCard.getAttribute('data-testid'))?.replace('operation-', '') ?? '';
      await adminPage.evaluate((operationId) => {
        const state = window.__avariFixture.state();
        state.operations[operationId].result = {
          pending_authority: {
            type: 'membership', authority_required: true,
            signing_payload: { typ: 'avari-membership-record-v1', subject: 'operator-1', version: 2, status: 'Active' },
          },
        };
      }, handoffOpId);
      await handoffCard.locator('[data-testid="poll-operation"]').click();
      await adminPage.waitForSelector('[data-testid="pending-authority-notice"]');
      assert.match(await adminPage.locator('[data-testid="authority-handoff"]').innerText(), /avari-membership-record-v1/);
      assert.match(await adminPage.locator('[data-testid="authority-handoff"]').innerText(), /operator-1/);
      await adminPage.locator('.ad-nav a[href="#trust"]').click();
      await adminPage.waitForSelector('#trust-title');
    });

    await runner.run('P10-S02-05', 'Admin: заявки регистрации (approve/reject с причиной) и смена ролей user ↔ admin', async (entry) => {
      // Requests: approve registration
      await adminPage.locator('.ad-nav a[href="#requests"]').click();
      await adminPage.waitForSelector('#requests-title');
      await adminPage.waitForSelector('[data-testid="requests-scope-notice"]');
      await auditPage(adminPage, entry, 'admin-requests');
      const requestCard = adminPage.locator('[data-testid="request-reg-marina"]');
      await requestCard.waitFor();
      assert.match(await requestCard.innerText(), /marina@avari/);
      await requestCard.getByRole('button', { name: 'Одобрить' }).click();
      const dialog = adminPage.locator('[data-testid="confirm-dialog"]');
      await dialog.waitFor();
      assert.equal(await dialog.locator('#approve-role').count(), 0, 'v6 approve must not offer admin role selection');
      assert.match(await dialog.innerText(), /роль user|Роль после одобрения|Роль при одобрении/i);
      await dialog.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForSelector('[data-testid="result-notice"]');
      await adminPage.waitForSelector('[data-testid="request-processed-reg-marina"]');
      assert.match(await adminPage.locator('[data-testid="request-processed-reg-marina"]').innerText(), /Одобрена/);

      // Requests: reject requires reason and stores it
      const rejectCard = adminPage.locator('[data-testid="request-reg-ilya"]');
      await rejectCard.getByRole('button', { name: 'Отклонить' }).click();
      const rejectDialog = adminPage.locator('[data-testid="confirm-dialog"]');
      await rejectDialog.waitFor();
      await rejectDialog.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForFunction(() => document.querySelector('[data-testid="confirm-dialog"]')?.innerText.includes('Укажите причину отклонения'));
      await rejectDialog.locator('#reject-reason').fill('не подтверждён аккаунт');
      await rejectDialog.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForSelector('[data-testid="request-processed-reg-ilya"]');
      const rejectedText = await adminPage.locator('[data-testid="request-processed-reg-ilya"]').innerText();
      assert.match(rejectedText, /Отклонена/);
      assert.match(rejectedText, /не подтверждён аккаунт/);

      // Requests: password reset request is shown and can be approved with confirmation.
      await adminPage.evaluate(() => {
        const state = window.__avariFixture.state();
        state.passwordResets = state.passwordResets ?? {};
        state.passwordHashes = state.passwordHashes ?? {};
        state.requests.unshift({ id: 'reset-e2e', subject: 'Алексей', username: 'user@avari', name: 'Алексей', kind: 'password_reset', status: 'New', created_at: new Date().toISOString() });
        state.passwordResets['reset-e2e'] = { actorId: 'user-alexey', passwordDigest: 'digest-e2e' };
      });
      await adminPage.getByRole('button', { name: 'Обновить' }).click();
      const resetCard = adminPage.locator('[data-testid="request-reset-e2e"]');
      await resetCard.waitFor();
      assert.match(await resetCard.innerText(), /Сброс пароля/);
      await resetCard.getByRole('button', { name: 'Одобрить' }).click();
      const resetDialog = adminPage.locator('[data-testid="confirm-dialog"]');
      await resetDialog.waitFor();
      assert.match(await resetDialog.innerText(), /сброс пароля/i);
      assert.match(await resetDialog.innerText(), /сессии/);
      await resetDialog.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForSelector('[data-testid="request-processed-reset-e2e"]');
      const resetProcessed = await adminPage.locator('[data-testid="request-processed-reset-e2e"]').innerText();
      assert.match(resetProcessed, /Одобрена/);
      assert.match(resetProcessed, /Сброс пароля/);

      // Roles: accounts list, promote approved user, self-change guard
      await adminPage.locator('.ad-nav a[href="#roles"]').click();
      await adminPage.waitForSelector('#roles-title');
      await adminPage.waitForSelector('[data-testid="roles-scope-notice"]');
      await adminPage.waitForSelector('[data-testid="roles-accounts"]');
      assert.equal(await adminPage.getByRole('button', { name: 'Редактировать' }).count(), 0, 'old matrix editing is not part of v6');
      const accountsText = await adminPage.locator('[data-testid="roles-accounts"]').innerText();
      assert.match(accountsText, /admin@avari/);
      assert.match(accountsText, /user@avari/);
      const matrixText = await adminPage.locator('[data-testid="roles-matrix-readonly"]').innerText();
      assert.match(matrixText, /Только чтение/);
      assert.doesNotMatch(matrixText, /desktop/i);
      for (const role of ['standard', 'premium', 'exclusive', 'test']) assert.match(matrixText, new RegExp(role));
      assert.match(matrixText, /Стандарт/);
      assert.match(matrixText, /Премиум/);
      assert.match(matrixText, /Эксклюзив/);
      assert.match(matrixText, /Тест/);
      assert.match(matrixText, /Admin/);
      assert.match(matrixText, /Тариф/);
      const marinaRow = adminPage.locator('[data-testid="role-account-reg-marina"]');
      await marinaRow.waitFor();
      await adminPage.locator('#role-select-reg-marina').selectOption('admin');
      await adminPage.locator('[data-testid="role-assign-reg-marina"]').click();
      const roleDialog = adminPage.locator('[data-testid="confirm-dialog"]');
      await roleDialog.waitFor();
      assert.match(await roleDialog.innerText(), /admin/);
      assert.match(await roleDialog.innerText(), /expected_version/i);
      await roleDialog.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForSelector('[data-testid="result-notice"]');
      await adminPage.waitForFunction(() => document.querySelector('[data-testid="role-account-reg-marina"]')?.innerText.includes('admin'));
      assert.match(await adminPage.locator('[data-testid="role-account-reg-marina"]').innerText(), /admin/);
      assert.match(await adminPage.locator('[data-testid="result-notice"]').innerText(), /Операция применена/);
      await screenshot(adminPage, entry, 'admin-roles');

      // Self role change must be rejected by server and shown clearly
      await adminPage.locator('#role-select-admin-main').selectOption('user');
      await adminPage.locator('[data-testid="role-assign-admin-main"]').click();
      await adminPage.locator('[data-testid="confirm-dialog"]').waitFor();
      await adminPage.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForFunction(() => document.querySelector('[data-testid="result-notice"]')?.innerText.includes('собственную роль'));
      assert.match(await adminPage.locator('[data-testid="result-notice"]').innerText(), /Недостаточно прав/);
      assert.match(await adminPage.locator('[data-testid="role-account-admin-main"]').innerText(), /admin/);
      entry.evidence.push({ approved: 'reg-marina', rejected: 'reg-ilya', roleAssigned: 'reg-marina → admin', selfChangeGuard: '403 self_role_change_forbidden' });

      // Nodes (fixture demo of v8-scope forms; real API hides/read-only until v8)
      await adminPage.locator('.ad-nav a[href="#nodes"]').click();
      await adminPage.waitForSelector('#nodes-title');
      await adminPage.getByRole('button', { name: 'Добавить узел' }).click();
      const nodeDialog = adminPage.getByRole('dialog');
      await nodeDialog.locator('#node-id').fill('node-e2e');
      await nodeDialog.locator('#node-address').fill('exit-e2e.synthetic.invalid');
      await nodeDialog.getByRole('button', { name: 'Продолжить' }).click();
      await adminPage.locator('[data-testid="confirm-dialog"]').waitFor();
      await adminPage.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForTimeout(250);
      assert.match(await adminPage.locator('table.ad-table').innerText(), /node-e2e/);

      // Cascades
      await adminPage.locator('.ad-nav a[href="#cascades"]').click();
      await adminPage.waitForSelector('#cascades-title');
      await adminPage.locator('article', { hasText: 'Entry A → Exit B' }).first().getByRole('button', { name: 'Переключить Exit' }).click();
      const cascadeDialog = adminPage.locator('[data-testid="confirm-dialog"]');
      await cascadeDialog.waitFor();
      await cascadeDialog.locator('#switch-exit-cascade-a-b-awg').selectOption('node-d');
      await cascadeDialog.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForSelector('[data-testid="result-notice"]');
      await adminPage.waitForTimeout(250);
      assert.match(await adminPage.locator('.ad-content').innerText(), /node-d/);

      // Billing (v7): confirm a pending claim
      await adminPage.locator('.ad-nav a[href="#billing"]').click();
      await adminPage.waitForSelector('#billing-title');
      await auditPage(adminPage, entry, 'admin-billing');
      const pendingPayment = adminPage.locator('[data-testid="billing-payment-2"]');
      await pendingPayment.waitFor();
      assert.match(await pendingPayment.innerText(), /user-maria/);
      assert.match(await pendingPayment.innerText(), /200,00/);
      await pendingPayment.getByRole('button', { name: 'Подтвердить' }).click();
      await adminPage.locator('[data-testid="confirm-dialog"]').waitFor();
      await adminPage.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForSelector('[data-testid="result-notice"]');
      await adminPage.waitForSelector('[data-testid="billing-history-2"]');
      assert.match(await adminPage.locator('[data-testid="billing-history-2"]').innerText(), /Подтверждён/);
      assert.equal(await adminPage.locator('[data-testid="billing-payment-2"]').count(), 0, 'confirmed payment removed from pending list');
    });

    await runner.run('P10-S02-07', 'Admin: биллинг — stale trust, отклонение с причиной, ручная запись и настройка реквизитов', async (entry) => {
      await adminPage.locator('.ad-nav a[href="#billing"]').click();
      await adminPage.waitForSelector('#billing-title');
      const pending = adminPage.locator('[data-testid="billing-payment-4"]');
      await pending.waitFor();
      // stale trust: critical billing:review is rejected and payment stays pending
      await adminPage.evaluate(() => { window.__avariFixture.setScenario('stale-trust'); });
      await pending.getByRole('button', { name: 'Отклонить' }).click();
      const staleDialog = adminPage.locator('[data-testid="confirm-dialog"]');
      await staleDialog.waitFor();
      await staleDialog.locator('#billing-reject-reason-4').fill('Перевод не найден');
      await staleDialog.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForFunction(() => document.querySelector('[data-testid="confirm-dialog"]')?.innerText.match(/свежий trust checkpoint|доверие|stale_trust/i));
      assert.match(await staleDialog.innerText(), /свежий trust checkpoint|доверие|stale_trust/i);
      assert.equal(await adminPage.locator('[data-testid="billing-payment-4"]').count(), 1, 'payment stays pending after stale trust');
      await staleDialog.locator('[data-testid="cancel-action"]').click();
      await adminPage.waitForSelector('[data-testid="confirm-dialog"]', { state: 'detached' });
      await adminPage.evaluate(() => { window.__avariFixture.setScenario('normal'); });
      await pending.getByRole('button', { name: 'Отклонить' }).click();
      const rejectDialog = adminPage.locator('[data-testid="confirm-dialog"]');
      await rejectDialog.waitFor();
      await rejectDialog.locator('#billing-reject-reason-4').fill('Перевод не найден');
      await rejectDialog.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForSelector('[data-testid="result-notice"]');
      await adminPage.waitForSelector('[data-testid="billing-history-4"]');
      assert.match(await adminPage.locator('[data-testid="billing-history-4"]').innerText(), /Перевод не найден/);

      await adminPage.locator('#billing-config-phone').fill('+7 (901) 111-22-33');
      await adminPage.locator('#billing-config-bank').fill('Сбербанк');
      await adminPage.locator('#billing-config-amount').fill('250');
      await adminPage.locator('#billing-config-period').fill('30');
      await adminPage.locator('#billing-config-note').fill('Переведите сумму и отправьте комментарий');
      await adminPage.getByRole('button', { name: 'Сохранить настройки' }).click();
      await adminPage.locator('[data-testid="confirm-dialog"]').waitFor();
      await adminPage.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForSelector('[data-testid="result-notice"]');
      await adminPage.waitForTimeout(300);

      await adminPage.locator('#billing-manual-actor').fill('user-alexey');
      await adminPage.locator('#billing-manual-amount').fill('250');
      await adminPage.locator('#billing-manual-note').fill('наличные');
      await adminPage.getByRole('button', { name: 'Записать платёж' }).click();
      await adminPage.locator('[data-testid="confirm-dialog"]').waitFor();
      await adminPage.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForSelector('[data-testid="result-notice"]');
      await adminPage.waitForTimeout(300);
      const billingText = await adminPage.locator('.ad-content').innerText();
      assert.match(billingText, /user-alexey/);
      assert.match(billingText, /наличные/);
      assert.match(billingText, /250,00/);
      assert.equal(await adminPage.locator('#billing-config-phone').inputValue(), '+7 (901) 111-22-33');
      assert.equal(await adminPage.locator('#billing-config-bank').inputValue(), 'Сбербанк');
      assert.equal(await adminPage.locator('#billing-config-amount').inputValue(), '250');
      await auditPage(adminPage, entry, 'admin-billing-actions');
      await screenshot(adminPage, entry, 'admin-billing');
      entry.evidence.push({ rejectedPayment: 4, manualPayment: true, settingsUpdated: true });
    });

    await runner.run('P10-S02-08', 'Admin: лимиты и создание каскада — подтверждение, версия и результат', async (entry) => {
      await adminPage.locator('.ad-nav a[href="#limits"]').click();
      await adminPage.waitForSelector('#limits-title');
      await auditPage(adminPage, entry, 'admin-limits');
      await adminPage.getByRole('button', { name: 'Добавить лимит' }).click();
      const limitDialog = adminPage.getByRole('dialog');
      assert.equal(await limitDialog.locator('#limit-role-options option[value="standard"]').count(), 1);
      assert.equal(await limitDialog.locator('#limit-role-options option[value="premium"]').count(), 1);
      assert.equal(await limitDialog.locator('#limit-role-options option[value="exclusive"]').count(), 1);
      assert.equal(await limitDialog.locator('#limit-role-options option[value="test"]').count(), 1);
      assert.equal(await limitDialog.locator('#limit-role-options option[value="admin"]').count(), 1);
      await limitDialog.locator('#limit-subject').fill('operator');
      await limitDialog.locator('#limit-value').fill('3');
      await limitDialog.getByRole('button', { name: 'Продолжить' }).click();
      await adminPage.locator('[data-testid="confirm-dialog"]').waitFor();
      assert.match(await adminPage.locator('[data-testid="confirm-dialog"]').innerText(), /operator · profiles = 3/);
      await adminPage.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForSelector('[data-testid="result-notice"]');
      await adminPage.waitForTimeout(250);
      assert.match(await adminPage.locator('table.ad-table').innerText(), /operator[\s\S]*profiles[\s\S]*3/);

      await adminPage.locator('.ad-nav a[href="#cascades"]').click();
      await adminPage.waitForSelector('#cascades-title');
      await adminPage.getByRole('button', { name: 'Создать каскад' }).click();
      const cascadeDialog = adminPage.getByRole('dialog');
      await cascadeDialog.locator('#cascade-id').fill('cascade-e2e');
      await cascadeDialog.locator('#cascade-name').fill('E2E каскад');
      await cascadeDialog.locator('#cascade-entry').fill('node-a');
      await cascadeDialog.locator('#cascade-exit').fill('node-b');
      await cascadeDialog.locator('#cascade-exits').fill('node-b:1, node-d:2');
      await cascadeDialog.getByRole('button', { name: 'Добавить правило' }).click();
      await cascadeDialog.locator('#rule-value-0').fill('example.invalid');
      await cascadeDialog.getByRole('button', { name: 'Продолжить' }).click();
      await adminPage.locator('[data-testid="confirm-dialog"]').waitFor();
      await adminPage.locator('[data-testid="confirm-action"]').click();
      await adminPage.waitForSelector('[data-testid="result-notice"]');
      await adminPage.waitForTimeout(250);
      assert.match(await adminPage.locator('.ad-content').innerText(), /E2E каскад/);
      entry.evidence.push({ limits: 'role operator profiles=3', cascade: 'cascade-e2e created with policy and exit pool' });
    });

    await runner.run('P10-S02-06', 'Admin: мониторинг E07-S05, Collector недоступен, детальная проверка', async (entry) => {
      await adminPage.evaluate(() => { window.__avariFixture.setScenario('collector-unavailable'); });
      await adminPage.locator('.ad-nav a[href="#monitoring"]').click();
      await adminPage.waitForSelector('#monitoring-title');
      await adminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
      await adminPage.waitForSelector('[data-testid="collector-unavailable"]');
      assert.match(await adminPage.locator('[data-testid="collector-unavailable"]').innerText(), /Collector недоступен/);
      await adminPage.waitForSelector('[data-testid="admin-architecture"]');
      const architectureText = await adminPage.locator('[data-testid="admin-architecture"]').innerText();
      assert.match(architectureText, /Архитектура/);
      assert.match(architectureText, /node-a/);
      assert.match(architectureText, /Доступен|Недоступен/);
      await adminPage.locator('[data-testid="architecture-node-node-c"]').hover();
      await adminPage.waitForSelector('[data-testid="architecture-tooltip-node-c"]');
      const architectureTooltip = await adminPage.locator('[data-testid="architecture-tooltip-node-c"]').innerText();
      assert.match(architectureTooltip, /node-c/);
      assert.match(architectureTooltip, /Недоступен/);
      assert.match(architectureTooltip, /Установлено на сервере/i);
      assert.match(architectureTooltip, /AmneziaWG/);
      assert.match(architectureTooltip, /Mieru/);
      entry.evidence.push({ architecture: 'node-c hover tooltip shows status and installed protocols' });
      await auditPage(adminPage, entry, 'admin-monitoring');
      const checkButton = adminPage.getByRole('button', { name: 'Детальная проверка' }).first();
      await checkButton.click();
      const sheet = adminPage.getByRole('dialog');
      await sheet.waitFor();
      assert.match(await sheet.innerText(), /Источник|Свежесть|Путь/);
      await adminPage.keyboard.press('Escape');
      await adminPage.waitForSelector('[role="dialog"]', { state: 'detached' });
      await adminPage.evaluate(() => { window.__avariFixture.setScenario('normal'); });
    });

    await runner.run('P10-05/P10-09/P10-16', 'Admin: потеря API Node → подтверждаемое переключение → 401 reauth → продолжение того же OperationID', async () => {
      await adminPage.locator('.ad-nav a[href="#profiles"]').click();
      await adminPage.waitForSelector('[data-testid="profile-row-p-laptop"]');
      await adminPage.getByRole('button', { name: 'Создать профиль' }).click();
      const dialog = adminPage.getByRole('dialog');
      await dialog.locator('#profile-name').fill('Операция через смену Node');
      await dialog.getByRole('button', { name: 'Создать', exact: true }).click();
      await adminPage.waitForSelector('[data-testid="result-notice"]');
      await adminPage.waitForTimeout(150);
      const opId = (await adminPage.locator('.operation-card').first().getAttribute('data-testid'))?.replace('operation-', '') ?? '';
      assert.ok(opId.length > 8);
      const profilesBefore = await adminPage.evaluate(() => window.__avariFixture.state().profiles.length);

      await adminPage.evaluate(() => { window.__avariFixture.failNode('node-a', true); });
      await adminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
      await adminPage.waitForTimeout(250);
      await adminPage.getByRole('button', { name: 'Обновить', exact: true }).click();
      await adminPage.waitForSelector('[data-testid="offer-switch"]', { timeout: 5000 });
      assert.match(await adminPage.locator('[data-testid="offline-banner"]').innerText(), /Соединение с API-узлом потеряно/);
      assert.match(await adminPage.locator('[data-testid="offline-banner"]').innerText(), /сохранённые данные|устаревшими/);
      await adminPage.locator('[data-testid="offer-switch"]').click();
      const switchDialog = adminPage.locator('[data-testid="confirm-dialog"]');
      await switchDialog.waitFor();
      assert.match(await switchDialog.innerText(), /VPN-подключение/);
      assert.match(await switchDialog.innerText(), /node-a → node-b/);
      await switchDialog.locator('[data-testid="confirm-action"]').click();
      // session is Node-local: login screen with preserved context
      await adminPage.waitForSelector('[data-testid="login-screen"]');
      assert.match(await adminPage.locator('[data-testid="login-screen"]').innerText(), /Контекст сохранён|Сохранён контекст/);
      await login(adminPage, 'admin@avari', 'admin-pass');
      await adminPage.waitForSelector('.ad-shell');
      await adminPage.waitForTimeout(300);
      // Same OperationID is present, no duplicate profile
      const storedOp = await adminPage.evaluate((id) => {
        const ops = JSON.parse(localStorage.getItem('avari.operations.v1.cluster-synthetic') ?? '[]');
        return ops.find((item) => item.operationId === id) ?? null;
      }, opId);
      assert.ok(storedOp, 'operation persisted with the same OperationID');
      const profilesAfter = await adminPage.evaluate(() => window.__avariFixture.state().profiles.length);
      assert.equal(profilesAfter, profilesBefore, 'no duplicate profile after switch/resume');
      await adminPage.locator('.ad-nav a[href="#operations"]').click();
      await adminPage.waitForSelector(`[data-testid="operation-${opId}"]`);
      await pollUntilApplied(adminPage, adminPage.locator(`[data-testid="operation-${opId}"]`));
      await adminPage.waitForTimeout(150);
      assert.match(await adminPage.locator(`[data-testid="operation-${opId}"]`).innerText(), /Применено/);
      // Reset node-a for following context? not needed
    });

    await runner.run('P10-A11Y', 'Admin: клавиатура, контраст, фокус, отсутствие горизонтальной прокрутки', async (entry) => {
      await auditPage(adminPage, entry, 'admin-final');
      await adminPage.locator('.ad-nav a[href="#settings"]').click();
      await adminPage.waitForSelector('#settings-title');
      await adminPage.setViewportSize({ width: 390, height: 844 });
      await auditPage(adminPage, entry, 'admin-settings-mobile');
      await adminPage.setViewportSize({ width: 1440, height: 960 });
    });
    await adminContext.close();

    // ============================== WEB LK ==============================
    const lkContext = await browser.newContext({ viewport: { width: 1280, height: 900 } });
    const lkPage = await lkContext.newPage();
    let lkErrors = [];

    await runner.run('P10-S02-MCP', 'Admin: MCP-токены — presets серверов/заявок, показ один раз, список и отзыв', async (entry) => {
      const mcpAdminCtx = await browser.newContext({ viewport: { width: 1280, height: 900 } });
      const mcpAdminPage = await mcpAdminCtx.newPage();
      const mcpAdminErrors = attachPageDiagnostics(mcpAdminPage, entry, 'admin-mcp');
      try {
        await mcpAdminPage.goto(`${servers.admin}/?fixtures=1`);
        await mcpAdminPage.waitForSelector('[data-testid="login-screen"]');
        await login(mcpAdminPage, 'admin@avari', 'admin-pass');
        await mcpAdminPage.waitForSelector('.ad-shell');
        await mcpAdminPage.locator('.ad-nav a[href="#settings"]').click();
        await mcpAdminPage.waitForSelector('#settings-title');
        await mcpAdminPage.waitForSelector('[data-testid="mcp-tokens-card"]');
        await mcpAdminPage.waitForSelector('[data-testid="mcp-token-empty"]');
        assert.equal(await mcpAdminPage.locator('[data-testid="mcp-preset-servers"]').count(), 1, 'admin must see server preset');
        assert.equal(await mcpAdminPage.locator('[data-testid="mcp-preset-requests"]').count(), 1, 'admin must see requests preset');
        assert.equal(await mcpAdminPage.locator('[data-testid="mcp-preset-keys"]').count(), 0, 'user preset must not be shown to admin');
        assert.equal(await mcpAdminPage.locator('[data-testid="mcp-scope-profiles-read"]').count(), 0, 'user scopes must not be shown to admin');
        await mcpAdminPage.locator('[data-testid="mcp-preset-servers"]').click();
        assert.equal(await mcpAdminPage.locator('[data-testid="mcp-scope-servers-read"]').isChecked(), true);
        assert.equal(await mcpAdminPage.locator('[data-testid="mcp-scope-operations-read"]').isChecked(), true);
        await mcpAdminPage.locator('[data-testid="mcp-token-name"]').fill('E2E Admin Servers');
        await mcpAdminPage.locator('[data-testid="mcp-token-create"]').click();
        await mcpAdminPage.waitForFunction(() => window.__avariFixture.state().mcpTokens.some((token) => token.name === 'E2E Admin Servers'));
        await mcpAdminPage.waitForSelector('[data-testid="mcp-token-created"]');
        const serverRawToken = await mcpAdminPage.locator('[data-testid="mcp-token-value"]').inputValue();
        assert.ok(serverRawToken.startsWith('fx-mcp-'));
        const adminState = await mcpAdminPage.evaluate(() => window.__avariFixture.state());
        const serverRecord = adminState.mcpTokens.find((token) => token.name === 'E2E Admin Servers');
        assert.deepEqual(serverRecord.scopes, ['operations:read', 'servers:read']);
        await mcpAdminPage.waitForSelector(`[data-testid="mcp-token-${serverRecord.id}"]`);
        const serverRowText = await mcpAdminPage.locator(`[data-testid="mcp-token-${serverRecord.id}"]`).innerText();
        assert.match(serverRowText, /servers:read/);
        assert.match(serverRowText, /operations:read/);
        const adminRawInStorage = await mcpAdminPage.evaluate((token) => {
          const values = [];
          for (let i = 0; i < localStorage.length; i += 1) values.push(localStorage.getItem(localStorage.key(i)) ?? '');
          for (let i = 0; i < sessionStorage.length; i += 1) values.push(sessionStorage.getItem(sessionStorage.key(i)) ?? '');
          return values.some((value) => value.includes(token));
        }, serverRawToken);
        assert.equal(adminRawInStorage, false, 'raw MCP token must not be stored in localStorage/sessionStorage');

        await mcpAdminPage.locator('[data-testid="mcp-preset-requests"]').click();
        assert.equal(await mcpAdminPage.locator('[data-testid="mcp-scope-requests-read"]').isChecked(), true);
        assert.equal(await mcpAdminPage.locator('[data-testid="mcp-scope-requests-decide"]').isChecked(), true);
        assert.equal(await mcpAdminPage.locator('[data-testid="mcp-scope-servers-read"]').isChecked(), false);
        await mcpAdminPage.locator('[data-testid="mcp-token-name"]').fill('E2E Admin Requests');
        await mcpAdminPage.locator('[data-testid="mcp-token-create"]').click();
        await mcpAdminPage.waitForFunction(() => window.__avariFixture.state().mcpTokens.some((token) => token.name === 'E2E Admin Requests'));
        const requestRecord = await mcpAdminPage.evaluate(() => window.__avariFixture.state().mcpTokens.find((token) => token.name === 'E2E Admin Requests'));
        assert.deepEqual(requestRecord.scopes, ['requests:decide', 'requests:read']);
        const requestRawToken = await mcpAdminPage.locator('[data-testid="mcp-token-value"]').inputValue();
        assert.notEqual(requestRawToken, serverRawToken, 'each create must return a fresh one-time token');
        await mcpAdminPage.waitForSelector(`[data-testid="mcp-token-${requestRecord.id}"]`);

        await mcpAdminPage.locator(`[data-testid="mcp-token-revoke-${serverRecord.id}"]`).click();
        await mcpAdminPage.waitForSelector(`[data-testid="mcp-token-${serverRecord.id}"][data-status="revoked"]`, { timeout: 8000 });
        assert.match(await mcpAdminPage.locator(`[data-testid="mcp-token-${serverRecord.id}"]`).innerText(), /Отозван/);
        await auditPage(mcpAdminPage, entry, 'admin-mcp-tokens');
        await screenshot(mcpAdminPage, entry, 'admin-mcp-tokens');
        assert.equal(mcpAdminErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `Admin MCP console errors: ${mcpAdminErrors.join('; ')}`);
        entry.evidence.push({ serverTokenId: serverRecord.id, requestTokenId: requestRecord.id, presets: ['servers', 'requests'], rawTokenInStorage: false, revoked: serverRecord.id });
      } finally {
        await mcpAdminCtx.close();
      }
    });

        await runner.run('P10-S02-LK-04', 'Web ЛК: публичная регистрация, pending, weak/duplicate/rate-limit и запрет входа до approval', async (entry) => {
      lkErrors = attachPageDiagnostics(lkPage, entry, 'web-lk');
      await lkPage.goto(`${servers.lk}/?fixtures=1`);
      await lkPage.waitForSelector('[data-testid="login-screen"]');
      await lkPage.click('[data-testid="show-register"]');
      await lkPage.waitForSelector('[data-testid="register-login"]');
      await lkPage.fill('[data-testid="register-login"]', 'new.user@avari');
      await lkPage.fill('[data-testid="register-password"]', 'short');
      await lkPage.fill('[data-testid="register-name"]', 'Новый пользователь');
      await lkPage.click('[data-testid="register-submit"]');
      await lkPage.waitForSelector('[data-testid="register-error"]');
      assert.match(await lkPage.locator('[data-testid="register-error"]').innerText(), /6–256/);

      await lkPage.fill('[data-testid="register-password"]', 'synthetic strong pass 2026');
      await lkPage.click('[data-testid="register-submit"]');
      await lkPage.waitForSelector('[data-testid="registration-pending"]');
      assert.match(await lkPage.locator('[data-testid="registration-pending"]').innerText(), /new.user@avari|Ожидает одобрения/);
      await screenshot(lkPage, entry, 'web-lk-registration-pending');

      // Login before approval is denied with a clear pending message and no session shell.
      await lkPage.click('[data-testid="pending-back"]');
      await lkPage.fill('#login-name', 'new.user@avari');
      await lkPage.fill('#login-password', 'synthetic strong pass 2026');
      await lkPage.click('[data-testid="login-submit"]');
      await lkPage.waitForSelector('[data-testid="login-error"]');
      assert.match(await lkPage.locator('[data-testid="login-error"]').innerText(), /Ожидает одобрения|ожидает одобрения/);
      assert.equal(await lkPage.locator('[data-lk-shell]').count(), 0);

      // Duplicate valid registration returns generic Pending (anti-enumeration) and does not create second request.
      const before = await lkPage.evaluate(() => window.__avariFixture.state().requests.filter((r) => r.username === 'new.user@avari').length);
      await lkPage.click('[data-testid="show-register"]');
      await lkPage.fill('[data-testid="register-login"]', 'new.user@avari');
      await lkPage.fill('[data-testid="register-password"]', 'synthetic strong pass 2026');
      await lkPage.click('[data-testid="register-submit"]');
      await lkPage.waitForSelector('[data-testid="registration-pending"]');
      const after = await lkPage.evaluate(() => window.__avariFixture.state().requests.filter((r) => r.username === 'new.user@avari').length);
      assert.equal(after, before, 'duplicate registration must not create another request');
      await lkPage.click('[data-testid="pending-back"]');

      // Rejected registration login is rejected with clear reason.
      await lkPage.fill('#login-name', 'rejected@avari');
      await lkPage.fill('#login-password', 'synthetic-rejected-pass');
      await lkPage.click('[data-testid="login-submit"]');
      await lkPage.waitForSelector('[data-testid="login-error"]');
      assert.match(await lkPage.locator('[data-testid="login-error"]').innerText(), /Регистрация отклонена/);

      // Rate limit error is shown on the registration form.
      await lkPage.click('[data-testid="show-register"]');
      await lkPage.evaluate(() => window.__avariFixture.setScenario('registration-rate-limited'));
      await lkPage.fill('[data-testid="register-login"]', 'limited.user@avari');
      await lkPage.fill('[data-testid="register-password"]', 'synthetic strong pass 2026');
      await lkPage.click('[data-testid="register-submit"]');
      await lkPage.waitForSelector('[data-testid="register-error"]');
      assert.match(await lkPage.locator('[data-testid="register-error"]').innerText(), /Слишком много попыток/);
      await lkPage.evaluate(() => window.__avariFixture.setScenario('normal'));
      await lkPage.click('[data-testid="register-back"]');
      await lkPage.waitForSelector('[data-testid="login-submit"]');
      entry.evidence.push({ pending: 'new.user@avari', duplicateGenericPending: true, rejected: 'rejected@avari', weak: 'shown', rateLimit: 'shown' });
    });

    await runner.run('P10-LK-PASSWORD-RESET', 'Web ЛК: заявка на сброс пароля — валидация, pending и отсутствие нового пароля в storage', async (entry) => {
      const resetCtx = await browser.newContext({ viewport: { width: 1280, height: 900 } });
      const resetPage = await resetCtx.newPage();
      const resetErrors = attachPageDiagnostics(resetPage, entry, 'web-lk-password-reset');
      try {
        await resetPage.goto(`${servers.lk}/?fixtures=1`);
        await resetPage.waitForSelector('[data-testid="login-screen"]');
        await resetPage.click('[data-testid="show-reset"]');
        await resetPage.waitForSelector('[data-testid="reset-login"]');
        await resetPage.fill('[data-testid="reset-login"]', 'user@avari');
        await resetPage.fill('[data-testid="reset-password"]', 'abcdef');
        await resetPage.click('[data-testid="reset-submit"]');
        await resetPage.waitForSelector('[data-testid="reset-error"]');
        assert.match(await resetPage.locator('[data-testid="reset-error"]').innerText(), /букву и одну цифру/);
        await resetPage.fill('[data-testid="reset-password"]', 'newpass1');
        await resetPage.click('[data-testid="reset-submit"]');
        await resetPage.waitForSelector('[data-testid="password-reset-pending"]');
        assert.match(await resetPage.locator('[data-testid="password-reset-pending"]').innerText(), /user@avari|Ожидает одобрения/);
        const resetRequest = await resetPage.evaluate(() => window.__avariFixture.state().requests.find((item) => item.kind === 'password_reset' && item.username === 'user@avari'));
        assert.equal(resetRequest?.status, 'New');
        assert.equal(await resetPage.evaluate(() => JSON.stringify(localStorage).includes('newpass1')), false, 'new password must not be stored in localStorage');
        await screenshot(resetPage, entry, 'web-lk-password-reset-pending');
        assert.equal(resetErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `Web ЛК reset console errors: ${resetErrors.join('; ')}`);
        entry.evidence.push({ login: 'user@avari', weak: 'shown', pending: true, plaintextInStorage: false });
      } finally {
        await resetCtx.close();
      }
    });

    await runner.run('P10-S02-LK-01', 'Web ЛК: вход пользователем, только собственные профили, навигация из 4 разделов и архитектура всех серверов', async (entry) => {
      await lkPage.goto(`${servers.lk}/?fixtures=1`);
      await lkPage.waitForSelector('[data-testid="login-screen"]');
      await auditPage(lkPage, entry, 'web-lk-login');
      await login(lkPage, 'user@avari', 'user-pass');
      await lkPage.waitForSelector('[data-lk-shell]');
      await lkPage.waitForSelector('#lk-keys-title');
      await lkPage.waitForSelector('[data-testid="lk-profile-p-laptop"]', { timeout: 8000 });

      // Ровно четыре раздела навигации; старые разделы отсутствуют, неизвестный hash ведёт в «Ключи».
      const navItems = await lkPage.locator('.lk-sidebar .av-nav a').evaluateAll((links) => links.map((link) => ({ href: link.getAttribute('href'), text: link.textContent?.replace(/\s+/g, ' ').trim() })));
      assert.deepEqual(navItems.map((item) => item.href), ['#keys', '#architecture', '#billing', '#settings']);
      assert.deepEqual(navItems.map((item) => item.text), ['Ключи', 'Архитектура', 'Оплата', 'Профиль']);
      for (const removed of ['overview', 'routing', 'availability', 'operations']) {
        assert.equal(await lkPage.locator(`a[href="#${removed}"]`).count(), 0, `removed section #${removed} must be absent`);
      }
      await lkPage.evaluate(() => { location.hash = '#unknown-section'; });
      await lkPage.waitForFunction(() => document.querySelector('#lk-keys-title') && document.querySelector('.lk-topbar__title')?.textContent?.includes('Ключи'));
      assert.equal(await lkPage.locator('#lk-keys-title').count(), 1, 'unknown hash must fall back to keys');

      const keysText = await lkPage.locator('.lk-feed').innerText();
      assert.match(keysText, /MacBook Pro/);
      assert.match(keysText, /iPhone/);
      assert.match(keysText, /Игровой ПК/);
      assert.doesNotMatch(keysText, /Рабочий ноутбук|Роутер|Ноутбук Марии/);
      assert.match(keysText, /Работает/);
      assert.match(keysText, /Настраивается/);
      assert.match(keysText, /На проверке у администратора/);
      // Архив скрыт под переключателем и содержит только собственный отключённый ключ.
      const archiveToggle = lkPage.locator('[data-testid="lk-archive-toggle"]');
      await archiveToggle.waitFor();
      assert.match(await archiveToggle.innerText(), /Показать архив \(1\)/);
      await archiveToggle.click();
      await lkPage.waitForSelector('[data-testid="lk-archive-list"]');
      const archiveText = await lkPage.locator('[data-testid="lk-archive-list"]').innerText();
      assert.match(archiveText, /Планшет/);
      assert.match(archiveText, /Отключён/);
      assert.doesNotMatch(archiveText, /Рабочий ноутбук|Ноутбук Марии/);
      assert.equal(await lkPage.locator('[data-testid="lk-archive-list"] article button', { hasText: 'Подключиться' }).count(), 0, 'archived key must not offer connect');
      await auditPage(lkPage, entry, 'web-lk-keys');
      await screenshot(lkPage, entry, 'web-lk-keys');

      // Архитектура: все серверы кластера сгруппированы по странам, без внутренних адресов.
      await webNav(lkPage, 'architecture').click();
      await lkPage.waitForSelector('#lk-architecture-title');
      await lkPage.waitForSelector('[data-testid="lk-architecture"]');
      for (const id of ['node-a', 'node-b', 'node-c', 'node-d']) {
        await lkPage.waitForSelector(`[data-testid="lk-server-${id}"]`);
      }
      const architectureText = await lkPage.locator('[data-testid="lk-architecture"]').innerText();
      assert.match(architectureText, /Финляндия/i);
      assert.match(architectureText, /Германия/i);
      assert.match(architectureText, /Нидерланды/i);
      for (const name of ['Entry A', 'Exit B', 'Exit C', 'Exit D']) assert.match(architectureText, new RegExp(name));
      assert.match(architectureText, /Доступен/);
      assert.match(architectureText, /Недоступен/);
      assert.match(architectureText, /AmneziaWG/);
      assert.match(architectureText, /Hysteria 2/);
      assert.match(architectureText, /Mieru/);
      assert.doesNotMatch(architectureText, /synthetic\.invalid|address/i);
      assert.match(await lkPage.locator('[data-testid="lk-server-node-c"]').innerText(), /Недоступен/);
      assert.match(await lkPage.locator('[data-testid="lk-server-node-c"]').innerText(), /Нет ответа/);
      assert.match(await lkPage.locator('[data-testid="lk-server-node-a"]').innerText(), /Доступен/);
      await auditPage(lkPage, entry, 'web-lk-architecture');
      await screenshot(lkPage, entry, 'web-lk-architecture');
      entry.evidence.push({ nav: navItems, unknownHashFallback: 'keys', architectureServers: ['node-a', 'node-b', 'node-c', 'node-d'], archiveToggle: true, noAddresses: true });
    });

    await runner.run('P10-S02-LK-CREATE', 'Web ЛК: создание ключа — русское название, каскад, сервер, авто-имя, авто-статус и подробности', async (entry) => {
      const createCtx = await browser.newContext({ viewport: { width: 1280, height: 900 } });
      const createPage = await createCtx.newPage();
      const createErrors = attachPageDiagnostics(createPage, entry, 'web-lk-create');
      try {
        await createPage.goto(`${servers.lk}/?fixtures=1`);
        await createPage.waitForSelector('[data-testid="login-screen"]');
        await login(createPage, 'user@avari', 'user-pass');
        await createPage.waitForSelector('[data-lk-shell]');
        await createPage.waitForSelector('#lk-keys-title');
        await createPage.getByRole('button', { name: 'Создать ключ' }).first().click();
        const dialog = createPage.getByTestId('create-key-sheet');
        await dialog.waitFor();
        await dialog.locator('[data-testid="create-key-name"]').fill('Мамин телефон');
        await createPage.waitForFunction(() => {
          const select = document.querySelector('#lk-create-server');
          return !!(select && select.value);
        });
        const autoInput = dialog.locator('[data-testid="create-key-auto-name"]');
        assert.equal(await autoInput.isEditable(), false, 'auto key name is read-only');
        const initialAutoName = await autoInput.inputValue();
        assert.ok(initialAutoName.length > 0, 'auto key name appears once defaults are available');
        assert.doesNotMatch(initialAutoName, /Каскад/);

        await dialog.locator('[data-testid="create-key-route"]').selectOption('Double Hop');
        await dialog.locator('[data-testid="create-key-server"]').selectOption('node-b');
        const expectedAutoName = 'Алексей · Каскад · AmneziaWG · Финляндия';
        await createPage.waitForFunction((expected) => document.querySelector('[data-testid="create-key-auto-name"]')?.value === expected, expectedAutoName, { timeout: 5000 });
        assert.equal(await autoInput.inputValue(), expectedAutoName);
        assert.match(await autoInput.inputValue(), /^Алексей · Каскад · AmneziaWG · /);
        assert.match(await autoInput.inputValue(), /Финляндия/);

        const advanced = dialog.locator('details.lk-details');
        await advanced.waitFor();
        assert.equal(await advanced.getAttribute('open'), null, 'protocol override is collapsed by default');
        await advanced.locator('summary').click();
        await createPage.waitForFunction(() => document.querySelector('details.lk-details')?.hasAttribute('open'));
        const protocolSelect = dialog.locator('[data-testid="create-key-protocol"]');
        assert.equal(await protocolSelect.inputValue(), 'AmneziaWG');
        assert.deepEqual(await protocolSelect.locator('option').evaluateAll((options) => options.map((option) => option.value)), ['AmneziaWG', 'Hysteria 2', 'Mieru']);
        assert.equal(await dialog.locator('#lk-create-protocol').count(), 1);
        await dialog.locator('[data-testid="create-key-submit"]').click();
        await createPage.waitForSelector('[role="dialog"]', { state: 'detached', timeout: 10000 });
        await createPage.waitForSelector('.lk-draft-banner');
        assert.match(await createPage.locator('.lk-draft-banner').innerText(), /Ключ создан\. Настраивается…/);

        const card = createPage.locator('.lk-keys-list article', { hasText: 'Мамин телефон' });
        await card.waitFor({ timeout: 8000 });
        const cardTestId = await card.getAttribute('data-testid');
        assert.ok(cardTestId?.startsWith('lk-profile-'));
        assert.equal(await card.getAttribute('data-key-state'), 'pending');
        const cardTextPending = await card.innerText();
        assert.match(cardTextPending, /Настраивается/);
        assert.match(cardTextPending, /Статус обновится автоматически/);
        assert.match(cardTextPending, /Каскад/);
        assert.match(cardTextPending, /AmneziaWG/);
        assert.match(cardTextPending, /Exit B · Финляндия/);
        const keyName = card.locator(`[data-testid="lk-key-name-${cardTestId.replace('lk-profile-', '')}"]`);
        await keyName.waitFor();
        assert.equal((await keyName.innerText()).trim(), expectedAutoName);
        assert.equal(await card.getByRole('button', { name: 'Проверить статус' }).count(), 0, 'pending key must not show manual status button');
        assert.equal(await createPage.getByRole('button', { name: 'Проверить статус' }).count(), 0, 'manual status polling is removed from keys');

        await waitForCardState(createPage, cardTestId, 'active', 10000);
        const cardTextActive = await card.innerText();
        assert.match(cardTextActive, /Работает/);
        assert.equal(await card.getByRole('button', { name: 'Проверить статус' }).count(), 0);
        await card.getByRole('button', { name: 'Подключиться' }).waitFor();
        await card.getByRole('button', { name: 'Открыть' }).waitFor();
        const stored = await createPage.evaluate(() => {
          const fixture = window.__avariFixture.state();
          const profile = fixture.profiles.find((item) => item.name === 'Мамин телефон');
          const operation = Object.values(fixture.operations).find((item) => item.action === 'self:profile:create' && item.targetId === profile?.id);
          return { profile, operation };
        });
        assert.equal(stored.profile?.server_id, 'node-b');
        assert.equal(stored.profile?.route, 'Double Hop');
        assert.equal(stored.profile?.protocol, 'awg');
        assert.equal(stored.profile?.user_id, 'user-alexey');
        assert.equal(stored.profile?.status, 'Applied');
        assert.equal(stored.operation?.status, 'Applied');

        await card.getByRole('button', { name: 'Открыть' }).click();
        const details = createPage.getByRole('dialog');
        await details.waitFor();
        const detailsText = await details.innerText();
        assert.match(detailsText, /Подробности/);
        assert.match(detailsText, /Протокол[\s\S]*AmneziaWG/);
        assert.match(detailsText, /Тип подключения[\s\S]*Каскад/);
        assert.match(detailsText, /Сервер[\s\S]*Exit B · Финляндия/);
        assert.match(detailsText, /Owner[\s\S]*node-a/);
        assert.match(detailsText, /OperationID/);
        assert.match(detailsText, /API Node[\s\S]*node-a/);
        assert.match(detailsText, /Только метаданные/);
        assert.doesNotMatch(detailsText, /synthetic\.invalid|private_key|config_base64/i);
        await details.getByRole('button', { name: 'Закрыть' }).last().click();
        await createPage.waitForSelector('[role="dialog"]', { state: 'detached' });

        await card.getByRole('button', { name: 'Подключиться' }).click();
        await createPage.waitForSelector('[data-testid="export-ready"]', { timeout: 10000 });
        const exportText = await createPage.locator('[data-testid="config-export-sheet"]').innerText();
        assert.match(exportText, /node-a/);
        assert.match(exportText, /Выдача напрямую с узла-владельца/);
        await createPage.getByRole('dialog').getByRole('button', { name: 'Закрыть' }).last().click();
        await auditPage(createPage, entry, 'web-lk-keys-created');
        assert.equal(createErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `Web ЛК create console errors: ${createErrors.join('; ')}`);
        entry.evidence.push({ title: 'Мамин телефон', server: 'node-b', route: 'Double Hop', autoName: expectedAutoName, pendingToActiveAuto: true, details: true, exportOwner: 'node-a' });
      } finally {
        await createCtx.close();
      }
    });

    await runner.run('P10-LK-TELEGRAM', 'Web ЛК: Telegram — без авто-модального окна после входа, привязка и статус в профиле', async (entry) => {
      const telegramCtx = await browser.newContext({ viewport: { width: 1280, height: 900 } });
      const telegramPage = await telegramCtx.newPage();
      const telegramErrors = attachPageDiagnostics(telegramPage, entry, 'web-lk-telegram');
      try {
        await telegramPage.goto(`${servers.lk}/?fixtures=1`);
        await telegramPage.waitForSelector('[data-testid="login-screen"]');
        await telegramPage.fill('#login-name', 'sergey@avari');
        await telegramPage.fill('#login-password', 'synthetic-sergey-pass');
        await telegramPage.click('[data-testid="login-submit"]');
        await telegramPage.waitForSelector('[data-lk-shell]');
        await telegramPage.waitForSelector('#lk-keys-title');
        await telegramPage.waitForTimeout(300);
        assert.equal(await telegramPage.locator('[data-testid="telegram-link-prompt"]').count(), 0, 'automatic Telegram modal must be gone');
        assert.equal(await telegramPage.locator('[data-testid="telegram-go-settings"]').count(), 0, 'Telegram modal settings CTA must be gone');
        assert.equal(await telegramPage.locator('[role="dialog"]').count(), 0, 'no Telegram dialog must open after login');
        await webNav(telegramPage, 'settings').click();
        await telegramPage.waitForSelector('#lk-settings-title');
        await telegramPage.waitForSelector('[data-testid="telegram-link-card"]');
        assert.match(await telegramPage.locator('[data-testid="telegram-link-status"]').innerText(), /Не привязан/);
        assert.match(await telegramPage.locator('[data-testid="telegram-link-fixture-note"]').innerText(), /fixtures/);
        const tgCardText = await telegramPage.locator('[data-testid="telegram-link-card"]').innerText();
        assert.match(tgCardText, /Быстрый вход через Telegram/i);
        assert.match(tgCardText, /Уведомления о серверах/i);
        assert.match(tgCardText, /TMA для минимального управления ключами/i);
        // MCP-карточка теперь в свёрнутом «Дополнительно»; открываем перед проверкой.
        await openDetails(telegramPage, 'lk-profile-advanced');
        await telegramPage.waitForSelector('[data-testid="mcp-tokens-card"]');
        await telegramPage.waitForSelector('[data-testid="mcp-telegram-required"]');
        assert.match(await telegramPage.locator('[data-testid="mcp-telegram-required"]').innerText(), /Telegram не привязан/);
        assert.equal(await telegramPage.locator('[data-testid="mcp-token-create"]').count(), 0, 'unbound account must not see MCP create form');
        assert.equal(await telegramPage.locator('[data-testid="mcp-token-name"]').count(), 0, 'unbound account must not see MCP name input');
        assert.equal(await telegramPage.locator('[data-testid="register-passkey"]').isDisabled(), true, 'passkey is disabled in fixtures');
        await auditPage(telegramPage, entry, 'web-lk-settings-telegram-unbound');

        await telegramPage.getByRole('button', { name: 'Выйти' }).click();
        await telegramPage.waitForSelector('[data-testid="login-screen"]');
        await login(telegramPage, 'user@avari', 'user-pass');
        await telegramPage.waitForSelector('[data-lk-shell]');
        await telegramPage.waitForTimeout(200);
        assert.equal(await telegramPage.locator('[data-testid="telegram-link-prompt"]').count(), 0, 'linked account must not see any auto prompt');
        assert.equal(await telegramPage.locator('[role="dialog"]').count(), 0, 'no dialog after linked login');
        await webNav(telegramPage, 'settings').click();
        await telegramPage.waitForSelector('#lk-settings-title');
        assert.match(await telegramPage.locator('[data-testid="telegram-link-status"]').innerText(), /Привязан/);
        await telegramPage.waitForSelector('[data-testid="telegram-link-bound"]');
        await openDetails(telegramPage, 'lk-profile-advanced');
        await telegramPage.waitForSelector('[data-testid="mcp-tokens-card"]');
        assert.equal(await telegramPage.locator('[data-testid="mcp-telegram-required"]').count(), 0, 'bound account must not see telegram-required');
        await auditPage(telegramPage, entry, 'web-lk-settings-telegram-bound');
        assert.equal(telegramErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `Web ЛК Telegram console errors: ${telegramErrors.join('; ')}`);
        entry.evidence.push({ autoModal: false, profileTelegramStatus: true, unboundMcpRequired: true, boundMcpAvailable: true, benefits: ['telegram-login', 'server-notifications', 'tma-keys'] });
      } finally {
        await telegramCtx.close();
      }
    });

    await runner.run('P10-LK-NAME', 'Web ЛК: редактирование собственного имени в профиле и сохранение после reload', async (entry) => {
      const nameCtx = await browser.newContext({ viewport: { width: 1280, height: 900 } });
      const namePage = await nameCtx.newPage();
      const nameErrors = attachPageDiagnostics(namePage, entry, 'web-lk-account-name');
      try {
        await namePage.goto(`${servers.lk}/?fixtures=1`);
        await namePage.waitForSelector('[data-testid="login-screen"]');
        await login(namePage, 'user@avari', 'user-pass');
        await namePage.waitForSelector('[data-lk-shell]');
        await namePage.locator('.lk-sidebar .av-nav a[href="#settings"]').click();
        await namePage.waitForSelector('#lk-settings-title');
        const input = namePage.locator('[data-testid="account-name-input"]');
        assert.equal(await input.inputValue(), 'Алексей');
        await input.fill('  Алексей Новый  ');
        await namePage.locator('[data-testid="account-name-save"]').click();
        await namePage.waitForFunction(() => document.querySelector('[data-testid="lk-profile-name"]')?.textContent?.includes('Алексей Новый'), null, { timeout: 5000 });
        assert.match(await namePage.locator('[data-testid="account-name-value"]').innerText(), /Алексей Новый/);
        assert.match(await namePage.locator('.av-notice').first().innerText(), /Имя профиля сохранено/);
        await assert.doesNotReject(async () => {
          await namePage.waitForFunction(() => document.querySelector('[data-testid="account-name-input"]')?.value === 'Алексей Новый', null, { timeout: 5000 });
        });
        await namePage.reload();
        await namePage.waitForSelector('[data-lk-shell]');
        await namePage.locator('.lk-sidebar .av-nav a[href="#settings"]').click();
        await namePage.waitForSelector('#lk-settings-title');
        assert.equal(await namePage.locator('[data-testid="account-name-input"]').inputValue(), 'Алексей Новый');
        assert.match(await namePage.locator('[data-testid="lk-profile-name"]').innerText(), /Алексей Новый/);
        const account = await namePage.evaluate(() => window.__avariFixture.state().roles.accounts.find((item) => item.actor_id === 'user-alexey'));
        assert.equal(account?.name, 'Алексей Новый');
        assert.equal(nameErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `Web ЛК name console errors: ${nameErrors.join('; ')}`);
        await screenshot(namePage, entry, 'web-lk-settings-account-name');
        entry.evidence.push({ name: 'Алексей Новый', persistedAfterReload: true });
      } finally {
        await nameCtx.close();
      }
    });

    await runner.run('P10-LK-MCP', 'Web ЛК: MCP-токен — создание, показ один раз, reload и отзыв без утечки в storage', async (entry) => {
      const mcpCtx = await browser.newContext({ viewport: { width: 1280, height: 900 } });
      const mcpPage = await mcpCtx.newPage();
      const mcpErrors = attachPageDiagnostics(mcpPage, entry, 'web-lk-mcp');
      try {
        await mcpPage.goto(`${servers.lk}/?fixtures=1`);
        await mcpPage.waitForSelector('[data-testid="login-screen"]');
        await login(mcpPage, 'user@avari', 'user-pass');
        await mcpPage.waitForSelector('[data-lk-shell]');
        await mcpPage.locator('.lk-sidebar .av-nav a[href="#settings"]').click();
        await mcpPage.waitForSelector('#lk-settings-title');
        await openDetails(mcpPage, 'lk-profile-advanced');
        await mcpPage.waitForSelector('[data-testid="mcp-tokens-card"]');
        await mcpPage.waitForSelector('[data-testid="mcp-token-empty"]');
        for (const scope of ['profiles-read', 'profiles-write', 'profiles-export']) {
          assert.equal(await mcpPage.locator(`[data-testid="mcp-scope-${scope}"]`).isChecked(), true, `user preset scope ${scope} must be checked by default`);
        }
        await mcpPage.locator('[data-testid="mcp-preset-keys"]').click();
        await mcpPage.locator('[data-testid="mcp-token-name"]').fill('E2E MCP Claude');
        await mcpPage.locator('[data-testid="mcp-token-create"]').click();
        await mcpPage.waitForSelector('[data-testid="mcp-token-created"]');
        const rawToken = await mcpPage.locator('[data-testid="mcp-token-value"]').inputValue();
        assert.ok(rawToken.startsWith('fx-mcp-'), `unexpected raw token format: ${rawToken.slice(0, 12)}`);
        const createdText = await mcpPage.locator('[data-testid="mcp-token-created"]').innerText();
        assert.match(createdText, /показывается один раз/i);
        assert.match(createdText, /не сохраняется в браузере/i);
        assert.match(await mcpPage.locator('[data-testid="mcp-token-connection"]').innerText(), /\/mcp\/v1/);
        assert.match(await mcpPage.locator('[data-testid="mcp-token-connection"]').innerText(), /Authorization: Bearer/);
        const rawInStorage = await mcpPage.evaluate((token) => {
          const values = [];
          for (let i = 0; i < localStorage.length; i += 1) values.push(localStorage.getItem(localStorage.key(i)) ?? '');
          for (let i = 0; i < sessionStorage.length; i += 1) values.push(sessionStorage.getItem(sessionStorage.key(i)) ?? '');
          return values.some((value) => value.includes(token));
        }, rawToken);
        assert.equal(rawInStorage, false, 'raw MCP token must not be stored in localStorage/sessionStorage');
        const fixtureState = await mcpPage.evaluate(() => window.__avariFixture.state());
        const record = fixtureState.mcpTokens.find((item) => item.name === 'E2E MCP Claude');
        assert.ok(record && record.id, 'fixture state must contain token metadata');
        assert.equal(JSON.stringify(fixtureState).includes(rawToken), false, 'fixture persistence must not contain raw token');
        const row = mcpPage.locator(`[data-testid="mcp-token-${record.id}"]`);
        await row.waitFor();
        const rowText = await row.innerText();
        assert.match(rowText, /E2E MCP Claude/);
        assert.match(rowText, /Активен/);
        assert.match(rowText, /profiles:read/);
        assert.doesNotMatch(rowText, new RegExp(rawToken.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')));
        await screenshot(mcpPage, entry, 'web-lk-mcp-created');

        await mcpPage.reload();
        await mcpPage.waitForSelector('[data-lk-shell]');
        await mcpPage.locator('.lk-sidebar .av-nav a[href="#settings"]').click();
        await mcpPage.waitForSelector('#lk-settings-title');
        await openDetails(mcpPage, 'lk-profile-advanced');
        await mcpPage.waitForSelector('[data-testid="mcp-tokens-card"]');
        await mcpPage.waitForSelector(`[data-testid="mcp-token-${record.id}"]`);
        assert.equal(await mcpPage.locator('[data-testid="mcp-token-created"]').count(), 0, 'one-time token panel must be gone after reload');
        assert.equal(await mcpPage.locator('[data-testid="mcp-token-value"]').count(), 0, 'raw token input must not return after reload');
        const domAfterReload = await mcpPage.evaluate(() => `${document.body.innerText} ${Array.from(document.querySelectorAll('input')).map((input) => input.value).join(' ')}`);
        assert.equal(domAfterReload.includes(rawToken), false, 'raw token must not reappear in DOM after reload');
        assert.match(await mcpPage.locator(`[data-testid="mcp-token-${record.id}"]`).innerText(), /E2E MCP Claude/);

        await mcpPage.locator(`[data-testid="mcp-token-revoke-${record.id}"]`).click();
        await mcpPage.waitForSelector(`[data-testid="mcp-token-${record.id}"][data-status="revoked"]`, { timeout: 8000 });
        assert.match(await mcpPage.locator(`[data-testid="mcp-token-${record.id}"]`).innerText(), /Отозван/);
        assert.equal(await mcpPage.locator(`[data-testid="mcp-token-revoke-${record.id}"]`).count(), 0, 'revoked token must not offer revoke again');

        await mcpPage.setViewportSize({ width: 375, height: 812 });
        const overflow = await mcpPage.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(overflow <= 1, `horizontal overflow ${overflow}px`);
        await auditPage(mcpPage, entry, 'web-lk-mcp-settings');
        await screenshot(mcpPage, entry, 'web-lk-mcp-settings');
        assert.equal(mcpErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `Web ЛК MCP console errors: ${mcpErrors.join('; ')}`);
        entry.evidence.push({ tokenId: record.id, rawTokenOneTime: true, rawTokenInStorage: false, reloadClearsToken: true, revoked: true, mobileOverflow: overflow });
      } finally {
        await mcpCtx.close();
      }
    });

    await runner.run('P10-S02-LK-02', 'Web ЛК: экспорт напрямую с Owner; Owner unavailable показан явно', async () => {
      await lkPage.locator('.lk-sidebar .av-nav a[href="#keys"]').click();
      await lkPage.waitForSelector('[data-testid="lk-profile-p-laptop"]');
      const laptop = lkPage.locator('[data-testid="lk-profile-p-laptop"]');
      await laptop.getByRole('button', { name: 'Подключиться' }).click();
      await lkPage.waitForSelector('[data-testid="export-ready"]');
      const ready = await lkPage.locator('[data-testid="config-export-sheet"]').innerText();
      assert.match(ready, /node-a/);
      assert.match(ready, /Выдача напрямую с узла-владельца/);
      const qrToggle = lkPage.getByTestId('config-qr-toggle');
      assert.equal(await qrToggle.getAttribute('aria-expanded'), 'false');
      await qrToggle.click();
      await lkPage.waitForSelector('[data-testid="config-qr"] svg[role="img"]');
      const qrLabel = await lkPage.locator('[data-testid="config-qr"] svg').getAttribute('aria-label');
      assert.match(qrLabel ?? '', /QR-код конфигурации профиля MacBook Pro/);
      assert.doesNotMatch(qrLabel ?? '', /synthetic|198\.51\.100\.10/);
      assert.ok(((await lkPage.locator('[data-testid="config-qr"] path').getAttribute('d')) ?? '').startsWith('M'));
      assert.equal(await qrToggle.getAttribute('aria-expanded'), 'true');
      await lkPage.getByRole('dialog').getByRole('button', { name: 'Закрыть' }).last().click();
      await lkPage.evaluate(() => { window.__avariFixture.setScenario('owner-unavailable'); });
      await laptop.getByRole('button', { name: 'Подключиться' }).click();
      await lkPage.waitForSelector('[data-testid="export-error"]');
      assert.match(await lkPage.locator('[data-testid="export-error"]').innerText(), /временно недоступна|Недоступен|недоступен/i);
      await lkPage.getByRole('dialog').getByRole('button', { name: 'Закрыть' }).last().click();
      await lkPage.evaluate(() => { window.__avariFixture.setScenario('normal'); });
    });

    await runner.run('P10-S02-LK-03', 'Web ЛК: биллинг — карточка баланса, реквизиты в details, snooze, отправка pending и история', async (entry) => {
      await lkPage.locator('.lk-sidebar .av-nav a[href="#billing"]').click();
      await lkPage.waitForSelector('#lk-billing-title');
      await lkPage.waitForSelector('[data-testid="lk-billing-due"]');
      await lkPage.waitForSelector('[data-testid="lk-billing-balance"]');
      const balanceText = await lkPage.locator('[data-testid="lk-billing-balance"]').innerText();
      assert.match(balanceText, /Баланс/i);
      assert.match(balanceText, /К оплате 200,00 ₽/);
      assert.match(balanceText, /за 30 дней/);

      await openDetails(lkPage, 'lk-billing-details');
      const billingText = await lkPage.locator('.lk-feed').innerText();
      assert.match(billingText, /200,00 ₽/);
      assert.match(billingText, /\+7 \(900\) 000-00-00/);
      assert.match(billingText, /Т-Банк/);
      assert.match(billingText, /Взнос за прошлый период/);

      await lkPage.getByRole('button', { name: 'Отложить напоминание на 3 дня' }).click();
      await lkPage.waitForSelector('[data-testid="lk-billing-snoozed"]');
      assert.match(await lkPage.locator('[data-testid="lk-billing-snoozed"]').innerText(), /отложено/i);
      await lkPage.waitForFunction(() => document.querySelector('[data-testid="lk-billing-balance"]')?.textContent?.includes('Напоминание отложено'));

      await lkPage.locator('#lk-billing-amount').fill('200,50');
      await lkPage.locator('#lk-billing-note').fill('Оплата по СБП <script>alert(1)</script>');
      await lkPage.getByRole('button', { name: 'Отправить подтверждение оплаты' }).click();
      await lkPage.waitForSelector('[data-testid="lk-billing-pending"]');
      await openDetails(lkPage, 'lk-billing-details');
      await lkPage.waitForFunction(() => document.body.innerText.includes('Оплата по СБП <script>alert(1)</script>'), null, { timeout: 8000 });
      assert.match(await lkPage.locator('[data-testid="lk-billing-balance"]').innerText(), /Платёж на проверке/);
      const historyText = await lkPage.locator('.lk-feed').innerText();
      assert.match(historyText, /На проверке/);
      assert.match(historyText, /200,50 ₽/);
      assert.equal(await lkPage.evaluate(() => document.querySelectorAll('.lk-feed script').length), 0, 'note is rendered as text, not HTML');
      await auditPage(lkPage, entry, 'web-lk-billing');
      await screenshot(lkPage, entry, 'web-lk-billing');
      entry.evidence.push({ balanceCard: true, detailsOpened: true, snooze: true, submittedPending: true, xssRenderedAsText: true });
    });

    await runner.run('P10-09/P10-10', 'Web ЛК: черновик и OperationID переживают reload, смену Node и повторный вход', async (entry) => {
      await lkPage.locator('.lk-sidebar .av-nav a[href="#keys"]').click();
      await lkPage.waitForSelector('#lk-keys-title');
      await lkPage.getByRole('button', { name: 'Создать ключ' }).first().click();
      const dialog = lkPage.getByRole('dialog');
      await dialog.locator('#lk-create-name').fill('E2E ключ ЛК');
      await dialog.getByRole('button', { name: 'Отмена' }).click();
      await lkPage.reload();
      await lkPage.waitForSelector('[data-lk-shell]');
      await lkPage.locator('.lk-sidebar .av-nav a[href="#keys"]').click();
      await lkPage.waitForSelector('#lk-keys-title');
      await lkPage.getByRole('button', { name: 'Создать ключ' }).first().click();
      assert.equal(await lkPage.getByRole('dialog').locator('#lk-create-name').inputValue(), 'E2E ключ ЛК');
      await lkPage.waitForFunction(() => {
        const select = document.querySelector('#lk-create-server');
        return !!(select && select.value);
      });
      const autoName = await lkPage.getByRole('dialog').locator('[data-testid="create-key-auto-name"]').inputValue();
      assert.match(autoName, /Алексей · Прямой · AmneziaWG · Финляндия/);
      await lkPage.getByRole('dialog').getByRole('button', { name: 'Создать ключ' }).click();
      await lkPage.waitForSelector('[role="dialog"]', { state: 'detached' });
      const createdCard = lkPage.locator('.lk-keys-list article', { hasText: 'E2E ключ ЛК' });
      await createdCard.waitFor({ timeout: 8000 });
      const profileId = (await createdCard.getAttribute('data-testid'))?.replace('lk-profile-', '') ?? '';
      assert.ok(profileId.length > 0);
      const storedAfterCreate = await readStoredOperations(lkPage);
      const createdOperation = storedAfterCreate.find((item) => item.action === 'self:profile:create' && item.targetId === profileId);
      assert.ok(createdOperation?.operationId, 'create operation persisted with stable OperationID');
      const operationId = createdOperation.operationId;
      assert.ok(operationId.length > 8);

      // Node failure: two failed refreshes -> offline banner with confirmation switch
      await lkPage.evaluate(() => { window.__avariFixture.failNode('node-a', true); });
      await lkPage.locator('.lk-sidebar .av-nav a[href="#keys"]').click();
      await lkPage.waitForSelector('#lk-keys-title');
      await lkPage.getByRole('button', { name: 'Обновить', exact: true }).click();
      await lkPage.waitForTimeout(250);
      await lkPage.getByRole('button', { name: 'Обновить', exact: true }).click();
      await lkPage.waitForSelector('[data-testid="offer-switch"]', { timeout: 5000 });
      assert.match(await lkPage.locator('[data-testid="offline-banner"]').innerText(), /Соединение с API-узлом потеряно/);
      await lkPage.locator('[data-testid="offer-switch"]').click();
      const confirm = lkPage.locator('[data-testid="confirm-dialog"]');
      await confirm.waitFor();
      assert.match(await confirm.innerText(), /VPN-подключение/);
      await confirm.locator('[data-testid="confirm-action"]').click();
      await lkPage.waitForSelector('[data-testid="login-screen"]');
      assert.match(await lkPage.locator('[data-testid="login-screen"]').innerText(), /Контекст сохранён|Сохранён контекст/);
      await login(lkPage, 'user@avari', 'user-pass');
      await lkPage.waitForSelector('[data-lk-shell]');
      await lkPage.waitForTimeout(300);
      assert.equal(await lkPage.locator('a[href="#operations"]').count(), 0, 'operations section is removed from Web ЛК');
      const cardAfterLogin = lkPage.locator(`[data-testid="lk-profile-${profileId}"]`);
      await cardAfterLogin.waitFor({ timeout: 10000 });
      await waitForCardState(lkPage, `lk-profile-${profileId}`, 'active', 15000);
      const storedAfterLogin = await readStoredOperations(lkPage);
      const retainedOperation = storedAfterLogin.find((item) => item.operationId === operationId);
      assert.ok(retainedOperation, 'OperationID retained after node switch and re-login');
      assert.equal(retainedOperation.status, 'Applied', 'operation reaches Applied via automatic polling');
      await cardAfterLogin.getByRole('button', { name: 'Открыть' }).click();
      const details = lkPage.getByRole('dialog');
      await details.waitFor();
      assert.match(await details.innerText(), /Подробности/);
      assert.match(await details.innerText(), new RegExp(operationId));
      assert.match(await details.innerText(), /E2E ключ ЛК/);
      await details.getByRole('button', { name: 'Закрыть' }).last().click();
      await lkPage.waitForSelector('[role="dialog"]', { state: 'detached' });
      const keysText = await lkPage.locator('.lk-feed').innerText();
      assert.match(keysText, /E2E ключ ЛК/);
      entry.evidence.push({ operationId, draftRestored: true, reauth: true, detailsOperationId: true, autoPolledToApplied: true });
    });

    await runner.run('P10-LK-A11Y', 'Web ЛК: доступность, контраст и мобильная ширина всех разделов', async (entry) => {
      await auditPage(lkPage, entry, 'web-lk-final');
      await lkPage.setViewportSize({ width: 375, height: 812 });
      const bottomNav = await lkPage.locator('.lk-bottom-nav a').evaluateAll((links) => links.map((link) => link.getAttribute('href')));
      assert.deepEqual(bottomNav, ['#keys', '#architecture', '#billing', '#settings']);
      await lkPage.locator('.lk-bottom-nav a[href="#keys"]').click();
      await lkPage.waitForSelector('#lk-keys-title');
      let overflow = await lkPage.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      assert.ok(overflow <= 1, `horizontal overflow keys ${overflow}px`);
      await auditPage(lkPage, entry, 'web-lk-mobile-keys');
      for (const [section, title] of [['architecture', '#lk-architecture-title'], ['billing', '#lk-billing-title'], ['settings', '#lk-settings-title']]) {
        await lkPage.locator(`.lk-bottom-nav a[href="#${section}"]`).click();
        await lkPage.waitForSelector(title);
        overflow = await lkPage.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(overflow <= 1, `horizontal overflow ${section} ${overflow}px`);
        await auditPage(lkPage, entry, `web-lk-mobile-${section}`);
      }
    });
    assert.equal(lkErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `Web ЛК console errors: ${lkErrors.join('; ')}`);
    await lkContext.close();

    // ============================== TMA ==============================
    const tmaContext = await browser.newContext({ viewport: { width: 390, height: 844 } });
    await tmaContext.route('https://telegram.org/**', (route) => route.fulfill({ status: 200, contentType: 'application/javascript', body: '/* isolated test stub */' }));
    const tmaPage = await tmaContext.newPage();
    let tmaErrors = [];

    await runner.run('P10-S04-01', 'TMA: синтетический initData, 3 вкладки, только собственные профили и авто-имя ключа', async (entry) => {
      tmaErrors = attachPageDiagnostics(tmaPage, entry, 'tma');
      await tmaPage.goto(`${servers.tma}/?fixtures=1`);
      await tmaPage.waitForSelector('[data-testid="tma-profiles"]', { timeout: 10000 });
      await tmaPage.waitForSelector('[data-testid="tma-profile-p-laptop"]', { timeout: 8000 });
      const tabItems = await tmaPage.locator('.tma-tabbar a').evaluateAll((links) => links.map((link) => ({ href: link.getAttribute('href'), text: link.textContent?.replace(/\s+/g, ' ').trim(), current: link.getAttribute('aria-current') })));
      assert.deepEqual(tabItems.map((item) => item.href), ['#profiles', '#monitor', '#billing']);
      assert.deepEqual(tabItems.map((item) => item.text), ['Профили', 'Мониторинг', 'Оплата']);
      assert.equal(tabItems[0].current, 'page');
      for (const removed of ['home', 'keys']) {
        assert.equal(await tmaPage.locator(`.tma-tabbar a[href="#${removed}"]`).count(), 0, `removed TMA tab #${removed} must be absent`);
      }
      assert.equal(await tmaPage.locator('[data-testid="tma-home"]').count(), 0, 'removed TMA home screen must be absent');
      const profilesText = await tmaPage.locator('.tma-shell').innerText();
      assert.match(profilesText, /Только собственные ключи/);
      assert.match(profilesText, /MacBook Pro|iPhone/);
      assert.doesNotMatch(profilesText, /Рабочий ноутбук|Роутер/);
      assert.match(profilesText, /Fixtures/);
      await tmaPage.waitForSelector('[data-testid="tma-keys"]');
      const laptopCard = tmaPage.locator('[data-testid="tma-profile-p-laptop"]');
      const laptopAutoName = await laptopCard.locator('[data-testid="tma-profile-auto-name-p-laptop"]').innerText();
      assert.match(laptopAutoName, /^Алексей · Прямой · AmneziaWG · /);
      assert.match(laptopAutoName, /Финляндия/);
      const laptopCardText = await laptopCard.innerText();
      assert.match(laptopCardText, /Работает/);
      assert.match(laptopCardText, /Каскад|Прямой/);
      await laptopCard.getByRole('button', { name: 'Подключиться' }).waitFor();
      await auditPage(tmaPage, entry, 'tma-profiles');
      await screenshot(tmaPage, entry, 'tma-profiles');
      entry.evidence.push({ tabs: tabItems.map((item) => item.href), defaultTab: 'profiles', laptopAutoName });
    });

    await runner.run('P10-12/P10-15', 'TMA: подробности, получение конфигурации с Owner, профиль с Техническим details и восстановление стартового URL', async (entry) => {
      const laptopCard = tmaPage.locator('[data-testid="tma-profile-p-laptop"]');
      await laptopCard.getByRole('button', { name: 'Открыть' }).click();
      const detailsSheet = tmaPage.getByTestId('tma-profile-details');
      await detailsSheet.waitFor();
      const detailsText = await detailsSheet.innerText();
      assert.match(detailsText, /Подробности/);
      assert.match(detailsText, /Протокол[\s\S]*AmneziaWG/);
      assert.match(detailsText, /Тип подключения[\s\S]*Прямой/);
      assert.match(detailsText, /Сервер[\s\S]*Exit B · Финляндия/);
      assert.match(detailsText, /OperationID[\s\S]*op-7f34c8a1/);
      assert.match(detailsText, /Только метаданные/);
      await detailsSheet.getByRole('button', { name: 'Закрыть' }).last().click();
      await tmaPage.waitForSelector('[data-testid="tma-profile-details"]', { state: 'detached' });

      await laptopCard.getByRole('button', { name: 'Подключиться' }).click();
      await tmaPage.waitForSelector('[data-testid="export-ready"]');
      assert.match(await tmaPage.locator('[data-testid="config-export-sheet"]').innerText(), /node-a/);
      await tmaPage.getByTestId('config-qr-toggle').click();
      await tmaPage.waitForSelector('[data-testid="config-qr"] svg[role="img"]');
      assert.ok(((await tmaPage.locator('[data-testid="config-qr"] path').getAttribute('d')) ?? '').startsWith('M'));
      await tmaPage.getByRole('dialog').getByRole('button', { name: 'Закрыть' }).last().click();
      await tmaPage.waitForSelector('[data-testid="config-export-sheet"]', { state: 'detached' });

      await tmaPage.locator('.tma-avatar-btn').click();
      const profileSheet = tmaPage.getByTestId('tma-profile-sheet');
      await profileSheet.waitFor();
      const status = await profileSheet.locator('[data-testid="tma-telegram-link-status"]').innerText();
      assert.equal(status.trim(), 'Привязан');
      assert.ok((await profileSheet.locator('[data-testid="mcp-tokens-card"]').count()) === 1, 'MCP card is in profile sheet');
      await openDetails(tmaPage, 'tma-profile-technical');
      const profileText = await profileSheet.innerText();
      assert.match(profileText, /initData signature/);
      assert.match(profileText, /Учётная запись/);
      assert.match(profileText, /API Node/);
      const tmaNameInput = profileSheet.locator('[data-testid="tma-account-name-input"]');
      assert.equal(await tmaNameInput.inputValue(), 'Алексей');
      await tmaNameInput.fill('Алексей TMA');
      await profileSheet.locator('[data-testid="tma-account-name-save"]').click();
      await tmaPage.waitForFunction(() => document.querySelector('[data-testid="tma-account-name-value"]')?.textContent?.includes('Алексей TMA'), null, { timeout: 5000 });
      assert.equal(await tmaNameInput.inputValue(), 'Алексей TMA');
      await profileSheet.getByRole('button', { name: 'Показать инструкцию' }).click();
      const recoverySheet = tmaPage.getByRole('dialog');
      await recoverySheet.waitFor();
      const text = await recoverySheet.innerText();
      assert.match(text, /Восстановление стартового URL/);
      assert.match(text, /\/start/);
      assert.match(text, /BotFather/);
      await auditPage(tmaPage, entry, 'tma-recovery-sheet');
      await recoverySheet.getByRole('button', { name: 'Закрыть' }).last().click();
      await tmaPage.waitForSelector('[role="dialog"]', { state: 'detached' });
      entry.evidence.push({ detailsSheet: true, profileTechnical: true, telegramStatus: 'Привязан', accountName: 'Алексей TMA', exportOwner: 'node-a' });
    });

    await runner.run('P10-05/P10-09/P10-14', 'TMA: потеря API Node, подтверждение смены, повторная Telegram-сессия, сохранение OperationID и черновика', async (entry) => {
      await tmaPage.locator('.tma-tabbar a[href="#profiles"]').click();
      await tmaPage.waitForSelector('[data-testid="tma-profiles"]');
      await tmaPage.locator('[data-testid="tma-create-key"]').click();
      let createDialog = tmaPage.getByTestId('create-key-sheet');
      await createDialog.waitFor();
      await createDialog.locator('[data-testid="create-key-name"]').fill('E2E ключ TMA');
      await createDialog.getByRole('button', { name: 'Отмена' }).click();
      await tmaPage.waitForSelector('[data-testid="create-key-sheet"]', { state: 'detached' });
      await tmaPage.reload();
      await tmaPage.waitForSelector('[data-testid="tma-profiles"]');
      await tmaPage.locator('[data-testid="tma-create-key"]').click();
      createDialog = tmaPage.getByTestId('create-key-sheet');
      await createDialog.waitFor();
      await tmaPage.waitForFunction(() => document.querySelector('#tma-create-name')?.value === 'E2E ключ TMA', null, { timeout: 5000 });
      assert.equal(await createDialog.locator('[data-testid="create-key-name"]').inputValue(), 'E2E ключ TMA');
      await tmaPage.waitForFunction(() => {
        const select = document.querySelector('#tma-create-server');
        return !!(select && select.value);
      });
      const autoName = await createDialog.locator('[data-testid="create-key-auto-name"]').inputValue();
      assert.match(autoName, /Каскад|Прямой/);
      await createDialog.locator('[data-testid="create-key-submit"]').click();
      await tmaPage.waitForSelector('[data-testid="create-key-sheet"]', { state: 'detached' });
      await tmaPage.waitForFunction(() => document.body.innerText.includes('Ключ «E2E ключ TMA» создаётся'));
      const createdCard = tmaPage.locator('.tma-profile-card', { hasText: 'E2E ключ TMA' });
      await createdCard.waitFor({ timeout: 8000 });
      const profileId = (await createdCard.getAttribute('data-testid'))?.replace('tma-profile-', '') ?? '';
      assert.ok(profileId.length > 0);
      const storedAfterCreate = await readStoredOperations(tmaPage);
      const createdOperation = storedAfterCreate.find((item) => item.action === 'self:profile:create' && item.targetId === profileId);
      assert.ok(createdOperation?.operationId, 'TMA create operation persisted');
      const operationId = createdOperation.operationId;
      assert.ok(operationId.length > 8);

      await openDetails(tmaPage, 'tma-profiles-operations');
      const opLocator = tmaPage.locator(`[data-testid="operation-${operationId}"]`);
      await opLocator.waitFor();
      await pollUntilApplied(tmaPage, opLocator);
      await tmaPage.waitForTimeout(200);
      assert.match(await opLocator.innerText(), /Применено/);

      await tmaPage.evaluate(() => { window.__avariFixture.failNode('node-a', true); });
      await tmaPage.locator('.tma-tabbar a[href="#monitor"]').click();
      await tmaPage.waitForSelector('[data-testid="tma-monitor"]');
      await tmaPage.getByRole('button', { name: 'Обновить', exact: true }).click();
      await tmaPage.waitForTimeout(250);
      await tmaPage.getByRole('button', { name: 'Обновить', exact: true }).click();
      await tmaPage.waitForSelector('[data-testid="offer-switch"]', { timeout: 5000 });
      assert.match(await tmaPage.locator('[data-testid="offline-banner"]').innerText(), /Соединение с API-узлом потеряно/);
      await tmaPage.locator('[data-testid="offer-switch"]').click();
      const confirm = tmaPage.locator('[data-testid="confirm-dialog"]');
      await confirm.waitFor();
      assert.match(await confirm.innerText(), /VPN-подключение/);
      await confirm.locator('[data-testid="confirm-action"]').click();
      // TMA re-authenticates with the same Telegram initData on the new Node.
      await tmaPage.waitForFunction(() => document.querySelector('.tma-api')?.textContent?.includes('node-b'), null, { timeout: 8000 });
      await tmaPage.waitForTimeout(400);
      await tmaPage.locator('.tma-tabbar a[href="#profiles"]').click();
      await tmaPage.waitForSelector('[data-testid="tma-profiles"]');
      await openDetails(tmaPage, 'tma-profiles-operations');
      await tmaPage.waitForSelector(`[data-testid="operation-${operationId}"]`);
      const opAfterSwitch = tmaPage.locator(`[data-testid="operation-${operationId}"]`);
      await pollUntilApplied(tmaPage, opAfterSwitch);
      await tmaPage.waitForTimeout(200);
      assert.match(await opAfterSwitch.innerText(), /Применено/);
      const storedAfterSwitch = await readStoredOperations(tmaPage);
      assert.ok(storedAfterSwitch.some((item) => item.operationId === operationId && item.status === 'Applied'), 'OperationID survives node switch');
      await tmaPage.waitForSelector(`[data-testid="tma-profile-${profileId}"]`, { timeout: 10000 });
      entry.evidence.push({ operationId, node: 'node-b', draftRestored: true, operationRetained: true });
      await auditPage(tmaPage, entry, 'tma-after-switch');
    });

    await runner.run('P10-07/P10-15', 'TMA: все узлы недоступны → recovery-экран с документированным стартовым URL', async (entry) => {
      const offlinePage = await tmaContext.newPage();
      attachPageDiagnostics(offlinePage, entry, 'tma-recovery');
      await offlinePage.goto(`${servers.tma}/?fixtures=1&fixtureScenario=all-down`);
      await offlinePage.waitForSelector('[data-testid="tma-recovery"]', { timeout: 10000 });
      const text = await offlinePage.locator('[data-testid="tma-recovery"]').innerText();
      assert.match(text, /Восстановление стартового URL/);
      assert.match(text, /\/start/);
      assert.match(text, /резервный URL/i);
      assert.match(text, /BotFather/);
      await auditPage(offlinePage, entry, 'tma-recovery-screen');
      await screenshot(offlinePage, entry, 'tma-recovery');
      await offlinePage.close();
    });

    await runner.run('P10-TMA-MCP', 'TMA: MCP-токен и технические details в шторке профиля — создание, показ один раз и отсутствие горизонтальной прокрутки', async (entry) => {
      const mcpTmaCtx = await browser.newContext({ viewport: { width: 390, height: 844 } });
      await mcpTmaCtx.route('https://telegram.org/**', (route) => route.fulfill({ status: 200, contentType: 'application/javascript', body: '/* isolated test stub */' }));
      const mcpTmaPage = await mcpTmaCtx.newPage();
      const mcpTmaErrors = attachPageDiagnostics(mcpTmaPage, entry, 'tma-mcp');
      try {
        await mcpTmaPage.goto(`${servers.tma}/?fixtures=1`);
        await mcpTmaPage.waitForSelector('[data-testid="tma-profiles"]', { timeout: 10000 });
        await mcpTmaPage.locator('.tma-avatar-btn').click();
        const profileSheet = mcpTmaPage.getByTestId('tma-profile-sheet');
        await profileSheet.waitFor();
        await openDetails(mcpTmaPage, 'tma-profile-technical');
        const profileText = await profileSheet.innerText();
        assert.match(profileText, /initData signature/);
        assert.match(profileText, /Учётная запись/);
        assert.match(profileText, /API Node/);
        await profileSheet.locator('[data-testid="mcp-tokens-card"]').waitFor();
        await profileSheet.locator('[data-testid="mcp-token-empty"]').waitFor();
        await profileSheet.locator('[data-testid="mcp-token-name"]').fill('E2E TMA MCP');
        await profileSheet.locator('[data-testid="mcp-token-create"]').click();
        await profileSheet.locator('[data-testid="mcp-token-created"]').waitFor();
        const rawToken = await profileSheet.locator('[data-testid="mcp-token-value"]').inputValue();
        assert.ok(rawToken.startsWith('fx-mcp-'));
        assert.match(await profileSheet.locator('[data-testid="mcp-token-created"]').innerText(), /показывается один раз/i);
        const rawInStorage = await mcpTmaPage.evaluate((token) => {
          const values = [];
          for (let i = 0; i < localStorage.length; i += 1) values.push(localStorage.getItem(localStorage.key(i)) ?? '');
          for (let i = 0; i < sessionStorage.length; i += 1) values.push(sessionStorage.getItem(sessionStorage.key(i)) ?? '');
          return values.some((value) => value.includes(token));
        }, rawToken);
        assert.equal(rawInStorage, false, 'raw MCP token must not be stored in localStorage/sessionStorage');
        const tmaState = await mcpTmaPage.evaluate(() => window.__avariFixture.state());
        const record = tmaState.mcpTokens.find((token) => token.name === 'E2E TMA MCP');
        assert.ok(record && record.id);
        await profileSheet.locator(`[data-testid="mcp-token-${record.id}"]`).waitFor();
        const overflow = await mcpTmaPage.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(overflow <= 1, `horizontal overflow ${overflow}px`);
        const cardOverflow = await profileSheet.locator('[data-testid="mcp-tokens-card"]').evaluate((element) => element.scrollWidth - element.clientWidth);
        assert.ok(cardOverflow <= 1, `MCP card horizontal overflow ${cardOverflow}px`);
        await screenshot(mcpTmaPage, entry, 'tma-mcp');
        assert.equal(mcpTmaErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `TMA MCP console errors: ${mcpTmaErrors.join('; ')}`);
        entry.evidence.push({ tokenId: record.id, rawTokenOneTime: true, rawTokenInStorage: false, viewport: '390x844', overflow, cardOverflow, technicalDetails: true });
      } finally {
        await mcpTmaCtx.close();
      }
    });

    await runner.run('P10-TMA-CREATE-MONITOR', 'TMA: создание ключа с авто-именем и авто-статусом, подробности и мониторинг всех серверов', async (entry) => {
      const createCtx = await browser.newContext({ viewport: { width: 390, height: 844 } });
      await createCtx.route('https://telegram.org/**', (route) => route.fulfill({ status: 200, contentType: 'application/javascript', body: '/* isolated test stub */' }));
      const createPage = await createCtx.newPage();
      const createErrors = attachPageDiagnostics(createPage, entry, 'tma-create-monitor');
      try {
        await createPage.goto(`${servers.tma}/?fixtures=1`);
        await createPage.waitForSelector('[data-testid="tma-profiles"]', { timeout: 10000 });
        await createPage.locator('[data-testid="tma-create-key"]').click();
        const dialog = createPage.getByTestId('create-key-sheet');
        await dialog.waitFor();
        await dialog.locator('[data-testid="create-key-name"]').fill('Мамин телефон TMA');
        await createPage.waitForFunction(() => {
          const select = document.querySelector('#tma-create-server');
          return !!(select && select.value);
        });
        const autoInput = dialog.locator('[data-testid="create-key-auto-name"]');
        assert.equal(await autoInput.isEditable(), false, 'TMA auto key name is read-only');
        const initialAuto = await autoInput.inputValue();
        assert.ok(initialAuto.includes('Алексей'));
        assert.ok(initialAuto.includes('Прямой'));
        assert.ok(!initialAuto.includes('Каскад'));
        await dialog.locator('[data-testid="create-key-route"]').selectOption('Double Hop');
        await dialog.locator('[data-testid="create-key-server"]').selectOption('node-b');
        const expectedAuto = 'Алексей · Каскад · AmneziaWG · Финляндия';
        await createPage.waitForFunction((expected) => document.querySelector('[data-testid="create-key-auto-name"]')?.value === expected, expectedAuto, { timeout: 5000 });
        await openDetails(createPage, 'create-key-advanced');
        assert.equal(await dialog.locator('[data-testid="create-key-protocol"]').inputValue(), 'awg');
        const summary = await dialog.locator('[data-testid="create-key-server-summary"]').innerText();
        assert.match(summary, /Финляндия · Exit B/);
        assert.match(summary, /Доступен/);
        assert.match(summary, /AmneziaWG/);
        await dialog.locator('[data-testid="create-key-submit"]').click();
        await createPage.waitForSelector('[data-testid="create-key-sheet"]', { state: 'detached' });
        await createPage.waitForFunction(() => document.body.innerText.includes('Ключ «Мамин телефон TMA» создаётся'));
        const card = createPage.locator('.tma-profile-card', { hasText: 'Мамин телефон TMA' });
        await card.waitFor({ timeout: 8000 });
        const cardTestId = await card.getAttribute('data-testid');
        assert.ok(cardTestId?.startsWith('tma-profile-'));
        assert.equal(await card.getAttribute('data-key-state'), 'pending');
        const pendingText = await card.innerText();
        assert.match(pendingText, /Настраивается/);
        assert.match(pendingText, /Статус обновится без действий|обновится автоматически/);
        assert.equal(await card.getByRole('button', { name: 'Проверить статус' }).count(), 0, 'TMA pending key has no manual status button');
        await waitForCardState(createPage, cardTestId, 'active', 20000);
        const activeText = await card.innerText();
        assert.match(activeText, /Работает/);
        assert.match(activeText, /Каскад/);
        assert.match(activeText, /AmneziaWG/);
        assert.match(activeText, /Exit B/);
        await card.getByRole('button', { name: 'Подключиться' }).waitFor();
        const autoNameText = await card.locator(`[data-testid="tma-profile-auto-name-${cardTestId.replace('tma-profile-', '')}"]`).innerText();
        assert.equal(autoNameText.trim(), expectedAuto);
        const storedProfile = await createPage.evaluate(() => {
          const state = window.__avariFixture.state();
          return state.profiles.find((item) => item.name === 'Мамин телефон TMA');
        });
        assert.equal(storedProfile?.server_id, 'node-b');
        assert.equal(storedProfile?.route, 'Double Hop');
        assert.equal(storedProfile?.protocol, 'awg');
        assert.equal(storedProfile?.status, 'Applied');

        await card.getByRole('button', { name: 'Открыть' }).click();
        const details = createPage.getByTestId('tma-profile-details');
        await details.waitFor();
        const detailsText = await details.innerText();
        assert.match(detailsText, /Подробности/);
        assert.match(detailsText, /Протокол[\s\S]*AmneziaWG/);
        assert.match(detailsText, /Тип подключения[\s\S]*Каскад/);
        assert.match(detailsText, /Сервер[\s\S]*Exit B · Финляндия/);
        assert.match(detailsText, /OperationID/);
        assert.match(detailsText, /Только метаданные/);
        assert.doesNotMatch(detailsText, /synthetic\.invalid|private_key|config_base64/i);
        await details.getByRole('button', { name: 'Закрыть' }).last().click();
        await createPage.waitForSelector('[data-testid="tma-profile-details"]', { state: 'detached' });

        await createPage.locator('.tma-tabbar a[href="#monitor"]').click();
        await createPage.waitForSelector('[data-testid="tma-monitor"]');
        for (const id of ['node-a', 'node-b', 'node-c', 'node-d']) {
          await createPage.waitForSelector(`[data-testid="tma-monitor-server-${id}"]`);
        }
        assert.match(await createPage.locator('[data-testid="tma-monitor-summary"]').innerText(), /Доступно 3 из 4/);
        const monitorText = await createPage.locator('[data-testid="tma-monitor"]').innerText();
        for (const name of ['Entry A', 'Exit B', 'Exit C', 'Exit D']) assert.match(monitorText, new RegExp(name));
        for (const country of ['Финляндия', 'Германия', 'Нидерланды']) assert.match(monitorText, new RegExp(country));
        assert.match(monitorText, /Доступен/);
        assert.match(monitorText, /Недоступен/);
        assert.match(monitorText, /AmneziaWG/);
        assert.match(monitorText, /Hysteria 2/);
        assert.match(monitorText, /Mieru/);
        assert.doesNotMatch(monitorText, /synthetic\.invalid|address/i);
        assert.match(await createPage.locator('[data-testid="tma-monitor-server-node-c"]').innerText(), /Недоступен/);
        let overflow = await createPage.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(overflow <= 1, `horizontal overflow monitor ${overflow}px`);
        await auditPage(createPage, entry, 'tma-monitor');
        await screenshot(createPage, entry, 'tma-monitor');
        assert.equal(createErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `TMA create/monitor console errors: ${createErrors.join('; ')}`);
        entry.evidence.push({ title: 'Мамин телефон TMA', autoName: expectedAuto, pendingToActiveAuto: true, details: true, monitorServers: ['node-a', 'node-b', 'node-c', 'node-d'], monitorNoAddresses: true });
      } finally {
        await createCtx.close();
      }
    });

    await runner.run('P10-TMA-BILLING', 'TMA: оплата — баланс, реквизиты/история в details, snooze и форма подтверждения', async (entry) => {
      const billingCtx = await browser.newContext({ viewport: { width: 390, height: 844 } });
      await billingCtx.route('https://telegram.org/**', (route) => route.fulfill({ status: 200, contentType: 'application/javascript', body: '/* isolated test stub */' }));
      const billingPage = await billingCtx.newPage();
      const billingErrors = attachPageDiagnostics(billingPage, entry, 'tma-billing');
      try {
        await billingPage.goto(`${servers.tma}/?fixtures=1`);
        await billingPage.waitForSelector('[data-testid="tma-profiles"]', { timeout: 10000 });
        await billingPage.locator('.tma-tabbar a[href="#billing"]').click();
        await billingPage.waitForSelector('[data-testid="tma-billing"]');
        await billingPage.waitForSelector('[data-testid="tma-billing-headline"]');
        assert.match(await billingPage.locator('[data-testid="tma-billing-headline"]').innerText(), /К оплате 200 ₽/);
        assert.match(await billingPage.locator('[data-testid="tma-billing-meta"]').innerText(), /период 30 дн\./);
        await openDetails(billingPage, 'tma-billing-requisites');
        await openDetails(billingPage, 'tma-billing-history');
        const requisitesText = await billingPage.locator('[data-testid="tma-billing-requisites"]').innerText();
        assert.match(requisitesText, /\+7 \(900\) 000-00-00/);
        assert.match(requisitesText, /Т-Банк/);
        const historyBefore = await billingPage.locator('[data-testid="tma-billing-history"]').innerText();
        assert.match(historyBefore, /Взнос за прошлый период/);
        assert.match(historyBefore, /200 ₽/);
        assert.match(historyBefore, /Подтверждён/);

        await billingPage.locator('[data-testid="tma-billing-snooze"]').click();
        await billingPage.waitForSelector('[data-testid="tma-billing-notice"]');
        assert.match(await billingPage.locator('[data-testid="tma-billing-notice"]').innerText(), /Напоминание отложено/);
        await billingPage.waitForFunction(() => document.querySelector('[data-testid="tma-billing-headline"]')?.textContent?.includes('Напоминание отложено до'));
        assert.equal(await billingPage.locator('[data-testid="tma-billing-snooze"]').count(), 0, 'snooze hidden once reminder snoozed');

        await billingPage.locator('[data-testid="tma-billing-pay-open"]').click();
        const paySheet = billingPage.getByTestId('tma-pay-sheet');
        await paySheet.waitFor();
        assert.equal(await paySheet.locator('[data-testid="tma-pay-amount"]').inputValue(), '200');
        await paySheet.locator('[data-testid="tma-pay-amount"]').fill('200,50');
        await paySheet.locator('[data-testid="tma-pay-note"]').fill('Оплата TMA <script>alert(1)</script>');
        await paySheet.locator('[data-testid="tma-pay-submit"]').click();
        await billingPage.waitForSelector('[data-testid="tma-pay-sheet"]', { state: 'detached' });
        await billingPage.waitForSelector('[data-testid="tma-billing-notice"]');
        assert.match(await billingPage.locator('[data-testid="tma-billing-notice"]').innerText(), /Заявка отправлена/);
        await billingPage.waitForFunction(() => document.querySelector('[data-testid="tma-billing-headline"]')?.textContent?.includes('Платёж на проверке'));
        await openDetails(billingPage, 'tma-billing-history');
        await billingPage.waitForFunction(() => document.querySelector('[data-testid="tma-billing-history"]')?.innerText.includes('Оплата TMA <script>alert(1)</script>'));
        const historyAfter = await billingPage.locator('[data-testid="tma-billing-history"]').innerText();
        assert.match(historyAfter, /На проверке/);
        assert.match(historyAfter, /200,50 ₽/);
        assert.equal(await billingPage.evaluate(() => document.querySelectorAll('.tma-main script').length), 0, 'TMA note rendered as text, not HTML');
        const savedPayment = await billingPage.evaluate(() => {
          const state = window.__avariFixture.state();
          return state.billing.payments.find((payment) => payment.actor_id === 'user-alexey' && payment.status === 'pending');
        });
        assert.equal(savedPayment?.amount_kopecks, 20050);
        assert.equal(savedPayment?.note, 'Оплата TMA <script>alert(1)</script>');
        const overflow = await billingPage.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(overflow <= 1, `horizontal overflow billing ${overflow}px`);
        await auditPage(billingPage, entry, 'tma-billing');
        await screenshot(billingPage, entry, 'tma-billing');
        assert.equal(billingErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `TMA billing console errors: ${billingErrors.join('; ')}`);
        entry.evidence.push({ balanceHeadline: true, detailsOpened: true, snooze: true, paymentSubmitted: true, xssRenderedAsText: true, overflow });
      } finally {
        await billingCtx.close();
      }
    });

    await runner.run('P10-TMA-A11Y', 'TMA: доступность, контраст, фокус, отсутствие горизонтальной прокрутки на всех вкладках', async (entry) => {
      await tmaPage.locator('.tma-tabbar a[href="#profiles"]').click();
      await tmaPage.waitForSelector('[data-testid="tma-profiles"]');
      let overflow = await tmaPage.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      assert.ok(overflow <= 1, `horizontal overflow profiles ${overflow}px`);
      await auditPage(tmaPage, entry, 'tma-final-mobile-profiles');
      for (const [tab, testId] of [['monitor', 'tma-monitor'], ['billing', 'tma-billing']]) {
        await tmaPage.locator(`.tma-tabbar a[href="#${tab}"]`).click();
        await tmaPage.waitForSelector(`[data-testid="${testId}"]`);
        overflow = await tmaPage.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(overflow <= 1, `horizontal overflow ${tab} ${overflow}px`);
        await auditPage(tmaPage, entry, `tma-final-mobile-${tab}`);
      }
    });
    await runner.run('P10-TMA-ADMIN', 'TMA: минимальный экран администратора — trust и заявки', async (entry) => {
      await tmaPage.goto(`${servers.tma}/?fixtures=1&fixtureRole=admin`);
      await tmaPage.waitForSelector('[data-testid="tma-admin-screen"]', { timeout: 10000 });
      const text = await tmaPage.locator('[data-testid="tma-admin-screen"]').innerText();
      assert.match(text, /Администрирование/);
      assert.match(text, /Доверие актуально|Доверие устарело/);
      assert.match(text, /Новые заявки на регистрацию/);
      await auditPage(tmaPage, entry, 'tma-admin');
      await screenshot(tmaPage, entry, 'tma-admin');
    });

    assert.equal(tmaErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `TMA console errors: ${tmaErrors.join('; ')}`);
    await tmaContext.close();

    assert.equal(adminErrors.filter((error) => !error.includes('Failed to load resource')).length, 0, `Admin console errors: ${adminErrors.join('; ')}`);
  } finally {
    await browser.close();
    servers.stop();
  }

  const report = await runner.writeReport({
    build: buildMeta,
    app_builds: {
      'admin': 'dist (Vite production build)',
      'web-lk': 'dist (Vite production build)',
      tma: 'dist (Vite production build)',
      sdk: '0.1.0',
    },
    note: 'Fixtures suite verifies UI/state/accessibility with synthetic data. It is not E2E evidence against a real API Node; see real-api report and blockers.',
  });
  await writeFile(path.join(artifactsDir, 'fixtures-commands.log'), `node tests/e2e/run-fixtures.mjs\nsummary: ${JSON.stringify(report.summary)}\n`);
  if (report.summary.fail > 0) process.exitCode = 1;
}

main().catch((error) => {
  console.error(error);
  process.exit(1);
});
