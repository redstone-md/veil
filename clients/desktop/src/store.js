// Veil desktop — Zustand vanilla store + TanStack QueryClient.
//
// All UI state lives in a single Zustand store. A Proxy facade lets
// existing code use `state.x = y` syntax while routing through
// zustand's setState (so subscribers fire and the renderer can stay
// reactive). The `set()` export is the canonical mutation API for
// nested updates.
//
// QueryClient wraps Tauri `invoke()` calls that are safe to cache —
// repeated nav between tabs reads from the cache instead of hitting
// the bridge each time, killing the navigation flicker.

import { createStore } from "zustand/vanilla";
import { QueryClient } from "@tanstack/query-core";
import { SETTINGS_VERSION } from "./traffic.js";

// ── Initial state (extracted verbatim from main.js) ─────────────
//
// IMPORTANT: only put fields here that should trigger a UI re-render
// when they change. High-frequency / volatile fields (byte counters,
// transport name, remote, message) live in `liveStats` below — they
// update on every traffic event and would otherwise flood the
// renderer.
const initial = {
  status: "idle",
  startedAt: 0,
  // The connected server denies some targets, so the core sends them
  // direct whatever settings.ruDirect says.
  directRequired: false,

  profiles: [],
  activeId: null,

  // The wide window's right pane: servers | settings | log, and a page
  // opened from it (networks), which replaces the tabs until Back.
  tab: "servers",
  subpage: null,
  // A narrow window shows the connect column, or this tab as a page.
  narrowPage: null,

  settings: {
    version: SETTINGS_VERSION,
    autostart: false,
    // Traffic shaping and cover traffic (see ./traffic.js), both off.
    mimicry: "",
    decoy: false,
    // "tun" (All apps) by default; "socks5" (Only proxy apps, on
    // 127.0.0.1:1080) needs no administrator rights, and the elevation
    // prompt offers it when the user declines UAC.
    mode: "tun",
    bypassCidrs: "",
    // Russian sites dial from the user's own address (preset:ru), so
    // their IP blocklists never see the exit node's.
    ruDirect: true,
  },

  log: [],
  update: null,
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

export const store = createStore(() => ({ ...initial }));

// Proxy facade: `state.x = y` routes through zustand setState so
// subscribers fire. Reads are always live snapshots — no stale refs.
// Equal-value writes are short-circuited so e.g. setting status to
// the value it already has doesn't schedule a useless re-render.
export const state = new Proxy({}, {
  get(_, key) {
    return store.getState()[key];
  },
  set(_, key, value) {
    if (Object.is(store.getState()[key], value)) return true;
    store.setState({ [key]: value });
    return true;
  },
  has(_, key) {
    return key in store.getState();
  },
  ownKeys() {
    return Reflect.ownKeys(store.getState());
  },
  getOwnPropertyDescriptor(_, key) {
    return { enumerable: true, configurable: true, value: store.getState()[key] };
  },
});

// `set(patch)` — explicit functional/object setter for nested updates
// (e.g. `set(s => ({ settings: { ...s.settings, mimicry: "off" } }))`).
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

// Subscribe to slice changes. Returns unsubscribe.
export function subscribe(selector, listener) {
  let prev = selector(store.getState());
  return store.subscribe((s) => {
    const next = selector(s);
    if (!Object.is(next, prev)) {
      const old = prev;
      prev = next;
      listener(next, old);
    }
  });
}

// Top-level subscribe (any change). Useful for the renderer.
export function subscribeAll(listener) {
  return store.subscribe(listener);
}

// ── QueryClient ─────────────────────────────────────────────────
// Cached calls live for 30s; navigating between tabs within that
// window is instant (no spinner, no flicker).
export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      gcTime: 5 * 60_000,
      retry: 1,
      refetchOnWindowFocus: false,
    },
  },
});

// Helper: cache-aware Tauri invoke. Skip caching by passing
// `{ cache: false }`.
import { invoke } from "@tauri-apps/api/core";
export async function cachedInvoke(cmd, args, opts = {}) {
  if (opts.cache === false) return invoke(cmd, args);
  const key = ["invoke", cmd, args];
  return queryClient.fetchQuery({
    queryKey: key,
    queryFn: () => invoke(cmd, args),
    staleTime: opts.staleTime,
  });
}

// Invalidate one or many cached invoke results.
export function invalidate(cmd, args) {
  return queryClient.invalidateQueries({ queryKey: args ? ["invoke", cmd, args] : ["invoke", cmd] });
}
