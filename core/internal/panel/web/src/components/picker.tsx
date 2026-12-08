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
 * A native select under a face that shows the picked option, so the
 * keyboard, the phone's wheel and form validation stay the browser's. An
 * empty value shows an en dash and, when required, fails validation.
 */
export function Picker({ value, options, onPick, id, label, required, disabled, quiet }: Props) {
  const picked = options.find((o) => o.value === value);
  return (
    <span class={quiet ? 'picker quiet' : 'input picker'}>
      <span class="picker-face" aria-hidden="true">
        {picked?.label ?? '–'}
      </span>
      <svg viewBox="0 0 16 16" aria-hidden="true">
        <path d="M4 6l4 4 4-4" />
      </svg>
      <select
        id={id}
        aria-label={label}
        value={picked ? value : ''}
        required={required}
        disabled={disabled}
        onChange={(event) => onPick(event.currentTarget.value)}
      >
        {/* The placeholder a required select cannot be submitted with. */}
        {!picked && <option value="">–</option>}
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
    </span>
  );
}
