// What the connect screen says about the tunnel: a reducer over what
// either platform can report, and connectView, the words and button
// for each phase. Pure, so it runs under `npm test` without React
// Native.
//
// Actions:
//   { kind: "start" } / { kind: "stop" }  the user's connect / disconnect
//   { kind: "fail", message }             the platform refused to start
//   { kind: "event", event }              a veil-event payload: libveil's
//                                         event, or the host's STOPPED
//   { kind: "metrics", metrics }          a veil_get_metrics poll
//   { kind: "restore", metrics }          the same, read once at launch
//
// "connected" comes only from core: its CONNECTED event, or metrics
// saying a session is up. Core's ERROR and DISCONNECTED are not the end,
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
};

export const idleTunnel = { phase: "idle", stage: "", error: "", transport: "", remote: "" };

export function reduceTunnel(state, action) {
  switch (action.kind) {
    case "start":
      return { ...idleTunnel, phase: "connecting", stage: "Starting the tunnel" };
    case "stop":
      return idleTunnel;
    case "fail":
      return failed(action.message);
    case "event":
      // Only a session the user wants up speaks for the tunnel.
      return isLive(state) ? applyEvent(state, action.event) : state;
    case "metrics":
      return state.phase === "connecting" && action.metrics.connected ? connected(state, action.metrics) : state;
    case "restore":
      return state.phase === "idle" ? restore(action.metrics) : state;
    default:
      return state;
  }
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
    case EVENT_TYPES.STOPPED:
      // A stop the user asked for has already made the tunnel idle.
      if (e.message) return failed(e.message);
      return state.phase === "connecting" ? failed("The tunnel stopped before it connected") : idleTunnel;
    default:
      return state;
  }
}

function restore(metrics) {
  if (metrics.connected) return connected(idleTunnel, metrics);
  if (metrics.running) return { ...idleTunnel, phase: "connecting", stage: "Reconnecting" };
  return idleTunnel;
}

const connected = (state, { transport, remote }) =>
  ({ ...state, phase: "connected", stage: "", error: "", transport: transport || "", remote: remote || "" });

const failed = (error) => ({ ...idleTunnel, phase: "error", error });

// Core's transport names (config.TransportType) as the user reads them.
const TRANSPORT_LABELS = { quic: "QUIC", wss: "WebSocket", reality: "Reality", masque: "MASQUE" };

/** A transport name for the user; one core adds later shows as sent. */
export const transportLabel = (transport) => TRANSPORT_LABELS[transport] ?? transport;

export const isLive = (state) => state.phase === "connecting" || state.phase === "connected";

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
      return { title: "Connecting", detail: tunnelDetail(state), action: stopAction("Cancel") };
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
