// Networks that bypass the VPN, a page under Settings: one row per
// network with a remove button, and a field to add one.

import { append, el, iconButton, listItem, smallButton } from "../dom.js";
import { addNetwork, parseNetworks, removeNetwork } from "../networks.js";
import { state } from "../store.js";

export function renderNetworks(host, app) {
  const stored = state.settings.bypassCidrs;
  const input = el("input", { type: "text", class: "box code", id: "network", placeholder: "192.168.1.0/24", spellcheck: "false", "aria-label": "Network" });
  const error = el("p", { class: "field-error", role: "alert" });
  const add = () => {
    const r = addNetwork(stored, input.value);
    if (r.error) {
      error.textContent = r.error;
      return;
    }
    input.value = "";
    app.patchSettings({ bypassCidrs: r.stored });
  };
  input.addEventListener("keydown", (ev) => { if (ev.key === "Enter") add(); });

  append(host,
    el("p", { class: "note wide" }, "Traffic to these networks goes direct when all apps use the VPN. Veil's own servers always do."),
    parseNetworks(stored).map((n) => listItem({
      lead: "lan",
      headline: el("span", { class: "code" }, n),
      trail: iconButton("close", `Remove ${n}`, () => app.patchSettings({ bypassCidrs: removeNetwork(stored, n) })),
    })),
    el("div", { class: "field-row" }, input, smallButton("Add", add, { tonal: true })),
    error,
  );
}
