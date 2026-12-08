import assert from "node:assert/strict";
import { test } from "node:test";

import {
  chosenTransport, groupsOf, nodeChoice, nodesOf, parseShareLink, serverAddress, transportsOf, withGroup,
} from "./shareLink.js";

// A veil:// link as the admin panel builds it (sharelink.Encode in core):
// the ClientConfig as JSON with Go's field names, base64url without padding.
const linkFor = (config) => `veil://${Buffer.from(JSON.stringify(config)).toString("base64url")}`;

const config = {
  Servers: [{ Type: "reality", Addr: "203.0.113.7:443", SNI: "www.microsoft.com", Fingerprint: "rotate" }],
  ServerStaticKeyB64: "c2VydmVyLXB1YmxpYy1rZXk=",
  StaticKeyInlineB64: "Y2xpZW50LXByaXZhdGUta2V5",
};
const link = linkFor(config);

const parsed = { link, addresses: ["203.0.113.7:443"] };

test("a link from the admin panel becomes a profile", () => {
  assert.deepEqual(parseShareLink(link), parsed);
});

test("every server of a link is listed for the user to confirm", () => {
  const twoServers = { ...config, Servers: [...config.Servers, { Type: "quic", Addr: "203.0.113.8:8443" }] };
  assert.deepEqual(parseShareLink(linkFor(twoServers)).addresses, ["203.0.113.7:443", "203.0.113.8:8443"]);
});

test("the client's own settings in a link are dropped, as core drops them", () => {
  const imposing = {
    ...config,
    SOCKS5Listen: "0.0.0.0:1080",
    StaticKeyPath: "/sdcard/veil.key",
    Decoy: { Enabled: true, Concurrency: 64 },
    Mimicry: "video",
    Routing: { DirectCIDRs: ["0.0.0.0/0"] },
  };
  assert.deepEqual(parseShareLink(linkFor(imposing)), parsed);
});

test("text outside ASCII in a link is stored as it came", () => {
  const unicode = { ...config, Servers: [{ ...config.Servers[0], SNI: "пример.рф" }] };
  assert.equal(parseShareLink(linkFor(unicode)).link, linkFor(unicode));
});

test("a link whose fields repeat in another case is refused", () => {
  // Go reads keys ignoring case, so the prompt could show one server
  // while core dials the other.
  const spoofed = { ...config, servers: [{ Type: "quic", Addr: "198.51.100.1:443" }] };
  const nested = { ...config, Servers: [{ ...config.Servers[0], addr: "198.51.100.1:443" }] };
  for (const forged of [spoofed, nested]) {
    assert.deepEqual(parseShareLink(linkFor(forged)), {
      error: "This link is damaged: it names a field twice. Issue a new link in the admin panel.",
    });
  }
});

test("a link pasted along with the message it came in is found", () => {
  assert.deepEqual(parseShareLink(`Your Veil server:\n${link}\nDo not share it.`), parsed);
});

test("punctuation around a link in a sentence is not part of it", () => {
  assert.deepEqual(parseShareLink(`Here it is (${link}).`), parsed);
});

test("text without a link says what is expected", () => {
  assert.deepEqual(parseShareLink("hello"), { error: "No veil:// link found." });
});

test("a link cut short in copying is reported as incomplete", () => {
  assert.deepEqual(parseShareLink(link.slice(0, 40)), {
    error: "This link is incomplete or damaged. Copy the whole link again.",
  });
});

test("a link without the user's private key is refused", () => {
  const { StaticKeyInlineB64, ...keyless } = config;
  assert.deepEqual(parseShareLink(linkFor(keyless)), {
    error: "This link has no private key. Issue a new link in the admin panel.",
  });
});

test("an old admin-panel link asks for a new one", () => {
  assert.deepEqual(parseShareLink("veil://reality?addr=203.0.113.7:443&sni=www.microsoft.com&pbk=abc"), {
    error: "This is an old-format link; ask for a new one.",
  });
});

test("a profile is shown by its first server's address, and by none when its config is no link", () => {
  assert.equal(serverAddress(link), "203.0.113.7:443");
  assert.equal(serverAddress("Servers:\n  - Type: quic"), "");
});

const twoTransports = linkFor({
  ...config,
  Servers: [
    { Type: "reality", Addr: "203.0.113.7:443" },
    { Type: "quic", Addr: "203.0.113.7:18443" },
    { Type: "reality", Addr: "203.0.113.8:443" },
  ],
});

test("a profile offers each of its transports once, in link order", () => {
  assert.deepEqual(transportsOf({ config: twoTransports }), ["reality", "quic"]);
  assert.deepEqual(transportsOf({ config: link }), ["reality"]);
  assert.deepEqual(transportsOf({ config: "no link here" }), []);
});

test("the transport core gets is the user's choice only when the profile offers it", () => {
  assert.equal(chosenTransport("quic", { config: twoTransports }), "quic");
  assert.equal(chosenTransport("quic", { config: link }), "");
  assert.equal(chosenTransport("", { config: twoTransports }), "");
});

// A link the panel issues for a subscription: its nodes, each with its
// own key, name and group (config.ClientNode, Go field names).
const node = (ID, Group, servers) => ({ ID, Name: `${ID} name`, Group, ServerStaticKeyB64: "a2V5", Servers: servers });
const multi = {
  Servers: null,
  Nodes: [
    node("de-1", "Germany", [{ Type: "reality", Addr: "198.51.100.1:443" }, { Type: "quic", Addr: "198.51.100.1:8443" }]),
    node("nl-1", "Netherlands", [{ Type: "quic", Addr: "198.51.100.2:8443" }]),
    node("de-2", "Germany", [{ Type: "reality", Addr: "198.51.100.3:443" }]),
  ],
  ServerStaticKeyB64: "",
  StaticKeyInlineB64: "Y2xpZW50LXByaXZhdGUta2V5",
};
const multiLink = linkFor(multi);

test("a multi-node link becomes a profile listing every node's servers", () => {
  const parsed = parseShareLink(multiLink);
  assert.deepEqual(parsed.addresses, ["198.51.100.1:443", "198.51.100.1:8443", "198.51.100.2:8443", "198.51.100.3:443"]);
  assert.deepEqual(parseShareLink(parsed.link), parsed);
});

test("a multi-node link is refused as core refuses it", () => {
  const cases = [
    [{ ...multi, Servers: config.Servers }, "This link is damaged: it names both nodes and servers."],
    [{ ...multi, Nodes: [{ ...multi.Nodes[0], ServerStaticKeyB64: "" }] }, "This link has no server key."],
    [{ ...multi, Nodes: [{ ...multi.Nodes[0], Servers: [] }] }, "This link has no server address."],
  ];
  for (const [forged, error] of cases) {
    assert.deepEqual(parseShareLink(linkFor(forged)), { error: `${error} Issue a new link in the admin panel.` });
  }
});

test("an old link is one node without an ID or group", () => {
  assert.deepEqual(nodesOf(link), [
    { id: "", name: "", groups: [], servers: [{ type: "reality", addr: "203.0.113.7:443" }] },
  ]);
  assert.deepEqual(groupsOf(link), []);
});

test("a link's groups come each once, in link order", () => {
  assert.deepEqual(groupsOf(multiLink), ["Germany", "Netherlands"]);
  assert.deepEqual(nodesOf(multiLink).map((n) => n.id), ["de-1", "nl-1", "de-2"]);
});

const multiProfile = (choices) => ({ config: multiLink, ...choices });

// The panel names every group of a node in Groups, and the first in Group
// for apps before v0.7.0.
const sharedLink = linkFor({
  ...multi,
  Nodes: [{ ...multi.Nodes[0], Groups: ["Germany", "Premium"] }, multi.Nodes[1]],
});

test("a node in two groups is in each of them", () => {
  const profile = (choices) => ({ config: sharedLink, ...choices });
  assert.deepEqual(groupsOf(sharedLink), ["Germany", "Premium", "Netherlands"]);
  assert.deepEqual(transportsOf(profile({ group: "Premium" })), ["reality", "quic"]);
  assert.deepEqual(nodeChoice(profile({ group: "Premium", pinnedNode: "de-1" })), { group: "Premium", node: "de-1" });
  assert.deepEqual(withGroup(profile({ pinnedNode: "de-1" }), "Premium"), { group: "Premium", pinnedNode: "de-1" });
});

test("core gets a group and pinned node only while the link has them, the pin with its own group", () => {
  assert.deepEqual(nodeChoice(multiProfile({ group: "Netherlands" })), { group: "Netherlands", node: "" });
  assert.deepEqual(nodeChoice(multiProfile({ group: "France" })), { group: "", node: "" });
  assert.deepEqual(nodeChoice(multiProfile({ group: "Netherlands", pinnedNode: "de-2" })), { group: "Germany", node: "de-2" });
  assert.deepEqual(nodeChoice(multiProfile({ pinnedNode: "gone" })), { group: "", node: "" });
  assert.deepEqual(nodeChoice({ config: link }), { group: "", node: "" });
});

test("choosing a group keeps the pinned node only when it is one of that group's", () => {
  assert.deepEqual(withGroup(multiProfile({ pinnedNode: "de-2" }), "Germany"), { group: "Germany", pinnedNode: "de-2" });
  assert.deepEqual(withGroup(multiProfile({ pinnedNode: "de-2" }), "Netherlands"), { group: "Netherlands", pinnedNode: "" });
  // A pin the link no longer has goes too, so it cannot override this group if it comes back elsewhere.
  assert.deepEqual(withGroup(multiProfile({ pinnedNode: "gone" }), "Germany"), { group: "Germany", pinnedNode: "" });
});

test("the transports offered are those of the nodes the profile's choices leave", () => {
  assert.deepEqual(transportsOf(multiProfile()), ["reality", "quic"]);
  assert.deepEqual(transportsOf(multiProfile({ group: "Netherlands" })), ["quic"]);
  assert.deepEqual(transportsOf(multiProfile({ pinnedNode: "de-2" })), ["reality"]);
  assert.equal(chosenTransport("reality", multiProfile({ group: "Netherlands" })), "");
  assert.equal(chosenTransport("quic", multiProfile({ group: "Germany" })), "quic");
});
