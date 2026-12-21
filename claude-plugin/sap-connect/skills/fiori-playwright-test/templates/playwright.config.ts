import * as fs from 'fs';
import { defineConfig, devices } from '@playwright/test';
import { STORAGE_STATE } from './src/env';

/**
 * - Project "setup": headed browser, the USER logs on, storageState saved outside the workspace.
 * - Project "regression": uses that storageState. One worker: tests create real data.
 * - retries 0 by default: a retry of a test that submits or posts data creates more data.
 */
const headless = process.env.PW_HEADLESS === '1';

// "setup" runs only with --project=setup; a plain `npx playwright test` skips it.
if (process.env.FIORI_SETUP_RUN === undefined) {
  process.env.FIORI_SETUP_RUN = /--project[= ]setup(\s|$)/.test(process.argv.join(' ')) ? '1' : '0';
}

export default defineConfig({
  testDir: './tests',
  outputDir: './results/test-output',
  fullyParallel: false,
  workers: 1,
  retries: Number(process.env.PW_RETRIES ?? '0'),
  timeout: 20 * 60_000,
  expect: { timeout: 30_000 },
  reporter: [
    ['list'],
    ['json', { outputFile: 'results/results.json' }],
    ['html', { outputFolder: 'results/html', open: 'never' }],
  ],
  use: {
    ...devices['Desktop Chrome'],
    channel: 'chrome', // installed Google Chrome: IAS may refuse Playwright's bundled Chromium
    headless,
    viewport: { width: 1680, height: 950 },
    locale: 'ja-JP', // match FIORI_LANGUAGE
    actionTimeout: 60_000,
    navigationTimeout: 180_000,
    screenshot: 'on',
    trace: 'on-first-retry',
    video: 'off',
  },
  projects: [
    {
      name: 'setup',
      testMatch: /auth\.setup\.ts$/,
      timeout: 7 * 60_000,
      use: { headless: false, storageState: undefined },
    },
    {
      name: 'regression',
      testMatch: /.*\.spec\.ts$/,
      use: { storageState: fs.existsSync(STORAGE_STATE) ? STORAGE_STATE : undefined },
    },
  ],
});
