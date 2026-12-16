import { fileURLToPath, URL } from 'node:url';

import { defineConfig, lazyPlugins, type PluginOption } from 'vite-plus';

import landmines from '@interfere/landmines/configs/recommended.json' with { type: 'json' };

// Oxlint's config `extends` takes objects, not paths, so the `recommended` config is
// applied through jsPlugins and rules. Every rule in it is a plain "error".
const landminesRules = Object.fromEntries(
  Object.keys(landmines.rules).map((rule) => [rule, 'error' as const]),
);

export default defineConfig({
  plugins: lazyPlugins(async () => [
    (await import('@vitejs/plugin-react')).default(),
    // Tailwind's plugin is typed against upstream Vite; vite-plus runs it unchanged.
    ...((await import('@tailwindcss/vite')).default() as PluginOption[]),
  ]),
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  build: {
    outDir: 'dist',
    assetsDir: 'assets',
    emptyOutDir: true,
    // The shell (React, router, Radix, motion) is ~210 kB gzipped and served from the panel itself.
    chunkSizeWarningLimit: 700,
  },
  server: {
    // Dev against a panel started with --ui-listen.
    proxy: { '/api': 'http://127.0.0.1:8080' },
  },
  test: {
    environment: 'happy-dom',
    setupFiles: ['./src/test/setup.ts'],
    // happy-dom echoes every non-2xx fetch like a browser console; tests assert on those on purpose.
    onConsoleLog: (log) => !/^[A-Z]+ http\S+ \d{3} \(/.test(log),
  },
  fmt: {
    ignorePatterns: ['dist/**'],
    singleQuote: true,
  },
  lint: {
    plugins: ['typescript', 'react'],
    jsPlugins: landmines.jsPlugins,
    rules: landminesRules,
    options: { typeAware: true, typeCheck: true },
    ignorePatterns: ['dist/**'],
  },
});
