// The connect column's words for each tunnel status: its headline, the
// line under it and its one button, as on mobile
// (clients/mobile/src/tunnelStatus.js connectView). Pure, so it runs
// under `npm test`.

import { transportLabel } from "./profiles.js";

const stop = (label) => ({ label, intent: "stop", icon: null, tonal: true, disabled: false });

/**
 * status is the store's idle | stopped | connecting | connected |
 * device_limit | error; message is core's last error text: why it is
 * still retrying while connecting, or why it failed; stage is the TUN
 * bring-up step. noNodes ({ group }, null while there are servers):
 * core has no server to try for the session's group ("" for Auto).
 * allApps: the session captures all traffic (TUN), so at the device
 * limit the whole internet is paused. devices: the column lists the
 * user's devices to free a slot.
 */
export function connectView({ status, message, stage, transport, hasServer, noNodes = null, allApps = false }) {
  const connect = { label: "Connect", intent: "connect", icon: "power_settings_new", tonal: false, disabled: !hasServer };
  const view = { title: "Not connected", detail: "", progress: false, live: false, devices: false, action: connect, exportLog: false };
  switch (status) {
    case "connecting":
      if (noNodes) {
        const detail = `${noNodes.group || "This subscription"} has none right now. Veil connects when one is back.`;
        return { ...view, title: "No servers", detail, action: stop("Cancel") };
      }
      return { ...view, title: "Connecting", detail: message || stage || "Starting", progress: true, action: stop("Cancel") };
    case "device_limit": {
      const detail = allApps ? "Your internet is paused until you remove a device or disconnect." : "Remove a device to connect this one.";
      return { ...view, title: "Device limit reached", detail, devices: true, action: stop("Disconnect") };
    }
    case "connected":
      return { ...view, title: "Connected", detail: transport ? `Over ${transportLabel(transport)}` : "", live: true, action: stop("Disconnect") };
    case "error":
      return {
        ...view,
        title: "Couldn't connect",
        detail: message,
        exportLog: true,
        action: { ...connect, label: "Try again", icon: "refresh" },
      };
    default:
      return view;
  }
}
