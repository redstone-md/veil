// Veil desktop's app state: a zustand vanilla store. Read it through
// the `state` view and change it with `set()`; every change re-renders
// the window (main.js). Values that change many times a second live
// outside it, in `throughput` and `liveStats`.

import { createStore } from "zustand/vanilla";
import { SETTINGS_VERSION } from "./traffic.js";

// The device list before it is loaded, and after the session ends.
export const NO_DEVICES = { list: null, loading: false, error: "", removing: "" };

const initial = {
  status: "idle",
  startedAt: 0,
  // The connected server denies some targets, so the core sends them
  // direct whatever settings.ruDirect says.
  directRequired: false,
  // { group } while core has no server to try for the session's group
  // ("" for Auto) and waits for one (core's event 9, main.js); else null.
  noNodes: null,
  // The user's devices as the connected node lists them: list is null
  // until loaded, error the reason the last load failed, removing the ID
  // of the device being removed.
  devices: NO_DEVICES,

  // Saved servers: { id, name, config, group, pinnedNode }. group and
  // pinnedNode are the user's choices for that server ("" = Auto; see
  // nodeChoice in ./profiles.js).
  profiles: [],
  activeId: null,

  // The pane's tab: servers | settings | log, and a page
  // opened from it (networks, devices), which replaces the tabs until Back.
  tab: "servers",
  subpage: null,
  // A narrow window shows the tab as a page over the connect column.
  pageOpen: false,

  settings: {
    version: SETTINGS_VERSION,
    autostart: false,
    // Traffic shaping and cover traffic (see ./traffic.js), both off.
    mimicry: "",
    decoy: false,
    // The transport to use on servers that offer several, "" to race
    // them all (see chosenTransport in ./profiles.js).
    transport: "",
    // "tun" (All apps) by default; "socks5" (Only proxy apps, on
    // 127.0.0.1:1080) needs no administrator rights, and the elevation
    // prompt offers it when the user declines UAC.
    mode: "tun",
    bypassCidrs: "",
    // Russian sites dial from the user's own address (preset:ru), so
    // their IP blocklists never see the exit node's.
    ruDirect: true,
  },

  // The Log tab's lines, { time, text }, oldest first.
  log: [],
  update: null,
  appVersion: "",
};

// Throughput lives outside the reactive store: it changes on every
// traffic event (250 ms) and would otherwise re-render the window each
// time. The connect column patches its numbers in place instead.
// lastTs / lastRx / lastTx are the previous event's snapshot, so each
// event computes a bytes-per-second rate.
export const throughput = {
  lastTs: 0,
  lastRx: 0,
  lastTx: 0,
  lastRateRx: 0,
  lastRateTx: 0,
};

// Per-event values from core, outside the store for the same reason.
// The connect column reads them when it renders.
export const liveStats = {
  transport: "",
  bytesTx: 0,
  bytesRx: 0,
  message: "",
  // Latest TUN bring-up step ({ step, total, label }), shown while
  // connecting.
  tunProgress: null,
  // Latest session detail from the metrics poller:
  // { connected, cipher, rtt_ms, streams, reconnects, uptime_s }.
  session: null,
};

const store = createStore(() => ({ ...initial }));

// A read-only view of the current state; `state.status` is always live.
export const state = new Proxy({}, {
  get: (_, key) => store.getState()[key],
});

// `set(patch)` — explicit functional/object setter for nested updates
// (e.g. `set(s => ({ settings: { ...s.settings, mimicry: "video" } }))`).
// Bails early when the patch wouldn't change anything, so callers
// can write idempotently without scheduling a useless render.
export function set(patch) {
  const cur = store.getState();
  const p = typeof patch === "function" ? patch(cur) : patch;
  let changed = false;
  for (const k in p) {
    if (!Object.is(cur[k], p[k])) { changed = true; break; }
  }
  if (!changed) return; // no-op: don't notify subscribers
  store.setState({ ...cur, ...p });
}

// Calls listener after every change.
export function subscribeAll(listener) {
  return store.subscribe(listener);
}
