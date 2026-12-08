import assert from "node:assert/strict";
import { test } from "node:test";

import { chosenTransport, groupsOf, nodeChoice, nodesOf, serverHosts, serverSummary, transportsOf } from "./profiles.js";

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

const twoNodes = link({
  Nodes: [
    { ID: "n1", Name: "de-1", Group: "Germany", ServerStaticKeyB64: "a2V5", Servers: [{ Type: "quic", Addr: "95.216.14.70:443" }] },
    { ID: "n2", Name: "nl-1", Group: "Netherlands", ServerStaticKeyB64: "a2V5Mg==", Servers: [{ Type: "reality", Addr: "[2a01:4f9::1]:443" }] },
    { ID: "n3", Name: "de-2", Group: "Germany", ServerStaticKeyB64: "a2V5Mw==", Servers: [{ Type: "quic", Addr: "de2.example.net:443" }] },
  ],
});

test("TUN routes every node's hosts around the tunnel, not just the first node's", () => {
  assert.deepEqual(serverHosts(twoNodes), ["95.216.14.70", "2a01:4f9::1", "de2.example.net"]);
  assert.deepEqual(transportsOf(twoNodes), ["quic", "reality"]);
  assert.deepEqual(serverSummary(twoNodes), { address: "95.216.14.70:443", transports: ["QUIC", "Reality"] });
});

test("a YAML config's nodes are all routed around the tunnel", () => {
  const yaml = "nodes:\n  - id: n1\n    group: Germany\n    servers:\n      - type: quic\n        addr: a.example:443\n" +
    "  - id: n2\n    group: France\n    servers:\n      - type: wss\n        addr: b.example:443\n";
  assert.deepEqual(serverHosts(yaml), ["a.example", "b.example"]);
});

test("a link's groups are each node's group once, in link order", () => {
  assert.deepEqual(groupsOf(twoNodes), [{ id: "Germany", name: "Germany" }, { id: "Netherlands", name: "Netherlands" }]);
});

test("a one-server link, a YAML config and garbage have no groups", () => {
  assert.deepEqual(groupsOf(twoTransports), []);
  assert.deepEqual(groupsOf("servers:\n  - type: quic\n    addr: a:1\n"), []);
  assert.deepEqual(groupsOf("veil://%%%"), []);
});

test("a link's nodes are listed with their ID, name and groups", () => {
  assert.deepEqual(nodesOf(twoNodes).map(({ id, name, groups }) => ({ id, name, groups })), [
    { id: "n1", name: "de-1", groups: ["Germany"] },
    { id: "n2", name: "nl-1", groups: ["Netherlands"] },
    { id: "n3", name: "de-2", groups: ["Germany"] },
  ]);
});

// The panel names every group of a node in Groups, and the first in Group
// for apps before v0.7.0.
const sharedNode = link({
  Nodes: [
    { ID: "n1", Name: "de-1", Group: "Germany", Groups: ["Germany", "Premium"], ServerStaticKeyB64: "a2V5", Servers: [{ Type: "quic", Addr: "95.216.14.70:443" }] },
    { ID: "n2", Name: "nl-1", Group: "Netherlands", Groups: ["Netherlands"], ServerStaticKeyB64: "a2V5Mg==", Servers: [{ Type: "reality", Addr: "[2a01:4f9::1]:443" }] },
  ],
});

test("a node in two groups is in each of them", () => {
  assert.deepEqual(groupsOf(sharedNode).map((g) => g.name), ["Germany", "Premium", "Netherlands"]);
  assert.deepEqual(transportsOf(sharedNode, { group: "Premium" }), ["quic"]);
  // A pin keeps the chosen group when the node is in it, else takes its first.
  assert.deepEqual(nodeChoice({ group: "Premium", pinnedNode: "n1" }, sharedNode), { group: "Premium", node: "n1" });
  assert.deepEqual(nodeChoice({ group: "Netherlands", pinnedNode: "n1" }, sharedNode), { group: "Germany", node: "n1" });
});

test("core gets the profile's group and pinned node only when the link has them", () => {
  assert.deepEqual(nodeChoice({ group: "Germany" }, twoNodes), { group: "Germany", node: "" });
  assert.deepEqual(nodeChoice({ group: "France" }, twoNodes), { group: "", node: "" });
  assert.deepEqual(nodeChoice({ pinnedNode: "gone" }, twoNodes), { group: "", node: "" });
  assert.deepEqual(nodeChoice({}, twoNodes), { group: "", node: "" });
  // A pinned node goes with its own group, so core never sees a node
  // outside the chosen group.
  assert.deepEqual(nodeChoice({ group: "Germany", pinnedNode: "n2" }, twoNodes), { group: "Netherlands", node: "n2" });
});

test("the transport core gets is one the chosen group or pinned node offers", () => {
  assert.deepEqual(transportsOf(twoNodes, { group: "Germany" }), ["quic"]);
  assert.deepEqual(transportsOf(twoNodes, { pinnedNode: "n2" }), ["reality"]);
  assert.equal(chosenTransport("reality", twoNodes, { group: "Germany" }), "");
  assert.equal(chosenTransport("reality", twoNodes, { group: "Netherlands" }), "reality");
  assert.equal(chosenTransport("reality", twoNodes), "reality");
});
