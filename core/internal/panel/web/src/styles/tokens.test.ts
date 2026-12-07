// @vitest-environment node
import { readFileSync } from 'node:fs';

import { describe, expect, it } from 'vite-plus/test';

const css = readFileSync(new URL('./tokens.css', import.meta.url), 'utf8');

describe('tokens.css', () => {
  it('defines the accent and its dark-mode counterparts', () => {
    expect(css).toContain('--accent: #ff5a36;');
    expect(css).toMatch(/prefers-color-scheme: dark[\s\S]*--bg: #111418;/);
  });

  it('flattens motion under prefers-reduced-motion', () => {
    expect(css).toMatch(/prefers-reduced-motion: reduce[\s\S]*--scale-large: 1;/);
  });
});
