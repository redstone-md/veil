<p align="center">
  <img src="docs/assets/banner.svg" alt="Veil — self-hosted, censorship-resistant VPN" width="920">
</p>

<p align="center">
  <a href="https://github.com/redstone-md/veil/releases/latest"><img src="https://img.shields.io/github/v/release/redstone-md/veil?color=5b4bdb&label=release" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache_2.0-5b4bdb.svg" alt="License: Apache 2.0"></a>
  <a href="docs/ROADMAP.md"><img src="https://img.shields.io/badge/status-alpha-orange.svg" alt="Status: alpha"></a>
  <a href="docs/AUDIT_PREP.md"><img src="https://img.shields.io/badge/external_audit-pending-yellow.svg" alt="External audit: pending"></a>
  <img src="https://img.shields.io/badge/clients-Windows_·_macOS_·_Linux_·_Android_·_iOS-30363d.svg" alt="Platforms">
</p>

<p align="center">
  <a href="#download">Download</a> ·
  <a href="#run-your-own-server">Run a server</a> ·
  <a href="#performance">Performance</a> ·
  <a href="#built-against-real-dpi">Anti-DPI</a> ·
  <a href="#bridges">Bridges</a> ·
  <a href="#documentation">Docs</a>
</p>

**Veil** is an open-source VPN you run on your own servers, built for networks where deep-packet
inspection decides what gets through: Russia, China, Iran and others like them. Its premise is that
blocking should cost the censor the legitimate web. A Veil connection looks like an ordinary HTTPS
visit to a real website, a probe that knocks on the port gets that real website back, and a single
connection carries everything a device does, so there is no pattern of VPN-shaped flows to pick out.

You get the whole stack in this repository: the protocol core and server, a web panel for users and
nodes, desktop and mobile apps, a command-line client, a GUI installer for servers, and SDKs for
embedding the protocol in your own software.

> [!WARNING]
> **Veil is alpha and has not had an external security audit.** The protocol is documented and the
> code is open for review, but no independent auditor has confirmed its claims yet. Do not rely on it
> for anything you cannot afford to leak until the first audit report is published.

## Why Veil

<table>
<tr>
<td width="50%" valign="top">

**Invisible on the wire**<br>
The Reality transport on port 443 borrows a real site's identity down to its certificate size,
ALPN and TLS 1.3 behaviour, and speaks with a browser's ClientHello. Anything that does not prove
it holds a key, whether a probe or a replay, is passed through to that genuine site.

</td>
<td width="50%" valign="top">

**Faster than Xray**<br>
A zero-allocation data path, hardware AES-256-GCM, batched writes and flow control tuned to the
link's round-trip time give **2.6× Xray's single-flow download** on the same machine, for the same
CPU time.

</td>
</tr>
<tr>
<td valign="top">

**Many servers, one link**<br>
Group your nodes by country or plan, and each user's `veil://` link carries every node of their
groups. The apps pick the fastest, move to another when one goes down, and receive new nodes over
the connection, so links never need re-sharing.

</td>
<td valign="top">

**Yours, end to end**<br>
One static Go binary is the server, the client and the panel. There are no accounts, no telemetry
and no control plane but your own. The panel counts usage across every node and enforces quotas,
expiry dates and per-user device limits.

</td>
</tr>
</table>

## Screenshots

<p align="center">
  <img src="docs/assets/screenshots/desktop-connection.png" alt="Desktop app, connected: live throughput, latency, open streams and negotiated cipher" width="860">
</p>
<p align="center">
  <img src="docs/assets/screenshots/desktop-profiles.png" alt="Desktop app: server profiles" width="49%">
  <img src="docs/assets/screenshots/desktop-settings.png" alt="Desktop app settings: transport, mimicry, TUN or SOCKS5" width="49%">
</p>
<p align="center"><sub>The desktop app shows live throughput, round-trip time and the negotiated cipher, imports servers from <code>veil://</code> links, and runs system-wide or as a SOCKS5 proxy for chosen apps.</sub></p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/screenshots/panel-users-light.png">
    <img src="docs/assets/screenshots/panel-users-dark.png" alt="Veil panel: users with live throughput, monthly usage, quotas and expiry" width="920">
  </picture>
</p>
<p align="center">
  <img src="docs/assets/screenshots/panel-nodes.png" alt="Veil panel: nodes with health, version and last poll" width="49%">
  <img src="docs/assets/screenshots/panel-link.png" alt="Veil panel: a user's link with its QR code" width="49%">
</p>
<p align="center"><sub>The panel (<code>veil panel serve</code>) tracks users and their usage across every node, joins new nodes with a one-time command, and hands out each user's link as text or a QR code.</sub></p>

## Download

Each [release](https://github.com/redstone-md/veil/releases/latest) is signed with Sigstore and
carries the apps, the installer and the command-line binaries.

| You want to | Download |
|---|---|
| Connect on **Windows** | `Veil_*_x64-setup.exe` or `.msi` |
| Connect on **macOS** (Apple silicon) | `Veil_*_aarch64.dmg` |
| Connect on **Linux** | `Veil_*_amd64.AppImage` or `.deb` |
| Connect on **Android** | `veil-android.apk` |
| Set up a **server** from a GUI | `Veil.Installer_*` for your OS |
| Run the **CLI**: server, client and panel | `veil-{linux,darwin,windows}-{amd64,arm64}` |
| Embed the protocol | `libveil-*` with `veil.h`, through the [Rust, Python or Node SDK](sdks/) |

To connect, install the app, paste the `veil://` link your server's operator gave you, and press
Connect. iOS builds go out through TestFlight.

## Run your own server

The quickest way to a working server is the **Installer**: give it SSH access to a fresh VPS and it
uploads Veil, writes the configuration and starts the service. To do the same by hand, or with Docker,
follow [docs/INSTALL.md](docs/INSTALL.md), which goes from an empty server to a connected phone,
including the panel, groups and joining more nodes. For containers, see
[deploy/docker](deploy/docker/README.md).

For a censored network, use the `reality` transport on TCP 443 and hand out links from the panel
rather than editing keys by hand. [docs/RUSSIA.md](docs/RUSSIA.md) is the operator recipe for Russian
filtering.

<details>
<summary><b>Build from source and try it on one machine</b></summary>

You need Go 1.27 or newer (with the default `GOTOOLCHAIN=auto`, an older Go fetches the right
toolchain) and Git.

```bash
git clone https://github.com/redstone-md/veil.git
cd veil/core
go build -o ../bin/veil ./cmd/veil
cd ..
./bin/veil --help
```

The script below starts a QUIC server on `127.0.0.1:18443` and a client with a SOCKS5 proxy on
`127.0.0.1:1080`, then fetches a page through them. Run it from the repository root.

```bash
mkdir -p state

# 1. The server. It creates state/server.key on first run.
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

# 2. The client, pinned to the server's public key (line 2 of the key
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

# 3. Authorise the client. The server reloads authorized_keys on its
#    own and the client keeps retrying, so nothing needs a restart.
sed -n '2p' state/client.key >> state/authorized_keys

# 4. Use it.
sleep 3
curl --proxy socks5h://127.0.0.1:1080 https://example.com
```

</details>

## Performance

<p align="center">
  <img src="docs/assets/perf.svg" alt="Veil vs Xray: 6.7 vs 2.6 Gbit/s single-flow download, 6.8 vs 3.3 Gbit/s with 8 flows, 6.8 vs 6.1 Gbit/s upload; new flow 0.44 vs 2.27 ms; CPU 9.3 vs 9.3 s; client RAM 40 vs 83 MiB" width="920">
</p>

<p align="center">
  <img src="docs/assets/rtt.svg" alt="Single-flow throughput: 1525 Mbit/s at 50 ms RTT (previous release: 40), 800 at 100 ms, 392 at 200 ms" width="920">
</p>

These are loopback numbers from one 4-core machine. They measure what moving a byte costs, not
what a censored link will deliver. [docs/PERFORMANCE.md](docs/PERFORMANCE.md) explains the method,
the caveats and the tuning, and [`tools/bench`](tools/bench/README.md) reproduces the runs, with Xray
alongside if you have it.

## Built against real DPI

<p align="center">
  <img src="docs/assets/anti-dpi.svg" alt="Censor techniques and Veil countermeasures" width="920">
</p>

The techniques above come from a year of field reports on Russian filtering.
[docs/RUSSIA.md](docs/RUSSIA.md) assesses each one, says what Veil already handles, and lists what
still depends on how a server is deployed.

## Bridges

<p align="center">
  <img src="docs/assets/bridges.svg" alt="30 users through an L4 forward: 30 TCP connections to the exit; through a Veil bridge: 2" width="920">
</p>

When foreign addresses are throttled or blocked outright, put a bridge on a server inside the
allowed network. Users connect to the bridge, and the bridge carries all of them to your exit over a
couple of long-lived sessions instead of one connection per user, which is exactly the traffic shape
that gets L4 forwards noticed.

```yaml
# server.yaml on the bridge: users connect here, everything rides 2 sessions to the exit
transports:
  - { type: reality, listen: "0.0.0.0:443", target_sni: "your-domain.example",
      target_addr: "127.0.0.1:8443", tunnel: true }   # tunnel mode: end to end to the exit
upstreams:
  - { name: de-1, link: "veil://…", connections: 2 }
routing:
  direct_domains: ["preset:ru"]                         # relay mode: Russian sites leave from the bridge
```

In **tunnel** mode the bridge never sees keys or destinations. In **relay** mode it opens domestic
sites itself, so they see a domestic address. A bridge can also spread users across several exits.
[docs/BRIDGES.md](docs/BRIDGES.md) covers both modes and the load balancing.

## How it works

<p align="center">
  <img src="docs/assets/architecture.svg" alt="Devices → camouflaged transport → optional bridge → exit server → internet; layers: outer TLS camouflage, Noise XK, VWP/1 streams" width="920">
</p>

A device opens one camouflaged transport, such as Reality, WebSocket over TLS, QUIC or MASQUE, and
runs a Noise XK handshake inside it that authenticates both ends with long-term keys. Every
connection the device makes then travels as a stream within that one session. The wire format is in
[docs/PROTOCOL.md](docs/PROTOCOL.md), the adversaries and assets in
[docs/THREAT_MODEL.md](docs/THREAT_MODEL.md), and the product design in [PRD.md](PRD.md).

## Compared with

Existing tools tend to be either easy to run and easy to block, like WireGuard, OpenVPN and
Outline, or hard to block and hard to run, like Xray-core and sing-box. Veil aims to be both easy to
run and hard to block.

| Capability                                  | Veil | Amnezia | Outline | Xray-core |
|---------------------------------------------|:----:|:-------:|:-------:|:---------:|
| One-click GUI server install                |  🟡  |   ✅    |   ✅    |    ❌     |
| Several transports, chosen at run time      |  ✅  |   ❌    |   ❌    |    🟡     |
| Reality-style probe splicing                |  ✅  |   ❌    |   ❌    |    ✅     |
| Many flows over one connection, built in    |  ✅  |   ❌    |   ❌    |    🟡     |
| Multiplexed bridges and cascades            |  ✅  |   ❌    |   ❌    |    🟡     |
| Browser fingerprint mimicry (uTLS)          |  ✅  |   ❌    |   ❌    |    ✅     |
| Dynamic SNI pool and decoy traffic          |  ✅  |   ❌    |   ❌    |    ❌     |
| Multi-server links with failover            |  ✅  |   ❌    |   ❌    |    🟡     |
| Web panel with quotas and device limits     |  ✅  |   🟡    |   🟡    |    ❌     |
| No phone-home, no central control           |  ✅  |   ✅    |   ❌    |    ✅     |
| Stable C API for third-party apps           |  🟡  |   ❌    |   ❌    |    🟡     |

<sub>✅ supported · 🟡 partly, or through add-ons and manual setup · ❌ not supported</sub>

## Status and limitations

Veil is **alpha and under active development**. The protocol, the anti-DPI layer, the panel, the
installer, the SDKs and the signed release pipeline are all in place, and an external audit is the
next milestone. Until v1.0, the wire protocol, the configuration format and the APIs may still
change between minor versions. [docs/ROADMAP.md](docs/ROADMAP.md) tracks the work phase by phase,
and [CHANGELOG.md](CHANGELOG.md) records every release.

The server, the CLI client and the SDKs run end to end against real servers over Reality, WebSocket
over TLS and QUIC, and MASQUE completes its roundtrip. The desktop app tunnels the whole system by
default and can run as a SOCKS5 proxy instead. The Android app ships with every release and the iOS
app goes to TestFlight, but neither has been tested on a wide range of devices yet. Windows cannot
yet route individual apps around the tunnel, since that needs a signed kernel driver; it can send
chosen address ranges, such as a LAN or game servers, around it instead.

Most importantly, **no independent auditor has reviewed Veil yet**. The audit depends on funding,
and until it happens every cryptographic claim here rests on the design alone.

## Repository layout

```
core/         Go core in one binary: server, client, panel, CLI and the C API (libveil)
clients/      Desktop (Tauri) and mobile (React Native with native tunnels) apps
installer/    Tauri GUI that sets up a server over SSH
deploy/       Docker, edge-function, Homebrew and Scoop recipes
sdks/         Rust, Python and Node bindings
tools/        Benchmarks and the screenshot and README-art generators
docs/         Protocol, threat model, ADRs, and the install, bridge and performance guides
```

## Documentation

- [docs/INSTALL.md](docs/INSTALL.md): from an empty server to connected apps, with the panel, groups and more nodes
- [docs/BRIDGES.md](docs/BRIDGES.md): multiplexed bridges in front of your exits, in tunnel or relay mode (in Russian)
- [docs/RUSSIA.md](docs/RUSSIA.md): how Veil fares against Russian TSPU filtering, with an operator recipe (in Russian)
- [docs/PERFORMANCE.md](docs/PERFORMANCE.md): the data path, benchmarks against Xray, and tuning
- [docs/PROTOCOL.md](docs/PROTOCOL.md): the Veil Wire Protocol specification
- [docs/THREAT_MODEL.md](docs/THREAT_MODEL.md): adversaries, assets and mitigations
- [docs/ROADMAP.md](docs/ROADMAP.md) and [PRD.md](PRD.md): the roadmap and product requirements
- [docs/architecture/](docs/architecture/): architecture decision records
- [SECURITY.md](SECURITY.md), [CONTRIBUTING.md](CONTRIBUTING.md) and [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)

## Funding

Veil is sustained by donations. There is no commercial offering, no enterprise edition and no paid
tier. Links to GitHub Sponsors and OpenCollective will appear here at general availability, and all
money in and out will be public on OpenCollective.

## License

Veil is licensed under the [Apache License 2.0](LICENSE). You may use, modify and redistribute it,
commercially too, as long as you keep the [NOTICE](NOTICE) file and credit the project as Section 4
of the license asks. Forks that improve the protocol or bring it to more platforms are welcome, and
so are the changes they send back.

The name "Veil" and its logo are project marks. If you ship a derivative that departs materially
from upstream, please give it a different name so users can tell the two apart.

## Disclaimer

Veil is a tool, and you are responsible for using it within the laws that apply to you. The project
offers no warranty of fitness for any purpose and no guarantee of uninterrupted service.
