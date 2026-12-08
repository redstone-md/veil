<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/brand/lockup-on-dark.svg">
    <img src="docs/assets/brand/lockup.svg" alt="Veil" width="260">
  </picture>
</p>

<p align="center">A self-hosted VPN that keeps working where DPI blocks the rest.</p>

<p align="center">
  <a href="https://github.com/redstone-md/veil/releases/latest"><img src="https://img.shields.io/github/v/release/redstone-md/veil?color=151515&label=release" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache_2.0-151515.svg" alt="Apache 2.0"></a>
  <a href="docs/AUDIT_PREP.md"><img src="https://img.shields.io/badge/status-alpha,_not_audited-orange.svg" alt="Alpha, not audited"></a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/screenshots/desktop-connected-light.png">
    <img src="docs/assets/screenshots/desktop-connected-dark.png" alt="Veil desktop app, connected" width="820">
  </picture>
</p>

Veil hides your traffic inside what looks like an ordinary visit to a real HTTPS site, and anyone
who probes the server gets that site back. You run it on your own servers and hand out links from
a web panel; the apps pick the fastest server and switch when one goes down.

- **Hard to block.** Reality on port 443 with browser TLS fingerprints, plus WebSocket, QUIC and MASQUE as fallbacks.
- **Fast.** 2.6× Xray's single-flow throughput on the same hardware ([benchmarks](docs/PERFORMANCE.md)).
- **Many servers, one link.** Group servers by country or plan; links update themselves when you add one.
- **Panel.** Users, monthly quotas, expiry dates and device limits across every server.
- **Bridges.** A server inside the censored network relays everyone to your exit over two connections ([guide](docs/BRIDGES.md)).

## Download

| | |
|---|---|
| Windows | [`Veil_*_x64-setup.exe`](https://github.com/redstone-md/veil/releases/latest) |
| macOS | [`Veil_*_aarch64.dmg`](https://github.com/redstone-md/veil/releases/latest) |
| Linux | [`Veil_*_amd64.AppImage` or `.deb`](https://github.com/redstone-md/veil/releases/latest) |
| Android | [`veil-android.apk`](https://github.com/redstone-md/veil/releases/latest) |
| iOS | TestFlight |

Install the app, paste the `veil://` link you were given, and connect.

## Run a server

Point the [Installer](https://github.com/redstone-md/veil/releases/latest) at a fresh VPS over SSH, or
follow [docs/INSTALL.md](docs/INSTALL.md) to set up the server, the panel and more nodes by hand or
with [Docker](deploy/docker/README.md).

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/screenshots/panel-users-light.png">
    <img src="docs/assets/screenshots/panel-users-dark.png" alt="Veil panel: users, usage, quotas and devices" width="820">
  </picture>
</p>
<p align="center">
  <img src="docs/assets/screenshots/panel-nodes-dark.png" alt="Veil panel: nodes and their groups" width="49%">
  <img src="docs/assets/screenshots/panel-groups-dark.png" alt="Veil panel: groups and defaults" width="49%">
</p>

## Learn more

[Protocol](docs/PROTOCOL.md) · [Threat model](docs/THREAT_MODEL.md) · [Russian DPI](docs/RUSSIA.md) ·
[Performance](docs/PERFORMANCE.md) · [Roadmap](docs/ROADMAP.md) · [Changelog](CHANGELOG.md) ·
[Contributing](CONTRIBUTING.md) · [Security](SECURITY.md)

> [!WARNING]
> Veil is alpha and has not had an independent security audit. Don't rely on it for anything you
> can't afford to leak.

Licensed under [Apache 2.0](LICENSE).
