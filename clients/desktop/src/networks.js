// The networks that bypass the VPN in TUN mode. The setting keeps them
// as one string, a network per line, as the old text box saved it;
// these read and edit that string as a list. Pure, so it runs under
// `npm test`.

const INVALID = "Enter an IPv4 network like 192.168.1.0/24.";

/** The networks in a stored list, without comments or blank lines. */
export function parseNetworks(stored) {
  return (stored || "")
    .split(/\r?\n/)
    .map((line) => line.replace(/#.*$/, "").trim())
    .filter(Boolean);
}

/** The list with input added at the end, or why it was refused. */
export function addNetwork(stored, input) {
  const network = input.trim();
  if (!isNetwork(network)) return { error: INVALID };
  const list = parseNetworks(stored);
  if (list.includes(network)) return { error: "Already in the list." };
  return { stored: [...list, network].join("\n") };
}

/** The list without network. */
export function removeNetwork(stored, network) {
  return parseNetworks(stored).filter((n) => n !== network).join("\n");
}

// An IPv4 address with a prefix length. The host installs bypass
// routes for IPv4 only (src-tauri/src/tun.rs parse_cidr).
function isNetwork(text) {
  const [addr, prefix, extra] = text.split("/");
  if (extra !== undefined || !/^\d{1,2}$/.test(prefix ?? "") || Number(prefix) > 32) return false;
  return /^\d{1,3}(\.\d{1,3}){3}$/.test(addr) && addr.split(".").every((octet) => Number(octet) <= 255);
}
