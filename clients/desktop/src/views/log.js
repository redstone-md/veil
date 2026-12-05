// The Log tab: what the app did this session, newest at the bottom.
// Export log saves core's full session log, which this window only
// samples.

import { append, el, textButton } from "../dom.js";
import { state } from "../store.js";

export function renderLog(host, app) {
  const lines = state.log.length
    ? state.log.map((line) => {
        const m = line.match(/^(\S+)\s+(.*)$/);
        return el("div", null, el("time", null, m ? m[1] : ""), m ? m[2] : line);
      })
    : [el("div", { class: "muted" }, "Nothing yet. Connect to start the log.")];
  const log = el("div", { class: "log", tabindex: "0", "aria-label": "Session log" }, lines);

  append(host,
    el("div", { class: "log-tools" },
      el("p", null, "Stays on this computer until you export it"),
      el("div", { class: "acts" },
        textButton("content_copy", "Copy", app.copyLog),
        textButton("download", "Export log", app.exportLog))),
    log,
  );
  requestAnimationFrame(() => { log.scrollTop = log.scrollHeight; });
}
