// Veil Installer — Zustand vanilla store.
//
// One central store for all UI state, accessed through a Proxy facade
// so existing `state.x = y` mutations route through Zustand setState
// (subscribers fire, the renderer can stay reactive).

import { createStore } from "zustand/vanilla";

function defaultComposeYaml() {
  return `version: "3.9"
services:
  veil:
    image: ghcr.io/redstone-md/veil:latest
    restart: unless-stopped
    network_mode: host
    volumes:
      - veil-state:/var/lib/veil
      - ./server.yaml:/etc/veil/server.yaml:ro
volumes:
  veil-state: {}
`;
}

const initial = {
  view: "welcome",
  toast: null,
  deploy: {
    composeYaml: defaultComposeYaml(),
    ssh: {
      host: "", port: "22", user: "root", password: "",
      probe: null, busy: false,
      // The host key the operator confirmed, and one awaiting confirmation:
      // { host, port, algorithm, fingerprint }.
      hostKey: null, pendingKey: null,
      domain: "", admin_email: "", with_panel: false,
      transports: { reality: true, quic: true, wss: true },
      decoy: "www.microsoft.com:443",
      // The last ssh_install run: { status, login, steps, report, error }.
      install: null,
    },
    edge: {
      provider: "deno",
      origin_host: "", origin_port: "443",
      path: "/ws", app_name: "veil-edge",
      files: null,
    },
  },
};

export const store = createStore(() => ({ ...initial }));

export const state = new Proxy({}, {
  get(_, key)        { return store.getState()[key]; },
  set(_, key, value) { store.setState({ [key]: value }); return true; },
  has(_, key)        { return key in store.getState(); },
});

export function subscribeAll(listener) {
  return store.subscribe(listener);
}
