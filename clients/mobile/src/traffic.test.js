import { test } from "node:test";
import assert from "node:assert/strict";

import { migrateSettings, withTrafficSettings } from "./traffic.js";

// veil:// + base64url of
// {"Servers":[{"Type":"reality","Addr":"203.0.113.7:443"}],"Mimicry":"","Decoy":{"Enabled":false,"Region":"ru"}}
const LINK =
  "veil://eyJTZXJ2ZXJzIjpbeyJUeXBlIjoicmVhbGl0eSIsIkFkZHIiOiIyMDMuMC4xMTMuNzo0NDMifV0sIk1pbWljcnkiOiIiLCJEZWNveSI6eyJFbmFibGVkIjpmYWxzZSwiUmVnaW9uIjoicnUifX0";

const decode = (link) =>
  JSON.parse(Buffer.from(link.slice("veil://".length), "base64url").toString("utf8"));

test("a link carries the chosen mimicry and decoy to core, still as a link", () => {
  const out = withTrafficSettings(LINK, { mimicry: "browse", decoy: true });
  assert.ok(out.startsWith("veil://"));
  assert.deepEqual(decode(out), {
    Servers: [{ Type: "reality", Addr: "203.0.113.7:443" }],
    Mimicry: "browse",
    Decoy: { Enabled: true, Region: "ru" },
  });
});

test("a JSON profile stays JSON, and off overrides what the profile says", () => {
  const out = withTrafficSettings('{"Mimicry":"video","Decoy":{"Enabled":true}}', { mimicry: "", decoy: false });
  assert.deepEqual(JSON.parse(out), { Mimicry: "", Decoy: { Enabled: false } });
});

test("a YAML profile is hand-written and keeps its own values", () => {
  const yaml = "servers:\n  - type: reality\n    addr: 203.0.113.7:443\nmimicry: video\n";
  assert.equal(withTrafficSettings(yaml, { mimicry: "browse", decoy: true }), yaml);
});

test("the msg choice is core's messaging profile", () => {
  assert.equal(decode(withTrafficSettings(LINK, { mimicry: "msg", decoy: false })).Mimicry, "messaging");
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
