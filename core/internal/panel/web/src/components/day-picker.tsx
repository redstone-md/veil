import '@ui-sdk/web/date-picker';
import type { DatePickerValue, UiDatePickerElement } from '@ui-sdk/web/date-picker';
import { useEffect, useId, useRef } from 'preact/hooks';

import { useElementProperties } from '../lib/ui-sdk';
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
 * A day typed or picked from a calendar (UI SDK's ui-date-picker). The text
 * follows the browser's language, as the native date field it replaced did.
 * A typed date counts once Enter or leaving the field commits it.
 */
export function DayPicker({ day, onPick, label, required }: Props) {
  const ref = useRef<UiDatePickerElement>(null);
  const id = useId();
  const wanted = day === '' ? null : day;

  useElementProperties(ref, 'ui-date-picker', (picker) => {
    if (picker.value !== wanted) picker.value = wanted;
  });

  useEffect(() => {
    const picker = ref.current;
    if (!picker) return;
    const pick = (event: CustomEvent<{ value: DatePickerValue }>) => {
      const next = event.detail.value;
      if (next === null || typeof next === 'string') onPick(next ?? '');
    };
    picker.addEventListener('valuechange', pick);
    return () => picker.removeEventListener('valuechange', pick);
  }, [onPick]);

  return (
    <ui-date-picker
      ref={ref}
      id={id}
      class="input day-picker"
      required={required}
      locale={navigator.language}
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
