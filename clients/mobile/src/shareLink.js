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
// A subscription's link names its Nodes, each with its own servers and
// key; an older one names the Servers and key of one.
const SERVER_FIELDS = ["Servers", "Nodes", "ServerStaticKeyB64", "StaticKeyInlineB64"];

const reissue = (problem) => `${problem} Issue a new link in the admin panel.`;

/**
 * Returns { link, addresses } (the link to store as the profile's
 * config, holding only what core reads from it, and every node's
 * servers' host:port), or { error } with text for the user.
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
  const addresses = linkNodes(shared).flatMap((n) => field(n, "Servers").map((s) => field(s, "Addr")));
  return { link: encodeConfig(shared), addresses };
}

/** The first server's host:port in a profile's link, "" if it holds none. */
export const serverAddress = (config) => parseShareLink(config).addresses?.[0] ?? "";

/**
 * The nodes a profile's link names, as { id, name, groups, servers:
 * [{ type, addr }] }, groups being the names of the user's groups the
 * node is in; [] when its config is no valid link. An older link is one
 * node without an ID or group.
 */
export function nodesOf(config) {
  if (!parseShareLink(config).link) return [];
  return linkNodes(decodeConfig(LINK.exec(config)[1])).map((n) => ({
    id: field(n, "ID") || "",
    name: field(n, "Name") || "",
    groups: groupsOfNode(n),
    servers: field(n, "Servers").map((s) => ({ type: field(s, "Type"), addr: field(s, "Addr") })),
  }));
}

/** The server groups a link's nodes belong to, each once, in link order (core takes the name). */
export const groupsOf = (config) => [...new Set(nodesOf(config).flatMap((n) => n.groups))];

// A link node's group names: Groups, or the one Group of a link from
// before nodes could be in several groups.
function groupsOfNode(n) {
  const groups = field(n, "Groups");
  if (Array.isArray(groups) && groups.length > 0) return groups;
  return field(n, "Group") ? [field(n, "Group")] : [];
}

/** The group a pinned node goes with: the chosen one when it is in it, else its first. */
export const pinnedGroup = (node, group) => (node.groups.includes(group) ? group : node.groups[0] || "");

/**
 * The group and pinned node to ask core for, from a profile ({ config,
 * group, pinnedNode }): each only while its link still has it, else ""
 * (Auto). A pinned node goes with its own group, so core never gets a
 * node outside the chosen group.
 */
export function nodeChoice({ config, group = "", pinnedNode = "" }) {
  const nodes = nodesOf(config);
  const pinned = pinnedNode && nodes.find((n) => n.id === pinnedNode);
  if (pinned) return { group: pinnedGroup(pinned, group), node: pinned.id };
  return { group: nodes.some((n) => group && n.groups.includes(group)) ? group : "", node: "" };
}

/**
 * What choosing group changes in a profile ({ config, pinnedNode }): the
 * group, and the pinned node, kept only while it is one of that group's
 * nodes in the link.
 */
export function withGroup({ config, pinnedNode = "" }, group) {
  const pinned = nodesOf(config).find((n) => n.id === pinnedNode);
  return { group, pinnedNode: pinned?.groups.includes(group) ? pinnedNode : "" };
}

/**
 * The transports a profile offers, each once, in link order (core's
 * names): those of the nodes its group and pinned node leave.
 */
export function transportsOf(profile) {
  const { group, node } = nodeChoice(profile);
  const nodes = nodesOf(profile.config).filter((n) => (node ? n.id === node : !group || n.groups.includes(group)));
  return [...new Set(nodes.flatMap((n) => n.servers.map((s) => s.type)))];
}

/**
 * The transport to ask core for: the user's choice when the profile
 * offers it, else "" (core races every endpoint). Core refuses a
 * transport the nodes it may dial lack, so a choice made for another
 * server or group never reaches it.
 */
export const chosenTransport = (choice, profile) => (choice && transportsOf(profile).includes(choice) ? choice : "");

// A link's nodes as it carries them: its Nodes, or for an older link
// one node of its top-level Servers and key.
const linkNodes = (config) =>
  (hasNodes(config) ? field(config, "Nodes") : [{ Servers: field(config, "Servers"), ServerStaticKeyB64: field(config, "ServerStaticKeyB64") }]);

const hasNodes = (config) => Array.isArray(field(config, "Nodes")) && field(config, "Nodes").length > 0;

const hasServers = (servers) => Array.isArray(servers) && servers.length > 0;

// What core's ClientConfig.Validate would refuse. The key must be
// inline: a link never names a key file.
function configError(shared) {
  if (hasNodes(shared) && (hasServers(shared.Servers) || shared.ServerStaticKeyB64)) {
    return "This link is damaged: it names both nodes and servers.";
  }
  const nodes = linkNodes(shared);
  if (!nodes.every((n) => isObject(n) && hasServers(field(n, "Servers")) && field(n, "Servers").every((s) => field(s, "Type") && field(s, "Addr")))) {
    return "This link has no server address.";
  }
  if (!nodes.every((n) => field(n, "ServerStaticKeyB64"))) return "This link has no server key.";
  if (!shared.StaticKeyInlineB64) return "This link has no private key.";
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
