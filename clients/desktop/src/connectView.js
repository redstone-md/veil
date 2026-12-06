// The connect column's words for each tunnel status: its headline, the
// line under it and its one button, as on mobile
// (clients/mobile/src/tunnelStatus.js connectView). Pure, so it runs
// under `npm test`.

import { transportLabel } from "./profiles.js";

const stop = (label) => ({ label, intent: "stop", icon: null, tonal: true, disabled: false });

/**
 * status is the store's idle | stopped | connecting | connected | error;
 * message is core's last error text: why it is still retrying while
 * connecting, or why it failed; stage is the TUN bring-up step.
 */
export function connectView({ status, message, stage, transport, hasServer }) {
  const connect = { label: "Connect", intent: "connect", icon: "power_settings_new", tonal: false, disabled: !hasServer };
  const view = { title: "Not connected", detail: "", progress: false, live: false, action: connect, exportLog: false };
  switch (status) {
    case "connecting":
      return { ...view, title: "Connecting", detail: message || stage || "Starting", progress: true, action: stop("Cancel") };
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
