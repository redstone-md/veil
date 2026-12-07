// Veil mobile — Zustand store + TanStack QueryClient.
//
// One global store for UI state; screens subscribe to the slices they
// need so navigating between screens doesn't trigger re-renders of
// unrelated state. Persistence is funneled through
// the AsyncStorage helper in ./store.js so its KV schema stays
// authoritative.

import { Platform } from "react-native";
import { create } from "zustand";
import { QueryClient, useQuery } from "@tanstack/react-query";

import * as nativeStore from "./store";
import * as veil from "./veil";
import { PRESET_BASELINE, prefillSelection, presetAdditions } from "./excludedApps";
import { idleTunnel, isLive, reduceTunnel } from "./tunnelStatus";

// The screen each screen's back arrow returns to; "connect" has none.
const PARENT_SCREEN = { settings: "connect", profiles: "connect", apps: "settings" };

export const useStore = create((set, get) => ({
  // tunnel status; see ./tunnelStatus.js for what moves it
  tunnel: idleTunnel,

  // navigation: "connect", "settings", "profiles" or "apps" (Android)
  screen: "connect",
  openScreen: (screen) => set({ screen }),
  // Returns false on the connect screen, which has nowhere to go back to.
  goBack() {
    const parent = PARENT_SCREEN[get().screen];
    if (parent) set({ screen: parent });
    return !!parent;
  },

  // local profile state (mirrors AsyncStorage; loaded once on boot)
  profiles: [],
  activeId: null,
  editor: "",

  setEditor:    (v) => set({ editor: v }),

  // settings (mirrors AsyncStorage)
  settings: nativeStore.DEFAULT_SETTINGS,

  // Applies a tunnelStatus action. Leaving the live phases forgets the
  // session's metrics.
  dispatchTunnel(action) {
    const prev = get().tunnel;
    const tunnel = reduceTunnel(prev, action);
    if (tunnel === prev) return;
    set({ tunnel });
    if (isLive(prev) && !isLive(tunnel)) dropMetrics();
  },
}));

// ── QueryClient ─────────────────────────────────────────────────
// Used wherever asynchronous reads benefit from caching across screen
// switches. Generous defaults: navigation reads from cache instantly.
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

// libveil's metrics JSON (see veil_get_metrics). Each read also reaches
// the tunnel status, in case core's CONNECTED event was missed.
const metricsQuery = {
  queryKey: metricsKey,
  queryFn: async () => {
    const metrics = await readMetrics();
    useStore.getState().dispatchTunnel({ kind: "metrics", metrics });
    return metrics;
  },
  staleTime: 0,
};

const useLive = () => useStore((s) => isLive(s.tunnel));

// Polls the metrics once a second while a session is up or coming up,
// whichever screen is open. Mounted once, at the root; never re-renders it.
export function useMetricsPoll() {
  useQuery({ ...metricsQuery, enabled: useLive(), refetchInterval: 1000, notifyOnChangeProps: [] });
}

// select(metrics) from the latest poll, or undefined while no session
// is live.
export function useMetrics(select) {
  const live = useLive();
  const { data } = useQuery({ ...metricsQuery, enabled: live, select });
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
  if (Platform.OS === "android") await syncExcludedApps(settings);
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

// Android: the installed apps from the built-in Russian list bypass
// the VPN. The first run ticks them all; each later start ticks only
// the list entries added since (see presetAdditions), so the list is
// otherwise the user's. A failed app query saves nothing, so the next
// launch tries again.
async function syncExcludedApps(settings) {
  const installed = await queryClient.fetchQuery(installedAppsQuery);
  if (!settings.excludedApps) {
    const selected = prefillSelection(installed);
    await patchSettings({ excludedApps: selected, seenPresetApps: selected });
    return;
  }
  const { selected, seen } = presetAdditions(
    installed.map((a) => a.packageName),
    settings.excludedApps,
    settings.seenPresetApps ?? PRESET_BASELINE,
  );
  if (!settings.seenPresetApps || seen.length !== settings.seenPresetApps.length) {
    await patchSettings({ excludedApps: selected, seenPresetApps: seen });
  }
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
