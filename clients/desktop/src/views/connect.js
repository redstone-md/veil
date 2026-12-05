// The connect column: the state in large type, the session's numbers
// while connected, the current server and one button. In a wide window
// it stays on the left; in a narrow one it is the whole window, with
// the app bar on top. Connected turns it green (style.css).

import { connectView } from "../connectView.js";
import { formatElapsed, formatLatency, formatRate } from "../format.js";
import { serverSummary } from "../profiles.js";
import { append, el, icon, iconButton, listItem, textButton } from "../dom.js";
import { liveStats, state, throughput } from "../store.js";

const elapsed = () => (state.startedAt ? Math.floor((Date.now() - state.startedAt) / 1000) : 0);

/** Fills host with the column; app carries the actions (see main.js). */
export function renderConnect(host, app, { narrow }) {
  const profile = app.activeProfile();
  const view = connectView({
    status: state.status,
    message: liveStats.message,
    stage: liveStats.tunProgress?.label || "",
    transport: liveStats.transport,
    hasServer: Boolean(profile),
  });

  const detail = [];
  if (state.status === "connected") detail.push(el("div", { class: "timer", id: "timer" }, formatElapsed(elapsed())));
  if (view.detail) detail.push(el("p", { class: state.status === "error" ? "core" : "stage", id: "stage" }, view.detail));
  if (view.progress) detail.push(el("div", { class: "progress", role: "progressbar", "aria-label": "Connecting" }, el("span")));
  if (view.exportLog) detail.push(textButton("description", "Export log", app.exportLog));

  const summary = profile ? serverSummary(profile.config) : null;
  const server = listItem({
    lead: "dns",
    headline: profile ? profile.name : "No server yet",
    support: profile ? summary.address : "Add one to connect",
    trail: narrow ? icon("chevron_right") : null,
    onClick: narrow ? () => app.openNarrow("servers") : undefined,
  });

  const { action } = view;
  const button = el("button", {
    class: "btn" + (action.tonal ? " tonal" : ""), disabled: action.disabled,
    onclick: action.intent === "connect" ? app.connect : app.disconnect,
  }, action.icon ? icon(action.icon) : null, action.label);

  append(host,
    narrow ? el("header", { class: "app-bar" }, el("h1", null, "Veil"), iconButton("settings", "Settings", () => app.openNarrow("settings"))) : null,
    el("div", { class: "state", "aria-live": "polite" }, el("h1", null, view.title), detail),
    el("div", { class: "spacer" }),
    state.status === "connected" ? trio() : null,
    el("div", { class: "server" }, server),
    el("div", { class: "action" }, button),
  );
}

function trio() {
  const cell = (id, value, label) => el("div", null, el("b", { id }, value), el("span", null, label));
  return el("div", { class: "trio" },
    cell("rate-down", formatRate(throughput.lastRateRx), "Download"),
    cell("rate-up", formatRate(throughput.lastRateTx), "Upload"),
    cell("latency", formatLatency(liveStats.session?.rtt_ms), "Latency"));
}

/** Updates the timer and the session's numbers in place, without a render. */
export function patchLive() {
  if (state.status !== "connected") return;
  const set = (id, text) => { const n = document.getElementById(id); if (n) n.textContent = text; };
  set("timer", formatElapsed(elapsed()));
  set("rate-down", formatRate(throughput.lastRateRx));
  set("rate-up", formatRate(throughput.lastRateTx));
  set("latency", formatLatency(liveStats.session?.rtt_ms));
}

/** While connecting, shows the TUN bring-up step without a render. */
export function patchStage(label) {
  const n = document.getElementById("stage");
  if (n && state.status === "connecting") n.textContent = label;
}
