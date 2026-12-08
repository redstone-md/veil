import assert from "node:assert/strict";
import { test } from "node:test";

import { lastSeen, profileUpdated, sortDevices } from "./devices.js";

const link = (config) => `veil://${Buffer.from(JSON.stringify(config)).toString("base64url")}`;
const node = (ID, Group) => ({ ID, Name: ID, Group, ServerStaticKeyB64: "a2V5", Servers: [{ Type: "quic", Addr: `${ID}.example:443` }] });
const key = { StaticKeyInlineB64: "Y2xpZW50LXByaXZhdGUta2V5" };

const oldLink = link({ Servers: [{ Type: "quic", Addr: "old.example:443" }], ServerStaticKeyB64: "a2V5", ...key });
const newLink = link({ Nodes: [node("n1", "Germany"), node("n2", "Netherlands")], ...key });

const profiles = [
  { id: "a", name: "Work", config: oldLink, group: "Germany", pinnedNode: "n1" },
  { id: "b", name: "Home", config: oldLink },
];

test("a profile update replaces the stored link and keeps the profile's name", () => {
  const [work, home] = profileUpdated(profiles, "a", newLink);
  assert.equal(work.config, newLink);
  assert.equal(work.name, "Work");
  assert.equal(home, profiles[1]);
});

test("a profile update keeps the group and pinned node the link still has, and drops the rest", () => {
  assert.deepEqual(profileUpdated(profiles, "a", newLink)[0], { ...profiles[0], config: newLink });
  const shrunk = link({ Nodes: [node("n2", "Netherlands")], ...key });
  assert.deepEqual(profileUpdated(profiles, "a", shrunk)[0], { ...profiles[0], config: shrunk, group: "", pinnedNode: "" });
});

test("a profile update for a profile deleted since connecting, or with a broken link, changes nothing", () => {
  assert.equal(profileUpdated(profiles, "gone", newLink), profiles);
  assert.equal(profileUpdated(profiles, "a", "veil://broken"), profiles);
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
  const now = 1_800_000_000_000;
  const s = now / 1000;
  assert.equal(lastSeen(0, now), "");
  assert.equal(lastSeen(s - 3600, now), "Seen today");
  assert.equal(lastSeen(s - 30 * 3600, now), "Seen yesterday");
  assert.equal(lastSeen(s - 5 * 86400, now), "Seen 5 days ago");
  assert.equal(lastSeen(s - 40 * 86400, now), "Seen a month ago");
  assert.equal(lastSeen(s - 100 * 86400, now), "Seen 3 months ago");
});
