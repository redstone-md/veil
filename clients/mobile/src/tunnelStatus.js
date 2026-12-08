// What the connect screen says about the tunnel: a reducer over what
// either platform can report, and connectView, the words and button
// for each phase. Pure, so it runs under `npm test` without React
// Native.
//
// Actions:
//   { kind: "start", profileId, group }   the user's connect, with the
//                                         profile and group ("" Auto) it asks for
//   { kind: "stop" }                      the user's disconnect
//   { kind: "fail", message }             the platform refused to start
//   { kind: "event", event }              a veil-event payload: libveil's
//                                         event, or the host's STOPPED
//   { kind: "metrics", metrics, epoch }   a veil_get_metrics poll, with the
//                                         state's epoch when it was asked
//   { kind: "restore", metrics, profileId, group }  the same, read once at
//                                         launch, with the profile and
//                                         group last connected
//   { kind: "signOut" } / { kind: "signOutFailed" }  this device's removal
//                                         from the user's devices, asked
//                                         for and refused
//
// "connected" comes only from core: its CONNECTED event, or metrics
// saying a session is up. "limited" is a session the user's device
// limit holds: up, carrying no traffic, until a device is removed. Core's ERROR and DISCONNECTED are not the end,
// since core keeps retrying; the tunnel is down only on STOPPED.

import { ICONS } from "./ui/icons.js";

// veil-event types: libveil's VeilEventType (veil.h).
export const EVENT_TYPES = {
  CONNECTED: 1,
  DISCONNECTED: 2,
  ERROR: 3,
  TRAFFIC: 4,
  TRANSPORT_SWITCH: 5,
  // The tunnel is down for good; message, when set, says why.
  STOPPED: 6,
  // The user's device limit holds the session (once per session).
  DEVICE_LIMIT: 7,
  // The panel's new link for the profile, the user's key in it: the
  // app stores it and passes it nowhere else (see appStore).
  PROFILE_UPDATE: 8,
  // message "1" (or "" from an older core): no server for the chosen
  // group, core waits for one; "0": there is one again.
  NO_NODES: 9,
};

// profileId and group: what the session started with. noNodes: core has
// no server to try. signingOut: this device is being removed, so the
// session's end is a sign-out. epoch counts the session events
// (SESSION_EVENTS) taken, so a poll asked before one is known as stale.
export const idleTunnel = {
  phase: "idle", stage: "", error: "", transport: "", remote: "",
  profileId: null, group: "", noNodes: false, signingOut: false, epoch: 0,
};

// The events that move the session between connecting, connected and
// held at the device limit.
const SESSION_EVENTS = [EVENT_TYPES.CONNECTED, EVENT_TYPES.DISCONNECTED, EVENT_TYPES.DEVICE_LIMIT];

export function reduceTunnel(state, action) {
  switch (action.kind) {
    case "start":
      return {
        ...idleTunnel, phase: "connecting", stage: "Starting the tunnel",
        profileId: action.profileId ?? null, group: action.group ?? "",
      };
    case "stop":
      return idleTunnel;
    case "fail":
      return failed(action.message);
    case "event":
      // Only a session the user wants up speaks for the tunnel.
      return isLive(state) ? takeEvent(state, action.event) : state;
    case "metrics":
      // A poll asked before the latest session event says less than it.
      if (action.epoch !== undefined && action.epoch !== state.epoch) return state;
      return isLive(state) ? applyMetrics(state, action.metrics) : state;
    case "restore":
      return state.phase === "idle" ? restore(action) : state;
    case "signOut":
      return isLive(state) ? { ...state, signingOut: true } : state;
    case "signOutFailed":
      return { ...state, signingOut: false };
    default:
      return state;
  }
}

function takeEvent(state, e) {
  const next = applyEvent(state, e);
  return SESSION_EVENTS.includes(e.type) && isLive(next) ? { ...next, epoch: state.epoch + 1 } : next;
}

function applyEvent(state, e) {
  switch (e.type) {
    case EVENT_TYPES.TRANSPORT_SWITCH:
      return { ...state, stage: `Handshake over ${transportLabel(e.transport)}`, error: "", transport: e.transport };
    case EVENT_TYPES.CONNECTED:
      return connected(state, e);
    case EVENT_TYPES.DISCONNECTED:
      return { ...state, phase: "connecting", stage: "Reconnecting" };
    case EVENT_TYPES.ERROR:
      return { ...state, error: e.message };
    case EVENT_TYPES.DEVICE_LIMIT:
      return limited(state);
    case EVENT_TYPES.NO_NODES:
      return { ...state, noNodes: e.message !== "0" };
    case EVENT_TYPES.STOPPED:
      // A stop the user asked for has already made the tunnel idle; a
      // sign-out ends the session as one.
      if (state.signingOut) return idleTunnel;
      if (e.message) return failed(e.message);
      return state.phase === "connecting" ? failed("The tunnel stopped before it connected") : idleTunnel;
    default:
      return state;
  }
}

// A poll connects a session still connecting, holds one whose
// device-limit event the app missed (its JS restarted), and releases
// one held since then.
function applyMetrics(state, metrics) {
  if (!metrics.connected) return state;
  if (metrics.device_limit) return state.phase === "limited" ? state : limited(state);
  return state.phase === "connecting" || state.phase === "limited" ? connected(state, metrics) : state;
}

function restore({ metrics, profileId = null, group = "" }) {
  const session = { ...idleTunnel, profileId, group };
  if (metrics.connected) return metrics.device_limit ? limited(session) : connected(session, metrics);
  if (metrics.running) return { ...session, phase: "connecting", stage: "Reconnecting" };
  return idleTunnel;
}

const connected = (state, { transport, remote }) => ({
  ...state, phase: "connected", stage: "", error: "", transport: transport || "", remote: remote || "", noNodes: false,
});

const limited = (state) => ({ ...state, phase: "limited", stage: "", error: "", noNodes: false });

const failed = (error) => ({ ...idleTunnel, phase: "error", error });

// Core's transport names (config.TransportType) as the user reads them.
const TRANSPORT_LABELS = { quic: "QUIC", wss: "WebSocket", reality: "Reality", masque: "MASQUE" };

/** A transport name for the user; one core adds later shows as sent. */
export const transportLabel = (transport) => TRANSPORT_LABELS[transport] ?? transport;

export const isLive = (state) => state.phase === "connecting" || state.phase === "connected" || state.phase === "limited";

/**
 * The connect screen's headline, the line under it and its one button.
 * The button's intent is "connect", "stop" (cancel or disconnect) or,
 * with no server to connect to, "addServer".
 */
export function connectView(state, { hasServer }) {
  const connect = hasServer
    ? { label: "Connect", intent: "connect", icon: ICONS.connect, tonal: false }
    : { label: "Add a server", intent: "addServer", icon: ICONS.addServer, tonal: false };
  switch (state.phase) {
    case "connecting":
      if (state.noNodes) {
        const detail = `${state.group || "This subscription"} has none right now. Veil connects when one is back.`;
        return { title: "No servers", detail, action: stopAction("Cancel") };
      }
      return { title: "Connecting", detail: tunnelDetail(state), action: stopAction("Cancel") };
    case "limited":
      return {
        title: "Device limit reached",
        detail: "Your internet is paused until you remove a device or disconnect.",
        action: stopAction("Disconnect"),
      };
    case "connected":
      return {
        title: "Connected",
        detail: state.transport ? `Over ${transportLabel(state.transport)}` : "",
        action: stopAction("Disconnect"),
      };
    case "error":
      return {
        title: "Couldn't connect",
        detail: tunnelDetail(state),
        action: hasServer ? { ...connect, label: "Try again", icon: ICONS.retry } : connect,
      };
    default:
      return { title: "Not connected", detail: "", action: connect };
  }
}

const stopAction = (label) => ({ label, intent: "stop", icon: undefined, tonal: true });

/** The line under the status title while connecting or after a failure. */
export function tunnelDetail(state) {
  if (state.phase === "error") return state.error;
  return state.error ? `Retrying: ${state.error}` : state.stage;
}
