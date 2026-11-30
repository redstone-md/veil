// Minimal Tauri v2 runtime stand-in so the desktop client's web UI can
// be rendered in a plain browser for screenshots (tools/screenshots).
// Not shipped in any app bundle.
(() => {
  const callbacks = new Map();
  let nextId = 1;
  const listeners = {}; // event -> [callbackId]
  const store = {
    profiles: [
      { id: "1", name: "Frankfurt · exit", config: 'servers:\n  - type: reality\n    addr: "de1.example.net:443"\n    sni: "www.microsoft.com"\n  - type: quic\n    addr: "de1.example.net:443"\nserver_static_key_b64: "AAAA"\n' },
      { id: "2", name: "Moscow bridge → Amsterdam", config: 'servers:\n  - type: reality\n    addr: "msk-bridge.example.ru:443"\n    sni: "cdn.example.ru"\nserver_static_key_b64: "AAAA"\n' },
      { id: "3", name: "Helsinki · CDN", config: 'servers:\n  - type: wss\n    addr: "fi.example.org:443"\n    path: "/ws"\nserver_static_key_b64: "AAAA"\n' },
    ],
    active_profile: "1",
    settings: { mode: "tun", mimicry: "browse", transport: "auto" },
  };
  const responses = {
    "plugin:store|load": () => 1,
    "plugin:store|get": ({ key }) => [store[key] ?? null, key in store],
    "plugin:store|set": ({ key, value }) => { store[key] = value; return null; },
    "plugin:app|version": () => "0.2.0",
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
