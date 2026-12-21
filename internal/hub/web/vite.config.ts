import { defineConfig, type Plugin } from 'vite';
import react from '@vitejs/plugin-react';
import { hubMockPlugin } from './mocks/mockPlugin';

// Strips CDN font URLs (cdn.jsdelivr.net/npm/@sap-theming/...) and the dead
// @openui5 CLDR CDN fallback loader from @ui5/webcomponents-base so the built
// bundle is 100% offline under strict CSP (font-src 'self' data:; connect-src 'self').
function offlineUi5Plugin(): Plugin {
  return {
    name: 'offline-ui5-assets',
    enforce: 'pre',
    transform(code, id) {
      const normalized = id.replace(/\\/g, '/');
      if (normalized.endsWith('/@ui5/webcomponents-base/dist/generated/css/FontFace.css.js') ||
          normalized.endsWith('/@ui5/webcomponents-base/dist/prod/generated/css/FontFace.css.js')) {
        return { code: 'export default "";\n', map: null };
      }
      if (
        (normalized.endsWith('/@ui5/webcomponents-base/dist/asset-registries/LocaleData.js') ||
          normalized.endsWith('/@ui5/webcomponents-base/dist/prod/asset-registries/LocaleData.js')) &&
        code.includes('cdn.jsdelivr.net')
      ) {
        let cleaned = code
          .replace(
            /registerLocaleDataLoader\("en",\s*async\s*\(\)\s*=>\s*\{[\s\S]*?cdn\.jsdelivr\.net[\s\S]*?\}\);/,
            '',
          )
          .replace(
            /\b[a-zA-Z_$][\w$]*\("en",\s*async\s*\(\)\s*=>\s*\([\s\S]*?cdn\.jsdelivr\.net[\s\S]*?\.json\(\)\)\),?/,
            '',
          );
        if (cleaned.includes('cdn.jsdelivr.net')) {
          throw new Error(`Failed to strip CDN fallback from ${normalized}`);
        }
        return { code: cleaned, map: null };
      }
      return null;
    },
  };
}

export default defineConfig(({ command }) => ({
  base: '/next/',
  plugins: [offlineUi5Plugin(), react(), ...(command === 'serve' ? [hubMockPlugin()] : [])],
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    sourcemap: false,
  },
}));
