// What the app shows about a saved server, read from its config: a
// veil:// share link (base64url JSON ClientConfig) or a client.yaml.
// Pure, so it runs under `npm test`.

// Core's transport names (config.TransportType) as the user reads them,
// as on mobile (clients/mobile/src/tunnelStatus.js).
const TRANSPORT_LABELS = { quic: "QUIC", wss: "WebSocket", reality: "Reality", masque: "MASQUE" };

/** A transport name for the user; one core adds later shows as sent. */
export const transportLabel = (transport) => TRANSPORT_LABELS[transport] ?? transport;

/**
 * The nodes a config names, as { id, name, groups, servers: [{ type, addr }] },
 * groups being the names of the user's groups the node is in. A link from
 * before groups, with top-level servers, is one node without an ID or group. A client.yaml is read as one node holding every
 * server it names: groups and pins come from veil:// links only.
 */
export function nodesOf(config) {
  if (!config) return [];
  if (config.startsWith("veil://")) {
    try {
      const link = decodeShareLink(config);
      const nodes = field(link, "nodes") || [{ servers: field(link, "servers") }];
      return nodes.map((n) => ({
        id: field(n, "id") || "", name: field(n, "name") || "", groups: groupsOfNode(n),
        servers: (field(n, "servers") || []).map((s) => ({ type: field(s, "type"), addr: field(s, "addr") || "" })),
      }));
    } catch {
      return [];
    }
  }
  const addrs = [...config.matchAll(/addr:\s*([^\s\n]+)/g)].map((m) => m[1].replace(/['"]/g, ""));
  const types = [...config.matchAll(/type:\s*["']?(\w+)/g)].map((m) => m[1]);
  return [{ id: "", name: "", groups: [], servers: types.map((type, i) => ({ type, addr: addrs[i] || "" })) }];
}

/** Every node's servers, in link order. */
const servers = (config) => nodesOf(config).flatMap((n) => n.servers);

/** The server groups a link's nodes belong to, each once, in link order; id is what core takes. */
export function groupsOf(config) {
  return [...new Set(nodesOf(config).flatMap((n) => n.groups))].map((name) => ({ id: name, name }));
}

// A link node's group names: Groups, or the one Group of a link from
// before nodes could be in several groups.
function groupsOfNode(n) {
  const groups = field(n, "groups");
  if (Array.isArray(groups) && groups.length > 0) return groups;
  return field(n, "group") ? [field(n, "group")] : [];
}

/** The group a pinned node goes with: the chosen one when it is in it, else its first. */
const pinnedGroup = (node, group) => (node.groups.includes(group) ? group : node.groups[0] || "");

/**
 * The group and pinned node to ask core for, from a profile's choices
 * ({ group, pinnedNode }): each only when the config still has it, else
 * "" (Auto). A pinned node goes with its own group, so core never gets a
 * node outside the chosen group.
 */
export function nodeChoice({ group = "", pinnedNode = "" }, config) {
  const nodes = nodesOf(config);
  const pinned = pinnedNode && nodes.find((n) => n.id === pinnedNode);
  if (pinned) return { group: pinnedGroup(pinned, group), node: pinned.id };
  return { group: nodes.some((n) => group && n.groups.includes(group)) ? group : "", node: "" };
}

/** The first server's host:port and its transports, each once, in link order. */
export function serverSummary(config) {
  const list = servers(config);
  return { address: list[0]?.addr || "", transports: transportsOf(config).map(transportLabel) };
}

/**
 * The transports a config offers, each once, in link order (core's
 * names); with a profile's choices ({ group, pinnedNode }), only those
 * of the nodes they leave.
 */
export function transportsOf(config, choices = {}) {
  const { group, node } = nodeChoice(choices, config);
  const nodes = nodesOf(config).filter((n) => (node ? n.id === node : !group || n.groups.includes(group)));
  return [...new Set(nodes.flatMap((n) => n.servers).map((s) => s.type).filter(Boolean))];
}

/**
 * The transport to ask core for: the user's choice when the nodes the
 * profile's choices leave offer it, else "" (core races every
 * endpoint). Core finds no node for a transport they lack, so a choice
 * made for another server or group never reaches it.
 */
export const chosenTransport = (choice, config, choices = {}) =>
  (choice && transportsOf(config, choices).includes(choice) ? choice : "");

/** Every node's server hosts, once each: TUN mode routes them around the tunnel. */
export function serverHosts(config) {
  return [...new Set(servers(config).map((s) => hostOf(s.addr)).filter(Boolean))];
}

// "host:port" or "[v6]:port" without the port and brackets.
const hostOf = (addr) => addr.replace(/:\d+$/, "").replace(/^\[(.*)\]$/, "$1");

// A share link's JSON field, matched without regard to case, as Go's
// encoding/json matches it in core.
const field = (obj, name) => obj?.[Object.keys(obj).find((k) => k.toLowerCase() === name)];

function decodeShareLink(link) {
  const b64 = link.slice("veil://".length).replace(/-/g, "+").replace(/_/g, "/");
  return JSON.parse(atob(b64 + "=".repeat((4 - (b64.length % 4)) % 4)));
}
