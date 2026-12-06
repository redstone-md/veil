import { defineConfig, lazyPlugins } from 'vite-plus';

import landmines from '@interfere/landmines/configs/recommended.json' with { type: 'json' };

// Oxlint's config `extends` takes objects, not paths, so the `recommended` config is
// applied through jsPlugins and rules. Every rule in it is a plain "error".
const landminesRules = Object.fromEntries(
  Object.keys(landmines.rules).map((rule) => [rule, 'error' as const]),
);

export default defineConfig({
  plugins: lazyPlugins(async () => [(await import('@preact/preset-vite')).default()]),
  build: {
    outDir: 'dist',
    assetsDir: 'assets',
    emptyOutDir: true,
  },
  server: {
    // Dev against a panel started with --ui-listen.
    proxy: { '/api': 'http://127.0.0.1:8080' },
  },
  fmt: {
    ignorePatterns: ['dist/**', 'src/fonts/**'],
    singleQuote: true,
  },
  lint: {
    plugins: ['typescript'],
    jsPlugins: landmines.jsPlugins,
    rules: landminesRules,
    options: { typeAware: true, typeCheck: true },
    ignorePatterns: ['dist/**'],
  },
});
