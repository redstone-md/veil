// Reads a veil:// share link out of whatever the user brought in: a
// deep link, the clipboard or a scanned QR code. Pure, so it runs under
// `npm test` without React Native.
//
// The link is veil://<base64url JSON ClientConfig> (core/internal/sharelink).
// libveil has no call that only validates, so the checks below mirror
// core's: sharelink.Decode keeps the server fields and the inline key,
// ClientConfig.Validate requires them.

// The first veil:// link in the text, so a message copied whole still
// imports: the base64url body, or an old link's transport and query.
const LINK = /veil:\/\/([\w-]+(?:\?\S*)?)/;

// Admin panels before v0.2.1 issued veil://<transport>?addr=… links,
// which no client parses. The text is core's (sharelink.ErrOldFormat).
const OLD_FORMAT = /^[a-z]+\?/i;
const OLD_FORMAT_ERROR = "This is an old-format link; ask for a new one.";

// The fields a link carries (sharelink.serverOnly); core drops the rest.
const SERVER_FIELDS = ["Servers", "ServerStaticKeyB64", "StaticKeyInlineB64"];

const reissue = (problem) => `${problem} Issue a new link in the admin panel.`;

/**
 * Returns { link, addresses } (the link to store as the profile's
 * config, holding only what core reads from it, and every server's
 * host:port), or { error } with text for the user.
 */
export function parseShareLink(text) {
  const match = LINK.exec(text);
  if (!match) return { error: "No veil:// link found." };
  if (OLD_FORMAT.test(match[1])) return { error: OLD_FORMAT_ERROR };

  const config = decodeConfig(match[1]);
  if (!config) return { error: "This link is incomplete or damaged. Copy the whole link again." };
  // Go matches keys ignoring case, so a repeated key would let the
  // prompt show one server while core dials another.
  if (hasCaseCollision(config)) return { error: reissue("This link is damaged: it names a field twice.") };

  const shared = Object.fromEntries(SERVER_FIELDS.map((name) => [name, field(config, name)]));
  const error = configError(shared);
  if (error) return { error: reissue(error) };
  return { link: encodeConfig(shared), addresses: shared.Servers.map((s) => field(s, "Addr")) };
}

/** The first server's host:port in a profile's link, "" if it holds none. */
export const serverAddress = (config) => parseShareLink(config).addresses?.[0] ?? "";

/** The transports a profile's link offers, each once, in link order (core's names). */
export function transportsOf(config) {
  if (!parseShareLink(config).link) return [];
  const servers = field(decodeConfig(LINK.exec(config)[1]), "Servers");
  return [...new Set(servers.map((s) => field(s, "Type")))];
}

/**
 * The transport to ask core for: the user's choice when this profile
 * offers it, else "" (core races every endpoint). Core refuses a
 * transport the profile lacks, so a choice made for another server
 * never reaches it.
 */
export const chosenTransport = (choice, config) => (choice && transportsOf(config).includes(choice) ? choice : "");

// What core's ClientConfig.Validate would refuse. The key must be
// inline: a link never names a key file.
function configError({ Servers, ServerStaticKeyB64, StaticKeyInlineB64 }) {
  if (!Array.isArray(Servers) || Servers.length === 0 || !Servers.every((s) => field(s, "Type") && field(s, "Addr"))) {
    return "This link has no server address.";
  }
  if (!ServerStaticKeyB64) return "This link has no server key.";
  if (!StaticKeyInlineB64) return "This link has no private key.";
  return undefined;
}

// The ClientConfig a link body carries, or undefined when the body is
// not base64url (RFC 4648 §5, unpadded, as core encodes it) of a JSON
// object. atob yields the UTF-8 bytes one per character, and
// encodeConfig writes them back unchanged.
function decodeConfig(body) {
  const base64 = body.replace(/-/g, "+").replace(/_/g, "/");
  try {
    const config = JSON.parse(atob(base64.padEnd(Math.ceil(base64.length / 4) * 4, "=")));
    return isObject(config) ? config : undefined;
  } catch {
    return undefined;
  }
}

function encodeConfig(config) {
  return `veil://${btoa(JSON.stringify(config)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "")}`;
}

function hasCaseCollision(value) {
  if (Array.isArray(value)) return value.some(hasCaseCollision);
  if (!isObject(value)) return false;
  const keys = Object.keys(value);
  return new Set(keys.map((k) => k.toLowerCase())).size !== keys.length || keys.some((k) => hasCaseCollision(value[k]));
}

// Reads a field the way Go's encoding/json matches it: by name,
// ignoring case (keys are known not to collide).
function field(object, name) {
  if (!isObject(object)) return undefined;
  const key = Object.keys(object).find((k) => k.toLowerCase() === name.toLowerCase());
  return key === undefined ? undefined : object[key];
}

function isObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}
