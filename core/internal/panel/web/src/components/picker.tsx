import '@ui-sdk/web/select';
import type { UiSelectElement } from '@ui-sdk/web/select';
import { useEffect, useRef } from 'preact/hooks';

import { useElementProperties } from '../lib/ui-sdk';
import './picker.css';

export type PickerOption = { value: string; label: string };

type Props = {
  value: string;
  options: readonly PickerOption[];
  onPick: (value: string) => void;
  /** For a visible <label for>. */
  id?: string;
  /** The accessible name when there is no visible label. */
  label?: string;
  required?: boolean;
  disabled?: boolean;
  /** Borderless, for a table cell: reads as the value until hovered. */
  quiet?: boolean;
};

/**
 * A select (UI SDK's ui-select) whose trigger shows the picked option and
 * opens a list of the options. It is controlled: a choice goes to `onPick`
 * and shows once `value` follows it. An empty value, or one not among the
 * options, shows an en dash and, when required, fails validation.
 */
export function Picker({ value, options, onPick, id, label, required, disabled, quiet }: Props) {
  const ref = useRef<UiSelectElement>(null);
  // The options last written: the select holds a copy, as it takes a mutable list.
  const written = useRef<readonly PickerOption[]>(undefined);
  const picked = options.some((o) => o.value === value) ? value : null;

  // The select reads labels for its trigger from `items`, not from the
  // ui-select-item markup, which only draws the list.
  useElementProperties(ref, 'ui-select', (select) => {
    if (written.current !== options) {
      select.items = [...options];
      written.current = options;
    }
    if (select.value !== picked) select.value = picked;
  });

  // Its own change is refused, so `value` stays the one truth: a pick the
  // caller turns down (a refused move) never shows.
  useEffect(() => {
    const select = ref.current;
    if (!select) return;
    const pick = (event: CustomEvent<{ value: unknown }>) => {
      event.preventDefault();
      if (typeof event.detail.value === 'string') onPick(event.detail.value);
    };
    select.addEventListener('valuechange', pick);
    return () => select.removeEventListener('valuechange', pick);
  }, [onPick]);

  return (
    <ui-select ref={ref} class="picker" placeholder="–" required={required}>
      {/* Disabled on the trigger, not the select: a disabled select refuses a new value. */}
      <ui-select-trigger disabled={disabled}>
        <button
          type="button"
          class={quiet ? 'picker-face quiet' : 'input picker-face'}
          id={id}
          aria-label={label}
        >
          <ui-select-value />
          <svg viewBox="0 0 16 16" aria-hidden="true">
            <path d="M4 6l4 4 4-4" />
          </svg>
        </button>
      </ui-select-trigger>
      <ui-select-content class="floating picker-list">
        {options.map((o) => (
          <ui-select-item key={o.value} value={o.value}>
            {o.label}
            <ui-select-item-indicator>
              <svg viewBox="0 0 16 16" aria-hidden="true">
                <path d="M3.5 8.5l3 3 6-7" />
              </svg>
            </ui-select-item-indicator>
          </ui-select-item>
        ))}
      </ui-select-content>
    </ui-select>
  );
}
