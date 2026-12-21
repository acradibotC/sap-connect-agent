import { expect, test } from '@playwright/test';
import { APP_URL, T, TEST_PREFIX, UI_LANGUAGE } from '../src/env';
import { Evidence } from '../src/evidence';
import { clickButton, fillField } from '../src/fiori';
import { getAppFrame, getUi5Language, readUi5Messages } from '../src/ui5';

/**
 * Shape of a test: annotations for the report, evidence per step, UI5 waits inside the helpers.
 * Labels below are examples (JA with meaning); use the labels of your app.
 */
test('EX-01 Create a draft and see the validation message', async ({ page }, testInfo) => {
  testInfo.annotations.push({ type: 'testId', description: 'EX-01' }, { type: 'mo-ta', description: 'Validation on save' });
  const ev = new Evidence(page, testInfo, 'EX-01');

  await page.goto(APP_URL, { waitUntil: 'domcontentloaded', timeout: T.appLoad });
  const frame = await getAppFrame(page); // throws "session expired, run setup" on the logon page
  expect((await getUi5Language(frame)).toLowerCase()).toContain(UI_LANGUAGE);
  await ev.shot('list');

  await clickButton(frame, frame, '作成', ['StandardAction::Create']); // 作成 = create
  const key = `${TEST_PREFIX}${Date.now().toString().slice(-8)}`;
  ev.note('product', key);
  await fillField(frame, frame, '名称', key); // 名称 = name
  await clickButton(frame, frame, /^(作成|保存)$/, ['fe::FooterBar::StandardAction::Save']); // save
  await ev.shot('after-save');

  const msgs = await readUi5Messages(frame);
  await ev.json('messages', msgs);
  expect(msgs.some((m) => m.type === 'Error')).toBeFalsy();
});

// A case blocked by a known open bug: remove test.fail() when Playwright reports "expected to fail, but passed".
test('EX-02 Known bug BUG-123', async ({ page }, testInfo) => {
  test.fail(true, 'Known bug BUG-123');
  testInfo.annotations.push({ type: 'testId', description: 'EX-02' }, { type: 'issue', description: 'BUG-123' });
  await page.goto(APP_URL, { waitUntil: 'domcontentloaded', timeout: T.appLoad });
  await getAppFrame(page);
  // ... steps that currently fail because of the bug
});
