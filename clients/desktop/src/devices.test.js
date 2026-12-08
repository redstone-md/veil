import assert from "node:assert/strict";
import { test } from "node:test";

import { lastSeen, sortDevices } from "./devices.js";

const NOW = 1_800_000_000_000;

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
