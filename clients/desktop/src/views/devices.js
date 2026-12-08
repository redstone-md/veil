// The user's devices as the connected node lists them: the Devices page
// under Settings, and the list the connect column shows at the device
// limit. Remove frees a device's slot; on this device it signs out.

import { append, el, listItem, smallButton, textButton } from "../dom.js";
import { lastSeen, sortDevices } from "../devices.js";
import { state } from "../store.js";

/** The Devices page. */
export function renderDevices(host, app) {
  if (!app.canListDevices()) {
    append(host, el("p", { class: "note wide" }, "Connect to see the devices on this server."));
    return;
  }
  append(host, deviceList(app));
}

/** The device list with its loading and failed states; app carries the actions (see main.js). */
export function deviceList(app) {
  const { list, loading, error, removing } = state.devices;
  const now = Date.now();
  return el("div", { class: "device-list", "aria-busy": String(loading) },
    loading && !list ? el("div", { class: "progress", role: "progressbar", "aria-label": "Loading devices" }, el("span")) : null,
    error ? el("div", { class: "device-error" },
      el("p", { class: "field-error", role: "alert" }, error),
      textButton("refresh", "Try again", app.loadDevices)) : null,
    list && list.length === 0 ? el("p", { class: "note wide" }, "No devices yet.") : null,
    sortDevices(list || []).map((d) => {
      const name = d.name || "Unnamed device";
      const action = d.current ? "Sign out" : "Remove";
      return listItem({
        lead: "devices",
        headline: name,
        support: d.current ? "This device" : lastSeen(d.last_seen, now),
        trail: smallButton(action, () => app.removeDevice(d), { label: `${action} ${name}`, disabled: Boolean(removing) }),
      });
    }));
}
