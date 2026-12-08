import type { UiDatePickerElement } from '@ui-sdk/web/date-picker';
import { useEffect, useId, useLayoutEffect, useRef, useState } from 'preact/hooks';

import { useElementProperties, useValueChange } from '../lib/ui-sdk';
import './day-picker.css';

type Props = {
  /** The picked day as an ISO day ("2026-12-12"), or '' for none. */
  day: string;
  onPick: (day: string) => void;
  /** The input's accessible name. */
  label: string;
  required?: boolean;
};

/**
 * A day typed or picked from a calendar (UI SDK's ui-date-picker). Days read
 * and are typed day first, in the panel's English ("12/12/2026"). A typed day
 * counts once Enter or leaving the field commits it.
 *
 * Text that is not a day blocks the form even when no day is required, and
 * the element keeps such text through a new value. So while not required,
 * it is dropped by mounting a fresh element on the kept day, once the field
 * is left or stops being required.
 */
export function DayPicker(props: Props) {
  const [generation, setGeneration] = useState(0);
  return <DayField key={generation} {...props} onBadText={() => setGeneration((n) => n + 1)} />;
}

/**
 * The element itself. It and its calendar load with the first day picker
 * shown, not with the panel: the markup upgrades in place once defined.
 */
function DayField({ day, onPick, label, required, onBadText }: Props & { onBadText: () => void }) {
  const ref = useRef<UiDatePickerElement>(null);
  const id = useId();
  const wanted = day === '' ? null : day;

  useElementProperties(ref, 'ui-date-picker', (picker) => {
    if (picker.value !== wanted) picker.value = wanted;
  });

  // Loads the element's module, which lives outside Preact; a repeat import is the cached one.
  useEffect(() => {
    void import('@ui-sdk/web/date-picker');
  }, []);

  useValueChange(ref, (event) => {
    const next = event.detail.value;
    if (next === null || typeof next === 'string') onPick(next ?? '');
  });

  // With nothing required, only text that is not a day leaves it invalid.
  // Before the element is defined it has no validity, and holds no such text.
  const dropBadText = () => {
    const picker = ref.current;
    if (!required && picker && customElements.get('ui-date-picker') && !picker.validity.valid) {
      onBadText();
    }
  };
  // When the field stops being required ("Never" picked over such text).
  useLayoutEffect(dropBadText, [required]);

  return (
    <ui-date-picker
      ref={ref}
      id={id}
      class="input day-picker"
      required={required}
      locale="en-GB"
      fixed-weeks
      // After the element's own blur handling has committed or flagged the text.
      onFocusOut={() => setTimeout(dropBadText)}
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
