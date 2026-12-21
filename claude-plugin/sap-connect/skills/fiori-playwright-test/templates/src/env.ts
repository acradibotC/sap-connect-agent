import * as os from 'os';
import * as path from 'path';

/**
 * Everything app-specific lives here. Override any value with an environment variable.
 * Fill in the defaults for your app; keep real hosts out of public repositories.
 */
export const PROJECT_ROOT = path.resolve(__dirname, '..');
export const RESULTS_DIR = path.join(PROJECT_ROOT, 'results');
export const EVIDENCE_DIR = path.join(RESULTS_DIR, 'evidence');

/** Launchpad / Work Zone URL of the app. Put sap-language=<LANG> before the '#'. */
export const APP_URL = process.env.FIORI_APP_URL || 'https://<site-host>/site?siteId=<id>&sap-language=JA#<SemanticObject>-<action>';

/** UI5 component id (sap.app/id in manifest.json). FE ids of the app start with "<APP_ID>::". */
export const APP_ID = process.env.FIORI_APP_ID || '<appid>';

/** Language the labels in the tests are written in (checked at the start of each test). */
export const UI_LANGUAGE = process.env.FIORI_LANGUAGE || 'ja';

/** Session cookies: OUTSIDE the workspace. Never open, print or commit this file. */
export const STORAGE_STATE = process.env.FIORI_PW_STATE || path.join(os.homedir(), '.fiori_pw_state.json');

/** netrc for curl calls to other HTTP APIs: created by the user; scripts only pass its path. */
export const NETRC_FILE = process.env.FIORI_NETRC || path.join(os.homedir(), '.fiori_api_netrc');

/** Hosts of the logon page (IAS / XSUAA). Seeing one means the session expired. */
export const LOGIN_HOST_PATTERNS: RegExp[] = [
  /\.accounts\.ondemand\.com/i,
  /\.authentication\.[a-z0-9-]+\.hana\.ondemand\.com\/login/i,
];

/** Prefix of every object the tests create; mutating helpers refuse anything else. */
export const TEST_PREFIX = process.env.FIORI_TEST_PREFIX || 'E2E';
export const MUTATION_ALLOWED = new RegExp(`^${TEST_PREFIX}`);

/** Timeouts (ms). Work Zone and draft handling are slow. */
export const T = {
  appLoad: 180_000,
  ui5Idle: 60_000,
  action: 60_000,
  dialog: 30_000,
  save: 120_000,
  api: 300_000,
  login: 5 * 60_000,
};
