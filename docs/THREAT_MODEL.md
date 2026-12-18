# Veil Threat Model

**Document version:** 0.1.0 (Draft)
**Last updated:** 2026-12-18
**Status:** Living document — open to public review and revision.

This document describes the adversaries Veil aims to defend against,
the assets it protects, the assumptions it relies on, and the
attack vectors it explicitly addresses. It is the source of truth
for "is this a vulnerability?" decisions and for evaluating proposed
features.

If you believe this model is incomplete or wrong in any specific way,
please open an issue. Threat-model evolution is a first-class
contribution.

---

## 1. Scope

Veil is a **self-hosted VPN platform**. The threat model covers:

- The Veil core protocol (Veil Wire Protocol, VWP).
- The Veil server (run on user-controlled infrastructure: VPS,
  Docker, edge function).
- The Veil clients (desktop, mobile, CLI, SDK consumers).
- The deployment tooling (installer, Docker recipes, Ansible).
- Edge-function backends used as transport (when configured).

It does **not** cover:

- The hardware or operating system the Veil server runs on.
- The hardware or operating system the Veil client runs on.
- Out-of-band channels used to distribute user configurations
  (the security of, e.g., emailing a `veil://` link to a friend
  is the user's responsibility).
- The behaviour of the upstream internet.

---

## 2. Adversaries

### A1. National-scale DPI operator (primary adversary)

Examples: Russian ТСПУ, Chinese GFW, Iranian SmartFilter.

**Capabilities (assumed in 2026):**
- Passive deep packet inspection at line rate on backbone links.
- Active probing of suspect endpoints (TLS handshake replay,
  HTTP probes, SSH banner grabs, etc.).
- Statistical / ML-based traffic classification using flow-level
  features (packet sizes, timings, burstiness, flow durations).
- ASN-wide and IP-range-wide blocklists; can block by hosting
  provider with little political cost.
- Known-protocol blacklisting (OpenVPN, IKEv2, plain WireGuard,
  Shadowsocks without obfuscation).
- Throttling and shaping of suspect flows.
- Periodic full-list updates (hours to days from new technique
  appearing to deployed counter-block).
- Subpoena power over domestic infrastructure (CDNs, hosting,
  registrars).

**Capabilities NOT assumed:**
- Real-time interactive analysis of every flow (cost-prohibitive).
- Cryptographic break of modern primitives (X25519, ChaCha20-Poly1305).
- Subpoena power over arbitrary foreign infrastructure (varies
  by jurisdiction).
- 0-day exploitation of Veil clients (treated separately as A6).

**Motivation:** Information control. The adversary wants to
maximise blocking efficacy while minimising collateral damage to
domestic legitimate traffic and economic activity.

### A2. Local network operator

Examples: corporate networks, hotel/cafe Wi-Fi, school networks.

**Capabilities:**
- DPI at the gateway.
- Port whitelisting (often only 80/443 outbound).
- DNS hijacking and SNI-based blocking.
- TLS interception in some corporate environments (rare for guest
  networks).

**Motivation:** Policy enforcement, bandwidth management.

### A3. VPS hosting provider

The provider hosting the Veil server.

**Capabilities:**
- Sees all traffic to and from the server.
- Can log, throttle, or terminate the service per their TOS.
- Can be subpoenaed by law enforcement in their jurisdiction.

**Motivation:** TOS compliance, legal compliance, abuse mitigation.

### A4. CDN provider (when used as edge)

The CDN whose edge network forwards Veil traffic.

**Capabilities:**
- Sees TLS metadata at the edge.
- Sees the inner HTTP requests if Veil is using HTTP-layer
  transport.
- Can ban accounts for TOS violation (high bandwidth, "tunnelling").

### A5. Edge-function provider (when used as backend)

Examples: Deno Deploy, Fly.io.

**Capabilities:**
- Sees all traffic through deployed functions.
- Can revoke API tokens, terminate the deployment.
- Code is uploaded by the user, so the provider can in principle
  inspect it.

### A6. Targeted attacker

A motivated adversary with the intent and resources to identify
or compromise a specific user.

**Capabilities:**
- Can develop or purchase 0-day exploits against client OSes,
  browsers, or Veil itself.
- May have physical access to the target's device.
- May coerce or compromise the user's social contacts who
  share Veil server access.

**This is partially out of scope.** Veil aims to provide reasonable
defence in depth, but cannot meaningfully resist a sufficiently
well-resourced targeted attacker. Users in this threat scenario
should layer Veil with additional tools (Tails, Qubes, hardware
security keys, compartmentalisation) and seek dedicated guidance
from organisations such as Access Now or EFF.

---

## 3. Assets

| ID  | Asset                                | Confidentiality | Integrity | Availability |
|-----|--------------------------------------|:---------------:|:---------:|:------------:|
| AS1 | User's tunneled traffic              |       ✅        |    ✅     |      ✅      |
| AS2 | User's real IP / identity from third parties beyond the server |  ✅  |     ✅    |     N/A      |
| AS3 | Server's IP / identity to the censor |       ✅        |    N/A    |     N/A      |
| AS4 | Veil presence / fact of use to censor (steganographic property) |   ✅  | N/A   | N/A      |
| AS5 | Server admin user database           |       ✅        |    ✅     |      ✅      |
| AS6 | Server admin UI (privileged plane)   |       ✅        |    ✅     |      ✅      |
| AS7 | Server static keypair                |       ✅        |    ✅     |      ✅      |
| AS8 | Per-user client keypairs             |       ✅        |    ✅     |      ✅      |
| AS9 | Veil release artifacts (supply chain) |      N/A       |    ✅     |      ✅      |
| AS10 | Panel secrets (`panel.key`, `panel.db`, `panel-tls.key`) and node credentials (`panel.json`) | ✅ | ✅ | ✅ |

---

## 4. Trust boundaries and assumptions

**Trusted by Veil:**
- The hardware and operating system on which Veil runs (client and
  server).
- The user-managed credentials (panel admin password, SSH keys
  used to deploy).
- Standard cryptographic primitives (X25519, ChaCha20-Poly1305,
  BLAKE2s, Noise framework).
- The Go runtime and the audited dependencies pinned in `go.mod`.

**Trusted only as far as their position requires:**
- The VPS provider — sees traffic, operates the infrastructure;
  Veil cannot prevent them from logging, only minimise what is
  meaningful to log.
- The CDN provider (when used) — same as VPS.
- The edge-function provider (when used) — same.

**Explicitly NOT trusted:**
- The network path between client and server (assumed adversarial).
- DNS responses on the client side (Veil resolves through its own
  configuration where possible).
- TLS certificates presented by intermediate proxies (Veil pins
  server identity through Noise static keys, not certificate trust).
- Any centralised Veil-project infrastructure for runtime operation
  (there is none; only release artifacts and update channel signing,
  both verified at the client).

---

## 5. Assets × Adversaries: defended scenarios

The mitigation column references sections of this document
and of the [Veil Wire Protocol spec](PROTOCOL.md).

### AS1 — User's tunneled traffic

| Threat | Adversary | Mitigation |
|--------|-----------|------------|
| Plaintext capture | A1, A2, A3, A4 | E2E Noise XK encryption with ephemeral session keys (PROTOCOL §3) |
| Modification in flight | A1, A2 | AEAD authentication; replay window |
| Long-term decryption (record-now-decrypt-later) | A1 | Forward secrecy via ephemeral DH; PQC roadmap (v2) |

### AS2 — User identity beyond the server

| Threat | Adversary | Mitigation |
|--------|-----------|------------|
| DNS leak | client-OS misconfiguration | Client documents required system configuration; future TUN integration enforces |
| WebRTC IP leak | application-layer | Out of Veil's scope — documented limitation |
| Server operator de-anonymisation | A3 (server hoster) | **Not defended.** Self-host model: server operator inherently sees user metadata. Documented in PRD §5.3 |

### AS3 — Server IP to the censor

| Threat | Adversary | Mitigation |
|--------|-----------|------------|
| Active probing reveals server | A1 | Reality-style SNI stealing: probes without valid auth tag receive real target site response (PROTOCOL §6.2) |
| Statistical fingerprint exposes server | A1 | Decoy traffic engine; statistical mimicry profiles; multi-transport rotation |
| ASN/IP-range scan flags server | A1 | Multi-IP server support; CDN fronting; edge-function topology |
| Bandwidth-pattern detection | A1 | Multi-server failover; client-side throttle option |

### AS4 — Fact of Veil use

| Threat | Adversary | Mitigation |
|--------|-----------|------------|
| TLS-in-TLS detection | A1 | HTTP/3 MASQUE primary; chunked WSS; uTLS fingerprint mimicry — all avoid raw nested TLS |
| ML flow classification | A1 | Statistical mimicry profiles; decoy traffic; per-user weighted SNI shards |
| Handshake timing fingerprint | A1 | Split handshake; jitter injection; matched to browser distributions |
| Static SNI enumeration | A1 | Dynamic SNI pool from Tranco snapshot; per-user weighted shards |

### AS5 — Server user database

| Threat | Adversary | Mitigation |
|--------|-----------|------------|
| Dump via exposed admin UI | external attacker, A1 | The panel's UI and operator API require sign-in. By default they share the panel's public HTTPS port (`--listen`, `:443`); `--ui-listen 127.0.0.1:…` moves them to a local address, and the public port then answers nodes only (empty 404 elsewhere). The panel is recommended on its own host. Nodes open no admin port |
| Dump via SQL injection | external attacker | Parameterised queries; no dynamic SQL construction; fuzz-tested |
| Dump via filesystem access | A3 (compromised hoster) | At-rest encryption optional; documented as residual risk |

### AS6 — Admin UI

| Threat | Adversary | Mitigation |
|--------|-----------|------------|
| Brute-force admin password | external | bcrypt password hashes; a 1 s delay after every failed sign-in; at most 5 sign-in attempts a minute from one address (an IPv6 /64 counts as one, and its /48 gets 20), refused before the password is checked. Failures from everywhere together are paced at 2 a second after a burst of 20: past that an attempt waits its turn, up to 3 s, and one that would wait longer gets 429 at once, so no queue builds up. At most 4 password checks run at once, so a flood cannot starve node sync. Residual risk: an attacker with many addresses still gets about 2 guesses a second, and while a sustained distributed flood lasts the operator's own sign-in can intermittently answer 429; sessions already signed in keep working, and with `--ui-listen` on loopback the flood cannot reach the sign-in at all. Use a long random admin password, and turn on two-step verification (below) |
| Session hijack | network MITM | HTTPS (TLS 1.2+) on the public port; HttpOnly, SameSite=Strict session cookie that lasts 12 h; state-changing requests must be `application/json` (else 415), which a cross-site form cannot send. Requests carrying an API token skip that check: a browser never adds an `Authorization` header on its own, so a page that could forge one already holds the token, and a request with any other `Authorization` header is refused rather than read with the cookie. With `--ui-listen` the UI is plain HTTP on the address given, so keep it on loopback and reach it through an SSH forward or a tailnet |
| Stolen or reused admin password | phishing, credential stuffing | Optional second factor (ADR-0010): TOTP (secret sealed with `panel.key`, each time step accepted once), ten single-use recovery codes stored hashed, or a passkey; owners can require one of every admin, and an admin without one then gets a session that can only enroll. Second-step codes share the sign-in limits plus a budget per admin from any address and 5 tries per step. Adding or removing a factor, or renewing recovery codes, needs a sign-in in the last 15 minutes, and the password or code checked there counts against the same per-admin and per-address limits, as does changing one's own password. Passkeys are bound to the console's origin and cannot be phished to another site; password sign-in can be turned off once an owner has a passkey or SSO. Residual risk: without a required factor, a password alone still signs in |
| Forged or replayed OIDC sign-in | external, A6 | Authorization code flow with PKCE (S256), state bound to a `SameSite=Lax` cookie limited to the callback path, nonce checked in the ID token, ID token signature checked against the issuer's published keys, issuer restricted to https (http only on loopback). Accounts sign in as the admin they are linked to by issuer and subject, never by name; auto-create is off by default and never attaches to an existing admin; an email without `email_verified: true` is refused when domains are restricted. Residual risk: the provider is trusted, and OIDC sessions do not take the panel's own second factor, so require one at the provider |
| Leaked API token | external, insider | The panel stores only the SHA-256 of a token's secret and shows the token once. A token holds either a role, following that role's permissions at each request, or a fixed list of scopes, and never more than its creator's current role or workspace grants allow: demoting the creator narrows it, disabling them stops it and removing them deletes it. `admins:manage`, `owners:manage`, `tokens:manage`, `notifications:manage` and `backups:manage` cannot be given to a token, and those routes refuse tokens outright, so a leaked token cannot mint access, redirect notifications or download the database. An optional expiry; the token list shows each token's effective permissions, its last use and address (written at most once a minute), and Revoke. Residual risk: a token with `users:links` reads users' private keys through their links, and tokens take no second factor |
| Scraping `/metrics` | external | Needs `metrics:read`, from an API token or a full console session (one still enrolling a second factor is refused). Served where the console is: with `--ui-listen` only on that address, unless `--public-metrics` adds it to the public port. It holds aggregate counts and per-node figures, nothing about a single user |
| Webhook used to reach the panel's own network (SSRF) | panel admin, external via DNS | Webhook URLs must be `https`. The panel checks the address it actually dials, after resolving, so a name repointed later is caught too: loopback, private (RFC 1918, `fc00::/7`), link-local, carrier-grade NAT, multicast, unspecified and reserved addresses are refused, and so are the IPv6 addresses that carry an IPv4 one a gateway would reach unchecked: 6to4 (`2002::/16`), Teredo (`2001::/32`), local-use NAT64 (`64:ff9b:1::/48`) and IPv4-compatible (`::/96`). Well-known NAT64 (`64:ff9b::/96`) is allowed only when the IPv4 address inside it is public. The same check covers client egress (unless `allow_private_targets` is on) and Reality targets. Redirects are not followed and proxy settings are ignored; Telegram deliveries always take this check. Only an owner can allow private networks on a webhook or change the URL of one that has it |
| Locked out after losing the second factor or SSO | operator error | Recovery codes; another owner can reset an admin's factors; turning password sign-in off and removing an owner's last way in are refused while no owner could sign in otherwise; `veil panel admin allow-password-login` and `reset-2fa` on the panel host, which already has the database |
| Default-exposed | misconfig | Not defended by default: the UI is served on the public port unless `--ui-listen` is set. INSTALL.md recommends `--ui-listen 127.0.0.1:…` with an SSH forward or Tailscale |

### AS7 — Server static keypair

| Threat | Adversary | Mitigation |
|--------|-----------|------------|
| Disk read by hoster | A3 | At-rest encryption optional with passphrase prompt at server start; documented residual risk |
| Backup leak | external | Backup tooling encrypts by default; key never echoed in logs |

### AS8 — Per-user keypairs

| Threat | Adversary | Mitigation |
|--------|-----------|------------|
| Lost client device | A6, opportunistic | Per-user revocation in the panel (or `veil user revoke` on a standalone node); nodes apply it on their next poll and close the user's open sessions |
| Node-side dump | A3 | A node stores only users' public keys; the private key is in the user's link and client |
| Panel-side dump | A3, external | The panel keeps every user's private key, sealed at rest with `panel.key`, so it can issue a link again for any node (users a server brought along when it started running its panel have none until their key is reset). A copy of `panel.db` alone does not reveal them; `panel.db` together with `panel.key` does. Run the panel on a host of its own and back the two up separately |

### AS9 — Release artifacts

| Threat | Adversary | Mitigation |
|--------|-----------|------------|
| Tampered binary in release | supply-chain | Reproducible builds; Sigstore signatures; SLSA Level 3 target |
| Tampered update | supply-chain | Update binary verifies signature before applying; rollback if new version crashes within 60s. A node's remote update from the panel, and `veil update apply --cosign`, require the asset's checksum and its Sigstore signature by the release workflow for that tag, and install only a newer release |
| Compromised release key | maintainer compromise | Sigstore keyless signing where possible; key custody plan documented |

### AS10 — Panel secrets and node credentials

| Threat | Adversary | Mitigation |
|--------|-----------|------------|
| Theft of `panel.key` with `panel.db` | A3, external | Together they expose every user's private key (see AS8). `panel.key`, `panel-tls.key` and the database files are kept 0600, and a state directory the panel creates is root-only (0700), as is the one the documented systemd unit makes (`StateDirectoryMode=0700`). Residual risk on a compromised panel host |
| Theft of a panel snapshot | A3, external | A snapshot holds `panel.db` (sealed keys, password hashes) but never `panel.key` unless an operator asks for it with `veil panel backup --include-key`, which warns and offers `--encrypt` (age, scrypt passphrase). Snapshot files are 0600 in a 0700 directory; downloading one needs `backups:manage`, which only owners hold, no API token can carry, and every download is audited |
| Theft of `panel-tls.key` | A3, external | In self-signed mode nodes pin this key (with ACME or `--tls-cert`, nodes trust the system roots, and the certificate's key carries the same weight). Whoever holds it and can reach nodes can impersonate the panel to them, as the row below describes, and collect their node credentials. Kept 0600 next to `panel.key` |
| Abuse of node control by a compromised panel or an admin with `nodes:manage` | A3, external, insider | The panel can push users (and so grant access), profiles and commands: restart, drain and undrain, read logs, update. A profile sets only transports, listen addresses, the Reality target, the WSS path and deny lists, never keys, file paths, certificates, the panel credential, bridge upstreams or `allow_private_targets`, and a profile whose listeners do not bind falls back to the YAML. Update installs only the newest release that is newer than the running one and whose checksum and Sigstore signature from Veil's release workflow for that tag verify; the command carries no URL or binary, so the panel cannot plant one or downgrade a node. Logs come back with join tokens, values of keys ending in `secret`, `token` or `password`, and every client address but loopback and wildcard redacted. Residual risk: a panel can still take nodes off the air (drain, restart) or admit users of its choosing |
| A compromised node process persisting in its own binary | A3 | Remote update writes the binary, so the installer's unit lists `/opt/veil/bin` in `ReadWritePaths` beside `/var/lib/veil`. Remote update itself installs only a newer release whose checksum and Sigstore signature from Veil's release workflow verify. An operator who does not use remote update can take the directory back out with a drop-in: `systemctl edit veil.service`, add `ReadWritePaths=` (which clears the list) and `ReadWritePaths=/var/lib/veil` under `[Service]`, then `systemctl restart veil.service`; an update command then fails. Residual risk: with the installer's unit, code running as the service can replace the binary and persist across restarts |
| Profile pointing Reality at node-local services | panel admin, external via DNS | Reality splices every unauthenticated probe to its target. A profile's target must be public: the panel refuses a non-public address, the node resolves the target names before it takes the profile and refuses private, loopback, link-local and carrier-grade NAT answers, and listeners from a profile check every address they splice to again, so a name repointed later cannot reach loopback services, cloud metadata or the node's LAN. Targets in the node's own YAML are unrestricted, since the operator owns the host. Residual risk: the node's own public addresses are not refused |
| Theft of a notification secret | A3, external | Webhook signing secrets and Telegram bot tokens are sealed with `panel.key`. The API shows a webhook secret once and never returns a bot token; a failed Telegram request is logged without the request URL that carries the token. The notification routes are console-only and no API token can hold `notifications:manage` |
| Theft of a node's `panel.json` | A3 | The node credential lets its holder poll as that node: read the user list with public keys and report usage. Removing the node in the panel revokes it |
| Join token interception | external, misconfig | Single use, expires after 24 h. The token carries the panel's URL and, for a self-signed panel, its key pin, so a joining node only talks to that panel. Keep it out of world-readable files: the installer writes it to a root-only env file read as `VEIL_JOIN_TOKEN`, never to the unit's command line |

---

## 6. Explicit non-goals

The following are deliberately not protected against. If you believe
one of these should be in scope, that is a request to expand the
threat model — open an issue.

1. **Anonymity from the Veil server operator.** This is fundamental to
   the self-host model. Use Tor for anonymity needs.
2. **Resistance to physical compromise of the client device.** Use
   full-disk encryption.
3. **Resistance to a malicious VPS operator who actively MITMs and
   coordinates with the censor.** Veil's E2E crypto limits damage,
   but if your hoster is the adversary, change hosters.
4. **Protection against zero-day exploits in Go runtime, quic-go,
   uTLS, or other dependencies.** Mitigated by timely updates and
   minimal attack surface, but not eliminated.
5. **Non-repudiation of network activity.** Veil does not authenticate
   the user to third parties.
6. **Hiding the existence of a server from a network observer who
   already knows the IP.** Reality-style stealth makes the IP look
   like a different service, but a determined adversary with full
   correlation power may still infer.

---

## 7. Residual risks

Even with all mitigations applied, the following residual risks
remain and should be communicated to users:

- **Single-server install with one IP** can be blocked by ASN/IP
  enumeration over time. Mitigation: rotate to a new VPS or use
  CDN fronting.
- **Decoy traffic still consumes bandwidth.** Users on metered
  connections may notice.
- **Mimicry profiles age.** A profile recorded from 2025 YouTube
  will eventually drift from current YouTube. Profiles must be
  refreshed periodically.
- **The client app itself is identifiable on a compromised device.**
  Veil does not provide plausible deniability of the app's presence
  on disk.
- **ASN-level and whitelist filtering are out of protocol reach.**
  The Russian TSPU "16-20 KB" block (TCP to whole hosting ASNs
  frozen after ~16 KB) and mobile-network IP whitelists cannot be
  defeated by wire-format changes. They need hosting choice or an
  entry node inside an allowed network. See [RUSSIA.md](RUSSIA.md) for the
  current field assessment.
- **ClientHello presets age.** uTLS browser presets lag real browsers;
  outdated ones become a blocking signal (Russia, May 2026). Refresh
  uTLS with every release and offer rotation.
- **First-time deployment leaks operator identity to the VPS provider.**
  Pay anonymously where possible (Mullvad-style cash, Monero) if
  this matters.

---

## 8. Review cadence

- This document is reviewed before every minor version release.
- Adversary capabilities (especially A1) are reassessed quarterly
  based on observed censorship behaviour.
- Major changes to the model require a public RFC and at least
  14 days of community comment before merging.
