// The UI SDK elements the panel renders, for Preact's JSX. Only attributes
// go here; data and live state (`items`, `value`) are set as properties
// through a ref (lib/ui-sdk.ts).
import type { UiDatePickerElement } from '@ui-sdk/web/date-picker';
import type { UiSelectElement } from '@ui-sdk/web/select';
import type { HTMLAttributes } from 'preact';

type Part = HTMLAttributes<HTMLElement>;

declare module 'preact' {
  namespace JSX {
    interface IntrinsicElements {
      'ui-select': HTMLAttributes<UiSelectElement> & { placeholder?: string; required?: boolean };
      'ui-select-trigger': Part & { disabled?: boolean };
      'ui-select-value': Part;
      'ui-select-content': Part;
      // `value` is the item's own property, a string here.
      'ui-select-item': Part & { value: string };
      'ui-select-item-indicator': Part;
      'ui-date-picker': HTMLAttributes<UiDatePickerElement> & {
        required?: boolean;
        locale?: string;
        'fixed-weeks'?: boolean;
      };
      'ui-date-picker-input': Part;
      'ui-date-picker-trigger': Part;
      // A CSS selector for what the popup is placed against.
      'ui-date-picker-content': Part & { anchor?: string };
      'ui-calendar-previous': Part;
      'ui-calendar-heading': Part;
      'ui-calendar-next': Part;
      'ui-calendar-grid': Part;
    }
  }
}
