import assert from "node:assert/strict";
import { test } from "node:test";

import { composeLogExport } from "./logExport.js";

const exportedAt = new Date("2026-12-04T10:00:00Z");

test("the export holds the disconnect reason, then the older log, then the current one", () => {
  const text = composeLogExport({
    previous: "old line\n",
    current: "new line\n",
    disconnectError: "The VPN session failed (NEVPNConnectionErrorDomain 12)",
    exportedAt,
  });
  assert.equal(
    text,
    [
      "Veil session log, exported 2026-12-04T10:00:00.000Z",
      "Last disconnect error: The VPN session failed (NEVPNConnectionErrorDomain 12)",
      "",
      "--- veil.log.1 ---",
      "old line",
      "",
      "--- veil.log ---",
      "new line",
      "",
    ].join("\n"),
  );
});

test("missing files and no disconnect error still say so", () => {
  const text = composeLogExport({ previous: "", current: "", disconnectError: "", exportedAt });
  assert.equal(
    text,
    [
      "Veil session log, exported 2026-12-04T10:00:00.000Z",
      "Last disconnect error: none",
      "",
      "--- veil.log.1 ---",
      "(empty)",
      "",
      "--- veil.log ---",
      "(empty)",
      "",
    ].join("\n"),
  );
});
