import { describe, expect, it } from 'vite-plus/test';

// Every component's source, read as text when the test is built.
const sources = import.meta.glob<string>(
  ['/src/**/*.tsx', '!/src/**/*.test.tsx', '!/src/test/**'],
  {
    query: '?raw',
    import: 'default',
    eager: true,
  },
);

/** Text that stays as it is in every language: product names, formats, keys. */
const ALLOWED = new Set(['CSV', 'JSON', 'Veil', 'EUR', 'SSO', 'URL', 'K']);

/** Capitalised text between JSX tags, such as `>Save<`, on one line or several. */
const TEXT = />\s*([A-Z][A-Za-z']*(?:[\s,.:;!?'’-]+[A-Za-z']+)*[.?!…]?)\s*</g;

/** A capitalised literal in an attribute people read, such as `title="Save"`. */
const ATTRIBUTE =
  /\b(?:title|placeholder|aria-label|label|description|action|summary|alt)="([A-Z][^"]*)"/g;

/** The literals of one file that are not on the allow list. */
function literals(source: string): string[] {
  const found = [...source.matchAll(TEXT), ...source.matchAll(ATTRIBUTE)].map((m) =>
    (m[1] ?? '').trim(),
  );
  return found.filter((text) => !ALLOWED.has(text));
}

describe('console sources', () => {
  it('found the components', () => {
    expect(Object.keys(sources).length).toBeGreaterThan(50);
  });

  it.each(Object.entries(sources))('%s has no untranslated text', (_path, source) => {
    expect(literals(source)).toEqual([]);
  });
});
