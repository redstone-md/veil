import i18n from 'i18next';
import LanguageDetector from 'i18next-browser-languagedetector';
import resourcesToBackend from 'i18next-resources-to-backend';
import { initReactI18next } from 'react-i18next';

import en from '@/locales/en';

/** The languages the console speaks; English is the default and the fallback. */
export const LANGUAGES = ['en', 'ru'] as const;
export type Language = (typeof LANGUAGES)[number];

/** Where the chosen language is kept between visits. */
export const LANGUAGE_KEY = 'veil.language';

/** The namespaces, one resource file each; every one is loaded at start. */
export const NAMESPACES = Object.keys(en) as (keyof typeof en)[];

/** The `Intl` locale for a language: day-month-year dates in English as well. */
const INTL_LOCALES: Record<Language, string> = { en: 'en-GB', ru: 'ru-RU' };

function current(): Language {
  return i18n.resolvedLanguage === 'ru' ? 'ru' : 'en';
}

/** The active language. */
export function language(): Language {
  return current();
}

/** The `Intl` locale of the active language, for dates, numbers and sizes. */
export function intlLocale(): string {
  return INTL_LOCALES[current()];
}

/**
 * Translates a key built at run time, such as `errors:${code}`, which the
 * typed `t` cannot check. Keys known when writing the code go through `t`.
 */
export function tKey(key: string, options?: Record<string, unknown>): string {
  return i18n.t(key as never, options as never) as unknown as string;
}

/** Saves the operator's choice; the detector reads it on the next visit. */
export function setLanguage(lng: Language): Promise<unknown> {
  return i18n.changeLanguage(lng);
}

i18n.on('languageChanged', () => {
  document.documentElement.lang = current();
});

/**
 * Starts i18next: English is bundled, other languages load on first use. The
 * language comes from a choice saved earlier, then from the browser.
 */
export const i18nReady = i18n
  .use(LanguageDetector)
  .use(initReactI18next)
  // Only languages other than English are fetched; their files form one chunk.
  .use(
    resourcesToBackend(async (lng: string, ns: string) => {
      if (lng !== 'ru') return null;
      // Partial: a namespace not translated yet falls back to English.
      const ru: Partial<typeof en> = (await import('@/locales/ru')).default;
      return ru[ns as keyof typeof en] ?? null;
    }),
  )
  .init({
    resources: { en },
    partialBundledLanguages: true,
    ns: NAMESPACES,
    defaultNS: 'common',
    fallbackLng: 'en',
    supportedLngs: LANGUAGES,
    nonExplicitSupportedLngs: true,
    load: 'languageOnly',
    interpolation: { escapeValue: false },
    detection: {
      order: ['localStorage', 'navigator'],
      lookupLocalStorage: LANGUAGE_KEY,
      caches: ['localStorage'],
    },
    react: { useSuspense: false },
  });

export { i18n };
