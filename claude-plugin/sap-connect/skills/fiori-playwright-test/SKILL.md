---
name: fiori-playwright-test
description: Write and run regression tests for an SAP Fiori app (Fiori Elements V4 / UI5, standalone or inside SAP Build Work Zone, logon through SAP IAS or another IdP) with Playwright, and decide when Playwright or Claude in Chrome / the built-in browser is the better tool. Use when the user asks to automate, retest or regression-test a Fiori app, write Playwright tests for UI5, export test results to Excel, or compare manual/browser testing with Playwright.
---

# Testing SAP Fiori apps with Playwright

Templates for every file named below are in `templates/` next to this file. Copy them into the test project and fill in the app-specific constants; do not copy business logic from another app's suite.

## 1. Playwright or a browser agent

| | Browser agent (Claude in Chrome, built-in browser) | Playwright |
|---|---|---|
| One regression run | 20–50 min, several hundred thousand tokens, more after each lost logon | about as long or shorter, almost no tokens (one command) |
| First cost | none | writing the suite, then one or two rounds of selector fixes on the real app |
| Repeatability | varies from run to run | identical steps, trace and screenshots each run |

- Playwright pays back from the **second** run. Use it for cases that are stable and will be rerun (regression, retest after a fix).
- Keep the browser agent for new cases, exploring an unknown screen, and judging layout, truncated text or anything that needs eyes.
- A good flow: explore and write the manual case with the browser agent once, then turn it into a Playwright test.

## 2. Project skeleton

A separate Node + TypeScript project (`@playwright/test`, `typescript`), not inside the app's source.

```
playwright.config.ts   channel 'chrome', 1 worker, projects setup + regression, reporters list/json/html
src/env.ts             app URL, app id, login host patterns, state/netrc paths, timeouts (env-overridable)
src/ui5.ts             app frame, waitForUI5, messages, session-expired detection
src/fiori.ts           Fiori Elements V4 helpers (fields, value help, tables, sections, dialogs)
src/odata.ts           GET the app's own OData service inside the page
src/evidence.ts        screenshot / JSON per step into results/evidence/<Test ID>/
tests/auth.setup.ts    manual logon, saves storageState
tests/NN_<id>.spec.ts  one file per case or case group
tools/export_results.ps1  results.json → a new Excel sheet
```

Config rules (see `templates/playwright.config.ts`):
- `channel: 'chrome'`: the installed Google Chrome. SAP IAS can refuse logon from Playwright's bundled Chromium ("could not authenticate").
- `workers: 1`, `fullyParallel: false`: tests create real data and may share a base object.
- `retries: 0` by default. A retry of a test that submits a workflow or posts data creates more data; let the user opt in (`PW_RETRIES=1` for a trace).
- Wide timeouts (`actionTimeout` ~60 s, `navigationTimeout` ~180 s, test ~20 min); Work Zone and draft handling are slow.
- Set `locale` and the URL parameter `sap-language=<LANG>` to the language the labels in the tests are written in, and check the UI5 language at the start of every test (`getUi5Language`); stop with a clear message if it differs.
- `screenshot: 'on'`, `trace: 'on-first-retry'`, JSON reporter to `results/results.json`, HTML to `results/html`.
- Project `setup` matches only `auth.setup.ts`, runs headed, and is skipped unless `--project=setup` was given. Project `regression` uses the saved storageState when the file exists.

## 3. Logon and session

- `tests/auth.setup.ts` opens the app headed and **waits for the user to log on** (up to ~5 min), then saves `context.storageState()`.
- The storageState file holds session cookies: store it **outside the workspace** (e.g. `%USERPROFILE%\.<project>_pw_state.json`), never open, print, attach or commit it.
- Every test checks the page and all frames for the IdP host (`assertNotLoginPage`). On the logon page it stops with "session expired, run `npx playwright test --project=setup`". It never logs on by itself.
- Work Zone sessions expire after idle time: tell the user to run setup right before a full run.

## 4. UI5 / Fiori Elements V4 helpers (`templates/src/ui5.ts`, `templates/src/fiori.ts`)

1. **Work Zone iframe.** The app runs in an iframe. Find the frame that contains an element whose id starts with the app's component prefix (`[id^="<appId>::"]`), preferring frames whose URL contains the app id. Fall back to the main frame for a standalone launch.
2. **Wait for UI5, never a fixed sleep.** `sap/ui/test/RecordReplay.waitForUI5` (XHR, timers, rendering), then wait until no busy indicator is visible. Do this after every click, fill and navigation.
3. **Visible elements only.** Controls of the previous page stay in the DOM hidden; `.first()` picks them. Always `filter({ visible: true })` (helper `firstVisible` tries several candidate locators in order).
4. **Selector order:** stable FE id suffix (`fe::FooterBar::StandardAction::Save`, `fe::table::<nav>::LineItem`, `StandardAction::Create`) → role + accessible name → label XPath. Never generated ids like `__button12`.
5. **Field by label:** `getByLabel(label, { exact: true })` combined with `input, textarea`, also with a trailing colon (`:` / `：`), then the FormElement that holds the `<label>`.
6. **Number + unit fields** (e.g. 総重量 (gross weight) + 重量単位 (weight unit)) often have no standard `<label>`; both inputs share the accessible name. Use `getByRole('textbox', { name: label, exact: true })`: input 0 = number, input 1 = unit.
7. **Pop-in columns** of a responsive table sit in the same row or in the sub-row right after it. Find the column index from `thead th`; otherwise look in the next `tr.sapMListTblSubRow`; otherwise `getByRole('textbox', { name: <column header> })` in the row or the next row.
8. **Sub-sections in the ▾ menu** of an Object Page anchor-bar tab (e.g. 数量単位 (units of measure) under 一般情報 (general information)): try the tab by role first, then open each tab's arrow and pick the `menuitem`.
9. **Collapsed filter bar** on a List Report: expand the header before using filter fields.
10. **Sub-object pages:** recognise them by a footer button such as 適用 (apply), not by an id.
11. **Value help:** F4 opens the dialog 「選択: …」 (select); type in its search field, Enter, click the cell of the matching row (not the checkbox), then OK if it is multi-select. Without a dialog, fall back to the typeahead popover.
12. **Messages:** read the UI5 message model (`sap/ui/core/Messaging`, older `getMessageManager()`) plus visible message strips, toasts and dialogs; assert on message text or code, and attach them to the evidence.
13. **Dialogs:** take the last visible `[role=dialog]` / `[role=alertdialog]`; close with 閉じる (close) / OK / キャンセル (cancel).

When a selector fails on the first real run, fix it in the shared helper, not in the test, so every test gets the fix.

## 5. Checking the backend

- **App data:** GET the app's own OData service inside the page (`frame.evaluate(fetch(..., { credentials: 'include' }))`), with the service URL from the component's main model (`getServiceUrl()`), falling back to the URL seen in `performance` entries. GET only; no writes this way.
- **Other HTTP APIs** (an approval/decision service, a custom ABAP HTTP service): call them with `curl.exe --netrc-file <file>`; send the body on stdin (`--data-binary @-`), never `-v`. The user creates the netrc file outside the workspace; the script only checks it exists and passes its path. Never read or print it.
- Guard any mutating API call with the test-data prefix (refuse objects that do not start with it).
- Say in the report what the test cannot check (fields not exposed by the app's entities, layout, workflow inbox state) so a human verifies those.

## 6. Known bugs, results and evidence

- A case that fails because of a known open bug gets `test.fail()` with the bug id in an annotation. When the bug is fixed, Playwright reports "expected to fail, but passed": remove `test.fail()` then.
- Annotations carry the facts the report needs: `testId`, `issue`, `mo-ta` (description), `product`/object created, `khong-kiem-duoc` (not checkable).
- Evidence: one numbered screenshot/JSON per step in `results/evidence/<Test ID>/`, also attached to the HTML report.
- A service that is temporarily busy ends the test with an error starting `BLOCKED:` so the export can report Blocked instead of NG.
- `tools/export_results.ps1` writes `results/results.json` into a **new** sheet "Playwright run <yyyy-MM-dd>" (time added when the name exists): Test ID, Issue, Description, Result (OK / NG / Blocked / Known bug (test.fail) / Skipped / OK (flaky)), Time, Error + notes, Evidence. It refuses a locked or read-only workbook and always quits Excel; `-DryRun` prints the table only.

## 7. Safety rules

- The script never types a password and never logs on by itself; the user logs on in the setup window.
- Never open, print, copy or commit the storageState file or the netrc file. Both live outside the workspace and in `.gitignore`.
- Never clear the browser cache, cookies or the user's Chrome profile; Playwright uses its own context.
- Test data carries its own prefix (e.g. `E2E` + timestamp), so it can be found and cleaned; approval or deletion helpers refuse anything without it.
- Each run creates real data (objects, drafts, workflow instances, quota on the workflow service). List what a run creates in the README. Cleanup (deleting objects, discarding drafts, terminating workflow instances) needs the user's explicit yes each time.
- Run headed for the first runs and after selector changes; headless (`PW_HEADLESS=1`) once the suite is stable.

## 8. Rollout

1. Pick the stable cases from the manual test list; write down the labels in the UI language with their meaning.
2. Copy the templates, set `env.ts` (URL with `sap-language`, app id, IdP host, paths).
3. `npm ci`, `npx playwright install chrome` if Chrome is missing, `npx playwright test --project=setup`.
4. Run one test headed, fix selectors in the helpers, repeat; then the full suite headless.
5. Export to Excel, record effort (time and tokens per run) next to the manual baseline.
