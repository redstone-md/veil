/** Where a query matched a text: the matched character indexes and a score, lower is better. */
export type Match = { idx: number[]; score: number };

/**
 * Substring first, then subsequence ("as7" finds "ams-07"). A substring
 * scores by how early it starts; a subsequence by how spread out it is.
 */
export function fuzzy(text: string, query: string): Match | null {
  if (!query) return { idx: [], score: 0 };
  const t = text.toLowerCase();
  const q = query.toLowerCase();
  const at = t.indexOf(q);
  if (at >= 0) return { idx: Array.from({ length: q.length }, (_, i) => at + i), score: at * 0.5 };
  const idx: number[] = [];
  let j = 0;
  for (let i = 0; i < t.length && j < q.length; i++) {
    if (t[i] === q[j]) {
      idx.push(i);
      j++;
    }
  }
  if (j < q.length) return null;
  const first = idx[0] ?? 0;
  const last = idx[idx.length - 1] ?? 0;
  return { idx, score: 20 + last - first };
}

/** A result group a query can be limited to. */
export type Scope = 'commands' | 'users' | 'nodes';

/** Scopes typed as the first character: `>` commands, `@` users, `#` nodes. */
const SCOPES = new Map<string, Scope>([
  ['>', 'commands'],
  ['@', 'users'],
  ['#', 'nodes'],
]);

/** Splits a typed query into its scope and the text to match. */
export function parseQuery(raw: string): { scope?: Scope; text: string } {
  const scope = SCOPES.get(raw.charAt(0));
  return scope ? { scope, text: raw.slice(1).trim() } : { text: raw.trim() };
}
