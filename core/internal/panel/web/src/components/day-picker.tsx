import type { UiDatePickerElement } from '@ui-sdk/web/date-picker';
import { useEffect, useId, useRef } from 'preact/hooks';

import { useElementProperties, useValueChange } from '../lib/ui-sdk';
import './day-picker.css';

type Props = {
  /** The picked day as an ISO day ("2026-12-12"), or '' for none. */
  day: string;
  onPick: (day: string) => void;
  /** The input's accessible name. */
  label: string;
  required?: boolean;
  /** Shows the day, dimmed, and takes no input or part in the form's checks. */
  disabled?: boolean;
};

/**
 * A day typed or picked from a calendar (UI SDK's ui-date-picker). Days read
 * and are typed day first, in the panel's English ("12/12/2026"). A typed day
 * counts once Enter or leaving the field commits it.
 *
 * Turning it on or off mounts a fresh element on the kept day: the element
 * keeps typed text that is not a day through a new value, and this drops it.
 */
export function DayPicker(props: Props) {
  return <DayField key={props.disabled ? 'off' : 'on'} {...props} />;
}

/**
 * The element itself. It and its calendar load with the first day picker
 * shown, not with the panel: the markup upgrades in place once defined, and
 * shows as an empty box until then (day-picker.css).
 */
function DayField({ day, onPick, label, required, disabled = false }: Props) {
  const ref = useRef<UiDatePickerElement>(null);
  const id = useId();
  const wanted = day === '' ? null : day;

  useElementProperties(ref, 'ui-date-picker', (picker) => {
    if (picker.value !== wanted) {
      // A disabled picker refuses a value, so the day goes in while it is on.
      picker.disabled = false;
      picker.value = wanted;
    }
    if (picker.disabled !== disabled) picker.disabled = disabled;
  });

  // Loads the element's module, which lives outside Preact; a repeat import is the cached one.
  useEffect(() => {
    void import('@ui-sdk/web/date-picker');
  }, []);

  useValueChange(ref, (event) => {
    const next = event.detail.value;
    if (next === null || typeof next === 'string') onPick(next ?? '');
  });

  return (
    <ui-date-picker
      ref={ref}
      id={id}
      class="input day-picker"
      required={required}
      locale="en-GB"
      fixed-weeks
    >
      <ui-date-picker-input>
        <input aria-label={label} />
      </ui-date-picker-input>
      <ui-date-picker-trigger>
        <button type="button" class="day-picker-open">
          <svg viewBox="0 0 16 16" aria-hidden="true">
            <rect x="2.5" y="3.5" width="11" height="10" rx="1.5" />
            <path d="M2.5 6.5h11M5.5 2v3M10.5 2v3" />
          </svg>
        </button>
      </ui-date-picker-trigger>
      {/* Placed against the whole box, not the input inside it. */}
      <ui-date-picker-content class="floating calendar" anchor={`#${id}`}>
        <div class="calendar-head">
          <ui-calendar-previous>
            <button type="button" class="ib">
              <svg viewBox="0 0 16 16" aria-hidden="true">
                <path d="M10 4l-4 4 4 4" />
              </svg>
            </button>
          </ui-calendar-previous>
          <ui-calendar-heading />
          <ui-calendar-next>
            <button type="button" class="ib">
              <svg viewBox="0 0 16 16" aria-hidden="true">
                <path d="M6 4l4 4-4 4" />
              </svg>
            </button>
          </ui-calendar-next>
        </div>
        <ui-calendar-grid />
      </ui-date-picker-content>
    </ui-date-picker>
  );
}
