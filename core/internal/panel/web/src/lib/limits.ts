// The quota, device limit and expiry fields of the user dialogs, between what
// the operator types and what the API stores (bytes, a count, unix seconds).

const GB = 1e9;
/**
 * Decimal gigabytes, for the quota field's pattern too. Under a million GB,
 * so the bytes stay a safe integer: a longer figure would round, or reach
 * Infinity, which JSON sends as null, "No limit".
 */
export const GB_PATTERN = String.raw`\d{1,6}(?:[.,]\d{1,9})?`;
const DECIMAL = new RegExp(`^${GB_PATTERN}$`);
/** A device count from 1 up; "Unlimited" is its own choice, not a 0 typed in. */
export const COUNT_PATTERN = String.raw`0*[1-9]\d{0,3}`;
const COUNT = new RegExp(`^${COUNT_PATTERN}$`);
const ISO_DAY = /^(\d{4})-(\d{2})-(\d{2})$/;

/** Decimal gigabytes ("50", "1,5") as whole bytes; undefined unless GB_PATTERN matches. */
export function parseGigabytes(text: string): number | undefined {
  const trimmed = text.trim();
  if (!DECIMAL.test(trimmed)) return undefined;
  // Whole bytes: the API decodes the quota into an int64.
  return Math.round(Number(trimmed.replace(',', '.')) * GB);
}

/** A typed device count as a number; undefined unless COUNT_PATTERN matches. */
export function parseCount(text: string): number | undefined {
  const trimmed = text.trim();
  return COUNT.test(trimmed) ? Number(trimmed) : undefined;
}

/** A quota in bytes as the gigabytes the field shows ("100", "0.3"). */
export function gigabytesOf(bytes: number): string {
  return String(bytes / GB);
}

/** The last second of a date input's day ("2026-12-12") in UTC, as unix seconds. */
export function endOfDay(day: string): number | undefined {
  const parts = ISO_DAY.exec(day);
  if (!parts) return undefined;
  const [, y, m, d] = parts.map(Number);
  if (y === undefined || m === undefined || d === undefined) return undefined;
  return Date.UTC(y, m - 1, d, 23, 59, 59) / 1000;
}

/** The UTC day of a unix time, in a date input's format. */
export function dayOf(unix: number): string {
  return new Date(unix * 1000).toISOString().slice(0, 10);
}
