import assert from "node:assert/strict";
import { test } from "node:test";

import { captureLifted, lastSeen, profileUpdated, sessionEventPatch, sortDevices } from "./devices.js";

const link = (config) => "veil://" + Buffer.from(JSON.stringify(config)).toString("base64url");
const node = (ID, Group) => ({ ID, Name: ID, Group, ServerStaticKeyB64: "a2V5", Servers: [{ Type: "quic", Addr: `${ID}.example:443` }] });

const oldLink = link({ Servers: [{ Type: "quic", Addr: "old.example:443" }], ServerStaticKeyB64: "a2V5" });
const newLink = link({ Nodes: [node("n1", "Germany"), node("n2", "Netherlands")] });

const profiles = [
  { id: "a", name: "Work", config: oldLink, group: "Germany", pinnedNode: "n1" },
  { id: "b", name: "Home", config: oldLink },
];
const at = (status, extra = {}) => ({ status, profiles, noNodes: null, ...extra });
const NOW = 1_800_000_000_000;

test("a device-limit event puts the session in the device_limit state", () => {
  assert.deepEqual(sessionEventPatch(at("connected"), { type: 7 }, { profileId: "a", now: NOW }), { status: "device_limit", startedAt: 0 });
});

test("a profile update replaces the session's profile config and keeps its name", () => {
  const patch = sessionEventPatch(at("connected"), { type: 8, message: newLink }, { profileId: "a", now: NOW });
  assert.equal(patch.profiles[0].config, newLink);
  assert.equal(patch.profiles[0].name, "Work");
  assert.deepEqual(patch.profiles[1], profiles[1]);
  // The link carries the user's key: it lands in the profile and nowhere else.
  assert.deepEqual(Object.keys(patch), ["profiles"]);
});

test("a profile update keeps the group and pinned node it still has, and drops the rest", () => {
  assert.deepEqual(profileUpdated(profiles, "a", newLink)[0], { id: "a", name: "Work", config: newLink, group: "Germany", pinnedNode: "n1" });
  const shrunk = link({ Nodes: [node("n2", "Netherlands")] });
  assert.deepEqual(profileUpdated(profiles, "a", shrunk)[0], { id: "a", name: "Work", config: shrunk, group: "", pinnedNode: "" });
});

test("a profile update for a profile deleted since connecting changes nothing", () => {
  assert.equal(sessionEventPatch(at("connected"), { type: 8, message: newLink }, { profileId: "gone", now: NOW }), null);
});

test("core's Connected admits the device; the TUN host's own Connected only ends connecting", () => {
  const real = { type: 1, remote: "95.216.14.70:443", transport: "quic" };
  assert.deepEqual(sessionEventPatch(at("device_limit", { noNodes: { group: "" } }), real, { profileId: "a", now: NOW }),
    { status: "connected", startedAt: NOW, noNodes: null });
  assert.equal(sessionEventPatch(at("device_limit"), { type: 1 }, { profileId: "a", now: NOW }), null);
  assert.equal(sessionEventPatch(at("connected"), { type: 1 }, { profileId: "a", now: NOW }), null);
  assert.deepEqual(sessionEventPatch(at("connecting"), { type: 1 }, { profileId: "a", now: NOW }),
    { status: "connected", startedAt: NOW, noNodes: null });
});

test("a no-nodes event marks the session as waiting for servers of the group it asked for", () => {
  for (const message of ["1", ""]) {
    assert.deepEqual(sessionEventPatch(at("connecting"), { type: 9, message }, { profileId: "a", group: "Germany", now: NOW }),
      { noNodes: { group: "Germany" } });
  }
});

test("a no-nodes event saying servers are back clears the wait", () => {
  assert.deepEqual(sessionEventPatch(at("connecting", { noNodes: { group: "" } }), { type: 9, message: "0" }, { profileId: "a", now: NOW }),
    { noNodes: null });
});

test("TUN capture lifts at the device limit and returns only when core admits the device", () => {
  const limit = { type: 7 };
  const admitted = { type: 1, remote: "95.216.14.70:443" };
  // The limit may arrive before tun_start returns; it lifts all the same.
  assert.equal(captureLifted(false, limit), true);
  // A drop and the TUN host's own Connected keep it lifted.
  assert.equal(captureLifted(true, { type: 2 }), true);
  assert.equal(captureLifted(true, { type: 1 }), true);
  assert.equal(captureLifted(true, admitted), false);
  assert.equal(captureLifted(false, admitted), false);
  assert.equal(captureLifted(false, { type: 4 }), false);
});

test("this device leads the list, then the most recently seen", () => {
  const list = [
    { id: "1", name: "old", last_seen: 100, current: false },
    { id: "2", name: "me", last_seen: 50, current: true },
    { id: "3", name: "new", last_seen: 200, current: false },
  ];
  assert.deepEqual(sortDevices(list).map((d) => d.name), ["me", "new", "old"]);
});

test("a device's last session reads in days", () => {
  const s = NOW / 1000;
  assert.equal(lastSeen(0, NOW), "");
  assert.equal(lastSeen(s - 3600, NOW), "Seen today");
  assert.equal(lastSeen(s - 30 * 3600, NOW), "Seen yesterday");
  assert.equal(lastSeen(s - 5 * 86400, NOW), "Seen 5 days ago");
  assert.equal(lastSeen(s - 40 * 86400, NOW), "Seen a month ago");
  assert.equal(lastSeen(s - 100 * 86400, NOW), "Seen 3 months ago");
});
