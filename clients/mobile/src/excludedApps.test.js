import assert from "node:assert/strict";
import { test } from "node:test";

import { PRESET_BASELINE, presetAdditions } from "./excludedApps.js";

const [a, b] = ["ru.ozon.app.android", "com.wildberries.ru"];

test("the first run ticks every installed preset app", () => {
  assert.deepEqual(presetAdditions([a, "org.example.app", b], [], []), { selected: [a, b], seen: [a, b] });
});

test("an installed preset app not seen before is ticked and marked seen", () => {
  assert.deepEqual(presetAdditions([a, b], [a], [a]), { selected: [a, b], seen: [a, b] });
});

test("a preset app the user unticked stays unticked", () => {
  assert.deepEqual(presetAdditions([a, b], [], [a, b]), { selected: [], seen: [a, b] });
});

test("a preset app that is not installed is not marked seen", () => {
  assert.deepEqual(presetAdditions([a], [a], [a]), { selected: [a], seen: [a] });
});

test("an install from before the preset ticks only the apps added since", () => {
  const unticked = "ru.sberbankmobile";
  const added = "ru.fns.lkfl";
  const selected = PRESET_BASELINE.filter((p) => p !== unticked);
  const result = presetAdditions([unticked, added], selected, PRESET_BASELINE);
  assert.ok(!result.selected.includes(unticked));
  assert.ok(result.selected.includes(added));
});
