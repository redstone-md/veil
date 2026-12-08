# Veil — desktop client

A Tauri 2 desktop GUI for the Veil VPN client. Wraps the safe Rust
SDK ([`sdks/veil-rs`](../../sdks/veil-rs)) so the JS frontend can
start / stop a Veil session and observe runtime events without
re-implementing the C ABI.

## Status

Alpha. Connect / disconnect, servers added from a veil:// link or a
client.yaml, and the live session (time connected, download and
upload rates, latency from keep-alive pings) work. The live values
come from libveil's metrics JSON via the 250 ms metrics poller in
`src-tauri/src/lib.rs`. A failed connect shows libveil's own reason.
libveil's session log goes to `veil.log` in the app data directory
(`veil.log.1` holds the older part); Export log, in the Log tab or
under a failed connect, saves both as one file.

A subscription link with several server groups gets a group picker
under the server row (Auto or one group), and Settings can pin one of
its servers; both are kept per server. Each session announces this
computer as a device (the OS's machine ID, its host name, OS and Veil
version). Over the subscription's device limit the connect column
lists the user's devices with Remove; in All apps mode traffic stays
in the tunnel meanwhile, so the internet is paused until a device is
removed or Veil disconnects. Settings → Devices
shows the same list while connected. When the panel changes the subscription's
servers, the stored link is replaced in place.

The window follows the mobile app's design. Wide, the connect column
sits on the left and the Servers, Settings and Log tabs on the right;
below 720 px it is the phone layout, where the server row and the
app bar's log and gear buttons open those as pages.

The Tauri host links libveil at runtime via the SDK's dynamic-load
path; the desktop bundle MUST ship `libveil.{so,dylib,dll}`
alongside the executable for the dynamic loader to find it.

## Develop

```bash
cd clients/desktop
npm install
npm run tauri:dev
```

The Vite dev server runs on port 1421; the Tauri window
auto-points there.

For the Veil session to start successfully, libveil has to be
discoverable. The simplest dev setup:

```bash
# Build libveil for your host
cd ../../core
CGO_ENABLED=1 go build -buildmode=c-shared \
  -o ../clients/desktop/src-tauri/libveil.so \
  ./pkg/cgo
# (substitute libveil.dylib on macOS, veil.dll on Windows)

# Now `npm run tauri:dev` from clients/desktop will find it.
```

## Build

```bash
npm run tauri:build
# Artefacts land in src-tauri/target/release/bundle/
```

## Layout

```
clients/desktop/
├── package.json            JS deps + npm scripts
├── vite.config.js          Vite config (port 1421)
├── index.html              SPA entry point
├── src/
│   ├── main.js             boot, actions, core's events, window layout
│   ├── deviceActions.js    devices, profile updates, no-servers wait
│   ├── views/              connect column and the Servers, Settings,
│   │                       Networks, Devices and Log pages
│   ├── dom.js, dialogs.js  Material 3 parts, dialogs, menus, snackbar
│   ├── icons.js            Material Symbols path data
│   ├── store.js            app state (zustand)
│   ├── connectView.js,     pure logic with tests (npm test)
│   │   devices.js, networks.js, profiles.js, format.js, traffic.js
│   └── style.css           styles
└── src-tauri/
    ├── Cargo.toml          links the veil-rs SDK
    ├── tauri.conf.json     window + bundle config
    ├── build.rs
    ├── capabilities/
    └── src/
        ├── main.rs         entry point
        ├── lib.rs          #[tauri::command] surface (start/stop/metrics,
        │                   devices)
        ├── device.rs       the device a session announces
        ├── tun.rs          TUN mode (Windows): Wintun adapter and routes
        ├── bypass.rs       which server addresses get a route around
        │                   the tunnel
        └── session_log.rs  session log file + Export log
```

## What lands in this revision

- Project scaffold (file layout above).
- `veil_start` / `veil_stop` / `veil_metrics_json` Tauri commands
  that drive an in-process `veil::Veil` instance.
- Frontend status panel: status dot, transport label, byte
  counters, last event line.
- Configuration text-area persisting through `localStorage` so a
  return visit does not lose the paste.
- Event-stream wiring: every Veil runtime event is emitted as a
  `"veil-event"` Tauri app-event with the SDK's payload shape.

## What lands next (Phase 4.5+)

- Auto-import for `veil://` share links scanned from a QR code.
- System-tray integration so the client can stay resident without
  an open window.
- "Set this as my system proxy" toggle (per-OS proxy APIs).
- Mobile clients (React Native + NetworkExtension on iOS,
  VpnService on Android).
