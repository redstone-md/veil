import { describe, expect, it } from 'vite-plus/test';

import en from '@/locales/en';
import ru from '@/locales/ru';

import { LANGUAGES } from '.';

type Tree = { [key: string]: string | Tree };

const RESOURCES: Record<string, Tree> = { en, ru };

/** i18next's plural suffixes, which differ between languages for one text. */
const PLURAL = /_(zero|one|two|few|many|other)$/;

/** Every leaf of a resource tree as a dotted key and its text. */
function leaves(tree: Tree, prefix = ''): [string, string][] {
  return Object.entries(tree).flatMap(([key, value]) =>
    typeof value === 'string' ? [[prefix + key, value]] : leaves(value, `${prefix}${key}.`),
  );
}

/** The texts of a language, with plural forms grouped under their base key. */
function texts(language: string) {
  const plain = new Set<string>();
  const plural = new Map<string, Set<string>>();
  for (const [key] of leaves(RESOURCES[language] ?? {})) {
    const form = PLURAL.exec(key);
    if (!form) plain.add(key);
    else {
      const base = key.slice(0, form.index);
      plural.set(base, (plural.get(base) ?? new Set()).add(form[1] ?? ''));
    }
  }
  return { plain, plural };
}

describe('locale resources', () => {
  const reference = texts('en');

  it.each(LANGUAGES)('%s has a text for every key and no empty one', (language) => {
    const { plain, plural } = texts(language);
    expect([...plain].sort()).toEqual([...reference.plain].sort());
    expect([...plural.keys()].sort()).toEqual([...reference.plural.keys()].sort());
    const empty = leaves(RESOURCES[language] ?? {}).filter(([, text]) => text.trim() === '');
    expect(empty).toEqual([]);
  });

  it.each(LANGUAGES)('%s has every plural form its language uses', (language) => {
    const forms = new Intl.PluralRules(language).resolvedOptions().pluralCategories;
    const { plural } = texts(language);
    for (const [base, have] of plural) {
      expect([base, [...have].sort()]).toEqual([base, [...forms].sort()]);
    }
  });
});
