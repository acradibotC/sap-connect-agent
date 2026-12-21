// Selective UI5 Web Components asset registration: bundles only the 4 Horizon themes
// (sap_horizon, sap_horizon_dark, sap_horizon_hcb, sap_horizon_hcw) and the 3 languages
// (vi, en, ja) used by SAP Manager so the committed dist/ embedded in Go stays compact
// and strictly offline (no CDN font or CLDR requests).
import { setDefaultFontLoading } from '@ui5/webcomponents-base/dist/config/Fonts.js';
import { setFetchDefaultLanguage } from '@ui5/webcomponents-base/dist/config/Language.js';
import { registerThemePropertiesLoader } from '@ui5/webcomponents-base/dist/asset-registries/Themes.js';
import { registerI18nLoader } from '@ui5/webcomponents-base/dist/asset-registries/i18n.js';
import { registerLocaleDataLoader } from '@ui5/webcomponents-base/dist/asset-registries/LocaleData.js';

setDefaultFontLoading(false);
setFetchDefaultLanguage(false);

const THEMES = ['sap_horizon', 'sap_horizon_dark', 'sap_horizon_hcb', 'sap_horizon_hcw'] as const;
const LOCALES = ['vi', 'en', 'ja'] as const;

const themingLoaders: Record<string, () => Promise<{ default: unknown }>> = {
  sap_horizon: () =>
    import('@ui5/webcomponents-theming/dist/generated/assets/themes/sap_horizon/parameters-bundle.css.json'),
  sap_horizon_dark: () =>
    import('@ui5/webcomponents-theming/dist/generated/assets/themes/sap_horizon_dark/parameters-bundle.css.json'),
  sap_horizon_hcb: () =>
    import('@ui5/webcomponents-theming/dist/generated/assets/themes/sap_horizon_hcb/parameters-bundle.css.json'),
  sap_horizon_hcw: () =>
    import('@ui5/webcomponents-theming/dist/generated/assets/themes/sap_horizon_hcw/parameters-bundle.css.json'),
};

const wcThemeLoaders: Record<string, () => Promise<{ default: unknown }>> = {
  sap_horizon: () =>
    import('@ui5/webcomponents/dist/generated/assets/themes/sap_horizon/parameters-bundle.css.json'),
  sap_horizon_dark: () =>
    import('@ui5/webcomponents/dist/generated/assets/themes/sap_horizon_dark/parameters-bundle.css.json'),
  sap_horizon_hcb: () =>
    import('@ui5/webcomponents/dist/generated/assets/themes/sap_horizon_hcb/parameters-bundle.css.json'),
  sap_horizon_hcw: () =>
    import('@ui5/webcomponents/dist/generated/assets/themes/sap_horizon_hcw/parameters-bundle.css.json'),
};

const fioriThemeLoaders: Record<string, () => Promise<{ default: unknown }>> = {
  sap_horizon: () =>
    import('@ui5/webcomponents-fiori/dist/generated/assets/themes/sap_horizon/parameters-bundle.css.json'),
  sap_horizon_dark: () =>
    import('@ui5/webcomponents-fiori/dist/generated/assets/themes/sap_horizon_dark/parameters-bundle.css.json'),
  sap_horizon_hcb: () =>
    import('@ui5/webcomponents-fiori/dist/generated/assets/themes/sap_horizon_hcb/parameters-bundle.css.json'),
  sap_horizon_hcw: () =>
    import('@ui5/webcomponents-fiori/dist/generated/assets/themes/sap_horizon_hcw/parameters-bundle.css.json'),
};

for (const theme of THEMES) {
  registerThemePropertiesLoader('@ui5/webcomponents-theming', theme, async (t) => {
    return (await themingLoaders[t]()).default as never;
  });
  registerThemePropertiesLoader(
    '@ui5/webcomponents',
    theme,
    async (t) => (await wcThemeLoaders[t]()).default as never,
    'host',
  );
  registerThemePropertiesLoader(
    '@ui5/webcomponents-fiori',
    theme,
    async (t) => (await fioriThemeLoaders[t]()).default as never,
    'host',
  );
}

const wcI18n: Record<string, () => Promise<{ default: unknown }>> = {
  vi: () => import('@ui5/webcomponents/dist/generated/assets/i18n/messagebundle_vi.json'),
  en: () => import('@ui5/webcomponents/dist/generated/assets/i18n/messagebundle_en.json'),
  ja: () => import('@ui5/webcomponents/dist/generated/assets/i18n/messagebundle_ja.json'),
};

const fioriI18n: Record<string, () => Promise<{ default: unknown }>> = {
  vi: () => import('@ui5/webcomponents-fiori/dist/generated/assets/i18n/messagebundle_vi.json'),
  en: () => import('@ui5/webcomponents-fiori/dist/generated/assets/i18n/messagebundle_en.json'),
  ja: () => import('@ui5/webcomponents-fiori/dist/generated/assets/i18n/messagebundle_ja.json'),
};

const iconsI18n: Record<string, () => Promise<{ default: unknown }>> = {
  vi: () => import('@ui5/webcomponents-icons/dist/generated/assets/i18n/messagebundle_vi.json'),
  en: () => import('@ui5/webcomponents-icons/dist/generated/assets/i18n/messagebundle_en.json'),
  ja: () => import('@ui5/webcomponents-icons/dist/generated/assets/i18n/messagebundle_ja.json'),
};

const cldrLoaders: Record<string, () => Promise<{ default: unknown }>> = {
  vi: () => import('@ui5/webcomponents-localization/dist/generated/assets/cldr/vi.json'),
  en: () => import('@ui5/webcomponents-localization/dist/generated/assets/cldr/en.json'),
  ja: () => import('@ui5/webcomponents-localization/dist/generated/assets/cldr/ja.json'),
};

for (const loc of LOCALES) {
  registerI18nLoader('@ui5/webcomponents', loc, async (l) => (await wcI18n[l]()).default as never);
  registerI18nLoader(
    '@ui5/webcomponents-fiori',
    loc,
    async (l) => (await fioriI18n[l]()).default as never,
  );
  registerI18nLoader(
    '@ui5/webcomponents-icons',
    loc,
    async (l) => (await iconsI18n[l]()).default as never,
  );
  registerLocaleDataLoader(loc, async (l) => (await cldrLoaders[l]()).default as never);
}
