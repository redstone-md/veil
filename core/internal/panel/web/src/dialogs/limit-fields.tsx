import type { ComponentChildren } from 'preact';
import { useId } from 'preact/hooks';

import { useDefaults } from '../api/queries';
import { DayPicker } from '../components/day-picker';
import {
  COUNT_PATTERN,
  dayOf,
  endOfDay,
  GB_PATTERN,
  gigabytesOf,
  parseCount,
  parseGigabytes,
} from '../lib/limits';

/** The quota as the form holds it: the radio, and the typed figure kept while "No limit" is on. */
export type QuotaDraft = { limited: boolean; gb: string };
/** The expiry as the form holds it: the radio, and the picked day ("2026-12-12"). */
export type ExpiryDraft = { expires: boolean; day: string };
/** The device limit as the form holds it: the radio, and the typed count kept while another is on. */
export type DeviceLimitDraft = { mode: 'default' | 'unlimited' | 'limited'; count: string };

// Preact writes a removed pattern as an empty one, which only an empty value matches.
const ANY = '.*';

export const quotaDraft = (bytes?: number): QuotaDraft =>
  bytes === undefined ? { limited: false, gb: '' } : { limited: true, gb: gigabytesOf(bytes) };

export const expiryDraft = (unix?: number): ExpiryDraft =>
  unix === undefined ? { expires: false, day: '' } : { expires: true, day: dayOf(unix) };

/** From the API's limit: null follows the default, 0 is unlimited. */
export function deviceLimitDraft(limit: number | null): DeviceLimitDraft {
  if (limit === null) return { mode: 'default', count: '' };
  if (limit === 0) return { mode: 'unlimited', count: '' };
  return { mode: 'limited', count: String(limit) };
}

/** The limit to send: null for Default, 0 for Unlimited, undefined while the count does not parse. */
export function deviceLimit(draft: DeviceLimitDraft): number | null | undefined {
  if (draft.mode === 'default') return null;
  return draft.mode === 'unlimited' ? 0 : parseCount(draft.count);
}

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

/**
 * "Expiry": Never, or On a day (expires at the end of that day, UTC). The
 * day is set under "On"; under "Never" it stays, dimmed, for a switch back.
 */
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
        <DayPicker
          label="Expiry date"
          day={value.day}
          required={value.expires}
          disabled={!value.expires}
          onPick={(day) => onChange({ ...value, day })}
        />
      </div>
    </fieldset>
  );
}

/** The default limit inside "Default (…)": the count, or "unlimited". */
const limitWord = (limit: number) => (limit === 0 ? 'unlimited' : String(limit));

/** "Default (3)": the panel's device limit, named once it has loaded. */
function DefaultRadio({
  name,
  checked,
  onPick,
}: {
  name: string;
  checked: boolean;
  onPick: () => void;
}) {
  const limit = useDefaults().data?.device_limit;
  return (
    <Radio name={name} checked={checked} onPick={onPick}>
      {limit === undefined ? 'Default' : `Default (${limitWord(limit)})`}
    </Radio>
  );
}

/**
 * "Device limit": Unlimited, or Up to N. A user's limit also offers
 * "Default (N)", which follows the panel's. Typing a count picks "Up to".
 */
export function DeviceLimitField({
  value,
  onChange,
  offerDefault,
}: {
  value: DeviceLimitDraft;
  onChange: (next: DeviceLimitDraft) => void;
  offerDefault?: boolean;
}) {
  const name = useId();
  const pick = (mode: DeviceLimitDraft['mode']) => () => onChange({ ...value, mode });
  const limited = value.mode === 'limited';
  return (
    <fieldset>
      <legend>Device limit</legend>
      <div class="opt wrap">
        {offerDefault && (
          <DefaultRadio name={name} checked={value.mode === 'default'} onPick={pick('default')} />
        )}
        <Radio name={name} checked={value.mode === 'unlimited'} onPick={pick('unlimited')}>
          Unlimited
        </Radio>
        <span class="opt-pair">
          <Radio name={name} checked={limited} onPick={pick('limited')}>
            Up to
          </Radio>
          <input
            class="input count"
            type="text"
            inputMode="numeric"
            aria-label="Number of devices"
            pattern={limited ? COUNT_PATTERN : ANY}
            required={limited}
            value={value.count}
            onInput={(event) => onChange({ mode: 'limited', count: event.currentTarget.value })}
          />
        </span>
      </div>
    </fieldset>
  );
}
