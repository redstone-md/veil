// Veil mobile — Zustand store + TanStack QueryClient.
//
// One global store for UI state; tab/screen components subscribe to
// the slices they need so navigating between tabs doesn't trigger
// re-renders of unrelated state. Persistence is funneled through
// the AsyncStorage helper in ./store.js so its KV schema stays
// authoritative.

import { Platform } from "react-native";
import { create } from "zustand";
import { QueryClient, useQuery } from "@tanstack/react-query";

import * as nativeStore from "./store";
import * as veil from "./veil";
import { prefillSelection } from "./excludedApps";
import { idleTunnel, isLive, reduceTunnel } from "./tunnelStatus";

export const useStore = create((set, get) => ({
  // tunnel status; see ./tunnelStatus.js for what moves it
  tunnel: idleTunnel,
  bytesTx: 0,
  bytesRx: 0,
  startedAt: 0,

  // throughput rolling buffer (30 samples, ~1s each)
  thru: new Array(30).fill(0),
  prevTx: 0,
  prevRx: 0,
  uptime: "—",

  // navigation
  tab: "connect",
  setTab: (tab) => set({ tab }),
  // page open inside the settings tab: "main" or "apps" (Android)
  settingsPage: "main",
  setSettingsPage: (settingsPage) => set({ settingsPage }),

  // local profile state (mirrors AsyncStorage; loaded once on boot)
  profiles: [],
  activeId: null,
  editor: "",

  setEditor:    (v) => set({ editor: v }),

  // settings (mirrors AsyncStorage)
  settings: nativeStore.DEFAULT_SETTINGS,

  // Applies a tunnelStatus action. Uptime counts from the move into
  // connected; leaving the live phases forgets the session's metrics.
  dispatchTunnel(action) {
    const prev = get().tunnel;
    const tunnel = reduceTunnel(prev, action);
    if (tunnel === prev) return;
    const up = tunnel.phase === "connected";
    set({ tunnel, startedAt: up ? (prev.phase === "connected" ? get().startedAt : Date.now()) : 0 });
    if (isLive(prev) && !isLive(tunnel)) dropMetrics();
  },
  // A veil-event's byte counters (TRAFFIC carries them).
  applyTraffic(e) {
    const patch = {};
    if (typeof e.bytes_tx === "number") patch.bytesTx = e.bytes_tx;
    if (typeof e.bytes_rx === "number") patch.bytesRx = e.bytes_rx;
    set(patch);
  },
  resetCounters: () =>
    set({ bytesTx: 0, bytesRx: 0, prevTx: 0, prevRx: 0, thru: new Array(30).fill(0) }),
  pushThruSample: (delta) =>
    set((s) => ({ thru: [...s.thru.slice(1), delta], prevRx: s.bytesRx, prevTx: s.bytesTx })),
  setUptime: (uptime) => set({ uptime }),
}));

// ── QueryClient ─────────────────────────────────────────────────
// Used wherever asynchronous reads benefit from caching across tab
// switches. Generous defaults: tab nav reads from cache instantly.
export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 60_000,
      gcTime: 5 * 60_000,
      retry: 1,
      refetchOnWindowFocus: false,
      refetchOnReconnect: false,
    },
  },
});

// Android's launchable apps, read by the first-run prefill and the
// apps screen.
export const installedAppsQuery = { queryKey: ["installedApps"], queryFn: veil.installedApps };

const metricsKey = ["metrics"];

const readMetrics = async () => JSON.parse((await veil.metricsJson()) || "{}");

// libveil's metrics JSON (see veil_get_metrics), polled once a second
// while a session is up or coming up. Each poll also reaches the
// tunnel status, in case core's CONNECTED event was missed.
// Returns select(metrics), or undefined while no session is live.
export function useMetrics(select) {
  const live = useStore((s) => isLive(s.tunnel));
  const { data } = useQuery({
    queryKey: metricsKey,
    queryFn: async () => {
      const metrics = await readMetrics();
      useStore.getState().dispatchTunnel({ kind: "metrics", metrics });
      return metrics;
    },
    enabled: live,
    refetchInterval: 1000,
    staleTime: 0,
    select,
  });
  return live ? data : undefined;
}

// Forgets the last session's metrics when it ends, so neither its
// detail nor its server's requirements show for the next one.
export const dropMetrics = () => queryClient.removeQueries({ queryKey: metricsKey });

// ── Persistence facade ──────────────────────────────────────────
let booting;
// Loads the stored profiles and settings into the store, once; every
// call returns the same promise, so a caller can wait for them.
export const bootPersistedState = () => (booting ??= loadPersistedState());

async function loadPersistedState() {
  const [profiles, activeId, settings] = await Promise.all([
    nativeStore.loadProfiles(),
    nativeStore.loadActiveId(),
    nativeStore.loadSettings(),
  ]);
  useStore.setState({
    profiles,
    activeId,
    settings,
    editor: profiles.find((p) => p.id === activeId)?.config || "",
  });
  if (Platform.OS === "android" && !settings.excludedApps) await prefillExcludedApps();
}

// The tunnel outlives the app's JS: as the store loads, pick up one
// still up. No answer (no tunnel to ask on iOS) leaves the status idle.
async function restoreTunnel() {
  try {
    useStore.getState().dispatchTunnel({ kind: "restore", metrics: await readMetrics() });
  } catch (e) {
    console.info("Veil: no running tunnel to pick up:", e);
  }
}
restoreTunnel();

// First run on Android: the installed apps from the built-in Russian
// list bypass the VPN. Runs once; after that the list is the user's.
// A failed app query saves nothing, so the next launch tries again.
async function prefillExcludedApps() {
  const installed = await queryClient.fetchQuery(installedAppsQuery);
  await patchSettings({ excludedApps: prefillSelection(installed) });
}

export async function commitProfile(profile) {
  const next = [...useStore.getState().profiles, profile];
  useStore.setState({ profiles: next, activeId: profile.id, editor: profile.config });
  await nativeStore.saveProfiles(next);
  await nativeStore.saveActiveId(profile.id);
}

export async function dropProfile(id) {
  const cur = useStore.getState();
  const next = cur.profiles.filter((p) => p.id !== id);
  const newActive = cur.activeId === id ? (next[0]?.id ?? null) : cur.activeId;
  useStore.setState({
    profiles: next,
    activeId: newActive,
    editor: next.find((p) => p.id === newActive)?.config || "",
  });
  await nativeStore.saveProfiles(next);
  await nativeStore.saveActiveId(newActive);
}

export async function selectProfileId(id) {
  const cur = useStore.getState();
  useStore.setState({
    activeId: id,
    editor: cur.profiles.find((p) => p.id === id)?.config || "",
  });
  await nativeStore.saveActiveId(id);
}

export async function patchSettings(patch) {
  const next = { ...useStore.getState().settings, ...patch };
  useStore.setState({ settings: next });
  await nativeStore.saveSettings(next);
}
