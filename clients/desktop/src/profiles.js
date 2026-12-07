// What the app shows about a saved server, read from its config: a
// veil:// share link (base64url JSON ClientConfig) or a client.yaml.
// Pure, so it runs under `npm test`.

// Core's transport names (config.TransportType) as the user reads them,
// as on mobile (clients/mobile/src/tunnelStatus.js).
const TRANSPORT_LABELS = { quic: "QUIC", wss: "WebSocket", reality: "Reality", masque: "MASQUE" };

/** A transport name for the user; one core adds later shows as sent. */
export const transportLabel = (transport) => TRANSPORT_LABELS[transport] ?? transport;

/** The servers a config names, as { type, addr }; [] when it names none. */
function servers(config) {
  if (!config) return [];
  if (config.startsWith("veil://")) {
    try {
      return (field(decodeShareLink(config), "servers") || []).map((s) => ({ type: field(s, "type"), addr: field(s, "addr") || "" }));
    } catch {
      return [];
    }
  }
  const addrs = [...config.matchAll(/addr:\s*([^\s\n]+)/g)].map((m) => m[1].replace(/['"]/g, ""));
  const types = [...config.matchAll(/type:\s*["']?(\w+)/g)].map((m) => m[1]);
  return types.map((type, i) => ({ type, addr: addrs[i] || "" }));
}

/** The first server's host:port and every transport, in link order. */
export function serverSummary(config) {
  const list = servers(config);
  return { address: list[0]?.addr || "", transports: list.map((s) => transportLabel(s.type)) };
}

/** The transports a config offers, each once, in link order (core's names). */
export const transportsOf = (config) => [...new Set(servers(config).map((s) => s.type).filter(Boolean))];

/**
 * The transport to ask core for: the user's choice when this config
 * offers it, else "" (core races every endpoint). Core refuses a
 * transport the profile lacks, so a choice made for another server
 * never reaches it.
 */
export const chosenTransport = (choice, config) => (choice && transportsOf(config).includes(choice) ? choice : "");

/** Every server's host, once each: TUN mode routes them around the tunnel. */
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
