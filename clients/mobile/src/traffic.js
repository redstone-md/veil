// Traffic shaping (mimicry) and cover traffic (decoy) are the user's
// own settings. They reach core as stored, through
// veil_set_traffic_options, which maps and checks the values. What is
// left here is the one-time reset of settings saved before they did.
// Twin of clients/desktop/src/traffic.js; keep the two in step.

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
