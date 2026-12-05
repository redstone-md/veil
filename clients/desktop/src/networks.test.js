import assert from "node:assert/strict";
import { test } from "node:test";

import { addNetwork, parseNetworks, removeNetwork } from "./networks.js";

test("a list saved by the old text box reads back without comments or blank lines", () => {
  assert.deepEqual(parseNetworks("192.168.0.0/16\r\n# Apex\n\n52.40.0.0/14 # edge\n"), ["192.168.0.0/16", "52.40.0.0/14"]);
  assert.deepEqual(parseNetworks(""), []);
  assert.deepEqual(parseNetworks(undefined), []);
});

test("a network is added to the end of the clean list", () => {
  assert.deepEqual(addNetwork("10.0.0.0/8", "192.168.1.0/24"), { stored: "10.0.0.0/8\n192.168.1.0/24" });
  assert.deepEqual(addNetwork("", " fd00::/8 "), { stored: "fd00::/8" });
});

test("a network already in the list is refused", () => {
  assert.deepEqual(addNetwork("10.0.0.0/8", "10.0.0.0/8"), { error: "Already in the list." });
});

test("anything but a network with a prefix is refused", () => {
  const error = { error: "Enter a network like 192.168.1.0/24." };
  for (const bad of ["300.1.1.0/24", "10.0.0.0", "10.0.0.0/33", "fd00::/129", "example.com/24", ""]) {
    assert.deepEqual(addNetwork("", bad), error, bad);
  }
});

test("removing a network keeps the rest in order", () => {
  assert.equal(removeNetwork("10.0.0.0/8\n52.40.0.0/14", "10.0.0.0/8"), "52.40.0.0/14");
});
