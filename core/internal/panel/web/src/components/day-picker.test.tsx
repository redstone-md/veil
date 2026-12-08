import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import { afterEach, describe, expect, it } from 'vite-plus/test';

import { DayPicker } from './day-picker';

afterEach(cleanup);

const noop = () => {};

// ui-date-picker draws the calendar's weeks into the grid Preact renders
// empty, and moves its open popup as ui-select does. A render while open
// must leave one calendar on the picked day.
describe('DayPicker', () => {
  it('keeps one six-week calendar on the picked day across renders', async () => {
    const { rerender } = render(<DayPicker label="Day" day="2026-12-12" onPick={noop} />);
    const input = screen.getByLabelText<HTMLInputElement>('Day');
    await waitFor(() => expect(input.value).toBe('12/12/2026'));

    fireEvent.click(screen.getByRole('button', { name: /^Choose date/ }));
    expect(await screen.findAllByRole('gridcell')).toHaveLength(42);
    rerender(<DayPicker label="Day" day="2026-12-20" onPick={noop} />);
    await waitFor(() => expect(input.value).toBe('12/20/2026'));
    expect(screen.getAllByRole('grid')).toHaveLength(1);
    expect(screen.getAllByRole('gridcell')).toHaveLength(42);
    expect(screen.getByRole('gridcell', { selected: true }).getAttribute('data-value')).toBe(
      '2026-12-20',
    );
  });
});
