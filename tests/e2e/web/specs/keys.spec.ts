import { expect, test, type Page } from '@playwright/test';

async function loginAsUser(page: Page, url = '/?fixtures=1') {
  await page.goto(url);
  await page.waitForSelector('[data-testid="login-screen"]');
  await page.fill('#login-name', 'user@avari');
  await page.fill('#login-password', 'user-pass');
  await page.click('[data-testid="login-submit"]');
  await page.waitForSelector('[data-lk-shell]');
  await page.waitForSelector('#lk-overview-title');
}

async function openKeys(page: Page) {
  await page.locator('.lk-sidebar a[href="#keys"]').click();
  await page.waitForSelector('#lk-keys-title');
}

test.describe('Web ЛК · создание ключей', () => {
  test('PW-KEY-17: ввод названия не теряет фокус и не перезагружает список', async ({ page }) => {
    await loginAsUser(page);
    await openKeys(page);
    await page.waitForSelector('[data-testid="lk-profile-p-laptop"]');

    let profileReads = 0;
    page.on('request', (request) => {
      const url = new URL(request.url());
      if (request.method() === 'GET' && url.pathname === '/api/v1/self/profiles') profileReads += 1;
    });
    await page.waitForTimeout(150);
    profileReads = 0;

    await page.getByRole('button', { name: 'Создать ключ' }).first().click();
    const name = page.locator('#lk-create-name');
    await expect(name).toBeFocused();

    for (const char of 'abcdef') {
      await page.keyboard.type(char);
      await expect(name).toBeFocused();
    }
    await expect(name).toHaveValue('abcdef');
    await page.waitForTimeout(250);
    expect(profileReads).toBe(0);
    await expect(page.getByTestId('profiles-access-error')).toHaveCount(0);
    await expect(page.getByText('Недостаточно прав', { exact: true })).toHaveCount(0);
  });

  test('PW-KEY-19: созданный ключ виден в списке сразу как Pending и становится Applied', async ({ page }) => {
    await loginAsUser(page);
    await openKeys(page);
    await page.getByRole('button', { name: 'Создать ключ' }).first().click();
    const dialog = page.getByTestId('create-key-sheet');
    await dialog.locator('#lk-create-name').fill('PW pending key');
    await dialog.locator('#lk-create-protocol').selectOption({ label: 'Hysteria 2' });
    await dialog.locator('#lk-create-route').selectOption({ label: 'Double Hop' });
    await dialog.getByTestId('create-key-submit').click();

    await expect(dialog).toHaveCount(0);
    await expect(page.getByText(/Команда принята локально: Ожидает узел-владелец/)).toBeVisible();
    const card = page.locator('.lk-keys-list article', { hasText: 'PW pending key' });
    await expect(card).toBeVisible();
    await expect(card).toHaveAttribute('data-key-state', 'pending');
    await expect(card).toContainText('Ожидает узел-владелец');
    const pendingTab = page.locator('.av-tab', { hasText: 'Ожидают' }).locator('.av-tab__count');
    await expect(pendingTab).not.toHaveText('0');

    await card.getByRole('button', { name: 'Проверить статус' }).click();
    await expect(page.getByTestId('key-check-status')).toContainText('применён');
    await expect(card).toHaveAttribute('data-key-state', 'active');
    await expect(card).toContainText('Применено');
  });

  test('PW-KEY-22: при единственном доверенном узле Owner выбирается автоматически', async ({ page }) => {
    await loginAsUser(page, '/?fixtures=1&fixtureScenario=single-node');
    await openKeys(page);
    await page.getByRole('button', { name: 'Создать ключ' }).first().click();
    const dialog = page.getByTestId('create-key-sheet');
    const server = dialog.locator('#lk-create-server');
    await expect(server).toHaveValue('node-b');
    await expect(server.locator('option')).toHaveCount(1);
    await dialog.locator('#lk-create-name').fill('PW single node');
    await dialog.getByTestId('create-key-submit').click();
    await expect(dialog).toHaveCount(0);
    const created = page.locator('.lk-keys-list article', { hasText: 'PW single node' });
    await expect(created).toContainText('Owner node-b');
    const stored = await page.evaluate(() => {
      const fixture = (window as unknown as { __avariFixture: { state: () => { operations: Record<string, { action?: string; ownerId?: string }>; profiles: Array<{ name: string; owner_id: string }> } } }).__avariFixture;
      const state = fixture.state();
      const operation = Object.values(state.operations).find((item) => item.action === 'self:profile:create');
      const profile = state.profiles.find((item) => item.name === 'PW single node');
      return { ownerId: operation?.ownerId, profileOwner: profile?.owner_id };
    });
    expect(stored).toEqual({ ownerId: 'node-b', profileOwner: 'node-b' });
  });

  test('PW-KEY-18: 403 на список ключей показывает понятную ошибку и восстанавливается', async ({ page }) => {
    await loginAsUser(page, '/?fixtures=1&fixtureScenario=self-read-forbidden');
    await openKeys(page);
    const accessError = page.getByTestId('profiles-access-error');
    await expect(accessError).toBeVisible();
    await expect(accessError).toContainText('Нет доступа к списку ключей');
    await expect(accessError).toContainText('self:profile:read');
    await expect(page.locator('.av-tab', { hasText: 'Все' }).locator('.av-tab__count')).toHaveText('—');
    await expect(page.getByText('В этом разделе пока нет ключей')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Проверить сессию' })).toBeVisible();

    await page.evaluate(() => {
      (window as unknown as { __avariFixture: { setScenario: (scenario: string) => void } }).__avariFixture.setScenario('normal');
    });
    await page.getByRole('button', { name: 'Проверить сессию' }).click();
    await expect(accessError).toHaveCount(0);
    await expect(page.locator('[data-testid="lk-profile-p-laptop"]')).toBeVisible();
    await expect(page.locator('.av-tab', { hasText: 'Все' }).locator('.av-tab__count')).not.toHaveText('—');
  });
});
