// What core's session events about the subscription change in the
// store, and how the user's devices are listed. Pure, so it runs under
// `npm test`.

import { groupsOf, nodesOf } from "./profiles.js";

// Core's event types handled here (veil.h VEIL_EVENT_*).
const CONNECTED = 1;
export const DEVICE_LIMIT = 7;
export const PROFILE_UPDATE = 8;
export const NO_NODES = 9;

/**
 * The store patch for core event e, or null when it changes nothing
 * here. profileId and group are the profile and group ("" for Auto)
 * the session started with; now stamps a new session. A Connected
 * without a remote is the TUN host's own, sent once its adapter is up:
 * it only ends "connecting", so it never undoes a device limit core
 * reported first (core's own always names the remote).
 */
export function sessionEventPatch(s, e, { profileId, group = "", now }) {
  switch (e.type) {
    case CONNECTED:
      if (!e.remote && s.status !== "connecting") return null;
      return { status: "connected", startedAt: now, noNodes: null };
    case DEVICE_LIMIT:
      return { status: "device_limit", startedAt: 0 };
    case PROFILE_UPDATE:
      return s.profiles.some((p) => p.id === profileId) ? { profiles: profileUpdated(s.profiles, profileId, e.message) } : null;
    // "0": servers are back; "1", or "" from an older core: none.
    case NO_NODES:
      return { noNodes: e.message === "0" ? null : { group } };
    default:
      return null;
  }
}

/**
 * Whether a TUN session's capture is lifted after core event e: the
 * device limit lifts it, so the computer stays online while the session
 * only lists and removes devices, and only core's own Connected (it
 * names the remote) restores it, since it means the device is admitted.
 */
export function captureLifted(lifted, e) {
  if (e.type === DEVICE_LIMIT) return true;
  if (e.type === CONNECTED && e.remote) return false;
  return lifted;
}

/**
 * profiles with profile id's config replaced by link, the panel's new
 * one. Its name stays, and so do its group and pinned node while the
 * link still has them; otherwise they go back to Auto.
 */
export function profileUpdated(profiles, id, link) {
  return profiles.map((p) => {
    if (p.id !== id) return p;
    const group = groupsOf(link).some((g) => g.id === p.group) ? p.group : "";
    const pinnedNode = nodesOf(link).some((n) => n.id && n.id === p.pinnedNode) ? p.pinnedNode : "";
    return { ...p, config: link, group, pinnedNode };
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
