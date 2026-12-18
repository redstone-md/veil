import { cleanup } from '@testing-library/react';
import { toast } from 'sonner';
import { afterEach, beforeAll } from 'vite-plus/test';

import { i18n, i18nReady } from '@/shared/i18n';

// Tests read the English text.
beforeAll(async () => {
  await i18nReady;
  await i18n.changeLanguage('en');
});

afterEach(() => {
  cleanup();
  // Sonner keeps toasts module-wide and a new Toaster replays the active
  // ones, so each test's toasts end with it.
  toast.dismiss();
});
