// Networks that bypass the VPN, a page under Settings: one row per
// network with a remove button, and a field to add one.

import { addField, append, el, iconButton, listItem } from "../dom.js";
import { addNetwork, parseNetworks, removeNetwork } from "../networks.js";
import { state } from "../store.js";

export function renderNetworks(host, app) {
  // Edits read the list as it is now, not as it was at this render:
  // two clicks can land before the next one.
  const stored = () => state.settings.bypassCidrs;
  const error = el("p", { class: "field-error", role: "alert" });
  const add = (input) => {
    const r = addNetwork(stored(), input.value);
    if (r.error) {
      error.textContent = r.error;
      return;
    }
    input.value = "";
    app.patchSettings({ bypassCidrs: r.stored });
  };

  append(host,
    el("p", { class: "note wide" }, "Traffic to these networks goes direct when all apps use the VPN. Veil's own servers always do."),
    parseNetworks(stored()).map((n) => listItem({
      lead: "lan",
      headline: el("span", { class: "code" }, n),
      trail: iconButton("close", `Remove ${n}`, () => app.patchSettings({ bypassCidrs: removeNetwork(stored(), n) })),
    })),
    addField({ id: "network", label: "Network", placeholder: "192.168.1.0/24", code: true, onAdd: add }),
    error,
  );
}
