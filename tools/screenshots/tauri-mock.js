// Minimal Tauri v2 runtime stand-in so the desktop client's web UI can
// be rendered in a plain browser for screenshots (tools/screenshots).
// Not shipped in any app bundle.
(() => {
  const callbacks = new Map();
  let nextId = 1;
  const listeners = {}; // event -> [callbackId]
  // A panel link: base64url JSON ClientConfig (core/internal/sharelink).
  const link = (nodes) => "veil://" + btoa(JSON.stringify({ Nodes: nodes, StaticKeyInlineB64: "AAAA" }))
    .replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  const node = (ID, Name, Groups, host) => ({
    ID, Name, Group: Groups[0], Groups, ServerStaticKeyB64: "AAAA",
    Servers: [{ Type: "reality", Addr: `${host}:443` }, { Type: "quic", Addr: `${host}:18443` }],
  });
  const store = {
    profiles: [
      { id: "1", name: "Home VPN", group: "", pinnedNode: "", config: link([
        node("n1", "Frankfurt", ["Germany", "Premium"], "203.0.113.24"),
        node("n2", "Nuremberg", ["Germany"], "203.0.113.31"),
        node("n3", "Amsterdam", ["Netherlands", "Premium"], "198.51.100.7"),
        node("n4", "Helsinki", ["Finland"], "198.51.100.40"),
      ]) },
      { id: "2", name: "Work", group: "", pinnedNode: "", config: link([node("w1", "Warsaw", ["Poland"], "192.0.2.15")]) },
    ],
    active_profile: "1",
    settings: { version: 2, autostart: false, mimicry: "browse", decoy: false, transport: "", mode: "tun", bypassCidrs: "", ruDirect: true },
  };
  const responses = {
    "plugin:store|load": () => 1,
    "plugin:store|get": ({ key }) => [store[key] ?? null, key in store],
    "plugin:store|set": ({ key, value }) => { store[key] = value; return null; },
    "plugin:app|version": () => "0.7.0",
    "plugin:event|listen": ({ event, handler }) => {
      (listeners[event] ||= []).push(handler);
      return nextId++;
    },
    "plugin:event|unlisten": () => null,
    get_autostart: () => false,
    elevation_status: () => ({ elevated: true, wintun_present: true }),
    veil_start: () => null,
    tun_start: () => ({ active: true }),
    check_update: () => ({ available: false }),
  };
  window.__TAURI_INTERNALS__ = {
    metadata: { currentWindow: { label: "main" }, currentWebview: { windowLabel: "main", label: "main" } },
    transformCallback(cb, once) {
      const id = nextId++;
      callbacks.set(id, (p) => { if (once) callbacks.delete(id); return cb(p); });
      return id;
    },
    unregisterCallback(id) { callbacks.delete(id); },
    convertFileSrc: (p) => p,
    async invoke(cmd, args = {}) {
      const r = responses[cmd];
      return r ? r(args) : null;
    },
  };
  window.__TAURI_EVENT_PLUGIN_INTERNALS__ = { unregisterListener() {} };
  // Test hook: deliver an app event to every registered listener.
  window.__emit = (event, payload) => {
    for (const id of listeners[event] || []) {
      const cb = callbacks.get(id);
      if (cb) cb({ event, id: 0, payload });
    }
  };
})();
