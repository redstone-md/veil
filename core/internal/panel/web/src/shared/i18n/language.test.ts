import { afterEach, describe, expect, it } from 'vite-plus/test';

import { formatBytes, formatDate } from '@/shared/lib/format';

import { i18n, LANGUAGE_KEY, setLanguage } from '.';

afterEach(() => setLanguage('en'));

describe('setLanguage', () => {
  it('loads Russian, keeps the choice and formats in it', async () => {
    await setLanguage('ru');
    expect(i18n.t('auth:signIn')).toBe('Войти');
    expect(i18n.t('users:col.onHold', { count: 5 })).toBe('5 дней с первого подключения');
    expect(document.documentElement.lang).toBe('ru');
    expect(localStorage.getItem(LANGUAGE_KEY)).toBe('ru');
    expect(formatBytes(1.5e9)).toBe('1,5 ГБ');
    expect(formatDate(Date.UTC(2026, 8, 3) / 1000)).toBe('3 сент. 2026 г.');
  });

  it('formats English dates with three-letter months', async () => {
    await setLanguage('en');
    expect(formatDate(Date.UTC(2026, 8, 3) / 1000)).toBe('3 Sep 2026');
    expect(document.documentElement.lang).toBe('en');
  });
});
