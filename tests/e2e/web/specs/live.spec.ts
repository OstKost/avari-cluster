import { expect, test } from '@playwright/test';

const liveUrl = process.env.WEB_LK_URL;
const liveLogin = process.env.E2E_USER_LOGIN ?? 'test@avari.dev';
const livePassword = process.env.E2E_USER_PASSWORD;

test.describe('@live Web ЛК · безопасный smoke на внешнем стенде', () => {
  test.skip(!liveUrl || !livePassword, 'Задайте WEB_LK_URL и E2E_USER_PASSWORD (логин по умолчанию test@avari.dev)');

  test('PW-KEY-LIVE-01: вход тестовым пользователем, список ключей и ввод без потери фокуса', async ({ page }) => {
    await page.goto(liveUrl!, { waitUntil: 'domcontentloaded' });
    await page.waitForSelector('[data-testid="login-screen"]');
    await page.fill('#login-name', liveLogin);
    await page.fill('#login-password', livePassword!);
    await page.click('[data-testid="login-submit"]');
    await page.waitForSelector('[data-lk-shell]');
    await page.waitForSelector('#lk-keys-title');
    await page.locator('.lk-sidebar .av-nav a[href="#keys"]').click();
    await page.waitForSelector('#lk-keys-title');

    await expect(page.getByTestId('profiles-access-error')).toHaveCount(0);
    await expect(async () => {
      const loading = await page.locator('.av-skeleton').count();
      const cards = await page.locator('.lk-keys-list article').count();
      const empty = await page.getByText('Ключей пока нет').count();
      expect(loading === 0 && (cards > 0 || empty > 0)).toBeTruthy();
    }).toPass({ timeout: 10_000 });
    await expect(page.getByTestId('profiles-access-error')).toHaveCount(0);

    let profileReads = 0;
    page.on('request', (request) => {
      const url = new URL(request.url());
      if (request.method() === 'GET' && url.pathname === '/api/v1/self/profiles') profileReads += 1;
    });
    await page.waitForTimeout(250);
    profileReads = 0;

    await page.getByRole('button', { name: 'Создать ключ' }).first().click();
    const name = page.getByTestId('create-key-name');
    await expect(name).toBeFocused();
    for (const char of 'smoke') {
      await page.keyboard.type(char);
      await expect(name).toBeFocused();
    }
    await expect(name).toHaveValue('smoke');
    await page.waitForTimeout(250);
    expect(profileReads).toBe(0);
    await page.getByTestId('create-key-sheet').getByRole('button', { name: 'Отмена' }).click();
  });
});
