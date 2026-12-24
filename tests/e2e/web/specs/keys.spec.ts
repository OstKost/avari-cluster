import { expect, test, type Locator, type Page } from '@playwright/test';

async function loginAsUser(page: Page, url = '/?fixtures=1') {
  await page.goto(url);
  await page.waitForSelector('[data-testid="login-screen"]');
  await page.fill('#login-name', 'user@avari');
  await page.fill('#login-password', 'user-pass');
  await page.click('[data-testid="login-submit"]');
  await page.waitForSelector('[data-lk-shell]');
  await page.waitForSelector('#lk-keys-title');
}

async function openKeys(page: Page) {
  await page.locator('.lk-sidebar .av-nav a[href="#keys"]').click();
  await page.waitForSelector('#lk-keys-title');
}

async function openAdvanced(page: Page, dialog: Locator) {
  const details = dialog.locator('details.lk-details');
  await expect(details).toBeVisible();
  if ((await details.getAttribute('open')) === null) {
    await details.locator('summary').click();
  }
  await expect(details).toHaveAttribute('open', '');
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

  test('PW-KEY-19: созданный ключ виден сразу как «Настраивается» и становится «Работает» автоматически', async ({ page }) => {
    await loginAsUser(page);
    await openKeys(page);
    await page.getByRole('button', { name: 'Создать ключ' }).first().click();
    const dialog = page.getByTestId('create-key-sheet');
    await expect(dialog).toBeVisible();
    await dialog.getByTestId('create-key-name').fill('PW pending key');
    await dialog.getByTestId('create-key-route').selectOption('Double Hop');
    await dialog.getByTestId('create-key-server').selectOption('node-b');
    await openAdvanced(page, dialog);
    await dialog.getByTestId('create-key-protocol').selectOption({ label: 'Hysteria 2' });
    await expect(dialog.getByTestId('create-key-auto-name')).toHaveValue('Алексей · Каскад · Hysteria 2 · Финляндия');
    await dialog.getByTestId('create-key-submit').click();

    await expect(dialog).toHaveCount(0);
    await expect(page.locator('.lk-draft-banner')).toContainText('Ключ создан. Настраивается…');
    const card = page.locator('.lk-keys-list article', { hasText: 'PW pending key' });
    await expect(card).toBeVisible();
    await expect(card).toHaveAttribute('data-key-state', 'pending');
    await expect(card).toContainText('Настраивается');
    await expect(card).toContainText('Каскад');
    await expect(card).toContainText('Hysteria 2');
    await expect(card).toContainText('Exit B · Финляндия');
    await expect(card.getByRole('button', { name: 'Проверить статус' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Проверить статус' })).toHaveCount(0);

    await expect(card).toHaveAttribute('data-key-state', 'active', { timeout: 10_000 });
    await expect(card).toContainText('Работает');
    await expect(card.getByRole('button', { name: 'Подключиться' })).toBeVisible();
    await expect(card.locator('.lk-key-card__keyname')).toHaveText('Алексей · Каскад · Hysteria 2 · Финляндия');
  });

  test('PW-KEY-22: при единственном доверенном узле Owner выбирается автоматически, а сервер — из всех серверов кластера', async ({ page }) => {
    await loginAsUser(page, '/?fixtures=1&fixtureScenario=single-node');
    await openKeys(page);
    await page.getByRole('button', { name: 'Создать ключ' }).first().click();
    const dialog = page.getByTestId('create-key-sheet');
    const server = dialog.getByTestId('create-key-server');
    await expect(server).toHaveValue('node-a');
    await expect(server.locator('option')).toHaveCount(4);
    await expect(server.locator('option')).toHaveText([
      'Entry A · Доступен',
      'Exit B · Доступен',
      'Exit C · Недоступен — Нет ответа',
      'Exit D · Доступен',
    ]);
    await dialog.getByTestId('create-key-name').fill('PW single node');
    await expect(dialog.getByTestId('create-key-auto-name')).toHaveValue('Алексей · Прямой · AmneziaWG · Финляндия');
    await dialog.getByTestId('create-key-submit').click();
    await expect(dialog).toHaveCount(0);
    const created = page.locator('.lk-keys-list article', { hasText: 'PW single node' });
    await expect(created).toBeVisible();
    await expect(created).toHaveAttribute('data-key-state', 'active', { timeout: 10_000 });
    await expect(created).toContainText('Entry A · Финляндия');
    const stored = await page.evaluate(() => {
      const fixture = (window as unknown as { __avariFixture: { state: () => { operations: Record<string, { action?: string; ownerId?: string }>; profiles: Array<{ name: string; owner_id: string; server_id?: string }> } } }).__avariFixture;
      const state = fixture.state();
      const operation = Object.values(state.operations).find((item) => item.action === 'self:profile:create');
      const profile = state.profiles.find((item) => item.name === 'PW single node');
      return { ownerId: operation?.ownerId, profileOwner: profile?.owner_id, serverId: profile?.server_id };
    });
    expect(stored).toEqual({ ownerId: 'node-b', profileOwner: 'node-b', serverId: 'node-a' });
    await created.getByRole('button', { name: 'Открыть' }).click();
    const details = page.getByRole('dialog');
    await expect(details).toBeVisible();
    await expect(details).toContainText('Подробности');
    await expect(details).toContainText(/Owner\s*node-b/);
    await expect(details).toContainText(/Сервер\s*Entry A · Финляндия/);
  });

  test('PW-KEY-18: 403 на список ключей показывает понятную ошибку и восстанавливается', async ({ page }) => {
    await loginAsUser(page, '/?fixtures=1&fixtureScenario=self-read-forbidden');
    await openKeys(page);
    const accessError = page.getByTestId('profiles-access-error');
    await expect(accessError).toBeVisible();
    await expect(accessError).toContainText('Нет доступа к списку ключей');
    await expect(accessError).toContainText('self:profile:read');
    await expect(page.locator('.av-tab')).toHaveCount(0);
    await expect(page.getByText('Ключей пока нет')).toHaveCount(0);
    await expect(page.getByText('В этом разделе пока нет ключей')).toHaveCount(0);
    await expect(page.locator('[data-testid="lk-profile-p-laptop"]')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Проверить сессию' })).toBeVisible();

    await page.evaluate(() => {
      (window as unknown as { __avariFixture: { setScenario: (scenario: string) => void } }).__avariFixture.setScenario('normal');
    });
    await page.getByRole('button', { name: 'Проверить сессию' }).click();
    await expect(accessError).toHaveCount(0);
    await expect(page.locator('[data-testid="lk-profile-p-laptop"]')).toBeVisible();
    await expect(page.locator('.lk-keys-list article').first()).toBeVisible();
  });
});
