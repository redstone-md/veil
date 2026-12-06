import { cleanup, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it } from 'vite-plus/test';

import type { RatePoint } from '../api/types';
import { Sparkline } from './sparkline';

afterEach(cleanup);

const T0 = 1_796_000_000; // a multiple of 10

/** The panel's series: one sample every 5 s. */
function series(n: number, bps = (i: number) => (i + 1) * 1000): RatePoint[] {
  return Array.from({ length: n }, (_, i) => ({ t: T0 + i * 5, bps: bps(i) }));
}

const bars = () => [...screen.getByRole('img').querySelectorAll('.spark-bar')];

describe('Sparkline', () => {
  it('draws one bar per 10 s, keeping the one leaving on the left', () => {
    render(<Sparkline series={series(26)} />);
    expect(bars()).toHaveLength(13);
    expect(bars()[0]?.classList.contains('is-leaving')).toBe(true);
    expect(bars()[1]?.getAttribute('style')).toContain('translateX(0px)');
    expect(bars()[12]?.getAttribute('style')).toContain('translateX(132px)');
    expect(bars()[12]?.querySelector('rect')?.classList.contains('now')).toBe(true);
  });

  it('right-aligns a short series', () => {
    render(<Sparkline series={series(4)} />);
    expect(bars()).toHaveLength(2);
    expect(bars()[0]?.getAttribute('style')).toContain('translateX(120px)');
  });

  it('draws a baseline when there is no traffic', () => {
    render(<Sparkline series={series(6, () => 0)} />);
    expect(bars()).toHaveLength(0);
    expect(screen.getByRole('img', { name: 'No traffic in the last two minutes' })).toBeTruthy();
  });
});
