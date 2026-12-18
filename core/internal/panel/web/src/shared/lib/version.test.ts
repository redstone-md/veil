import { describe, expect, it } from 'vite-plus/test';

import { isOlder } from './version';

describe('isOlder', () => {
  it.each([
    ['v0.4.0', 'v0.4.1', true],
    ['v0.4.1', 'v0.4.1', false],
    ['v0.5.0', 'v0.4.1', false],
    ['v0.9.0', 'v0.10.0', true],
    ['v1.0.0', 'v0.10.0', false],
    ['v0.3.9', 'v1.0.0', true],
  ])('%s older than %s: %s', (version, panel, want) => {
    expect(isOlder(version, panel)).toBe(want);
  });

  it.each([
    ['dev', 'v0.4.1'],
    ['v0.4.0', 'dev'],
    ['v0.4.0-rc1', 'v0.4.1'],
    ['0.4.0', 'v0.4.1'],
    ['', 'v0.4.1'],
  ])('%s against %s: no comparison', (version, panel) => {
    expect(isOlder(version, panel)).toBe(false);
  });
});
