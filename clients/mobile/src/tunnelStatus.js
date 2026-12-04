// What the connect screen says about the tunnel, as a reducer over
// what either platform can report. Pure, so it runs under `npm test`
// without React Native.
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
      return { ...state, stage: `Handshake over ${e.transport}`, error: "", transport: e.transport };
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

export const isLive = (state) => state.phase === "connecting" || state.phase === "connected";

/** The line under the status title while connecting or after a failure. */
export function tunnelDetail(state) {
  if (state.phase === "error") return state.error;
  return state.error ? `Retrying: ${state.error}` : state.stage;
}
