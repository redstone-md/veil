import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { test } from "node:test";

import { ICONS } from "./icons.js";

// A name missing from the font renders as a "?" box, which no build step catches.
test("every icon the app names exists in MaterialCommunityIcons", () => {
  const require = createRequire(import.meta.url);
  const glyphMap = JSON.parse(readFileSync(require.resolve(
    "@expo/vector-icons/build/vendor/react-native-vector-icons/glyphmaps/MaterialCommunityIcons.json",
  ), "utf8"));
  const missing = Object.values(ICONS).filter((name) => !(name in glyphMap));
  assert.deepEqual(missing, []);
});
