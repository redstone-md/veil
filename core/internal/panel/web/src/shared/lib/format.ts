const UNITS = ['B', 'KB', 'MB', 'GB', 'TB'] as const;
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const MINUTE = 60;
const HOUR = 3600;
const DAY = 86400;
/** Dates near now that are worth a caption ("in 3 days"). */
const SOON_DAYS = 7;

/** A figure and its unit, for layouts that set them apart ("41.2" + "GB"). */
export type Parts = { value: string; unit: string };

/**
 * Decimal sizes: one decimal under 100, whole numbers above, two decimals for
 * TB. Zero reads "0 GB", the panel's everyday unit.
 */
export function bytesParts(n: number): Parts {
  if (n === 0) return { value: '0', unit: 'GB' };
  let value = n;
  let unit = 0;
  while (value >= 1000 && unit < UNITS.length - 1) {
    value /= 1000;
    unit++;
  }
  const digits = unit === 0 ? 0 : UNITS[unit] === 'TB' ? 2 : value < 100 ? 1 : 0;
  return { value: value.toFixed(digits), unit: UNITS[unit] ?? 'B' };
}

export function formatBytes(n: number): string {
  const { value, unit } = bytesParts(n);
  return `${value} ${unit}`;
}

/** A limit the operator set, without trailing zeros ("10 GB", "1 TB"). */
export function formatLimit(n: number): string {
  const { value, unit } = bytesParts(n);
  return `${value.replace(/\.0+$/, '')} ${unit}`;
}

/** Throughput in bytes per second, always MB/s with two decimals. */
export function rateParts(bps: number): Parts {
  return { value: (bps / 1e6).toFixed(2), unit: 'MB/s' };
}

export function formatRate(bps: number): string {
  const { value, unit } = rateParts(bps);
  return `${value} ${unit}`;
}

/** A UTC date: "12 Dec 2026". */
export function formatDate(unix: number): string {
  const d = new Date(unix * 1000);
  return `${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]} ${d.getUTCFullYear()}`;
}

/** A UTC time of day: "14:02 UTC". */
export function formatClock(unix: number): string {
  const d = new Date(unix * 1000);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())} UTC`;
}

/** The full name of the UTC month, the one the panel counts usage in. */
export function monthName(unix: number): string {
  return new Date(unix * 1000).toLocaleString('en-US', { month: 'long', timeZone: 'UTC' });
}

/** Relative time within the last day, "Yesterday", then a UTC date. Both arguments are unix seconds. */
export function formatAgo(unix: number, now: number): string {
  const diff = now - unix;
  if (diff < MINUTE) return 'Just now';
  if (diff < HOUR) return `${Math.floor(diff / MINUTE)} min ago`;
  if (diff < DAY) return `${Math.floor(diff / HOUR)} h ago`;
  if (Math.floor(unix / DAY) === Math.floor(now / DAY) - 1) return 'Yesterday';
  return formatDate(unix);
}

/**
 * A length of time in whole units: "3 s", "5 min", "23 h", "3 days". Hours
 * run up to two days, so a 24-hour join token never reads "1 day".
 */
export function formatSpan(seconds: number): string {
  if (seconds < MINUTE) return `${Math.floor(seconds)} s`;
  if (seconds < HOUR) return `${Math.floor(seconds / MINUTE)} min`;
  if (seconds < 2 * DAY) return `${Math.floor(seconds / HOUR)} h`;
  return `${Math.floor(seconds / DAY)} days`;
}

export type DateNote = { text: string; tone: 'warn' | 'bad' };

/**
 * The caption under an expiry date, counted in UTC calendar days: "in 3 days"
 * (warn) within a week, "yesterday" or "4 days ago" (bad) once passed, none otherwise.
 */
export function expiryNote(expires: number, now: number): DateNote | undefined {
  const days = Math.floor(expires / DAY) - Math.floor(now / DAY);
  if (expires <= now) {
    const text = days === 0 ? 'today' : days === -1 ? 'yesterday' : `${-days} days ago`;
    return { text, tone: 'bad' };
  }
  if (days > SOON_DAYS) return undefined;
  const text = days === 0 ? 'today' : days === 1 ? 'tomorrow' : `in ${days} days`;
  return { text, tone: 'warn' };
}

const LINK_SCHEME = 'veil://';

/** `veil://` plus the first and last four characters of the payload. */
export function shortenLink(link: string): string {
  const payload = link.startsWith(LINK_SCHEME) ? link.slice(LINK_SCHEME.length) : link;
  if (payload.length <= 8) return LINK_SCHEME + payload;
  return `${LINK_SCHEME}${payload.slice(0, 4)}…${payload.slice(-4)}`;
}

/** The first eight and the last four characters of a join token. */
export function shortenToken(token: string): string {
  return token.length <= 12 ? token : `${token.slice(0, 8)}…${token.slice(-4)}`;
}

/** A count and its noun, singular for one: "1 user", "3 users". */
export function plural(n: number, one: string, many = `${one}s`): string {
  return `${n.toLocaleString('en-US')} ${n === 1 ? one : many}`;
}
