// The user's devices as the connected node lists them, and the panel's
// profile updates, as on desktop (clients/desktop/src/devices.js).
// Pure, so it runs under `npm test` without React Native.

import { nodeChoice, parseShareLink } from "./shareLink.js";

/**
 * What link, the panel's new one (core's ProfileUpdate), changes in a
 * profile: its config, and its group and pinned node, kept while the
 * link still has them and otherwise back to Auto. null for a link that
 * does not parse. The link carries the user's key: it goes into the
 * profile and nowhere else.
 */
export function profileUpdate(profile, link) {
  const config = parseShareLink(link).link;
  if (!config) return null;
  const { group, node } = nodeChoice({ ...profile, config });
  return { config, group, pinnedNode: node };
}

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
