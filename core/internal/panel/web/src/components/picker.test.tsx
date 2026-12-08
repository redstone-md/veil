import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import { afterEach, describe, expect, it } from 'vite-plus/test';

import { Picker } from './picker';

afterEach(cleanup);

const noop = () => {};

// Preact owns the parts it renders inside ui-select, which writes its own
// attributes on them and moves its open list (into <body> where, as in
// happy-dom, there is no top layer). A render while mounted or open must
// leave one list, with the right option selected.
describe('Picker', () => {
  it('keeps one list in step with its options and value across renders, open or not', async () => {
    const two = [
      { value: 'a', label: 'Alpha' },
      { value: 'b', label: 'Beta' },
    ];
    const { rerender } = render(<Picker label="Group" value="a" options={two} onPick={noop} />);
    const trigger = await screen.findByRole('combobox', { name: 'Group' });
    await waitFor(() => expect(trigger.textContent).toBe('Alpha'));

    fireEvent.click(trigger);
    await screen.findByRole('listbox');
    rerender(
      <Picker
        label="Group"
        value="c"
        options={[...two, { value: 'c', label: 'Gamma' }]}
        onPick={noop}
      />,
    );
    await waitFor(() => expect(trigger.textContent).toBe('Gamma'));
    expect(screen.getAllByRole('listbox')).toHaveLength(1);
    expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual([
      'Alpha',
      'Beta',
      'Gamma',
    ]);
    expect(screen.getByRole('option', { selected: true }).textContent).toBe('Gamma');

    fireEvent.keyDown(screen.getByRole('option', { name: 'Gamma' }), { key: 'Escape' });
    await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull());
    fireEvent.click(trigger);
    expect((await screen.findAllByRole('option')).map((o) => o.textContent)).toEqual([
      'Alpha',
      'Beta',
      'Gamma',
    ]);
    expect(screen.getByRole('option', { selected: true }).textContent).toBe('Gamma');
  });
});
