// How the user's devices are listed: order and last-seen text. Pure,
// so it runs under `npm test`.

/** This device first, then the most recently seen. */
export const sortDevices = (list) => [...list].sort((a, b) => b.current - a.current || b.last_seen - a.last_seen);

const DAY = 86400;

/** When a device was last seen (unix seconds), in days; "" when unknown. */
export function lastSeen(seconds, nowMs) {
  if (!seconds) return "";
  const days = Math.floor((nowMs / 1000 - seconds) / DAY);
  if (days < 1) return "Seen today";
  if (days < 2) return "Seen yesterday";
  if (days < 30) return `Seen ${days} days ago`;
  const months = Math.floor(days / 30);
  return months === 1 ? "Seen a month ago" : `Seen ${months} months ago`;
}
