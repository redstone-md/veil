import { describe, expect, it } from 'vite-plus/test';

import { fuzzy, parseQuery } from './fuzzy';

describe('fuzzy', () => {
  it('ranks an early substring above a spread-out subsequence', () => {
    const substring = fuzzy('ams-07', 'ams');
    const subsequence = fuzzy('ams-07', 'as7');
    expect(substring?.idx).toEqual([0, 1, 2]);
    expect(subsequence?.idx).toEqual([0, 2, 5]);
    expect(substring!.score).toBeLessThan(subsequence!.score);
  });

  it('rejects text that lacks a query character', () => {
    expect(fuzzy('fra-01', 'x')).toBeNull();
  });
});

describe('parseQuery', () => {
  it('reads the scope from the first character', () => {
    expect(parseQuery('> add')).toEqual({ scope: 'Commands', text: 'add' });
    expect(parseQuery('#ams')).toEqual({ scope: 'Nodes', text: 'ams' });
    expect(parseQuery('alice ')).toEqual({ text: 'alice' });
  });
});
