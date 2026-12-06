// @vitest-environment node
import { readFileSync } from 'node:fs';

import { describe, expect, it } from 'vite-plus/test';

const css = readFileSync(new URL('./dialog.css', import.meta.url), 'utf8');
const tokens = readFileSync(new URL('../styles/tokens.css', import.meta.url), 'utf8');

describe('dialog.css', () => {
  it('keeps reduced-motion users to a fade, with no scale', () => {
    // The dialog scales only through the token, which reduced motion flattens to 1.
    expect(css).toContain('transform: scale(var(--scale-large));');
    expect(css).not.toMatch(/scale\(0\.\d+\)/);
    expect(tokens).toMatch(/prefers-reduced-motion: reduce[\s\S]*--scale-large: 1;/);
    // The fade stays: nothing switches the dialog's transitions off.
    expect(css).not.toContain('transition: none');
  });
});
