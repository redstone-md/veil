import { fireEvent, screen } from '@testing-library/preact';
import type { UiSelectElement } from '@ui-sdk/web/select';

/** The ui-select a Picker's trigger belongs to: its `value` is the picked option. */
export function selectOf(trigger: HTMLElement): UiSelectElement {
  const select = trigger.closest('ui-select');
  if (!select) throw new Error('not a ui-select trigger');
  return select;
}

/**
 * Picks an option from a Picker by pointer: opens it with its trigger and
 * presses the option. happy-dom has no top layer, so the open list moves
 * to <body>, out of any dialog; the option is found on the whole screen.
 */
export async function choose(trigger: HTMLElement, label: string) {
  fireEvent.click(trigger);
  fireEvent.click(await screen.findByRole('option', { name: label }));
}
