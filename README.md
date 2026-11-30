<p align="center">
  <img src="docs/assets/banner.svg" alt="Veil — self-hosted, censorship-resistant VPN" width="920">
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache_2.0-5b4bdb.svg" alt="License: Apache 2.0"></a>
  <a href="docs/ROADMAP.md"><img src="https://img.shields.io/badge/status-pre--alpha-orange.svg" alt="Status: pre-alpha"></a>
  <a href="docs/SECURITY_REVIEW_2026-11.md"><img src="https://img.shields.io/badge/security_review-2026--11_(internal)-blue.svg" alt="Security review: 2026-11, internal"></a>
  <a href="docs/AUDIT_PREP.md"><img src="https://img.shields.io/badge/independent_audit-not_yet-yellow.svg" alt="Independent audit: not yet"></a>
  <img src="https://img.shields.io/badge/Go-1.26-00ADD8.svg?logo=go&logoColor=white" alt="Go 1.26">
  <img src="https://img.shields.io/badge/clients-Windows_·_macOS_·_Linux_·_Android_·_iOS-30363d.svg" alt="Platforms">
</p>

<p align="center">
  <a href="#-download">Download</a> ·
  <a href="#-quick-start">Quick start</a> ·
  <a href="#-performance">Performance</a> ·
  <a href="#-built-against-real-dpi">Anti-DPI</a> ·
  <a href="#-bridges">Bridges</a> ·
  <a href="#-documentation">Docs</a>
</p>

> [!WARNING]
> **Pre-alpha, not independently audited. Do not use it for anything you can't afford to leak.**
> An internal security review in November 2026 found 28 issues and fixed 27 of them (one is
> partially fixed); its [report](docs/SECURITY_REVIEW_2026-11.md) lists the method, every finding
> and what is still open. That review was AI-assisted and done by the same side that wrote much of
> the code, so it does not replace an independent third-party audit, which is still needed.

**Veil** is an open-source VPN you run on your own server, built for networks with active
deep-packet inspection — Russia, China, Iran and similar. It is designed around one principle:
**make blocking expensive enough to break the legitimate web.** Your traffic looks like an
ordinary HTTPS visit to a real website; probes see that real website; and a single connection
carries everything your devices do.

This repository contains the protocol core, server, command-line client, desktop and mobile
apps, the GUI installer, deployment recipes and SDK bindings.

## ✨ Highlights

<table>
<tr>
<td width="50%" valign="top">

**🕶 Invisible by design**<br>
TLS-Reality on port 443 shaped like the real site it borrows (certificate size, ALPN,
TLS 1.3), browser ClientHellos via uTLS, padded handshakes. Probes and replays are spliced
to the genuine website.

</td>
<td width="50%" valign="top">

**⚡ Faster than Xray**<br>
Zero-allocation data path, hardware AES-256-GCM, group-commit writes and RTT-tuned flow
control: **2.6× Xray's single-flow download** on the same box, at the same CPU cost.

</td>
</tr>
<tr>
<td valign="top">

**🌉 Native bridges**<br>
Put a node inside an allowed network; it reaches your exit over **2 multiplexed sessions**
instead of one connection per user. Blind *tunnel* mode keeps traffic end-to-end encrypted.

</td>
<td valign="top">

**🏠 Yours, end to end**<br>
One static Go binary: server, client, admin web UI, user quotas. No accounts, no telemetry,
no central control plane. Desktop, mobile, CLI and a stable C API.

</td>
</tr>
</table>

## 📸 Screenshots

<p align="center">
  <img src="docs/assets/screenshots/desktop-connection.png" alt="Desktop client — connected, live throughput, latency, open streams and negotiated cipher" width="860">
</p>
<p align="center">
  <img src="docs/assets/screenshots/desktop-profiles.png" alt="Desktop client — server profiles" width="49%">
  <img src="docs/assets/screenshots/desktop-settings.png" alt="Desktop client — settings: transport, mimicry, TUN or SOCKS5" width="49%">
</p>
<p align="center"><sub>Desktop client (Tauri): live throughput, RTT, open streams, negotiated cipher; profiles from <code>veil://</code> links; system-wide TUN or per-app SOCKS5.</sub></p>

<p align="center">
  <img src="docs/assets/screenshots/admin-dashboard.png" alt="Admin web UI — overview with live throughput, usage and quotas" width="920">
</p>
<p align="center"><sub>Built-in admin web UI (<code>veil admin serve</code>): live aggregate throughput, monthly usage, per-user quotas and expiry, QR share links.</sub></p>

## 📈 Performance

<p align="center">
  <img src="docs/assets/perf.svg" alt="Veil vs Xray: 6.7 vs 2.6 Gbit/s single-flow download, 6.8 vs 3.3 Gbit/s with 8 flows, 6.8 vs 6.1 Gbit/s upload; new flow 0.44 vs 2.27 ms; CPU 9.3 vs 9.3 s; client RAM 40 vs 83 MiB" width="920">
</p>

<p align="center">
  <img src="docs/assets/rtt.svg" alt="Single-flow throughput: 1525 Mbit/s at 50 ms RTT (previous release: 40), 800 at 100 ms, 392 at 200 ms" width="920">
</p>

Loopback numbers on one 4-core machine — they measure the *cost* of moving bytes, not what a
censored link will deliver. Method, caveats and tuning: [docs/PERFORMANCE.md](docs/PERFORMANCE.md).
Reproduce with [`tools/bench`](tools/bench/README.md) (Xray optional).

## 🛡 Built against real DPI

<p align="center">
  <img src="docs/assets/anti-dpi.svg" alt="Censor techniques and Veil countermeasures" width="920">
</p>

The list comes from a year of field reports on Russian filtering; the assessment, what is
fixed and what still needs deployment work is in [docs/RUSSIA.md](docs/RUSSIA.md).

## 🌉 Bridges

<p align="center">
  <img src="docs/assets/bridges.svg" alt="30 users through an L4 forward: 30 TCP connections to the exit; through a Veil bridge: 2" width="920">
</p>

```yaml
# server.yaml on the bridge — users connect here, everything rides 2 sessions to the exit
transports:
  - { type: reality, listen: "0.0.0.0:443", target_sni: "your-domain.example",
      target_addr: "127.0.0.1:8443", tunnel: true }   # blind: end-to-end to the exit
upstreams:
  - { name: de-1, link: "veil://…", connections: 2 }
routing:
  direct_domains: ["preset:ru"]                         # relay mode: RU sites straight from the bridge
```

Two modes — **tunnel** (the bridge never sees keys or destinations) and **relay**
(domestic sites go direct) — plus load balancing across exits:
[docs/BRIDGES.md](docs/BRIDGES.md).

## 🧭 How it works

<p align="center">
  <img src="docs/assets/architecture.svg" alt="Devices → camouflaged transport → optional bridge → exit server → internet; layers: outer TLS camouflage, Noise XK, VWP/1 streams" width="920">
</p>

Wire format: [docs/PROTOCOL.md](docs/PROTOCOL.md) · threat model:
[docs/THREAT_MODEL.md](docs/THREAT_MODEL.md) · design: [PRD.md](PRD.md).

## 📦 Download

**Regular users — just connect to a Veil server someone shared with you:**

→ Grab the desktop client from the [latest Release](https://github.com/redstone-md/veil/releases/latest).
Pick `Veil_*-setup.exe` (Windows), `Veil-*.dmg` (macOS) or `Veil-*.AppImage` / `.deb` (Linux),
install, paste the `veil://…` link your operator gave you, click Connect.

**Operators — running your own Veil server:**

→ Download the Veil **Installer** from the same release page (look for the
`Veil.Installer_*` artefacts). It walks you through SSH bring-up, edge-worker
deployment, and ongoing user / quota management against an existing server.

**Power users / CI / SDK:** the `veil` CLI (server + client + admin in one static
Go binary) is attached to every release as `veil-{linux,darwin,windows}-{amd64,arm64}`,
plus a `libveil` shared library + `veil.h` header if you want to embed the protocol
directly via the Rust / Python / Swift SDK bindings.

## 🚀 Quick start

### Prerequisites

- Go 1.26 or newer (with the default `GOTOOLCHAIN=auto`, an older Go
  fetches the right toolchain automatically)
- Git

### Build the core

```bash
git clone https://github.com/redstone-md/veil.git
cd veil/core
go build -o ../bin/veil ./cmd/veil
cd ..
./bin/veil --help
```

### Run a server and tunnel through it (local smoke test)

Run from the repository root. This brings up a QUIC server on
`127.0.0.1:18443` and a client exposing SOCKS5 on `127.0.0.1:1080`.

```bash
mkdir -p state

# 1. Server. It creates state/server.key on first run.
cat > server.yaml <<'EOF'
transports:
  - type: quic
    listen: "127.0.0.1:18443"
static_key_path: "state/server.key"
authorized_keys_path: "state/authorized_keys"
EOF
touch state/authorized_keys
./bin/veil serve --config server.yaml &
sleep 1

# 2. Client, pinned to the server's public key (line 2 of the key
#    file). It creates state/client.key on first run.
SERVER_PUB=$(sed -n '2p' state/server.key)
cat > client.yaml <<EOF
servers:
  - type: quic
    addr: "127.0.0.1:18443"
server_static_key_b64: "$SERVER_PUB"
static_key_path: "state/client.key"
socks5_listen: "127.0.0.1:1080"
EOF
./bin/veil connect --config client.yaml &
sleep 1

# 3. Authorise the client. authorized_keys is hot-reloaded, so no
#    restart is needed; the client's reconnect loop retries by itself.
sed -n '2p' state/client.key >> state/authorized_keys

# 4. Use it
sleep 3
curl --proxy socks5h://127.0.0.1:1080 https://example.com
```

For real deployments mint `veil://` share links with `veil user add`
and `veil user show-config` (server with `user_db_path`) instead of hand-editing keys, and prefer the
`reality` transport on TCP 443 — see [docs/INSTALL.md](docs/INSTALL.md).

### Run a server in Docker

See [`deploy/docker/README.md`](deploy/docker/README.md) (single server) and
[`deploy/docker/bridge.example.yaml`](deploy/docker/bridge.example.yaml) (bridge).

## 🆚 Compared with

Existing tools fall into two camps: **easy but blockable** (WireGuard, OpenVPN,
Outline / Shadowsocks) or **strong but hard to deploy** (Xray-core, sing-box, hand-rolled
XTLS-Reality setups). Veil aims at the gap: an easy-to-run product with a state-of-the-art
anti-censorship core.

| Capability                                  | Veil | Amnezia | Outline | Xray-core |
|---------------------------------------------|:----:|:-------:|:-------:|:---------:|
| One-click GUI server install                |  🟡  |   ✅    |   ✅    |    ❌     |
| Multi-transport adaptive runtime            |  ✅  |   ❌    |   ❌    |    🟡     |
| Reality-style probe splicing                |  ✅  |   ❌    |   ❌    |    ✅     |
| Many flows over one connection (built in)   |  ✅  |   ❌    |   ❌    |    🟡     |
| Native multiplexed bridges / cascades       |  ✅  |   ❌    |   ❌    |    🟡     |
| uTLS browser fingerprint mimicry            |  ✅  |   ❌    |   ❌    |    ✅     |
| Dynamic SNI pool · decoy traffic            |  ✅  |   ❌    |   ❌    |    ❌     |
| Per-user quotas + admin web UI              |  ✅  |   🟡    |   🟡    |    ❌     |
| Zero phone-home / no central control        |  ✅  |   ✅    |   ❌    |    ✅     |
| Stable C API for third-party apps           |  🟡  |   ❌    |   ❌    |    🟡     |

<sub>✅ supported · 🟡 partial / via add-ons or manual configuration · ❌ not supported</sub>

## ⚠️ Known limitations (pre-alpha)

The [roadmap](docs/ROADMAP.md) tracks what's wired and what isn't. As of this revision, the rough shape:

- ✅ **Server + CLI client + SDKs** are exercised end-to-end against a real VPS — three
  transports (Reality / WSS / QUIC) plus the MASQUE roundtrip, multi-stream multiplex,
  cosign-signed releases.
- ⚠️ **Desktop GUI client** (Tauri 2) functions in SOCKS5 mode end-to-end. The system-wide
  TUN mode is wired through Wintun but has not been exercised on a wide hardware matrix yet.
- ⚠️ **Mobile clients** (React Native + iOS NEPacketTunnelProvider + Android VpnService)
  are scaffolded with the platform-specific TUN code wired into libveil; bring-up against
  Xcode / Android NDK builds is the operator's job until we ship signed binaries.
- ⚠️ **Per-app split tunneling on Windows** is not a thing yet (would require a signed
  kernel driver). The desktop instead supports CIDR-level split routing — game IPs / LAN
  ranges that bypass the tunnel without kernel-mode work.
- ⚠️ **Security review** — an internal, AI-assisted review (November 2026) is done and its
  fixes are in; open items are listed in the [report](docs/SECURITY_REVIEW_2026-11.md).
- ❌ **Independent audit** — not done yet (funding-gated). Until then the cryptographic claims
  mean "the design and an internal review say so", not "an independent auditor confirmed it".

## 🗺 Project status

**Pre-alpha, under active development.** Phases 0–6 (protocol, anti-DPI layer, self-host
UX, installer, SDKs, release machinery) and an internal security review are done; an
independent audit is next. Phase by
phase: [docs/ROADMAP.md](docs/ROADMAP.md) · changes: [CHANGELOG.md](CHANGELOG.md).
APIs, configuration formats and the wire protocol may change until v1.0.

## 🗂 Repository layout

```
core/         Single-binary Go core: server, client, admin, CLI, C API (libveil)
clients/      Desktop (Tauri) and mobile (React Native + native tunnels) apps
installer/    Tauri GUI for one-click server deployment
deploy/       Docker, edge-function and package-manager recipes
sdks/         Language bindings (Rust, Python, Node)
tools/        Benchmarks, screenshot and README-art generators
docs/         Protocol, threat model, ADRs, install / bridge / performance guides
```

## 📚 Documentation

- [docs/INSTALL.md](docs/INSTALL.md) — end-to-end server + client bring-up
- [docs/BRIDGES.md](docs/BRIDGES.md) — bridges: multiplexed tunnel / relay nodes in front of exits (RU)
- [docs/RUSSIA.md](docs/RUSSIA.md) — how Veil fares against Russian TSPU filtering, operator recipe (RU)
- [docs/PERFORMANCE.md](docs/PERFORMANCE.md) — data-path design, benchmarks vs Xray, tuning
- [docs/PROTOCOL.md](docs/PROTOCOL.md) — Veil Wire Protocol specification
- [docs/THREAT_MODEL.md](docs/THREAT_MODEL.md) — adversaries, assets, mitigations
- [docs/SECURITY_REVIEW_2026-11.md](docs/SECURITY_REVIEW_2026-11.md) — internal security review: findings, fixes, open items
- [docs/AUDIT_PREP.md](docs/AUDIT_PREP.md) — scope and material for an independent audit
- [docs/ROADMAP.md](docs/ROADMAP.md) · [PRD.md](PRD.md) — roadmap and product requirements
- [docs/architecture/](docs/architecture/) — Architecture Decision Records
- [SECURITY.md](SECURITY.md) · [CONTRIBUTING.md](CONTRIBUTING.md) · [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)

## 💜 Funding

Veil is sustained by donations. There is no commercial offering, no enterprise
edition, and no paid features. If the project is useful to you, consider supporting
ongoing development:

- GitHub Sponsors: *(link will be added when GA)*
- OpenCollective: *(link will be added when GA)*

All financial flows will be public via OpenCollective.

---

## 📄 License

Veil is licensed under the [Apache License 2.0](LICENSE).

You may use, modify, and redistribute Veil — including for commercial purposes —
as long as you preserve the [NOTICE](NOTICE) file and credit the project per
Apache 2.0 Section 4. We particularly encourage forks that improve the protocol
or extend client coverage; please contribute changes back when possible.

The name "Veil" and the project's logo are project marks; if you ship a derivative
that materially diverges from upstream, please use a different product name to
avoid user confusion.

---

## ⚖️ Disclaimer

Veil is a tool. Like any tool, it can be used responsibly or irresponsibly.
Users are solely responsible for compliance with the laws of their jurisdiction.
The Veil project provides no warranty of fitness for any purpose
and no guarantee of uninterrupted service.
