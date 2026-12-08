// The connect column: the state in large type, the session's numbers
// while connected, the current server and one button. In a wide window
// it stays on the left; in a narrow one it is the whole window, with
// the app bar on top. Connected turns it green (style.css). At the
// device limit it lists the user's devices to free a slot; a server
// with several groups adds a group picker under the server row.

import { connectView } from "../connectView.js";
import { formatElapsed, formatLatency, formatRate } from "../format.js";
import { groupsOf, nodeChoice, serverSummary } from "../profiles.js";
import { append, el, icon, iconButton, listItem, selectRow, textButton } from "../dom.js";
import { deviceList } from "./devices.js";
import { liveStats, state, throughput } from "../store.js";

const elapsed = () => (state.startedAt ? Math.floor((Date.now() - state.startedAt) / 1000) : 0);

// The session's live numbers by element id, for the render and each tick.
const liveValues = () => ({
  timer: formatElapsed(elapsed()),
  "rate-down": formatRate(throughput.lastRateRx),
  "rate-up": formatRate(throughput.lastRateTx),
  latency: formatLatency(liveStats.session?.rtt_ms),
});

/** Fills host with the column; app carries the actions (see main.js). */
export function renderConnect(host, app, { narrow }) {
  const profile = app.activeProfile();
  const view = connectView({
    status: state.status,
    message: liveStats.message,
    stage: liveStats.tunProgress?.label || "",
    transport: liveStats.transport,
    hasServer: Boolean(profile),
    noNodes: state.noNodes,
    // The mode can't change while a session is live (setMode).
    allApps: state.settings.mode === "tun",
  });

  const live = view.live ? liveValues() : null;
  const detail = [];
  if (live) detail.push(el("div", { class: "timer", id: "timer" }, live.timer));
  if (view.detail) detail.push(el("p", { class: state.status === "error" ? "core" : "stage", id: "stage" }, view.detail));
  if (view.progress) detail.push(el("div", { class: "progress", role: "progressbar", "aria-label": "Connecting" }, el("span")));
  if (view.exportLog) detail.push(textButton("description", "Export log", app.exportLog));
  if (view.devices) detail.push(deviceList(app));

  const summary = profile ? serverSummary(profile.config) : null;
  const server = listItem({
    lead: "dns",
    headline: profile ? profile.name : "No server yet",
    support: profile ? summary.address : "Add one to connect",
    trail: narrow ? icon("chevron_right") : null,
    onClick: narrow ? () => app.openTab("servers") : undefined,
  });

  const { action } = view;
  const button = el("button", {
    class: "btn" + (action.tonal ? " tonal" : ""), disabled: action.disabled,
    onclick: action.intent === "connect" ? app.connect : app.disconnect,
  }, action.icon ? icon(action.icon) : null, action.label);

  append(host,
    narrow ? el("header", { class: "app-bar" }, el("h1", null, "Veil"), el("div", null,
      iconButton("description", "Log", () => app.openTab("log")),
      iconButton("settings", "Settings", () => app.openTab("settings")))) : null,
    el("div", { class: "state", "aria-live": "polite" }, el("h1", null, view.title), detail),
    el("div", { class: "spacer" }),
    live ? sessionStats(live) : null,
    el("div", { class: "server" }, server, profile ? groupRow(profile, app) : null),
    el("div", { class: "action" }, button),
  );
}

// Auto and each of the server's groups, when it has more than one. The
// choice applies on the next connect, so it is fixed while connected.
function groupRow(profile, app) {
  const groups = groupsOf(profile.config);
  if (groups.length < 2) return null;
  return selectRow({
    id: "group-select", lead: "public", label: "Server group",
    options: [{ value: "", label: "Auto" }, ...groups.map((g) => ({ value: g.id, label: g.name }))],
    value: nodeChoice(profile, profile.config).group,
    onChange: (group) => app.chooseNodes({ group, pinnedNode: "" }),
    disabled: app.sessionLive(),
  });
}

function sessionStats(live) {
  const cell = (id, label) => el("div", null, el("b", { id }, live[id]), el("span", null, label));
  return el("div", { class: "session-stats" }, cell("rate-down", "Download"), cell("rate-up", "Upload"), cell("latency", "Latency"));
}

/** Updates the timer and the session's numbers in place, without a render. */
export function patchLive() {
  if (state.status !== "connected") return;
  for (const [id, text] of Object.entries(liveValues())) {
    const node = document.getElementById(id);
    if (node) node.textContent = text;
  }
}

/** While connecting, shows the TUN bring-up step without a render. */
export function patchStage(label) {
  const n = document.getElementById("stage");
  if (n && state.status === "connecting") n.textContent = label;
}
