// The Settings tab (a page of its own in a narrow window). Every row
// here changes something; nothing is shown that does not.

import { append, el, icon, listItem, segmented, selectRow, smallButton, switchControl } from "../dom.js";
import { parseNetworks } from "../networks.js";
import { chosenTransport, groupsOf, nodeChoice, nodesOf, transportLabel, transportsOf } from "../profiles.js";
import { state } from "../store.js";

const SHAPING = [
  { value: "", label: "Off" },
  { value: "browse", label: "Browsing" },
  { value: "video", label: "Video" },
  { value: "msg", label: "Messaging" },
];
const MODES = [
  { value: "tun", label: "All apps" },
  { value: "socks5", label: "Only proxy apps" },
];
const SOURCE_URL = "https://github.com/redstone-md/veil";

export function renderSettings(host, app) {
  const s = state.settings;
  const networks = parseNetworks(s.bypassCidrs).length;

  append(host,
    el("div", { class: "subhead" }, "Connection"),
    listItem({ lead: "login", headline: "Start Veil when you sign in",
      trail: switchControl(s.autostart, app.setAutostart, "Start Veil when you sign in") }),
    listItem({ lead: "language", headline: "Russian sites bypass the VPN",
      support: state.directRequired ? "This server requires it" : "Takes effect on next connect",
      trail: switchControl(s.ruDirect || state.directRequired, (v) => app.patchSettings({ ruDirect: v }),
        "Russian sites bypass the VPN", state.directRequired) }),
    transportRow(app),
    listItem({ lead: "lan", headline: "What goes through the VPN", support: "Change it while disconnected" }),
    segmented(MODES, s.mode, app.setMode, "What goes through the VPN"),
    el("p", { class: "note" }, "All apps needs administrator rights. Proxy apps use SOCKS5 at 127.0.0.1:1080."),
    s.mode === "tun" ? listItem({
      lead: "alt_route", headline: "Networks that bypass the VPN",
      support: networks === 1 ? "1 network" : `${networks} networks`,
      trail: icon("chevron_right"), onClick: () => app.openSubpage("networks"),
    }) : null,
    listItem({ lead: "devices", headline: "Devices", trail: icon("chevron_right"),
      onClick: () => { app.openSubpage("devices"); app.loadDevices(); } }),

    el("div", { class: "subhead" }, "Traffic"),
    listItem({ lead: "graphic_eq", headline: "Cover traffic", support: "Sends decoy requests while idle. Uses data.",
      trail: switchControl(s.decoy, (v) => app.patchSettings({ decoy: v }), "Cover traffic") }),
    listItem({ lead: "tune", headline: "Traffic shaping", support: "Hides the VPN's traffic pattern from blockers. Slightly slower." }),
    segmented(SHAPING, s.mimicry || "", (v) => app.patchSettings({ mimicry: v }), "Traffic shaping"),

    pinRow(app),

    el("div", { class: "subhead" }, "About"),
    updateRow(app),
    listItem({ lead: "code", headline: "Source on GitHub", trail: icon("open_in_new"), onClick: () => app.openExternal(SOURCE_URL) }),
  );
}

// The active server's transports to choose from, when it has more than
// one: Auto races them all, a choice keeps only that one.
function transportRow(app) {
  const profile = app.activeProfile() || {};
  const config = profile.config || "";
  const transports = transportsOf(config, profile);
  if (transports.length < 2) return null;
  const options = [{ value: "", label: "Auto" }, ...transports.map((t) => ({ value: t, label: transportLabel(t) }))];
  return [
    listItem({ lead: "dns", headline: "Transport", support: "Auto tries each and keeps the one that answers" }),
    segmented(options, chosenTransport(state.settings.transport, config, profile), (v) => app.patchSettings({ transport: v }), "Transport"),
  ];
}

// The active server's nodes to pin one, when it has more than one: None
// lets core pick by latency and load within the group.
function pinRow(app) {
  const profile = app.activeProfile();
  const nodes = nodesOf(profile?.config || "").filter((n) => n.id);
  if (nodes.length < 2) return null;
  const named = groupsOf(profile.config).length > 1;
  return [
    el("div", { class: "subhead" }, "Advanced"),
    selectRow({
      id: "pin-select", lead: "dns", label: "Pinned server",
      options: [{ value: "", label: "None" }, ...nodes.map((n) => ({ value: n.id, label: named ? `${n.name} · ${n.groups.join(", ")}` : n.name }))],
      value: nodeChoice(profile, profile.config).node,
      onChange: (pinnedNode) => app.chooseNodes({ pinnedNode }),
      disabled: app.sessionLive(),
    }),
  ];
}

function updateRow(app) {
  const u = state.update;
  if (u?.update_available) {
    return listItem({ lead: "upgrade", headline: "Update available",
      support: `${u.current} → ${u.latest}`,
      trail: smallButton("Restart and update", app.applyUpdate, { tonal: true }) });
  }
  return listItem({ lead: "info", headline: "Version", support: state.appVersion,
    trail: smallButton("Check", () => app.checkUpdate()) });
}
