// Reads a veil:// share link out of whatever the user brought in: a
// deep link, the clipboard or a scanned QR code. Pure, so it runs under
// `npm test` without React Native.
//
// The link is veil://<base64url JSON ClientConfig> (core/internal/sharelink).

// The first veil:// link in the text: a message copied whole still imports.
const LINK = /veil:\/\/(\S+)/;

// Admin panels before v0.2.1 issued veil://<transport>?addr=… links,
// which no client parses.
const OLD_FORMAT = /^[a-z]+\?/i;

/**
 * Returns { link, address } (the link to store as the profile's config
 * and the first server's host:port), or { error } with text for the user.
 */
export function parseShareLink(text) {
  const match = LINK.exec(text);
  if (!match) return { error: "No veil:// link found." };
  const [link, body] = match;
  if (OLD_FORMAT.test(body)) {
    return { error: "This link is in an old format Veil cannot read. Issue a new link in the admin panel." };
  }
  const config = decodeConfig(body);
  if (!config) return { error: "This link is incomplete or damaged. Copy the whole link again." };
  const error = configError(config);
  return error ? { error } : { link, address: field(field(config, "Servers")[0], "Addr") };
}

// The ClientConfig a link body carries, or undefined when the body is
// not base64url (RFC 4648 §5, unpadded, as core encodes it) of a JSON object.
function decodeConfig(body) {
  const base64 = body.replace(/-/g, "+").replace(/_/g, "/");
  try {
    const config = JSON.parse(atob(base64.padEnd(Math.ceil(base64.length / 4) * 4, "=")));
    return config !== null && typeof config === "object" ? config : undefined;
  } catch {
    return undefined;
  }
}

// What core's ClientConfig.Validate would refuse, in its words for a
// user. The key must be inline: a phone has no key file for a path to name.
function configError(config) {
  const servers = field(config, "Servers");
  if (!Array.isArray(servers) || servers.length === 0 || !servers.every((s) => field(s, "Type") && field(s, "Addr"))) {
    return "This link has no server address. Issue a new link in the admin panel.";
  }
  if (!field(config, "ServerStaticKeyB64")) return "This link has no server key. Issue a new link in the admin panel.";
  if (!field(config, "StaticKeyInlineB64")) return "This link has no private key. Issue a new link in the admin panel.";
  return undefined;
}

// Reads a ClientConfig field the way Go's encoding/json matches it:
// by name, ignoring case.
function field(object, name) {
  if (object === null || typeof object !== "object") return undefined;
  const key = Object.keys(object).find((k) => k.toLowerCase() === name.toLowerCase());
  return key === undefined ? undefined : object[key];
}
