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

/** The `Intl` locale for a language: day-month-year dates in English as well. */
const INTL_LOCALES: Record<Language, string> = { en: 'en-GB', ru: 'ru-RU' };

/** The active language. */
export function language(): Language {
  return i18n.resolvedLanguage === 'ru' ? 'ru' : 'en';
}

/** The `Intl` locale of the active language, for dates, numbers and sizes. */
export function intlLocale(): string {
  return INTL_LOCALES[language()];
}

/**
 * Translates a key built at run time, such as `errors:${code}`, which the
 * typed `t` cannot check; a missing key reads as itself unless the options
 * give a defaultValue. Keys known when writing the code go through `t`.
 */
export function tKey(
  key: string,
  options?: { defaultValue?: string; [value: string]: unknown },
): string {
  return i18n.t(key, { defaultValue: key, ...options });
}

/** Saves the operator's choice; the detector reads it on the next visit. */
export function setLanguage(lng: Language): Promise<unknown> {
  return i18n.changeLanguage(lng);
}

i18n.on('languageChanged', () => {
  document.documentElement.lang = language();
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
      return new Map(Object.entries(ru)).get(ns) ?? null;
    }),
  )
  .init({
    resources: { en },
    partialBundledLanguages: true,
    // Every namespace, one resource file each, is loaded at start.
    ns: Object.keys(en),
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
