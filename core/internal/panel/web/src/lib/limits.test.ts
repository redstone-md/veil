import { describe, expect, it } from 'vite-plus/test';

import { dayOf, endOfDay, gigabytesOf, parseCount, parseGigabytes } from './limits';

describe('limits', () => {
  it('reads decimal gigabytes, with a point or a comma', () => {
    expect(parseGigabytes('50')).toBe(50e9);
    expect(parseGigabytes(' 1,5 ')).toBe(1.5e9);
    expect(parseGigabytes('0.1')).toBe(100_000_000);
    expect(parseGigabytes('')).toBeUndefined();
    expect(parseGigabytes('ten')).toBeUndefined();
    expect(parseGigabytes('-5')).toBeUndefined();
  });

  it('reads a device count from 1 up', () => {
    expect(parseCount(' 3 ')).toBe(3);
    expect(parseCount('9999')).toBe(9999);
    expect(parseCount('0')).toBeUndefined();
    expect(parseCount('2.5')).toBeUndefined();
    expect(parseCount('')).toBeUndefined();
  });

  it('refuses a figure too large to send as whole bytes', () => {
    expect(parseGigabytes('999999')).toBe(999_999e9);
    expect(parseGigabytes('1000000')).toBeUndefined();
    // Past Number.MAX_VALUE: Infinity, which JSON would send as null, "No limit".
    expect(parseGigabytes('9'.repeat(400))).toBeUndefined();
  });

  it('writes a quota back as gigabytes', () => {
    expect(gigabytesOf(100e9)).toBe('100');
    expect(gigabytesOf(1.5e12)).toBe('1500');
    expect(gigabytesOf(300_000_000)).toBe('0.3');
  });

  it('turns a picked day into its last second in UTC, and back', () => {
    const end = Date.UTC(2026, 11, 12, 23, 59, 59) / 1000;
    expect(endOfDay('2026-12-12')).toBe(end);
    expect(dayOf(end)).toBe('2026-12-12');
    expect(endOfDay('12/12/2026')).toBeUndefined();
  });
});
