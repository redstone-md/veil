// Traffic shaping (mimicry) and cover traffic (decoy) are the user's
// own settings. Core takes them through veil_set_traffic_options, over
// whatever the profile says. Twin of clients/desktop/src/traffic.js;
// keep the two in step.

// Settings choice → core mimicry profile (core/internal/dpi/mimicry).
// Anything else, "" included, is off.
const MIMICRY_PROFILES = { browse: "browse", video: "video", msg: "messaging" };

/** The veil_set_traffic_options payload for settings.mimicry and settings.decoy. */
export function trafficOptions({ mimicry, decoy }) {
  return { mimicry: MIMICRY_PROFILES[mimicry] ?? "", decoy: !!decoy };
}

// Version of the stored settings. Before 2, mimicry and decoy were saved
// but never reached core.
export const SETTINGS_VERSION = 2;

/**
 * Stored settings brought to SETTINGS_VERSION: ones from before it start
 * with mimicry and decoy off, once; a choice made since then stands.
 */
export function migrateSettings(stored) {
  if ((stored.version ?? 1) >= SETTINGS_VERSION) return stored;
  return { ...stored, mimicry: "", decoy: false, version: SETTINGS_VERSION };
}
