import assert from "node:assert/strict";
import { test } from "node:test";

import { PRESET_BASELINE, RU_APPS, presetAdditions } from "./excludedApps.js";

const [a, b] = ["ru.ozon.app.android", "com.wildberries.ru"];

test("the preset covers tax, government and bank apps", () => {
  for (const pkg of [
    "com.gnivts.selfemployed",
    "ru.fns.lkfl",
    "ru.gosuslugi.auto",
    "ru.sigma.gisgkh",
    "ru.gosuslugi.goskey",
    "com.octopod.russianpost.client.android",
  ]) {
    assert.ok(RU_APPS.includes(pkg), pkg);
  }
});

test("an installed preset app not seen before is ticked and marked seen", () => {
  assert.deepEqual(presetAdditions([a, b], [a], [a]), { selected: [a, b], seen: [a, b] });
});

test("a preset app the user unticked stays unticked", () => {
  assert.deepEqual(presetAdditions([a, b], [], [a, b]), { selected: [], seen: [a, b] });
});

test("a preset app that is not installed is not marked seen", () => {
  assert.deepEqual(presetAdditions([], [], []), { selected: [], seen: [] });
  assert.deepEqual(presetAdditions([a], [], []), { selected: [a], seen: [a] });
});

test("installed apps outside the preset are left alone", () => {
  assert.deepEqual(presetAdditions(["org.example.app"], [], []), { selected: [], seen: [] });
});

test("an install from before the preset ticks only the apps added since", () => {
  const unticked = "ru.sberbankmobile";
  const added = "ru.fns.lkfl";
  const selected = PRESET_BASELINE.filter((p) => p !== unticked);
  const result = presetAdditions([unticked, added], selected, PRESET_BASELINE);
  assert.ok(!result.selected.includes(unticked));
  assert.ok(result.selected.includes(added));
});
