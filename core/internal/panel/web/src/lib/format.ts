const UNITS = ['B', 'KB', 'MB', 'GB', 'TB'] as const;
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
const MINUTE = 60;
const HOUR = 3600;
const DAY = 86400;

/** Decimal sizes: one decimal under 100, whole numbers above, two decimals for TB. */
export function formatBytes(n: number): string {
  let value = n;
  let unit = 0;
  while (value >= 1000 && unit < UNITS.length - 1) {
    value /= 1000;
    unit++;
  }
  const digits = unit === 0 ? 0 : UNITS[unit] === 'TB' ? 2 : value < 100 ? 1 : 0;
  return `${value.toFixed(digits)} ${UNITS[unit]}`;
}

/** Throughput in bytes per second, always MB/s with two decimals. */
export function formatRate(bps: number): string {
  return `${(bps / 1e6).toFixed(2)} MB/s`;
}

function formatDate(unix: number): string {
  const d = new Date(unix * 1000);
  return `${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]} ${d.getUTCFullYear()}`;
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

const LINK_SCHEME = 'veil://';

/** `veil://` plus the first and last four characters of the payload. */
export function shortenLink(link: string): string {
  const payload = link.startsWith(LINK_SCHEME) ? link.slice(LINK_SCHEME.length) : link;
  if (payload.length <= 8) return LINK_SCHEME + payload;
  return `${LINK_SCHEME}${payload.slice(0, 4)}…${payload.slice(-4)}`;
}
