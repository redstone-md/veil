import { cleanup } from '@testing-library/react';
import { afterEach, beforeAll } from 'vite-plus/test';

import { i18n, i18nReady } from '@/shared/i18n';

// Tests read the English text.
beforeAll(async () => {
  await i18nReady;
  await i18n.changeLanguage('en');
});

afterEach(() => cleanup());
