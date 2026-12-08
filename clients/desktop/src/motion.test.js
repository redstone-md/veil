import { test } from "node:test";
import assert from "node:assert/strict";

import { motionBetween, sceneOf } from "./motion.js";

const scene = (patch) => ({ ...sceneOf({ status: "idle", tab: "servers", subpage: null, pageOpen: false }, false), ...patch });

test("the first render and a render of the same scene do not move", () => {
  assert.equal(motionBetween(null, scene()), null);
  assert.equal(motionBetween(scene(), scene()), null);
});

test("opening and closing a page slides forward and back", () => {
  assert.equal(motionBetween(scene(), scene({ subpage: "devices" })), "forward");
  assert.equal(motionBetween(scene({ subpage: "devices" }), scene()), "back");
  assert.equal(motionBetween(scene(), scene({ page: true })), "forward");
  assert.equal(motionBetween(scene({ page: true, subpage: "devices" }), scene()), "back");
});

test("a tab change outranks the status change it comes with", () => {
  assert.equal(motionBetween(scene(), scene({ tab: "log", status: "error" })), "tab");
  assert.equal(motionBetween(scene(), scene({ status: "connected" })), "status");
});

test("a wide window has no page to open", () => {
  assert.equal(sceneOf({ status: "idle", tab: "log", subpage: null, pageOpen: true }, false).page, false);
});
