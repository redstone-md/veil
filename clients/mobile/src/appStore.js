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
import { profileUpdated } from "./devices";
import { nodeChoice, nodesOf } from "./shareLink";
import { EVENT_TYPES, idleTunnel, isLive, reduceTunnel } from "./tunnelStatus";

// The screen each screen's back arrow returns to; "connect" has none.
const PARENT_SCREEN = { settings: "connect", profiles: "connect", apps: "settings", devices: "settings" };

export const useStore = create((set, get) => ({
  // tunnel status; see ./tunnelStatus.js for what moves it
  tunnel: idleTunnel,

  // navigation: "connect", "settings", "profiles", "devices" or "apps" (Android)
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
  // session's metrics and devices; a session up or held at the device
  // limit lists the devices afresh (one admitted after a removal
  // changes the list).
  dispatchTunnel(action) {
    const prev = get().tunnel;
    const tunnel = reduceTunnel(prev, action);
    if (tunnel === prev) return;
    set({ tunnel });
    if (isLive(prev) && !isLive(tunnel)) dropSession();
    if (tunnel.phase !== prev.phase && canListDevices(tunnel)) queryClient.invalidateQueries({ queryKey: devicesKey });
  },
}));

/**
 * Takes one of core's events. A profile update (8) goes into the
 * session's profile before anything else sees it: its message is the
 * link with the user's key, so it never reaches the tunnel state, the
 * console or the screen.
 */
export function takeEvent(event) {
  if (event.type === EVENT_TYPES.PROFILE_UPDATE) {
    applyProfileUpdate(event.message).catch((e) => console.warn("Veil: saving the profile update failed:", veil.errorText(e)));
    return;
  }
  useStore.getState().dispatchTunnel({ kind: "event", event });
}

// The panel's new link for the session's profile, which keeps its
// name and the choices the link still has. Without a known session
// profile the update is dropped: one subscription's key must never
// land on another profile. The platform's saved start gets it too.
async function applyProfileUpdate(link) {
  const { tunnel, profiles, activeId, editor, settings } = useStore.getState();
  if (!isLive(tunnel) || !tunnel.profileId) return;
  const next = profileUpdated(profiles, tunnel.profileId, link);
  if (next === profiles) return;
  const updated = next.find((p) => p.id === tunnel.profileId);
  useStore.setState({ profiles: next, editor: activeId === updated.id ? updated.config : editor });
  await nativeStore.saveProfiles(next);
  await veil.updateStart(updated.config, settings, updated);
}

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
    const { epoch } = useStore.getState().tunnel;
    const metrics = await readMetrics();
    useStore.getState().dispatchTunnel({ kind: "metrics", metrics, epoch });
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

// Forgets the last session's metrics and devices when it ends, so
// neither its detail nor its server's requirements show for the next one.
const dropSession = () => {
  queryClient.removeQueries({ queryKey: metricsKey });
  queryClient.removeQueries({ queryKey: devicesKey });
};

// ── Devices ─────────────────────────────────────────────────────
const devicesKey = ["devices"];

/** Only a session that is up, or held at the device limit, can ask its node. */
export const canListDevices = (tunnel) => tunnel.phase === "connected" || tunnel.phase === "limited";

// Each read waits up to 15 s for the node; a failure shows with Try
// again rather than retrying unseen.
const devicesQuery = { queryKey: devicesKey, queryFn: veil.devices, retry: false, staleTime: 0 };

/** The user's devices while a session can list them: { query, enabled }, query TanStack's result. */
export function useDevices() {
  const enabled = useStore((s) => canListDevices(s.tunnel));
  const query = useQuery({ ...devicesQuery, enabled });
  return { query, enabled };
}

/**
 * Frees another device's slot and drops it from the list. A session
 * held at the device limit then reconnects by itself, and its
 * Connected lists the devices again.
 */
export async function removeOtherDevice(device) {
  await veil.removeDevice(device.id);
  queryClient.setQueryData(devicesKey, (list) => list?.filter((d) => d.id !== device.id));
  if (useStore.getState().tunnel.phase === "connected") queryClient.invalidateQueries({ queryKey: devicesKey });
}

/**
 * Signs this device out: core ends the session, which the tunnel takes
 * as a disconnect (see tunnelStatus). Rejects only while the session is
 * up to answer: on iOS the extension may end before it does, and the
 * STOPPED that follows is still the sign-out.
 */
export async function signOutDevice(device) {
  const { dispatchTunnel } = useStore.getState();
  dispatchTunnel({ kind: "signOut" });
  try {
    await veil.removeDevice(device.id, { signOut: true });
  } catch (e) {
    if (e?.code === veil.NOT_CONNECTED || !isLive(useStore.getState().tunnel)) return;
    dispatchTunnel({ kind: "signOutFailed" });
    throw e;
  }
}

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
// still up, with the profile and group it was started for. No answer
// (no tunnel to ask on iOS) leaves the status idle.
async function restoreTunnel() {
  try {
    const [metrics, profileId, profiles] = await Promise.all([
      readMetrics(), nativeStore.loadSessionProfileId(), nativeStore.loadProfiles(),
    ]);
    const profile = profiles.find((p) => p.id === profileId);
    const group = profile ? nodeChoice(profile, profile.config).group : "";
    useStore.getState().dispatchTunnel({ kind: "restore", metrics, profileId, group });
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

/**
 * Connects to the active server with the settings and the profile's
 * group and pinned node. The profile is remembered as the session's, so
 * the panel's updates during it go there.
 */
export async function connect() {
  const st = useStore.getState();
  const profile = activeProfile(st);
  const config = st.editor.trim();
  if (!profile || !config) return;
  st.dispatchTunnel({ kind: "start", profileId: profile.id, group: nodeChoice(profile, config).group });
  try {
    await veil.start(config, st.settings, profile);
  } catch (e) {
    st.dispatchTunnel({ kind: "fail", message: veil.errorText(e) });
    return;
  }
  await nativeStore.saveSessionProfileId(profile.id)
    .catch((e) => console.warn("Veil: saving the session's profile failed:", veil.errorText(e)));
}

/** The profile Connect uses, or undefined: a store selector. */
export const activeProfile = (s) => s.profiles.find((p) => p.id === s.activeId);

// Patches the active profile's choices.
async function patchActiveProfile(patch) {
  const { profiles, activeId } = useStore.getState();
  const next = profiles.map((p) => (p.id === activeId ? { ...p, ...patch } : p));
  useStore.setState({ profiles: next });
  await nativeStore.saveProfiles(next);
}

/** The active profile's server group ("" Auto); a pinned node outside it is unpinned. */
export function chooseGroup(group) {
  const p = activeProfile(useStore.getState());
  const pinned = nodesOf(p.config).find((n) => n.id === p.pinnedNode);
  return patchActiveProfile({ group, pinnedNode: pinned && pinned.group !== group ? "" : p.pinnedNode || "" });
}

/** The active profile's pinned node ("" none); pinning a node chooses its group. */
export function pinNode(id) {
  const p = activeProfile(useStore.getState());
  const node = nodesOf(p.config).find((n) => n.id === id);
  return patchActiveProfile({ pinnedNode: node ? id : "", group: node ? node.group : p.group || "" });
}

export async function patchSettings(patch) {
  const next = { ...useStore.getState().settings, ...patch };
  useStore.setState({ settings: next });
  await nativeStore.saveSettings(next);
}
