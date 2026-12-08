// Veil desktop: boot, persistence, the actions the views call, core's
// events, and the window's layout. A wide window shows the connect
// column beside the Servers, Settings and Log tabs; a narrow one is the
// phone layout, where the server row and the app bar open those as pages.
//
// State lives in the zustand store (./store.js); every store change
// re-renders the window on the next frame. Core's traffic events only
// patch the numbers in place (views/connect.js patchLive).

import { invoke } from "@tauri-apps/api/core";
import { listen } from "@tauri-apps/api/event";
import { getVersion } from "@tauri-apps/api/app";
import { Store } from "@tauri-apps/plugin-store";
import { relaunch } from "@tauri-apps/plugin-process";
import { openUrl } from "@tauri-apps/plugin-opener";
import { readText, writeText } from "@tauri-apps/plugin-clipboard-manager";

import { NO_DEVICES, state, set, subscribeAll, throughput, liveStats } from "./store.js";
import { migrateSettings } from "./traffic.js";
import { chosenTransport, nodeChoice, nodesOf, serverHosts, serverSummary, transportLabel } from "./profiles.js";
import { sessionEventPatch } from "./devices.js";
import { parseNetworks } from "./networks.js";
import { el, iconButton } from "./dom.js";
import { dialogOpen, openModal, toast } from "./dialogs.js";
import { renderUpdateNotes } from "./updateNotes.js";
import { patchLive, patchStage, renderConnect } from "./views/connect.js";
import { renderServers } from "./views/servers.js";
import { renderSettings } from "./views/settings.js";
import { renderNetworks } from "./views/networks.js";
import { renderDevices } from "./views/devices.js";
import { renderLog } from "./views/log.js";

const STORE_FILE = "veil.store.json";

// Direct rules the "Russian sites bypass the VPN" toggle hands the core.
const RU_DIRECT_RULES = { direct_domains: ["preset:ru"], direct_cidrs: ["preset:ru"] };

// Below this window width the layout is the phone's.
const narrowQuery = window.matchMedia("(max-width: 719px)");

const root = document.getElementById("app");
let store = null;

// ─── boot and persistence ─────────────────────────────────────

async function bootStore() {
  store = await Store.load(STORE_FILE, { autoSave: true });
  set({
    profiles: (await store.get("profiles")) || [],
    activeId: (await store.get("active_profile")) || null,
  });
  // A migration is saved at once, so it runs once.
  const persisted = await store.get("settings");
  if (persisted) {
    const migrated = migrateSettings(persisted);
    set((s) => ({ settings: { ...s.settings, ...migrated } }));
    if (migrated !== persisted) await persistSettings();
  }
  try {
    const a = await invoke("get_autostart");
    set((s) => ({ settings: { ...s.settings, autostart: a } }));
  } catch (_) {}

  setInterval(patchLive, 1000);
  subscribeAll(scheduleRender);
  narrowQuery.addEventListener("change", scheduleRender);
  render();
}

async function persistProfiles() {
  await store.set("profiles", state.profiles);
  await store.set("active_profile", state.activeId);
}
async function persistSettings() { await store.set("settings", state.settings); }

// Patch one settings field or several and save them.
function patchSettings(patch) {
  set((s) => ({ settings: { ...s.settings, ...patch } }));
  persistSettings().catch((e) => console.warn("settings persist failed", e));
}

// ─── layout ───────────────────────────────────────────────────

let renderQueued = false;
function scheduleRender() {
  if (renderQueued) return;
  renderQueued = true;
  requestAnimationFrame(() => { renderQueued = false; render(); });
}

const TABS = [
  { id: "servers", label: "Servers", render: renderServers },
  { id: "settings", label: "Settings", render: renderSettings },
  { id: "log", label: "Log", render: renderLog },
];
const SUBPAGES = {
  networks: { label: "Networks that bypass the VPN", render: renderNetworks },
  devices: { label: "Devices", render: renderDevices },
};

// Builds the window from state. What the user is in the middle of
// survives it: the page's scroll position, text typed into a field with
// an id, and keyboard focus.
function render() {
  const scroller = root.querySelector("[data-page]");
  const keep = scroller ? { page: scroller.dataset.page, top: scroller.scrollTop } : null;
  const typed = [...root.querySelectorAll("input[id]")].map((n) => [n.id, n.value]);
  const focused = focusKey(document.activeElement);

  // Wide shows both; narrow shows the pane only while a page is open.
  const narrow = narrowQuery.matches;
  const connect = el("section", { class: "connect" });
  renderConnect(connect, app, { narrow });
  root.replaceChildren(el("div", { class: `window ${state.status}${narrow ? " narrow" : ""}` },
    !narrow || !state.pageOpen ? connect : null,
    !narrow || state.pageOpen ? pane(narrow) : null));

  const page = root.querySelector("[data-page]");
  if (page && keep && page.dataset.page === keep.page) page.scrollTop = keep.top;
  for (const [id, value] of typed) {
    const input = document.getElementById(id);
    if (input) input.value = value;
  }
  if (focused) [...root.querySelectorAll("button, input, [tabindex]")].find((n) => focusKey(n) === focused)?.focus();
}

// Names a control in the window well enough to find it again after a render.
function focusKey(node) {
  if (!node || node === document.body || !root.contains(node)) return null;
  return `${node.tagName}|${node.id || node.getAttribute("aria-label") || node.textContent}`;
}

function pageBody(id, render) {
  const body = el("div", { class: "page", "data-page": id });
  render(body, app);
  return body;
}

// The right pane: the current tab under the tab bar, or a page under a
// back bar (a subpage, or in a narrow window the tab itself).
function pane(narrow) {
  const sub = SUBPAGES[state.subpage];
  const tab = TABS.find((t) => t.id === state.tab);
  if (sub || narrow) {
    const [id, page, back] = sub ? [state.subpage, sub, () => openSubpage(null)] : [tab.id, tab, closePage];
    return el("section", { class: "pane" },
      el("div", { class: "sub-bar" }, iconButton("arrow_back", "Back", back), el("h2", null, page.label)),
      pageBody(id, page.render));
  }
  return el("section", { class: "pane" },
    el("nav", { class: "tabs", role: "tablist" }, TABS.map((t) => el("button", {
      class: t.id === tab.id ? "on" : "", role: "tab", "aria-selected": String(t.id === tab.id),
      onclick: () => openTab(t.id),
    }, t.label))),
    pageBody(tab.id, tab.render));
}

// openTab picks the pane's tab; in a narrow window the tab opens as a
// page over the connect column until closePage.
function openTab(tab) { set({ tab, subpage: null, pageOpen: narrowQuery.matches }); }
function openSubpage(subpage) { set({ subpage }); }
function closePage() { set({ pageOpen: false, subpage: null }); }

// ─── servers ──────────────────────────────────────────────────

function activeProfile() { return state.profiles.find((p) => p.id === state.activeId) || null; }

async function selectProfile(id) {
  if (id !== state.activeId && sessionLive()) {
    toast("Disconnect before switching servers.");
    return;
  }
  set({ activeId: id });
  await persistProfiles();
}

// Saves config as a new server and makes it current; the name defaults
// to the first server's address.
async function addServer(text, name = "") {
  const config = (text || "").trim();
  if (!config) throw new Error("Paste a veil:// link or a config.");
  const fallback = serverSummary(config).address || `Server ${state.profiles.length + 1}`;
  const id = String(Date.now());
  set((s) => ({ profiles: [...s.profiles, { id, name: name.trim() || fallback, config }], activeId: id }));
  await persistProfiles();
  toast(`Added ${name.trim() || fallback}.`);
}

async function pasteServer() {
  let text;
  try {
    text = await readText();
  } catch (e) {
    toast("Couldn't read the clipboard. Use Enter a link or config.");
    pushLog("clipboard read failed: " + e);
    return;
  }
  const link = (text || "").match(/veil:\/\/\S+/)?.[0];
  if (!link) { toast("No veil:// link in the clipboard."); return; }
  await addServer(link);
}

function openAddServer() {
  openModal({
    title: "Add a server",
    body: "Paste the veil:// link from whoever runs your server, or a client.yaml.",
    fields: [
      { key: "config", label: "Link or config", placeholder: "veil://", multiline: true },
      { key: "name", label: "Name", placeholder: "Optional" },
    ],
    submitLabel: "Add",
    onSubmit: (v) => addServer(v.config, v.name),
  });
}

function editProfile(p) {
  openModal({
    title: "Edit server",
    fields: [
      { key: "name", label: "Name", initial: p.name },
      { key: "config", label: "Link or config", initial: p.config, multiline: true },
    ],
    submitLabel: "Save",
    onSubmit: async (v) => {
      const config = v.config.trim();
      if (!config) throw new Error("The config is empty.");
      set((s) => ({ profiles: s.profiles.map((x) => (x.id === p.id ? { ...x, name: v.name.trim() || x.name, config } : x)) }));
      await persistProfiles();
    },
  });
}

function deleteProfile(p) {
  if (p.id === state.activeId && sessionLive()) {
    toast("Disconnect before deleting the server you are connected to.");
    return;
  }
  openModal({
    title: `Delete ${p.name}?`,
    body: "The server and its key are removed from this computer.",
    submitLabel: "Delete",
    danger: true,
    onSubmit: async () => {
      set((s) => {
        const profiles = s.profiles.filter((x) => x.id !== p.id);
        const activeId = s.activeId === p.id ? (profiles[0]?.id ?? null) : s.activeId;
        return { profiles, activeId };
      });
      await persistProfiles();
    },
  });
}

// The active server's group and pinned node, kept on its profile. A
// pinned node outside the chosen group is unpinned; pinning a node
// chooses its group.
async function patchActiveProfile(patch) {
  set((s) => ({ profiles: s.profiles.map((p) => (p.id === s.activeId ? { ...p, ...patch } : p)) }));
  await persistProfiles();
}

function chooseGroup(group) {
  if (sessionLive()) { toast("Disconnect before switching groups."); return; }
  const p = activeProfile();
  const pinned = nodesOf(p.config).find((n) => n.id === p.pinnedNode);
  patchActiveProfile({ group, pinnedNode: pinned && pinned.group !== group ? "" : p.pinnedNode || "" });
}

function pinNode(id) {
  if (sessionLive()) { toast("Disconnect before changing the pinned server."); return; }
  const p = activeProfile();
  const node = nodesOf(p.config).find((n) => n.id === id);
  patchActiveProfile({ pinnedNode: node ? id : "", group: node ? node.group : p.group || "" });
}

// ─── settings ─────────────────────────────────────────────────

async function setAutostart(enabled) {
  patchSettings({ autostart: enabled });
  try { await invoke("set_autostart", { enabled }); }
  catch (e) { patchSettings({ autostart: !enabled }); toast("Couldn't change autostart: " + e); }
}

function setMode(mode) {
  if (sessionLive()) {
    toast("Disconnect before changing what goes through the VPN.");
    return;
  }
  patchSettings({ mode });
}

// ─── connect / disconnect ─────────────────────────────────────

// The tunnel being started or running: its profile, the mode it
// started in (stopping must use the same one, whatever Settings says
// now) and the start call, which a stop waits out. TUN bring-up runs to the end once
// begun, so stopping it early would find nothing to stop.
let session = null;
// Counts connect attempts; a stop bumps it, so an attempt still waiting
// on the elevation check knows it was cancelled.
let attempts = 0;

// A session held at the device limit is live too: it lists and removes
// devices, and core reconnects it once a slot is free.
const sessionLive = () => ["connected", "connecting", "device_limit"].includes(state.status);

// What a session leaves behind in the store once it is over.
const SESSION_ENDED = { startedAt: 0, directRequired: false, noNodes: null, devices: NO_DEVICES };

async function connect() {
  const profile = activeProfile();
  if (!profile) { toast("Add a server first."); return; }
  const cfg = (profile.config || "").trim();
  if (!cfg) { toast("This server's config is empty."); return; }
  liveStats.message = "";
  signingOut = false;
  liveStats.bytesTx = 0; liveStats.bytesRx = 0;
  liveStats.tunProgress = null;
  liveStats.session = null;
  throughput.lastTs = 0; throughput.lastRx = 0; throughput.lastTx = 0;
  throughput.lastRateRx = 0; throughput.lastRateTx = 0;
  set({ status: "connecting" });
  pushLog(`connect requested (mode=${state.settings.mode})`);
  const attempt = ++attempts;

  // TUN needs admin rights: ask the OS to restart Veil elevated rather
  // than fail with a hint. Servers and settings survive on disk.
  if (state.settings.mode === "tun") {
    try {
      const elev = await invoke("elevation_status");
      if (!elev.elevated) {
        if (elev.can_request) {
          set({ status: "idle" });
          return openElevationPrompt();
        }
        return fail("All apps needs administrator rights. Run Veil as administrator, or choose Only proxy apps in Settings.");
      }
    } catch (e) {
      pushLog("elevation probe failed: " + e);
      // Fall through and let tun_start surface the real error.
    }
    if (attempt !== attempts) return;
  }

  const directRules = state.settings.ruDirect ? RU_DIRECT_RULES : null;
  // veil_set_traffic_options takes the settings' values as stored; the
  // transport, group and pinned node only when this server has them.
  const traffic = {
    mimicry: state.settings.mimicry, decoy: state.settings.decoy,
    transport: chosenTransport(state.settings.transport, cfg, profile),
    ...nodeChoice(profile, cfg),
  };
  const mode = state.settings.mode;
  const started = mode === "tun"
    ? invoke("tun_start", { args: {
        config_text: cfg, bypass_cidrs: parseNetworks(state.settings.bypassCidrs), server_ips: serverHosts(cfg),
        direct_rules: directRules, traffic_options: traffic,
      } })
    : invoke("veil_start", { configText: cfg, directRules, trafficOptions: traffic });
  // A profile update during the session goes to this profile, whichever
  // is current by then; "No servers" names the group it asked for.
  session = { mode, started, profileId: profile.id, group: traffic.group };
  try {
    await started;
  } catch (e) {
    pushLog("connect failed: " + e);
    // A cancelled attempt has already been stopped; its failure is moot.
    if (session?.started !== started) return;
    session = null;
    fail(String(e));
  }
}

// A failed connect shows core's text in the column and the log in the
// pane (beside it when wide; behind it when narrow).
function fail(message) {
  liveStats.message = message;
  set({ status: "error", ...SESSION_ENDED, tab: "log", subpage: null });
}

function openElevationPrompt() {
  openModal({
    title: "Restart with administrator rights?",
    body: "All apps needs administrator rights to add Veil's network adapter and routes. Veil closes and opens again " +
          "after you confirm; your servers and settings stay. Only proxy apps works without them, for apps that use " +
          "SOCKS5 at 127.0.0.1:1080.",
    submitLabel: "Restart as administrator",
    cancelLabel: "Use only proxy apps",
    onSubmit: async () => {
      try {
        await invoke("request_elevation");
        toast("Confirm the system prompt to continue.");
      } catch (e) {
        throw new Error("Elevation declined: " + e);
      }
    },
    onCancel: async () => {
      patchSettings({ mode: "socks5" });
      await connect();
    },
  });
}

async function disconnect() {
  pushLog("disconnect requested");
  signingOut = false;
  try {
    await stopSession();
    liveStats.transport = "";
    liveStats.message = "";
    set({ status: "stopped", ...SESSION_ENDED });
    pushLog("stopped");
  } catch (e) {
    toast("Disconnect failed: " + e);
    pushLog("disconnect failed: " + e);
  }
}

// Stops the session in the mode it started in, after its start call
// settles. Leaves the status to the caller.
async function stopSession() {
  attempts++;
  const s = session;
  session = null;
  if (!s) return;
  await s.started.catch(() => {});
  await invoke(s.mode === "tun" ? "tun_stop" : "veil_stop");
}

// ─── devices ──────────────────────────────────────────────────

// Only a session that is up can ask its node for the user's devices.
const canListDevices = () => state.status === "connected" || state.status === "device_limit";

// Set while this device removes itself: core then ends the session,
// which is a sign-out, not a failure.
let signingOut = false;
// Counts device-list loads; only the latest one's answer is kept.
let deviceLoads = 0;

async function loadDevices() {
  if (!canListDevices()) return;
  const load = ++deviceLoads;
  set((s) => ({ devices: { ...s.devices, loading: true, error: "" } }));
  try {
    const list = await invoke("veil_devices");
    if (load === deviceLoads) set((s) => ({ devices: { ...s.devices, list, loading: false, error: "" } }));
  } catch (e) {
    if (load === deviceLoads) set((s) => ({ devices: { ...s.devices, loading: false, error: String(e) } }));
  }
}

// Frees another device's slot; this device asks first, since removing
// it signs it out.
async function removeDevice(device) {
  if (device.current) {
    openModal({
      title: "Sign out this device?",
      body: "Veil disconnects and frees this computer's slot. Connecting again takes a slot.",
      submitLabel: "Sign out",
      danger: true,
      onSubmit: () => signOut(device),
    });
    return;
  }
  if (state.devices.removing) return;
  set((s) => ({ devices: { ...s.devices, removing: device.id } }));
  try {
    await invoke("veil_remove_device", { id: device.id });
  } catch (e) {
    set((s) => ({ devices: { ...s.devices, removing: "" } }));
    toast("Couldn't remove the device: " + e);
    return;
  }
  pushLog("device removed");
  set((s) => ({ devices: { ...s.devices, removing: "", list: s.devices.list?.filter((d) => d.id !== device.id) ?? null } }));
  // A session at the limit reconnects by itself; Connected reloads the list.
  if (state.status === "connected") loadDevices();
}

async function signOut(device) {
  signingOut = true;
  try {
    await invoke("veil_remove_device", { id: device.id });
  } catch (e) {
    signingOut = false;
    throw new Error("Couldn't sign out: " + e);
  }
  pushLog("signed out this device");
}

// The panel's new link for the session's profile. It carries the user's
// key, so it goes into the stored profile and nowhere else: no log, no
// liveStats. TUN mode routes the new nodes' hosts around the tunnel.
async function takeProfileUpdate(e) {
  if (!session) return;
  const patch = sessionEventPatch(state, e, { profileId: session.profileId, now: Date.now() });
  if (!patch) return;
  set(patch);
  pushLog(`servers updated (${nodesOf(e.message).length})`);
  await persistProfiles().catch((err) => pushLog("profiles persist failed: " + err));
  if (session?.mode === "tun") {
    await invoke("tun_add_bypass", { hosts: serverHosts(e.message) }).catch((err) => pushLog("bypass routes: " + err));
  }
}

// ─── log ──────────────────────────────────────────────────────

// Adds a line to the Log tab, keeping the last 200.
function pushLog(text) {
  const entry = { time: new Date().toLocaleTimeString(), text };
  set((s) => ({ log: [...s.log, entry].slice(-200) }));
}

// Saves the session log where the user picks; the host shows the dialog.
async function exportLog() {
  try {
    if (await invoke("export_log")) toast("Log saved.");
  } catch (e) {
    toast("Export failed: " + e);
  }
}

async function copyLog() {
  try {
    await writeText(state.log.map((e) => `${e.time} ${e.text}`).join("\n"));
    toast("Copied.");
  } catch (e) {
    toast("Couldn't copy: " + e);
  }
}

// ─── updates ──────────────────────────────────────────────────

async function checkUpdate({ silent = false } = {}) {
  try {
    set({ update: await invoke("check_update") });
    pushLog(`update check: latest=${state.update.latest} ${state.update.update_available ? "(available)" : "(up to date)"}`);
    if (!silent && !state.update.update_available) toast(`Veil ${state.update.current} is the latest.`);
  } catch (e) {
    if (!silent) toast("Update check failed: " + e);
    pushLog("update check failed: " + e);
  }
  return state.update;
}

// Fired ~8 s after launch, past the moment the user typically clicks
// Connect. Silent when there is nothing new.
async function maybeAutoCheckUpdate() {
  const u = await checkUpdate({ silent: true });
  // The Settings row offers it too; never replace a dialog in use.
  if (!u?.update_available || dialogOpen()) return;
  openModal({
    title: `Veil ${u.latest} is available`,
    bodyNode: renderUpdateNotes(u.notes?.trim() || `Install ${u.latest}? Veil restarts to finish.`),
    submitLabel: "Restart and update",
    cancelLabel: "Later",
    onSubmit: () => { applyUpdate(); },
  });
}

// Downloads and installs the update, showing progress in the snackbar,
// then restarts the app.
let updateListeners = null;
function applyUpdate() {
  if (!state.update?.update_available || updateListeners) return;
  const latest = state.update.latest;
  const mb = (b) => (b / 1024 / 1024).toFixed(1);
  let lastShown = 0;
  const stop = () => { updateListeners?.forEach((off) => off()); updateListeners = null; };
  toast(`Downloading ${latest}…`);
  (async () => {
    try {
      updateListeners = [
        await listen("update-progress", (msg) => {
          const { downloaded = 0, total = 0 } = msg.payload || {};
          if (Date.now() - lastShown < 200) return;
          lastShown = Date.now();
          toast(total > 0
            ? `Downloading ${latest}… ${mb(downloaded)} of ${mb(total)} MB`
            : `Downloading ${latest}… ${mb(downloaded)} MB`);
        }),
        await listen("update-event", async (msg) => {
          if (msg.payload?.kind !== "finished") return;
          stop();
          toast("Update installed. Restarting…");
          await new Promise((r) => setTimeout(r, 1200));
          try { await relaunch(); }
          catch (e) { toast("Restart failed: " + e + ". Close Veil and open it again."); }
        }),
      ];
      await invoke("apply_update");
    } catch (e) {
      stop();
      toast("Update failed: " + e);
      pushLog("update apply failed: " + e);
    }
  })();
}

// ─── core's events ────────────────────────────────────────────
//
// Traffic events arrive every 250 ms. They update liveStats and
// throughput outside the store and patch the numbers in place; only
// status changes go through the store and re-render.

listen("veil-event", (msg) => {
  const e = msg.payload || {};
  // Before anything reads e.message: here it is the link with the user's key.
  if (e.type === 8) { takeProfileUpdate(e); return; }
  if (e.transport) liveStats.transport = e.transport;
  if (typeof e.bytes_tx === "number") liveStats.bytesTx = e.bytes_tx;
  if (typeof e.bytes_rx === "number") liveStats.bytesRx = e.bytes_rx;
  if (e.message)   liveStats.message   = e.message;
  switch (e.type) {
    // Core keeps a session up on its own: a drop (2) or a failed attempt
    // (3) is followed by another try, and only Stopped (6) is final.
    case 1: {
      const patch = sessionEventPatch(state, e, { profileId: session?.profileId, now: Date.now() });
      if (!patch) break;
      liveStats.message = "";
      set(patch);
      pushLog(e.remote ? `connected via ${e.transport} → ${e.remote}` : "connected");
      // A device admitted after a removal changes the list; an open
      // Devices page can load it now.
      if (state.devices.list || state.subpage === "devices") loadDevices();
      break;
    }
    case 2:
      pushLog("session dropped, reconnecting");
      if (signingOut || (state.status !== "connected" && state.status !== "device_limit")) break;
      liveStats.tunProgress = { label: "Reconnecting" };
      set({ status: "connecting", startedAt: 0 });
      break;
    case 3:
      pushLog("error: " + (e.message || "?"));
      if (e.message) patchStage(e.message);
      break;
    case 6: {
      // A stop the user asked for has already cleared the session.
      if (!session) break;
      pushLog("stopped: " + (e.message || "session ended"));
      const wasConnecting = state.status === "connecting";
      // The host has taken TUN's routes down; this releases the instance.
      stopSession().catch((err) => pushLog("stop failed: " + err));
      if (signingOut) {
        signingOut = false;
        liveStats.message = "";
        set({ status: "stopped", ...SESSION_ENDED });
      } else if (e.message || wasConnecting) fail(e.message || "The tunnel stopped before it connected.");
      else set({ status: "stopped", ...SESSION_ENDED });
      break;
    }
    case 4: {
      const now = performance.now();
      const dtMs = now - throughput.lastTs;
      // The first event after connect only sets the baseline.
      if (throughput.lastTs > 0 && dtMs >= 50) {
        const dt = dtMs / 1000;
        throughput.lastRateRx = Math.max(0, (liveStats.bytesRx - throughput.lastRx) / dt);
        throughput.lastRateTx = Math.max(0, (liveStats.bytesTx - throughput.lastTx) / dt);
      }
      throughput.lastTs = now;
      throughput.lastRx = liveStats.bytesRx;
      throughput.lastTx = liveStats.bytesTx;
      if (e.session) {
        const prev = liveStats.session;
        liveStats.session = e.session;
        set({ directRequired: e.session.direct_required });
        if (prev && e.session.reconnects > prev.reconnects) {
          pushLog(`session re-established (reconnect #${e.session.reconnects})`);
        }
      }
      patchLive();
      break;
    }
    case 7:
      // A late event from a session already stopped changes nothing.
      if (!session) break;
      set(sessionEventPatch(state, e, { profileId: session.profileId, now: Date.now() }));
      pushLog("device limit reached");
      loadDevices();
      break;
    case 9:
      if (!session) break;
      set(sessionEventPatch(state, e, { profileId: session.profileId, group: session.group, now: Date.now() }));
      pushLog("no servers to connect to");
      break;
    case 5:
      // A new attempt: its handshake replaces the last attempt's error.
      liveStats.message = "";
      liveStats.tunProgress = { label: `Handshake over ${transportLabel(e.transport)}` };
      patchStage(liveStats.tunProgress.label);
      pushLog(`transport switch: ${e.transport}`);
      break;
  }
});

listen("tray-action", (msg) => {
  if (msg.payload === "connect") connect();
  else if (msg.payload === "disconnect") disconnect();
});

// TUN bring-up steps (gateway probe, adapter, routes, DNS) while
// connecting; shown under the headline without a render.
listen("tun-progress", (msg) => {
  liveStats.tunProgress = msg.payload || null;
  pushLog(`tun: ${msg.payload?.label || "?"}`);
  if (msg.payload?.label) patchStage(msg.payload.label);
});

// ─── the actions views call ───────────────────────────────────

const app = {
  activeProfile, selectProfile, addServer, pasteServer, openAddServer, editProfile, deleteProfile,
  connect, disconnect, exportLog, copyLog,
  chooseGroup, pinNode, loadDevices, removeDevice, canListDevices, sessionLive,
  patchSettings, setAutostart, setMode,
  checkUpdate, applyUpdate,
  openTab, openSubpage,
  openExternal: (url) => openUrl(url).catch((e) => toast("Couldn't open the link: " + e)),
};

getVersion().then((appVersion) => set({ appVersion })).catch((e) => pushLog("app version unknown: " + e));
bootStore();
setTimeout(maybeAutoCheckUpdate, 8000);
