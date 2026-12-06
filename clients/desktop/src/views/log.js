// The Log tab: what the app did this session, newest at the bottom.
// Export log saves core's full session log, which this window only
// samples.

import { append, el, textButton } from "../dom.js";
import { state } from "../store.js";

export function renderLog(host, app) {
  const lines = state.log.length
    ? state.log.map((e) => el("div", null, el("time", null, e.time), e.text))
    : [el("div", { class: "muted" }, "Nothing yet. Connect to start the log.")];
  // A reader scrolled up to older lines stays there; at the bottom (or
  // on first open) the newest line stays in view.
  const old = document.querySelector(".log");
  const follow = !old || old.scrollHeight - old.scrollTop - old.clientHeight < 24;
  const keepTop = old?.scrollTop ?? 0;
  const log = el("div", { class: "log", tabindex: "0", "aria-label": "Session log" }, lines);

  append(host,
    el("div", { class: "log-tools" },
      el("p", null, "Stays on this computer until you export it"),
      el("div", { class: "acts" },
        textButton("content_copy", "Copy", app.copyLog),
        textButton("download", "Export log", app.exportLog))),
    log,
  );
  requestAnimationFrame(() => { log.scrollTop = follow ? log.scrollHeight : keepTop; });
}
