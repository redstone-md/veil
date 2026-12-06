import { describe, expect, it } from 'vite-plus/test';

import {
  expiryNote,
  formatAgo,
  formatBytes,
  formatClock,
  formatLimit,
  formatRate,
  monthName,
  shortenLink,
} from './format';

describe('formatBytes', () => {
  it.each([
    [0, '0 GB'],
    [512, '512 B'],
    [41_200_000_000, '41.2 GB'],
    [97_000_000_000, '97.0 GB'],
    [212_000_000_000, '212 GB'],
    [1_120_000_000_000, '1.12 TB'],
    [1_000_000_000_000, '1.00 TB'],
  ])('%d -> %s', (n, want) => {
    expect(formatBytes(n)).toBe(want);
  });
});

describe('formatLimit', () => {
  it.each([
    [10_000_000_000, '10 GB'],
    [1_000_000_000_000, '1 TB'],
    [1_500_000_000_000, '1.50 TB'],
    [300_000_000_000, '300 GB'],
  ])('%d -> %s', (n, want) => {
    expect(formatLimit(n)).toBe(want);
  });
});

describe('formatClock and monthName', () => {
  it('read the UTC clock and month', () => {
    const t = Date.UTC(2026, 11, 6, 14, 2, 59) / 1000;
    expect(formatClock(t)).toBe('14:02 UTC');
    expect(monthName(t)).toBe('December');
  });
});

describe('expiryNote', () => {
  const now = Date.UTC(2026, 11, 6, 14, 2) / 1000;
  const day = (d: number) => Date.UTC(2026, 11, d) / 1000;
  it.each([
    [day(12), { text: 'in 6 days', tone: 'warn' }],
    [day(7), { text: 'tomorrow', tone: 'warn' }],
    [day(5), { text: 'yesterday', tone: 'bad' }],
    [day(2), { text: '4 days ago', tone: 'bad' }],
    [day(14), undefined],
  ])('%d', (expires, want) => {
    expect(expiryNote(expires, now)).toEqual(want);
  });
});

describe('formatRate', () => {
  it.each([
    [2_310_000, '2.31 MB/s'],
    [0, '0.00 MB/s'],
  ])('%d -> %s', (bps, want) => {
    expect(formatRate(bps)).toBe(want);
  });
});

describe('formatAgo', () => {
  const now = Date.UTC(2026, 11, 6, 10, 0, 0) / 1000;
  it.each([
    [now - 5, 'Just now'],
    [now + 30, 'Just now'],
    [now - 120, '2 min ago'],
    [now - 3 * 3600, '3 h ago'],
    [Date.UTC(2026, 11, 5, 8, 0, 0) / 1000, 'Yesterday'],
    [Date.UTC(2026, 9, 19, 12, 0, 0) / 1000, '19 Oct 2026'],
    [Date.UTC(2026, 8, 3, 12, 0, 0) / 1000, '3 Sep 2026'],
  ])('%d -> %s', (unix, want) => {
    expect(formatAgo(unix, now)).toBe(want);
  });
});

describe('shortenLink', () => {
  it('keeps the scheme and the ends of the payload', () => {
    expect(shortenLink('veil://abcd1234567890wxyz')).toBe('veil://abcd…wxyz');
  });
  it('leaves a short payload alone', () => {
    expect(shortenLink('veil://abcd')).toBe('veil://abcd');
  });
});
