import assert from "node:assert/strict";
import { test } from "node:test";

import { connectView } from "./connectView.js";

const base = { message: "", stage: "", transport: "", hasServer: true };
const view = (status, extra = {}) => connectView({ ...base, status, ...extra });

test("not connected offers Connect, and disables it with no server", () => {
  for (const status of ["idle", "stopped"]) {
    const v = view(status);
    assert.equal(v.title, "Not connected");
    assert.equal(v.detail, "");
    assert.deepEqual(v.action, { label: "Connect", intent: "connect", icon: "power_settings_new", tonal: false, disabled: false });
  }
  assert.equal(view("idle", { hasServer: false }).action.disabled, true);
});

test("connecting shows the stage, a progress bar and Cancel", () => {
  const v = view("connecting", { stage: "Creating the network adapter" });
  assert.equal(v.title, "Connecting");
  assert.equal(v.detail, "Creating the network adapter");
  assert.equal(v.progress, true);
  assert.deepEqual(v.action, { label: "Cancel", intent: "stop", icon: null, tonal: true, disabled: false });
  assert.equal(view("connecting").detail, "Starting");
  // Core keeps retrying after a failed attempt; its reason shows meanwhile.
  assert.equal(view("connecting", { stage: "Reconnecting", message: "handshake: timeout" }).detail, "handshake: timeout");
});

test("connected names the transport and offers Disconnect", () => {
  const v = view("connected", { transport: "quic" });
  assert.equal(v.title, "Connected");
  assert.equal(v.detail, "Over QUIC");
  assert.equal(v.progress, false);
  assert.equal(v.action.label, "Disconnect");
  assert.equal(v.action.tonal, true);
  assert.equal(v.live, true);
  assert.equal(view("connecting").live, false);
  assert.equal(view("error").live, false);
});

test("a failure keeps core's whole message and offers Try again and the log", () => {
  const message = "no handshake with the server in 45s: " + "dial tcp 95.216.14.70:443: i/o timeout ".repeat(4);
  const v = view("error", { message });
  assert.equal(v.title, "Couldn't connect");
  assert.equal(v.detail, message);
  assert.equal(v.exportLog, true);
  assert.equal(v.action.label, "Try again");
  assert.equal(v.action.icon, "refresh");
  assert.equal(view("idle").exportLog, false);
});

test("the device limit keeps the session and offers Disconnect", () => {
  const v = view("device_limit");
  assert.equal(v.title, "Device limit reached");
  assert.equal(v.detail, "Remove a device to connect this one.");
  assert.equal(v.devices, true);
  assert.equal(v.live, false);
  assert.equal(v.progress, false);
  assert.equal(v.action.label, "Disconnect");
  assert.equal(view("connected").devices, false);
});

test("in All apps mode the device limit says the internet is paused", () => {
  assert.equal(view("device_limit", { allApps: true }).detail, "Your internet is paused until you remove a device or disconnect.");
});

test("with no servers to connect to, it says so and waits", () => {
  const v = view("connecting", { noNodes: { group: "" } });
  assert.equal(v.title, "No servers");
  assert.equal(v.detail, "This subscription has none right now. Veil connects when one is back.");
  assert.equal(v.progress, false);
  assert.equal(v.action.label, "Cancel");
  assert.equal(view("connecting", { noNodes: { group: "Germany" } }).detail,
    "Germany has none right now. Veil connects when one is back.");
});
