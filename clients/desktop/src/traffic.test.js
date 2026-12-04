import { test } from "node:test";
import assert from "node:assert/strict";

import { migrateSettings, trafficOptions } from "./traffic.js";

test("the chosen mimicry and decoy become core's traffic options", () => {
  assert.deepEqual(trafficOptions({ mimicry: "browse", decoy: true }), { mimicry: "browse", decoy: true });
});

test("the msg choice is core's messaging profile", () => {
  assert.deepEqual(trafficOptions({ mimicry: "msg", decoy: false }), { mimicry: "messaging", decoy: false });
});

test("off, or a choice core doesn't know, is no shaping", () => {
  assert.deepEqual(trafficOptions({ mimicry: "", decoy: false }), { mimicry: "", decoy: false });
  assert.deepEqual(trafficOptions({ mimicry: "turbo" }), { mimicry: "", decoy: false });
});

test("settings saved before both reached core start off once", () => {
  assert.deepEqual(migrateSettings({ mimicry: "browse", decoy: true, ruDirect: false }), {
    mimicry: "", decoy: false, ruDirect: false, version: 2,
  });
});

test("a choice made after the reset stands", () => {
  const settings = { mimicry: "video", decoy: true, version: 2 };
  assert.equal(migrateSettings(settings), settings);
});
