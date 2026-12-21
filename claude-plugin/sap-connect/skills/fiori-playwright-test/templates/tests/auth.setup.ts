import * as fs from 'fs';
import * as path from 'path';
import { test as setup } from '@playwright/test';
import { APP_URL, STORAGE_STATE, T } from '../src/env';
import { findAppFrame, isLoginUrl, waitForUI5 } from '../src/ui5';

/** Manual logon: the user logs on in the window; the script never types a password. */
setup.skip(process.env.FIORI_SETUP_RUN !== '1', 'Runs only with: npx playwright test --project=setup');

setup('Manual logon, save storageState', async ({ page, context }) => {
  await page.goto(APP_URL, { waitUntil: 'domcontentloaded', timeout: T.appLoad });
  console.log(`\n>>> Log on in the browser window (up to ${T.login / 60_000} min). The session is saved once the app has loaded.\n`);

  const deadline = Date.now() + T.login;
  let frame = null;
  while (Date.now() < deadline) {
    const onLogin = [page.url(), ...page.frames().map((f) => f.url())].some(isLoginUrl);
    if (!onLogin) {
      frame = await findAppFrame(page);
      if (frame) break;
    }
    await page.waitForTimeout(2000);
  }
  if (!frame) throw new Error('The app did not load in time (not logged on?). Run again: npx playwright test --project=setup');
  await waitForUI5(frame).catch(() => undefined);

  fs.mkdirSync(path.dirname(STORAGE_STATE), { recursive: true });
  await context.storageState({ path: STORAGE_STATE });
  console.log('>>> Session saved (outside the workspace; holds cookies: do not share or commit it).');
});
