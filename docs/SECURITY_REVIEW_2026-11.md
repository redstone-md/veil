# Security review — November 2026

| | |
|---|---|
| **Type** | Internal security review (code review + targeted testing) |
| **Reviewed revision** | `f52fdf0` (main, 2026-11) |
| **Fixes** | branch `security/audit-2026-11` |
| **Result** | 28 findings: 27 fixed, 1 partially fixed; 10 open items or accepted risks |

> [!IMPORTANT]
> **This is not an independent audit.** The review was done with an AI
> coding assistant that also wrote a large part of the code it reviewed.
> Reviewers who know the design share its blind spots. Treat this report
> as a hardening pass and as preparation for an independent third-party
> audit, which is still needed (see [AUDIT_PREP.md](AUDIT_PREP.md)). It
> does **not** certify anything.

## 1. Scope

In scope, at the revision above:

- **Core** (`core/`): Noise XK handshake and transport cipher, VWP/1
  session layer (frames, streams, flow control, keep-alive), transports
  (Reality, QUIC, WSS, MASQUE), server (`serve`), bridges (`upstream`,
  `relay`, tunnel mode), forwarding and the private-address guard,
  user store, quotas, authentication, admin HTTP API and web UI,
  self-update, share links, key files, diagnostics.
- **libveil C API** (`core/pkg/cgo`) and the Rust / Python SDKs.
- **Clients**: desktop (Tauri, including the Windows TUN path), Android
  `VpnService`, iOS `NEPacketTunnelProvider`.
- **Installer** (Tauri): SSH deployment, release download, admin client.
- **Supply chain**: Go / Rust / npm dependencies, GitHub Actions release
  workflows.

Out of scope: the edge-worker templates (Deno / Fly) beyond a quick
read, the React Native UI layer, third-party services (GitHub, CDNs),
and censorship resistance measured on real networks (covered by
[RUSSIA.md](RUSSIA.md) as field observations, not by this review).

## 2. Method

1. Manual reading of every in-scope package against the threat model
   ([THREAT_MODEL.md](THREAT_MODEL.md)): an unauthenticated network
   attacker and active prober (DPI), an authenticated but malicious
   user, a malicious server or link sender (client side), other users
   and apps on the client device, and a compromised dependency or CI
   input.
2. Five parallel review passes (session layer, transports, server /
   admin / operations, clients / FFI, supply chain), each required to
   reproduce a finding with a proof of concept before reporting it.
   Findings without a working reproduction were dropped or downgraded.
3. Scanners: `govulncheck`, `cargo audit` (desktop, installer, Rust
   SDK), `npm audit` (desktop, installer), `go vet`, `gofmt`.
4. Every fix ships with a regression test where the code is testable
   on Linux; the full Go suite runs under `-race`.

Platform code (Windows routing, Android, iOS) was reviewed and changed
but **not exercised on devices** in this review; Rust and Swift changes
were compile-checked where the toolchain allowed (see §6).

## 3. Findings

Severity reflects impact under Veil's threat model and how much access
the attacker needs. Status is as of the end of the fix branch.

| ID | Severity | Area | Finding | Status |
|---|---|---|---|---|
| V-01 | High | Server auth | Expired users were still accepted, and live sessions were never re-checked: a user revoked, deleted or re-keyed in the admin UI kept a working tunnel until they disconnected. | Fixed |
| V-02 | High | Admin API | No Host check (DNS rebinding) and no CSRF defence: a web page opened by the operator could drive the local admin API — create users, read links — through the browser. | Fixed |
| V-03 | High | Share links | A crafted `veil://` link could make the client open its SOCKS5 proxy on `0.0.0.0` (an open proxy on the victim's LAN) or write its key file to an arbitrary path. | Fixed |
| V-04 | High | Session layer | An authenticated peer could exhaust server memory: PINGs with up to 16 KiB tokens echoed without bound while the peer stopped reading; unlimited peer-opened streams, each with a 16 MiB window; streams half-closed by the server but never by the peer kept their buffers forever. | Fixed |
| V-05 | High | Reality | The auth tag in the SessionID was not bound to the rest of the ClientHello. An on-path observer could copy it from a genuine client into its own ClientHello and receive the forged certificate — confirming the server is not the site it imitates. | Partially fixed (O-2) |
| V-06 | High | Clients | Windows TUN tore its routes down on any error event (usually a transient reconnect), sending traffic outside the tunnel; IPv6 bypassed the tunnel on Windows and iOS. | Fixed |
| V-07 | High | Installer | SSH accepted any host key, so the root password or key and the uploaded binary could go to a machine-in-the-middle; the downloaded server binary was not verified. | Fixed |
| V-08 | Medium | Self-update | `veil update` did not require the cosign signature by default and accepted downgrades. | Fixed |
| V-09 | Medium | Quotas | Parallel sessions each counted from the stored value (quota × N), the monthly reset never ran, and a failed flush lost usage. | Fixed |
| V-10 | Medium | Admin UI | No login rate limit; the password lived in `sessionStorage`; scripts and fonts loaded from third-party CDNs (a CDN compromise = admin takeover). | Fixed |
| V-11 | Medium | libveil / SDKs | Event callbacks could run after `veil_destroy` (use-after-free in host apps); the Rust SDK passed `&self` as user data (dangling after a move); the Python SDK freed a live ctypes thunk when a second `start` failed. | Fixed |
| V-12 | Medium | Mobile | The loopback SOCKS5 listener stayed up on Android/iOS, so any app on the device could use the tunnel (bypassing per-app rules) or detect it. | Fixed |
| V-13 | Medium | Reality client | Any self-signed certificate with serial 1 passed the spoofing check (legacy-server exception), which an interceptor can trivially produce. | Fixed |
| V-14 | Medium | Forwarding | The private-target guard missed `0.0.0.0/8`, `198.18.0.0/15`, `240.0.0.0/4`, `192.0.0.0/24`, documentation ranges and IPv6 prefixes that embed IPv4 (NAT64, 6to4, Teredo, `::/96`). | Fixed |
| V-15 | Medium | Windows TUN | Server addresses and the bypass list were passed to `route.exe` unvalidated; a value such as `-f` flushes the routing table. | Fixed |
| V-16 | Medium | Dependencies | Known vulnerabilities in the Go toolchain (`net/http`, `crypto/tls`, `crypto/x509`), `x/net`, `quic-go`, `klauspost/compress`, sigstore libraries, `grpc`, and six in `russh`. | Fixed |
| V-17 | Medium | Installer UI | The SSH install wizard played a canned animation ending in "Your server is live" with a placeholder link, without installing anything. | Fixed (wizard now fails honestly) |
| V-18 | Medium | Admin UI | Share links were built in a format no client parses and without the user's private key; the key generated on user creation was discarded. | Fixed |
| V-19 | Low | Session layer | AES-256-GCM keys were never rotated (safe only up to ~2^32 records per direction); the spec described a rekey that did not exist. | Fixed (CONTROL/REKEY) |
| V-20 | Low | Reality | The replay cache evicted live nonces when full, letting replays through. | Fixed |
| V-21 | Low | Reality | Probe splice dropped bytes read before a parse error or timeout and never timed out idle splices — both observable differences from the real site, and a resource sink. | Fixed |
| V-22 | Low | Transports | Fingerprints: the QUIC certificate's CN was `veil-prototype`; WSS answered with Go's plain-text 404. | Fixed |
| V-23 | Low | Files | Key files followed symlinks and could be clobbered; the user DB and the desktop app-data directory were world-readable under the default umask. | Fixed |
| V-24 | Low | Bridges | A tunnelled session could open nested tunnels (recursion, multiplied limits). | Fixed |
| V-25 | Low | Release CI | `workflow_dispatch` input was interpolated into a shell script (needs repo write access); the upload step's `continue-on-error` could hide missing assets. | Fixed |
| V-26 | Low | Android | The TUN fd was closed by both libveil and the `ParcelFileDescriptor` (double close can hit a reused descriptor). | Fixed |
| V-27 | Low | Desktop | No CSP; Google Fonts loaded on every launch (tells a third party, and an observer, that Veil is running). | Fixed |
| V-28 | Info | Diagnostics / spec | pprof served `/debug/pprof/cmdline` and ignored Host; PROTOCOL.md described anti-replay windows, a DH rekey and a CAPABILITIES exchange that the code does not implement. | Fixed |

### Notes on selected fixes

- **V-01** — `StoreBackend.Verify` rejects users past `expires_at`; the
  server re-verifies every live session every 30 s and closes it when
  authorisation is withdrawn. Fails closed if the user row cannot be
  read.
- **V-02, V-10** — the admin API requires an allowed `Host`, a custom
  `X-Veil-Admin` header and a JSON content type; logins are exchanged
  for random session tokens; per-IP lockout with exponential backoff
  and a cap on concurrent bcrypt checks; strict CSP with script hashes;
  no third-party resources.
- **V-04** — PING must carry exactly 8 octets and a PONG must match an
  outstanding PING; the dispatcher's control queue is capped; at most
  1024 peer-opened streams per session; peer-opened streams start at a
  256 KiB window; 64 MiB of buffered data per session; `Stream.Reset`
  removes a stream and its buffer at once. Tests:
  `core/internal/session/audit_internal_test.go`.
- **V-05** — the v2 tag is
  `HMAC(secret, "VEIL-R2" ‖ nonce ‖ minute ‖ SHA-256(ClientHello with SessionID zeroed))`,
  so a tag only verifies inside the ClientHello it was made for. New
  clients send v2; servers accept v1 too until the operator sets
  `require_bound_auth: true` on the Reality transport (O-2). Tests:
  `TestBoundAuthAllPresets` (every browser preset), `TestBoundTagNotTransplantable`.
- **V-19** — key rotation is negotiated with a new handshake flag
  (`CAP_REKEY`), so older peers are unaffected. See PROTOCOL.md §3.4.

## 4. Open items and accepted risks

| ID | Item | Status | Guidance |
|---|---|---|---|
| O-1 | The Reality auth secret is derived from the server's public key, which every share link contains. Anyone holding a link can confirm that a server runs Veil (the same holds for Xray REALITY). | Accepted (design) | Treat links as secrets. If links leak at scale, rotate the server key and reissue links. |
| O-2 | Servers accept the unbound v1 Reality tag by default, for clients older than this release. | Open | After all clients are upgraded, set `require_bound_auth: true` on Reality transports. A later release will flip the default. |
| O-3 | The desktop SOCKS5 listener on `127.0.0.1` has no authentication; other local users and programs can use the tunnel. | Accepted | Browsers cannot authenticate to SOCKS5. Use TUN mode on shared machines. |
| O-4 | Windows TUN does not install WFP filters: DNS queries may still go to other adapters' servers, and a crash of the app leaves the routes until the adapter disappears. | Open | Planned: WFP-based leak protection, as WireGuard for Windows does. |
| O-5 | The installer verifies the server binary against the release's `checksums.txt` (integrity), not the cosign signature (origin). Desktop and installer bundles are not cosign-signed; GitHub Actions are pinned by tag, not by commit SHA. | Open | Verify signatures with `cosign verify-blob` when installing by hand ([RELEASING.md](RELEASING.md)). |
| O-6 | `glib` 0.18 (RUSTSEC unsoundness in `VariantStrIter`) comes in through Tauri's GTK stack on Linux. | Accepted (upstream) | Not called by Veil code; follows the Tauri upgrade. |
| O-7 | Traffic analysis: timing of the inner Noise handshake and server-side packet sizes remain observable; mimicry shapes only client → server traffic. | Known limitation | See [RUSSIA.md](RUSSIA.md) §1 and the roadmap. |
| O-8 | Key rotation is a symmetric ratchet: it limits data per key and protects earlier keys, but compromise of a current key exposes the rest of that session. | Accepted | Sessions are re-established (fresh DH) on every reconnect. |
| O-9 | The admin server speaks plain HTTP; binding it off loopback only logs a warning. | Accepted | Reach it over an SSH tunnel or put a TLS reverse proxy in front. |
| O-10 | The Windows TUN, Android and iOS changes were not tested on devices in this review. | Open | Test on hardware before the next release. |

## 5. Areas found sound

- Noise XK use (pattern, prologue, static-key pinning by the client,
  responder identity hiding) and the allocation-free AEAD wrapper,
  including the ChaCha20-Poly1305 wire-compatibility test against
  `flynn/noise`.
- Cipher negotiation: the capability payloads are encrypted and bound
  into the transcript; no downgrade path was found.
- Record layer: strict in-order nonces, length limits, frame parsing
  (also fuzzed in CI).
- Certificate binding for spoof detection (serial = HMAC over the
  certificate key) once the legacy exception was removed.
- Bridge tunnel mode: the bridge never holds user keys; exits
  authenticate tunnelled users exactly like direct ones.
- Admin password storage (bcrypt) and the users DB access patterns
  (parameterised SQL throughout).

## 6. Verification

- `go test -race ./...` (Go 1.26.11): pass. `go vet`: clean.
- `govulncheck ./...`: no vulnerabilities reachable from Veil code.
- `cargo audit`: Rust SDK clean; desktop and installer only report the
  upstream items in O-6 plus "unmaintained" notices.
- `npm audit --omit=dev` (desktop, installer): 0 vulnerabilities.
- Rust changes: the SDK builds; installer `ssh.rs` / `release.rs` were
  built and unit-checked in a standalone crate against russh 0.65; the
  Windows TUN validation helpers were compiled and tested on their own
  (the full Tauri crates need GTK / Windows SDKs this environment lacks).
- Swift and Kotlin changes are small and were reviewed only.

## 7. Recommendations

1. **Commission an independent third-party audit** of the core
   (handshake, session layer, Reality transport, bridges) and of
   libveil. This review does not replace it.
2. Ship the release that contains these fixes to all clients, then
   enable `require_bound_auth` (O-2).
3. Add WFP leak protection on Windows (O-4) and verify cosign
   signatures in the installer (O-5); sign desktop and installer
   bundles with cosign; pin Actions by SHA.
4. Run the platform test matrix (O-10) before tagging.
5. Keep running `govulncheck` / `cargo audit` / `npm audit` in CI and
   treat new advisories as release blockers.
