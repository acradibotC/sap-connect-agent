import { setLanguage } from '@ui5/webcomponents-base/dist/config/Language.js';
import { setTheme } from '@ui5/webcomponents-base/dist/config/Theme.js';
import type { Lang, PageSettings, ThemeId } from '../types/api';

const STORAGE_KEY = 'sapHubSettings';

export const THEME_OPTIONS: ReadonlyArray<readonly [ThemeId, string]> = [
  ['auto', 'Joule tím – theo hệ thống'],
  ['joule', 'Joule tím – sáng'],
  ['joule_dark', 'Joule tím – tối'],
  ['horizon', 'SAP Horizon – sáng'],
  ['horizon_dark', 'SAP Horizon – tối'],
  ['hcb', 'Tương phản cao – đen'],
  ['hcw', 'Tương phản cao – trắng'],
];

const VALID_LANGS = new Set<string>(['vi', 'en', 'ja']);
const VALID_THEMES = new Set<string>([
  'auto',
  'joule',
  'joule_dark',
  'horizon',
  'horizon_dark',
  'hcb',
  'hcw',
]);

export function loadCachedSettings(): PageSettings {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (raw) {
      const parsed = JSON.parse(raw) as Partial<PageSettings>;
      const lang: Lang = parsed.lang && VALID_LANGS.has(parsed.lang) ? parsed.lang : 'vi';
      const theme: ThemeId = parsed.theme && VALID_THEMES.has(parsed.theme) ? parsed.theme : 'auto';
      return { lang, theme };
    }
  } catch {
    // ignore storage errors
  }
  return { lang: 'vi', theme: 'auto' };
}

export function saveCachedSettings(settings: PageSettings): void {
  try {
    localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({ lang: settings.lang, theme: settings.theme }),
    );
  } catch {
    // ignore storage errors
  }
}

export function resolveUi5Theme(
  theme: ThemeId,
  prefersDark: boolean,
): { ui5Theme: string; purple: boolean } {
  switch (theme) {
    case 'auto':
      return { ui5Theme: prefersDark ? 'sap_horizon_dark' : 'sap_horizon', purple: true };
    case 'joule':
      return { ui5Theme: 'sap_horizon', purple: true };
    case 'joule_dark':
      return { ui5Theme: 'sap_horizon_dark', purple: true };
    case 'horizon':
      return { ui5Theme: 'sap_horizon', purple: false };
    case 'horizon_dark':
      return { ui5Theme: 'sap_horizon_dark', purple: false };
    case 'hcb':
      return { ui5Theme: 'sap_horizon_hcb', purple: false };
    case 'hcw':
      return { ui5Theme: 'sap_horizon_hcw', purple: false };
    default:
      return { ui5Theme: 'sap_horizon', purple: true };
  }
}

export function applyThemeAndLang(settings: PageSettings): void {
  const prefersDark =
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-color-scheme: dark)').matches;
  const { ui5Theme, purple } = resolveUi5Theme(settings.theme, prefersDark);
  if (typeof document !== 'undefined') {
    document.documentElement.lang = settings.lang;
    document.documentElement.classList.toggle('hubPurple', purple);
    document.documentElement.classList.toggle('hubDark', ui5Theme === 'sap_horizon_dark' || ui5Theme === 'sap_horizon_hcb');
  }
  void setLanguage(settings.lang);
  void setTheme(ui5Theme);
}
