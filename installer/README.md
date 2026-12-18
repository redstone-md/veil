# Veil Installer

A Tauri v2 desktop application that walks an operator through
deploying a Veil VPN server. The frontend is a small vanilla
JavaScript SPA built with Vite; the host is a Rust binary using
Tauri 2.

## Status

Pre-alpha. Three workflows:

- **VPS via SSH** installs the server on a Linux host with systemd,
  signing in as root with a password. The Rust host (`install::install`)
  reads the architecture, downloads the latest release binary and
  checks it against the release's `checksums.txt`, writes
  `/etc/veil/server.yaml` from the chosen transports, domain and
  Let's Encrypt email (`server_config.rs`), writes and starts the
  systemd unit, and checks the service stays active. It streams each
  step to the wizard as it runs; a failed step shows its error and can
  be retried. The done screen shows the host, release, listeners and
  how to add users, or how to reach the panel when the server runs one.
- **Docker compose** generates a `compose.yaml` to save.
- **Edge function** generates a Deno Deploy or Fly.io worker bundle to
  save and deploy with the provider's CLI.

The SSH flow pins the server's host key on first use. Probe reads the
key before signing in and shows its type and SHA256 fingerprint;
compare it with what
`for f in /etc/ssh/ssh_host_*_key.pub; do ssh-keygen -lf "$f"; done`
lists on the server before trusting it. Every later connect accepts
that key alone and stops with "host key changed" on any other.

## Prerequisites

- Rust 1.77+ with the `cargo` toolchain.
- Node.js 20+ with `npm`.
- Tauri 2 platform prerequisites: see
  https://tauri.app/start/prerequisites/.
  - Windows: Microsoft Edge WebView2 runtime.
  - macOS: Xcode CLT.
  - Linux: webkit2gtk + assorted -dev packages.

## Develop

```bash
cd installer
npm install
npm run tauri:dev      # opens the desktop window
```

The Vite dev server runs on port 1420; the Tauri window
points at it via `tauri.conf.json`.

If you want to iterate on the JS only (no Tauri host), run
`npm run dev` and open http://localhost:1420 in a browser. The
screens render, but everything that needs the Rust host (probe,
install, save, bundle generation) does not run: the SSH screens say
the install needs the desktop app.

## Build

```bash
npm run tauri:build
# Artefacts land in src-tauri/target/release/bundle/
```

## Layout

```
installer/
├── package.json            JS deps + npm scripts
├── vite.config.js          Vite config
├── index.html              HTML entry point
├── src/
│   ├── main.js             SPA logic
│   ├── store.js            UI state (Zustand)
│   └── style.css           styles
└── src-tauri/
    ├── Cargo.toml          Rust deps
    ├── tauri.conf.json     window + bundle config
    ├── build.rs
    ├── capabilities/       Tauri capability scopes
    └── src/
        ├── main.rs           entry point
        ├── lib.rs            #[tauri::command] surface
        ├── ssh.rs            SSH session, host key pinning
        ├── install.rs        the install steps
        ├── server_config.rs  server.yaml from the wizard's choices
        ├── release.rs        release download and checksum check
        └── edge_deploy.rs    edge worker deploys
```

## What lands next

- SSH: key-based sign-in in the wizard, remembering confirmed host
  keys between runs, joining a panel with a join token (`install::install`
  takes one already), and a first user's `veil://` link on the done
  screen.
- Edge: deploy straight from the wizard with a provider token.
