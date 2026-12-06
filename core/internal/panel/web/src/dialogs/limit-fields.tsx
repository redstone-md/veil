import type { ComponentChildren } from 'preact';
import { useId } from 'preact/hooks';

import { dayOf, endOfDay, gigabytesOf, parseGigabytes } from '../lib/limits';

/** The quota as the form holds it: the radio, and the typed figure kept while "No limit" is on. */
export type QuotaDraft = { limited: boolean; gb: string };
/** The expiry as the form holds it: the radio, and the picked day ("2026-12-12"). */
export type ExpiryDraft = { expires: boolean; day: string };

/** Decimal gigabytes, as parseGigabytes reads them. */
const GB_PATTERN = String.raw`\d+([.,]\d+)?`;
// Preact writes a removed pattern as an empty one, which only an empty value matches.
const ANY = '.*';

export const quotaDraft = (bytes?: number): QuotaDraft =>
  bytes === undefined ? { limited: false, gb: '' } : { limited: true, gb: gigabytesOf(bytes) };

export const expiryDraft = (unix?: number): ExpiryDraft =>
  unix === undefined ? { expires: false, day: '' } : { expires: true, day: dayOf(unix) };

/** The quota in bytes, null for "No limit", undefined while the figure does not parse. */
export function quotaBytes(draft: QuotaDraft): number | null | undefined {
  return draft.limited ? parseGigabytes(draft.gb) : null;
}

/** The expiry in unix seconds, null for "Never", undefined while no day is picked. */
export function expiryTime(draft: ExpiryDraft): number | null | undefined {
  return draft.expires ? endOfDay(draft.day) : null;
}

function Radio({
  name,
  checked,
  onPick,
  children,
}: {
  name: string;
  checked: boolean;
  onPick: () => void;
  children: ComponentChildren;
}) {
  return (
    <label class="radio">
      <input type="radio" name={name} checked={checked} onChange={onPick} />
      <span>{children}</span>
    </label>
  );
}

/** "Monthly quota": No limit, or Limit to N GB. Typing a figure picks "Limit to". */
export function QuotaField({
  value,
  onChange,
  hint,
}: {
  value: QuotaDraft;
  onChange: (next: QuotaDraft) => void;
  hint?: ComponentChildren;
}) {
  const name = useId();
  return (
    <fieldset>
      <legend>Monthly quota</legend>
      <div class="opt">
        <Radio
          name={name}
          checked={!value.limited}
          onPick={() => onChange({ ...value, limited: false })}
        >
          No limit
        </Radio>
        <Radio
          name={name}
          checked={value.limited}
          onPick={() => onChange({ ...value, limited: true })}
        >
          Limit to
        </Radio>
        <span class="input affix">
          <input
            type="text"
            inputMode="decimal"
            aria-label="Quota in gigabytes"
            // Checked only while "Limit to" is on; a stray figure never blocks "No limit".
            pattern={value.limited ? GB_PATTERN : ANY}
            required={value.limited}
            value={value.gb}
            onInput={(event) => onChange({ limited: true, gb: event.currentTarget.value })}
          />
          <em>GB</em>
        </span>
      </div>
      {hint}
    </fieldset>
  );
}

/** "Expiry": Never, or On a day (expires at the end of that day, UTC). Picking a day picks "On". */
export function ExpiryField({
  value,
  onChange,
}: {
  value: ExpiryDraft;
  onChange: (next: ExpiryDraft) => void;
}) {
  const name = useId();
  return (
    <fieldset>
      <legend>Expiry</legend>
      <div class="opt">
        <Radio
          name={name}
          checked={!value.expires}
          onPick={() => onChange({ ...value, expires: false })}
        >
          Never
        </Radio>
        <Radio
          name={name}
          checked={value.expires}
          onPick={() => onChange({ ...value, expires: true })}
        >
          On
        </Radio>
        <input
          class="input date"
          type="date"
          aria-label="Expiry date"
          required={value.expires}
          value={value.day}
          onInput={(event) => {
            const day = event.currentTarget.value;
            onChange({ expires: day !== '' || value.expires, day });
          }}
        />
      </div>
    </fieldset>
  );
}
