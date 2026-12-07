import assert from "node:assert/strict";
import { test } from "node:test";

import { chosenTransport, serverHosts, serverSummary, transportsOf } from "./profiles.js";

const link = (config) => "veil://" + Buffer.from(JSON.stringify(config)).toString("base64url");

const twoTransports = link({
  Servers: [
    { Type: "reality", Addr: "95.216.14.70:443" },
    { Type: "quic", Addr: "95.216.14.70:18443" },
  ],
});

test("a link's summary is its first address and its transports in link order", () => {
  assert.deepEqual(serverSummary(twoTransports), { address: "95.216.14.70:443", transports: ["Reality", "QUIC"] });
});

test("a YAML config is summarised from its servers list", () => {
  const yaml = "servers:\n  - type: wss\n    addr: vpn.example.net:443\n";
  assert.deepEqual(serverSummary(yaml), { address: "vpn.example.net:443", transports: ["WebSocket"] });
});

test("text that is no config has an empty summary", () => {
  assert.deepEqual(serverSummary("garbage"), { address: "", transports: [] });
  assert.deepEqual(serverSummary("veil://%%%"), { address: "", transports: [] });
});

test("the hosts TUN routes around are each server's host, once", () => {
  assert.deepEqual(serverHosts(twoTransports), ["95.216.14.70"]);
});

test("an IPv6 server's host is the address inside the brackets", () => {
  const config = "servers:\n  - type: quic\n    addr: \"[2a01:4f9:c010::1]:443\"\n";
  assert.deepEqual(serverHosts(config), ["2a01:4f9:c010::1"]);
});

test("a share link's field names are read whatever their case, as core reads them", () => {
  const link = "veil://" + btoa(JSON.stringify({ servers: [{ type: "quic", addr: "95.216.14.70:443" }] }));
  assert.deepEqual(serverSummary(link), { address: "95.216.14.70:443", transports: ["QUIC"] });
  assert.deepEqual(serverHosts(link), ["95.216.14.70"]);
});

test("a config offers each of its transports once, in link order", () => {
  const twice = link({ Servers: [{ Type: "quic", Addr: "a:1" }, { Type: "reality", Addr: "b:2" }, { Type: "quic", Addr: "c:3" }] });
  assert.deepEqual(transportsOf(twice), ["quic", "reality"]);
  assert.deepEqual(transportsOf("garbage"), []);
});

test("a YAML config's quoted transport types count", () => {
  const yaml = "servers:\n  - type: \"reality\"\n    addr: a:443\n  - type: 'quic'\n    addr: a:18443\n";
  assert.deepEqual(transportsOf(yaml), ["reality", "quic"]);
});

test("the transport core gets is the user's choice only when the server offers it", () => {
  assert.equal(chosenTransport("reality", twoTransports), "reality");
  assert.equal(chosenTransport("wss", twoTransports), "");
  assert.equal(chosenTransport("", twoTransports), "");
});
