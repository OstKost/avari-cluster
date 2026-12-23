import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { defineConfig, devices } from '@playwright/test';

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, '../../..');
const port = Number(process.env.WEB_LK_PORT ?? 4274);
const baseURL = process.env.WEB_LK_URL ?? `http://127.0.0.1:${port}`;
const chromePath = process.env.CHROME_PATH;

export default defineConfig({
  testDir: './specs',
  outputDir: path.join(repoRoot, 'tests/e2e/artifacts/web-test-results'),
  fullyParallel: false,
  workers: 1,
  retries: process.env.CI ? 1 : 0,
  timeout: 45_000,
  expect: { timeout: 8_000 },
  reporter: [
    ['list'],
    ['html', { outputFolder: path.join(repoRoot, 'tests/e2e/artifacts/web-report'), open: 'never' }],
  ],
  use: {
    baseURL,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    video: 'retain-on-failure',
  },
  webServer: process.env.WEB_LK_URL ? undefined : {
    command: `npm run build -w @avari/web-lk && npm run preview -w @avari/web-lk -- --host 127.0.0.1 --port ${port}`,
    cwd: repoRoot,
    url: baseURL,
    reuseExistingServer: !process.env.CI,
    timeout: 120_000,
  },
  projects: [
    {
      name: 'chromium',
      use: {
        ...devices['Desktop Chrome'],
        ...(chromePath ? { launchOptions: { executablePath: chromePath } } : { channel: 'chrome' }),
      },
    },
  ],
});
