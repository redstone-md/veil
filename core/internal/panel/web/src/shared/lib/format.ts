import { i18n, intlLocale, language } from '@/shared/i18n';

const UNITS = ['b', 'kb', 'mb', 'gb', 'tb'] as const;
const MINUTE = 60;
const HOUR = 3600;
const DAY = 86400;
/** Dates near now that are worth a caption ("in 3 days"). */
const SOON_DAYS = 7;

/** A figure and its unit, for layouts that set them apart ("41.2" + "GB"). */
export type Parts = { value: string; unit: string };

/** A number in the active language, with `digits` decimals when given. */
export function formatNumber(n: number, digits?: number): string {
  return new Intl.NumberFormat(intlLocale(), {
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  }).format(n);
}

function unit(name: (typeof UNITS)[number]): string {
  return i18n.t(`common:units.${name}`);
}

/** Size in bytes as a figure, its decimals and the unit's index. */
function scaleBytes(n: number): { value: number; digits: number; index: number } {
  let value = n;
  let index = 0;
  while (value >= 1000 && index < UNITS.length - 1) {
    value /= 1000;
    index++;
  }
  const digits = index === 0 ? 0 : UNITS[index] === 'tb' ? 2 : value < 100 ? 1 : 0;
  return { value, digits, index };
}

/** The active language's decimal mark ("." or ","). */
export function decimalMark(): string {
  return (
    new Intl.NumberFormat(intlLocale()).formatToParts(1.5).find((p) => p.type === 'decimal')
      ?.value ?? '.'
  );
}

/** A size as a number in its unit with the digits to show, for figures that animate. */
export function bytesFigure(n: number): { value: number; digits: number; unit: string } {
  if (n === 0) return { value: 0, digits: 0, unit: unit('gb') };
  const { value, digits, index } = scaleBytes(n);
  return { value: Number(value.toFixed(digits)), digits, unit: unit(UNITS[index] ?? 'b') };
}

/**
 * Decimal sizes: one decimal under 100, whole numbers above, two decimals for
 * TB. Zero reads "0 GB", the panel's everyday unit.
 */
export function bytesParts(n: number): Parts {
  if (n === 0) return { value: formatNumber(0), unit: unit('gb') };
  const { value, digits, index } = scaleBytes(n);
  return { value: formatNumber(value, digits), unit: unit(UNITS[index] ?? 'b') };
}

export function formatBytes(n: number): string {
  const { value, unit } = bytesParts(n);
  return `${value} ${unit}`;
}

/** A limit the operator set, without an all-zero fraction ("10 GB", "1 TB", "1.50 TB"). */
export function formatLimit(n: number): string {
  if (n === 0) return formatBytes(0);
  const { value, digits, index } = scaleBytes(n);
  const whole = Number(value.toFixed(digits)) % 1 === 0;
  return `${formatNumber(value, whole ? 0 : digits)} ${unit(UNITS[index] ?? 'b')}`;
}

/** Throughput in bytes per second, always MB/s with two decimals. */
export function rateParts(bps: number): Parts {
  return { value: formatNumber(bps / 1e6, 2), unit: unit('mb') + i18n.t('common:units.perSecond') };
}

export function formatRate(bps: number): string {
  const { value, unit } = rateParts(bps);
  return `${value} ${unit}`;
}

/** A UTC day with a short month name, and the year when asked. */
function shortDay(unix: number, year: boolean): string {
  const options: Intl.DateTimeFormatOptions = {
    day: 'numeric',
    month: 'short',
    year: year ? 'numeric' : undefined,
    timeZone: 'UTC',
  };
  const date = new Date(unix * 1000);
  if (language() !== 'en') return new Intl.DateTimeFormat(intlLocale(), options).format(date);
  // British English abbreviates September as "Sept"; the console keeps the
  // three-letter names in its day-month-year order.
  const parts = new Intl.DateTimeFormat('en-US', options).formatToParts(date);
  const part = (type: Intl.DateTimeFormatPartTypes) => parts.find((p) => p.type === type)?.value;
  return [part('day'), part('month'), part('year')].filter(Boolean).join(' ');
}

/** A UTC date: "12 Dec 2026". */
export function formatDate(unix: number): string {
  return shortDay(unix, true);
}

/** A UTC day without the year: "12 Dec". */
export function formatDayMonth(unix: number): string {
  return shortDay(unix, false);
}

/** A UTC time of day: "14:02 UTC". */
export function formatClock(unix: number): string {
  const d = new Date(unix * 1000);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getUTCHours())}:${pad(d.getUTCMinutes())} UTC`;
}

/** The full name of the UTC month, the one the panel counts usage in. */
export function monthName(unix: number): string {
  return new Intl.DateTimeFormat(intlLocale(), { month: 'long', timeZone: 'UTC' }).format(
    new Date(unix * 1000),
  );
}

/** Relative time within the last day, "Yesterday", then a UTC date. Both arguments are unix seconds. */
export function formatAgo(unix: number, now: number): string {
  const diff = now - unix;
  if (diff < MINUTE) return i18n.t('common:time.justNow');
  if (diff < HOUR) return i18n.t('common:time.minutesAgo', { count: Math.floor(diff / MINUTE) });
  if (diff < DAY) return i18n.t('common:time.hoursAgo', { count: Math.floor(diff / HOUR) });
  if (Math.floor(unix / DAY) === Math.floor(now / DAY) - 1) return i18n.t('common:time.yesterday');
  return formatDate(unix);
}

/**
 * A length of time in whole units: "3 s", "5 min", "23 h", "3 days". Hours
 * run up to two days, so a 24-hour join token never reads "1 day".
 */
export function formatSpan(seconds: number): string {
  if (seconds < MINUTE) return i18n.t('common:span.seconds', { count: Math.floor(seconds) });
  if (seconds < HOUR) return i18n.t('common:span.minutes', { count: Math.floor(seconds / MINUTE) });
  if (seconds < 2 * DAY) return i18n.t('common:span.hours', { count: Math.floor(seconds / HOUR) });
  return i18n.t('common:span.days', { count: Math.floor(seconds / DAY) });
}

export type DateNote = { text: string; tone: 'warn' | 'bad' };

/**
 * The caption under an expiry date, counted in UTC calendar days: "in 3 days"
 * (warn) within a week, "yesterday" or "4 days ago" (bad) once passed, none otherwise.
 */
export function expiryNote(expires: number, now: number): DateNote | undefined {
  const days = Math.floor(expires / DAY) - Math.floor(now / DAY);
  if (expires <= now) {
    const text =
      days === 0
        ? i18n.t('common:expiry.today')
        : days === -1
          ? i18n.t('common:expiry.yesterday')
          : i18n.t('common:expiry.daysAgo', { count: -days });
    return { text, tone: 'bad' };
  }
  if (days > SOON_DAYS) return undefined;
  const text =
    days === 0
      ? i18n.t('common:expiry.today')
      : days === 1
        ? i18n.t('common:expiry.tomorrow')
        : i18n.t('common:expiry.inDays', { count: days });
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
