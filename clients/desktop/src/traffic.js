// Traffic shaping (mimicry) and cover traffic (decoy) are the user's
// own settings, written into the profile on its way to core. Twin of
// clients/mobile/src/traffic.js; keep the two in step.

const SCHEME = "veil://";

// Settings choice → core mimicry profile (core/internal/dpi/mimicry).
// Anything else, "" included, is off.
const MIMICRY_PROFILES = { browse: "browse", video: "video", msg: "messaging" };

/**
 * configText with settings.mimicry and settings.decoy written in, in the
 * form it came: a veil:// link stays a link, JSON stays JSON. Core's
 * ClientConfig has no json tags, so the keys are its Go field names.
 * A YAML profile is hand-written and comes back as it is, with its own
 * mimicry and decoy.
 */
export function withTrafficSettings(configText, { mimicry, decoy }) {
  const isLink = configText.startsWith(SCHEME);
  if (!isLink && !configText.startsWith("{")) return configText;
  const cfg = isLink ? decodeShareLink(configText) : JSON.parse(configText);
  cfg.Mimicry = MIMICRY_PROFILES[mimicry] ?? "";
  cfg.Decoy = { ...cfg.Decoy, Enabled: !!decoy };
  return isLink ? encodeShareLink(cfg) : JSON.stringify(cfg);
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

// veil://<base64url-no-pad of UTF-8 JSON> (core/internal/sharelink).
export function decodeShareLink(link) {
  const b64 = link.slice(SCHEME.length).replace(/-/g, "+").replace(/_/g, "/");
  // Padded: not every atob (Hermes) takes base64 without it.
  const bytes = atob(b64.padEnd(Math.ceil(b64.length / 4) * 4, "="));
  const utf8 = Array.from(bytes, (c) => "%" + c.charCodeAt(0).toString(16).padStart(2, "0")).join("");
  return JSON.parse(decodeURIComponent(utf8));
}

function encodeShareLink(cfg) {
  const bytes = encodeURIComponent(JSON.stringify(cfg))
    .replace(/%([0-9A-F]{2})/g, (_, hex) => String.fromCharCode(parseInt(hex, 16)));
  return SCHEME + btoa(bytes).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}
