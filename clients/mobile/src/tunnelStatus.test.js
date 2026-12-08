import assert from "node:assert/strict";
import { test } from "node:test";

import { EVENT_TYPES, connectView, idleTunnel, reduceTunnel, tunnelDetail } from "./tunnelStatus.js";
import { ICONS } from "./ui/icons.js";

const run = (...actions) => actions.reduce(reduceTunnel, idleTunnel);
const event = (e) => ({ kind: "event", event: e });

test("connected only once core reports the handshake", () => {
  const connecting = run({ kind: "start" }, event({ type: EVENT_TYPES.TRANSPORT_SWITCH, transport: "quic" }));
  assert.equal(connecting.phase, "connecting");
  assert.equal(tunnelDetail(connecting), "Handshake over QUIC");

  const up = reduceTunnel(connecting, event({ type: EVENT_TYPES.CONNECTED, transport: "quic", remote: "203.0.113.7:443" }));
  assert.equal(up.phase, "connected");
  assert.equal(up.transport, "quic");
});

test("a failed attempt keeps connecting and shows core's error, since core retries", () => {
  const retrying = run({ kind: "start" }, event({ type: EVENT_TYPES.ERROR, message: "handshake: EOF" }));
  assert.equal(retrying.phase, "connecting");
  assert.equal(tunnelDetail(retrying), "Retrying: handshake: EOF");

  const next = reduceTunnel(retrying, event({ type: EVENT_TYPES.TRANSPORT_SWITCH, transport: "wss" }));
  assert.equal(tunnelDetail(next), "Handshake over WebSocket");
});

test("a dropped session goes back to connecting while core reconnects", () => {
  const dropped = run(
    { kind: "start" },
    event({ type: EVENT_TYPES.CONNECTED, transport: "quic" }),
    event({ type: EVENT_TYPES.DISCONNECTED, transport: "quic" }),
  );
  assert.equal(dropped.phase, "connecting");
  assert.equal(tunnelDetail(dropped), "Reconnecting");
});

test("cancel from connecting is idle, and the dying session's events leave it so", () => {
  const cancelled = run(
    { kind: "start" },
    event({ type: EVENT_TYPES.TRANSPORT_SWITCH, transport: "quic" }),
    { kind: "stop" },
    event({ type: EVENT_TYPES.ERROR, message: "transport dial: context canceled" }),
    event({ type: EVENT_TYPES.DISCONNECTED }),
    event({ type: EVENT_TYPES.STOPPED, message: null }),
  );
  assert.deepEqual(cancelled, idleTunnel);
});

test("a tunnel stopped with a reason fails with that text, whatever arrives after", () => {
  const revoked = "VPN was turned off: another VPN app took over";
  const failed = run(
    { kind: "start" },
    event({ type: EVENT_TYPES.CONNECTED, transport: "quic" }),
    event({ type: EVENT_TYPES.STOPPED, message: revoked }),
    event({ type: EVENT_TYPES.DISCONNECTED, transport: "quic" }),
    event({ type: EVENT_TYPES.STOPPED }),
  );
  assert.equal(failed.phase, "error");
  assert.equal(tunnelDetail(failed), revoked);
});

test("a tunnel that stops unasked before connecting has failed, even without a reason", () => {
  const failed = run({ kind: "start" }, event({ type: EVENT_TYPES.STOPPED }));
  assert.equal(failed.phase, "error");
  assert.equal(tunnelDetail(failed), "The tunnel stopped before it connected");
});

test("a metrics snapshot with a live session connects a tunnel that is connecting", () => {
  const metrics = { running: true, connected: true, transport: "wss", remote: "203.0.113.7:443" };
  const up = run({ kind: "start" }, { kind: "metrics", metrics });
  assert.equal(up.phase, "connected");
  assert.equal(up.transport, "wss");

  // A poll that lands after the user's stop does not bring it back.
  assert.deepEqual(run({ kind: "start" }, { kind: "stop" }, { kind: "metrics", metrics }), idleTunnel);
});

test("on launch, a tunnel the service still runs is picked up from its metrics", () => {
  const up = run({ kind: "restore", metrics: { running: true, connected: true, transport: "quic" } });
  assert.equal(up.phase, "connected");

  const coming = run({ kind: "restore", metrics: { running: true, connected: false } });
  assert.equal(coming.phase, "connecting");

  assert.deepEqual(run({ kind: "restore", metrics: { running: false } }), idleTunnel);
});

test("a start the platform refuses fails with its text", () => {
  const failed = run({ kind: "start" }, { kind: "fail", message: "user denied VPN consent dialog" });
  assert.equal(failed.phase, "error");
  assert.equal(tunnelDetail(failed), "user denied VPN consent dialog");
});

// iOS relays the extension's buffered core events once a second, the
// newest traffic tick last, and sends STOPPED itself when the system
// takes the tunnel down, with the reason the extension left.
test("iOS: a relayed batch shows the stage, and only core's handshake connects", () => {
  const connecting = run(
    { kind: "start" },
    event({ type: EVENT_TYPES.TRANSPORT_SWITCH, transport: "quic" }),
    event({ type: EVENT_TYPES.TRAFFIC, bytes_tx: 120, bytes_rx: 300 }),
  );
  assert.equal(connecting.phase, "connecting");
  assert.equal(tunnelDetail(connecting), "Handshake over QUIC");

  const up = reduceTunnel(connecting, event({ type: EVENT_TYPES.CONNECTED, transport: "quic", remote: "203.0.113.7:443" }));
  assert.equal(up.phase, "connected");
  assert.equal(up.remote, "203.0.113.7:443");
});

test("iOS: a session that ends on its own fails with core's text, relayed and then from the host", () => {
  const reason = "session: keepalive timeout";
  const failed = run(
    { kind: "start" },
    event({ type: EVENT_TYPES.CONNECTED, transport: "quic" }),
    event({ type: EVENT_TYPES.STOPPED, message: reason }),
    event({ type: EVENT_TYPES.STOPPED, message: reason }),
  );
  assert.equal(failed.phase, "error");
  assert.equal(tunnelDetail(failed), reason);
});

test("idle offers to connect, or to add a server when there is none", () => {
  assert.deepEqual(connectView(idleTunnel, { hasServer: true }), {
    title: "Not connected", detail: "", action: { label: "Connect", intent: "connect", icon: ICONS.connect, tonal: false },
  });
  assert.deepEqual(connectView(idleTunnel, { hasServer: false }).action,
    { label: "Add a server", intent: "addServer", icon: ICONS.addServer, tonal: false });
});

test("connecting shows the stage and offers to cancel", () => {
  const retrying = run({ kind: "start" }, event({ type: EVENT_TYPES.ERROR, message: "handshake: EOF" }));
  assert.deepEqual(connectView(retrying, { hasServer: true }), {
    title: "Connecting", detail: "Retrying: handshake: EOF", action: { label: "Cancel", intent: "stop", icon: undefined, tonal: true },
  });
});

test("connected names the transport, when core said which, and offers to disconnect", () => {
  const up = run({ kind: "start" }, event({ type: EVENT_TYPES.CONNECTED, transport: "quic" }));
  assert.deepEqual(connectView(up, { hasServer: true }), {
    title: "Connected", detail: "Over QUIC", action: { label: "Disconnect", intent: "stop", icon: undefined, tonal: true },
  });
  const restored = reduceTunnel(idleTunnel, { kind: "restore", metrics: { connected: true } });
  assert.equal(connectView(restored, { hasServer: true }).detail, "");
});

test("a failure shows core's text and offers to try again", () => {
  const failed = run({ kind: "start" }, { kind: "fail", message: "user denied VPN consent dialog" });
  assert.deepEqual(connectView(failed, { hasServer: true }), {
    title: "Couldn't connect", detail: "user denied VPN consent dialog",
    action: { label: "Try again", intent: "connect", icon: ICONS.retry, tonal: false },
  });
});

test("a start with no handshake in time fails with core's text", () => {
  const reason = "no handshake with the server in 45s: transport dial: i/o timeout";
  const failed = run(
    { kind: "start" },
    event({ type: EVENT_TYPES.ERROR, message: "transport dial: i/o timeout" }),
    event({ type: EVENT_TYPES.STOPPED, message: reason }),
  );
  assert.equal(failed.phase, "error");
  assert.equal(tunnelDetail(failed), reason);
});

const limited = () => run(
  { kind: "start", profileId: "a", group: "" },
  event({ type: EVENT_TYPES.CONNECTED, transport: "quic", remote: "203.0.113.7:443" }),
  event({ type: EVENT_TYPES.DEVICE_LIMIT }),
);

test("at the device limit the session is held, says the internet is paused and offers to disconnect", () => {
  const held = limited();
  assert.equal(held.phase, "limited");
  assert.deepEqual(connectView(held, { hasServer: true }), {
    title: "Device limit reached",
    detail: "Your internet is paused until you remove a device or disconnect.",
    action: { label: "Disconnect", intent: "stop", icon: undefined, tonal: true },
  });
});

test("a held session that frees a slot reconnects and is admitted", () => {
  const admitted = [
    event({ type: EVENT_TYPES.DISCONNECTED }),
    event({ type: EVENT_TYPES.CONNECTED, transport: "quic", remote: "203.0.113.7:443" }),
  ].reduce(reduceTunnel, limited());
  assert.equal(admitted.phase, "connected");
});

test("a device limit the app missed is read from the metrics", () => {
  const metrics = { running: true, connected: true, device_limit: true };
  assert.equal(run({ kind: "restore", metrics }).phase, "limited");
  assert.equal(run({ kind: "start" }, { kind: "metrics", metrics }).phase, "limited");
  const up = run({ kind: "start" }, event({ type: EVENT_TYPES.CONNECTED, transport: "quic" }));
  const held = reduceTunnel(up, { kind: "metrics", metrics });
  assert.equal(held.phase, "limited");
  // A poll read before the admitting reconnect, landing after it, is undone by the next.
  assert.equal(reduceTunnel(held, { kind: "metrics", metrics: { running: true, connected: true, transport: "quic" } }).phase, "connected");
});

test("signing this device out ends the session as a disconnect, not a failure", () => {
  const signedOut = run(
    { kind: "start" },
    event({ type: EVENT_TYPES.CONNECTED, transport: "quic" }),
    event({ type: EVENT_TYPES.DEVICE_LIMIT }),
    { kind: "signOut" },
    event({ type: EVENT_TYPES.STOPPED, message: "session ended" }),
  );
  assert.deepEqual(signedOut, idleTunnel);

  const refused = run({ kind: "start" }, event({ type: EVENT_TYPES.CONNECTED }), { kind: "signOut" }, { kind: "signOutFailed" },
    event({ type: EVENT_TYPES.STOPPED, message: "session ended" }));
  assert.equal(refused.phase, "error");
});

test("with no servers for its group the session waits, and says so, until they are back", () => {
  for (const message of ["1", ""]) {
    const waiting = run(
      { kind: "start", profileId: "a", group: "Germany" },
      event({ type: EVENT_TYPES.NO_NODES, message }),
    );
    assert.deepEqual(connectView(waiting, { hasServer: true }), {
      title: "No servers",
      detail: "Germany has none right now. Veil connects when one is back.",
      action: { label: "Cancel", intent: "stop", icon: undefined, tonal: true },
    });
    const back = reduceTunnel(waiting, event({ type: EVENT_TYPES.NO_NODES, message: "0" }));
    assert.equal(connectView(back, { hasServer: true }).title, "Connecting");
  }
  const auto = run({ kind: "start" }, event({ type: EVENT_TYPES.NO_NODES, message: "1" }));
  assert.equal(connectView(auto, { hasServer: true }).detail, "This subscription has none right now. Veil connects when one is back.");
});

test("the session remembers which profile and group it started with", () => {
  const up = run({ kind: "start", profileId: "a", group: "Germany" }, event({ type: EVENT_TYPES.CONNECTED, transport: "quic" }));
  assert.equal(up.profileId, "a");
  assert.equal(up.group, "Germany");
  const restored = run({ kind: "restore", profileId: "b", group: "Germany", metrics: { running: true, connected: true } });
  assert.equal(restored.profileId, "b");
  assert.equal(restored.group, "Germany");
});

test("a poll read before a session event, landing after it, changes nothing", () => {
  const up = run({ kind: "start" }, event({ type: EVENT_TYPES.CONNECTED, transport: "quic", remote: "203.0.113.7:443" }));
  const held = reduceTunnel(up, event({ type: EVENT_TYPES.DEVICE_LIMIT }));
  const admitted = [
    event({ type: EVENT_TYPES.DISCONNECTED }),
    event({ type: EVENT_TYPES.CONNECTED, transport: "quic", remote: "203.0.113.7:443" }),
  ].reduce(reduceTunnel, held);
  const free = { running: true, connected: true, transport: "quic" };
  const limit = { running: true, connected: true, device_limit: true };

  // Read before core's device limit: the session stays held.
  assert.equal(reduceTunnel(held, { kind: "metrics", metrics: free, epoch: up.epoch }).phase, "limited");
  // Read before the admitting reconnect: the session stays connected.
  assert.equal(reduceTunnel(admitted, { kind: "metrics", metrics: limit, epoch: held.epoch }).phase, "connected");
  // A poll read since the last event still counts.
  assert.equal(reduceTunnel(admitted, { kind: "metrics", metrics: limit, epoch: admitted.epoch }).phase, "limited");
  // Traffic ticks are no session event.
  const ticked = reduceTunnel(admitted, event({ type: EVENT_TYPES.TRAFFIC, bytes_tx: 1, bytes_rx: 1 }));
  assert.equal(reduceTunnel(ticked, { kind: "metrics", metrics: limit, epoch: admitted.epoch }).phase, "limited");
});
