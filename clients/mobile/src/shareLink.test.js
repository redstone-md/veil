import assert from "node:assert/strict";
import { test } from "node:test";

import { parseShareLink } from "./shareLink.js";

// A veil:// link as the admin panel builds it (sharelink.Encode in core):
// the ClientConfig as JSON with Go's field names, base64url without padding.
const linkFor = (config) => `veil://${Buffer.from(JSON.stringify(config)).toString("base64url")}`;

const config = {
  Servers: [{ Type: "reality", Addr: "203.0.113.7:443", SNI: "www.microsoft.com", Fingerprint: "rotate" }],
  ServerStaticKeyB64: "c2VydmVyLXB1YmxpYy1rZXk=",
  StaticKeyInlineB64: "Y2xpZW50LXByaXZhdGUta2V5",
};
const link = linkFor(config);

test("a link from the admin panel becomes a profile for its first server", () => {
  assert.deepEqual(parseShareLink(link), { link, address: "203.0.113.7:443" });
});

test("a link pasted along with the message it came in is found", () => {
  assert.deepEqual(parseShareLink(`Your Veil server:\n${link}\nDo not share it.`), {
    link,
    address: "203.0.113.7:443",
  });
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
    error: "This link is in an old format Veil cannot read. Issue a new link in the admin panel.",
  });
});
