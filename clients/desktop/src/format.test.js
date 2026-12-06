import assert from "node:assert/strict";
import { test } from "node:test";

import { formatElapsed, formatLatency, formatRate } from "./format.js";

test("elapsed time reads like a clock, hours only once there are any", () => {
  assert.equal(formatElapsed(7), "0:07");
  assert.equal(formatElapsed(247), "4:07");
  assert.equal(formatElapsed(5047), "1:24:07");
});

test("a rate keeps one decimal below ten and drops it above", () => {
  assert.equal(formatRate(0), "0 B/s");
  assert.equal(formatRate(512), "512 B/s");
  assert.equal(formatRate(180 * 1024), "180 KB/s");
  assert.equal(formatRate(2.4 * 1024 * 1024), "2.4 MB/s");
});

test("latency is whole milliseconds, with a decimal under ten, and a dash before the first sample", () => {
  assert.equal(formatLatency(48.37), "48 ms");
  assert.equal(formatLatency(4.25), "4.3 ms");
  assert.equal(formatLatency(undefined), "—");
});
