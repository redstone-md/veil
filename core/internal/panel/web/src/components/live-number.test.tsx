import { cleanup, render } from '@testing-library/preact';
import { afterEach, describe, expect, it } from 'vite-plus/test';

import { LiveNumber } from './live-number';

afterEach(cleanup);

const digits = (container: Element) => container.querySelector('[aria-hidden="true"]');

describe('LiveNumber', () => {
  it('cross-fades only the digits that changed', () => {
    const { container, rerender } = render(<LiveNumber text="2.31" />);
    expect(digits(container)?.querySelectorAll('.t-subtle-slot')).toHaveLength(0);

    rerender(<LiveNumber text="2.47" />);
    const slots = [...(digits(container)?.querySelectorAll('.t-subtle-slot') ?? [])];
    expect(slots.map((s) => s.querySelector('.t-subtle-old')?.textContent)).toEqual(['3', '1']);
    expect(slots.map((s) => s.querySelector('.t-subtle-new')?.textContent)).toEqual(['4', '7']);
    expect(digits(container)?.getAttribute('style')).toContain('--subtle-dir: 1');

    rerender(<LiveNumber text="2.40" />);
    expect(digits(container)?.getAttribute('style')).toContain('--subtle-dir: -1');
  });

  it('swaps every digit when the length changes', () => {
    const { container, rerender } = render(<LiveNumber text="9" />);
    rerender(<LiveNumber text="10" />);
    expect(digits(container)?.querySelectorAll('.t-subtle-new')).toHaveLength(2);
    expect(digits(container)?.querySelectorAll('.t-subtle-old')).toHaveLength(0);
  });
});
