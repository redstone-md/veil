// The user's devices as the connected node lists them, and the panel's
// profile updates, as on desktop (clients/desktop/src/devices.js).
// Pure, so it runs under `npm test` without React Native.

import { groupsOf, nodesOf, parseShareLink } from "./shareLink.js";

/**
 * profiles with profile id's config replaced by link, the panel's new
 * one (core's ProfileUpdate). Its name stays, and so do its group and
 * pinned node while the link still has them; otherwise they go back to
 * Auto. A link that does not parse, or a profile deleted since, leaves
 * profiles as they are. The link carries the user's key: it goes into
 * the profile and nowhere else.
 */
export function profileUpdated(profiles, id, link) {
  const parsed = parseShareLink(link).link;
  if (!parsed || !profiles.some((p) => p.id === id)) return profiles;
  return profiles.map((p) => {
    if (p.id !== id) return p;
    const group = groupsOf(parsed).includes(p.group) ? p.group : "";
    const pinnedNode = nodesOf(parsed).some((n) => n.id && n.id === p.pinnedNode) ? p.pinnedNode : "";
    return { ...p, config: parsed, group, pinnedNode };
  });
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
