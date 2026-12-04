import { test } from "node:test";
import assert from "node:assert/strict";

import { migrateSettings } from "./traffic.js";

test("settings saved before both reached core start off once", () => {
  assert.deepEqual(migrateSettings({ mimicry: "browse", decoy: true, ruDirect: false }), {
    mimicry: "", decoy: false, ruDirect: false, version: 2,
  });
});

test("a choice made after the reset stands", () => {
  const settings = { mimicry: "video", decoy: true, version: 2 };
  assert.equal(migrateSettings(settings), settings);
});
