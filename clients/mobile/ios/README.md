# iOS — Veil PacketTunnelProvider

This directory is the Xcode project of the iOS app: the Expo template
(`Veil/`, `Podfile`) plus the Veil glue between the React Native UI in
`clients/mobile/` and `libveil`.

## Layout

```
ios/
├── Veil.xcodeproj                   ← targets Veil (app) + PacketTunnel (extension)
├── Veil/                            ← Expo app target (AppDelegate, Info.plist, entitlements)
├── VeilBridge/                      ← host-app React Native module (Veil target)
│   ├── VeilBridge.swift             ← NETunnelProviderManager wrapper
│   └── VeilBridge.m                 ← RCT_EXTERN_MODULE glue
├── PacketTunnelProvider/            ← sources of the PacketTunnel target
│   ├── PacketTunnelProvider.swift   ← NEPacketTunnelProvider subclass
│   ├── VeilSession.swift            ← Swift wrapper over the C ABI (ingest + emit)
│   ├── Veil-Bridging-Header.h       ← includes core/pkg/cgo/include/veil.h
│   ├── Info.plist                   ← NetworkExtension target plist
│   └── PacketTunnel.entitlements    ← App Group + packet-tunnel-provider
└── libveil/Libveil.xcframework      ← built from core/pkg/cgo, not committed
```

## Build

1. **libveil.** `../scripts/build-libveil-ios.sh` builds `core/pkg/cgo`
   as a static archive (`-buildmode=c-archive`) for devices and the
   arm64 simulator and wraps both in `libveil/Libveil.xcframework`. A
   static library, because the App Store only accepts dynamic code
   inside frameworks and the extension is libveil's only user. The
   PacketTunnel target links it together with `-lresolv`, Security and
   CoreFoundation, which the Go runtime needs. It builds with a copy of
   Go made by `../scripts/go-ios-cpu-detect.sh`: stock Go detects no CPU
   features on iOS and would run AES-GCM in software.

2. **Pods and app.** `pod install`, then build the `Veil` scheme from
   `Veil.xcworkspace`. The app target depends on PacketTunnel and
   embeds `PacketTunnel.appex`. For an unsigned check, pass
   `CODE_SIGNING_ALLOWED=NO` with `-destination 'generic/platform=iOS'`.
   `Podfile.lock`, the CocoaPods integration in `Veil.xcodeproj` and
   `Veil/PrivacyInfo.xcprivacy` are committed, so `pod install` leaves
   the tree unchanged; after a dependency upgrade, commit what it
   rewrites.

3. **Signing.** Real devices need a team on both targets, the bundle
   IDs `org.veil.mobile` and `org.veil.mobile.PacketTunnel`, the
   **Network Extensions** capability with **Packet Tunnel**, and the
   App Group `group.org.veil.mobile`. The entitlements files already
   declare both.

The deployment target, iOS 16.4, appears in both targets
(`IPHONEOS_DEPLOYMENT_TARGET`), the `Podfile` and the libveil script;
change them together.

## Status

Phase 4.6 — end-to-end functional. PacketTunnelProvider, VeilSession,
the host-app VeilBridge module, and the full tun2socks pipe are all
wired:

  * Packets: once the network settings are applied, the extension
    finds the tunnel's utun socket (the descriptor whose
    `UTUN_OPT_IFNAME` names a utun interface, as WireGuard for iOS
    reads it) and passes it to `veil_mobile_start_with_tun`. libveil
    reads and writes a duplicate of it through wireguard-go's utun
    device and the same gVisor netstack Android uses, which opens each
    flow on the session. No packet passes through Swift or
    `packetFlow`. Without a utun socket the start fails with that
    reason.

  * Direct flows: the pipe routes every TCP / UDP flow through the
    client's router, like the Windows Wintun pipe. Flows the direct
    rules match by IP, TLS SNI or HTTP Host are dialed from a plain
    socket of the extension process, which iOS keeps out of the
    tunnel, so no `excludedRoutes` are installed. The app saves the
    "Russian sites around the VPN" toggle (JS `start(configText,
    { ruDirect })`) as `ru_direct` in the providerConfiguration next to
    `veil_config`; the extension reads it, treats a missing key as on,
    and passes `preset:ru` to `veil_add_direct_rules` before starting.
    Traffic shaping and cover traffic ride along the same way, as the
    `veil_set_traffic_options` JSON under `traffic_options` (missing
    means both off).

The pipe (`core/internal/mobile/tun_pipe.go`) builds its gVisor stack
via `xjasonlyu/tun2socks/v2/core.CreateStack`, MTU 1380 like the
tunnel settings, and logs the tunnel's rates, CPU, GC and memory, and
the transport socket's TCP_CONNECTION_INFO every 10 s while traffic
flows (see [`../README.md`](../README.md)).

## Tunnel status

The extension completes `startTunnel` only on core's handshake
(`VEIL_EVENT_CONNECTED`), so iOS shows the VPN as connected only then.
A session that ends on its own (`VEIL_EVENT_STOPPED`) fails a start
still waiting for it, or cancels the tunnel with
`cancelTunnelWithError`, so it never stays up while dropping traffic.
Core ends a mobile session that gets no handshake in 45 s
(`handshakeTimeout` in `core/pkg/cgo/veil.go`) with its last retry
error. The extension writes that text to `veil.stop-reason` in the
App Group container (cleared at each start), and the bridge's
`lastDisconnectError` prefers it over `fetchLastDisconnectError`.

Core events reach the app through `handleAppMessage`: the extension
queues them (traffic ticks coalesce into the latest), and `VeilBridge`
drains them with the `events` message once a second while the tunnel
is up or coming up, then emits each as `veil-event`, the same input
Android gives `src/tunnelStatus.js`. When the tunnel goes down without
a stop from JS, the bridge sends `STOPPED` with `lastDisconnectError`'s
text. The `devices` and `remove-device:<id>` messages reach
`veil_list_devices` / `veil_remove_device` off the extension's state
queue, since each waits up to 15 s for the node.

The app names the phone to core with a random ID it keeps in the
Keychain (service `org.veil.device`, this device only, so it outlives a
reinstall) and "<model> · iOS <version> · Veil <version>", passed to the
extension in `providerConfiguration` for `veil_set_device`. A session
the user's device limit holds stays up with its routes, carrying
nothing, until a device is removed or the user disconnects. Once the
tunnel is down, the bridge saves two edits to `providerConfiguration`:
a profile update's link and traffic options (`updateStart`), and, after
this phone signs itself out, the removal of `veil_config`, so a start
from Settings cannot take the slot back.

## Session log

Each start points libveil's session log (`veil_set_log_path`) at
`veil.log` in the App Group container `group.org.veil.mobile`, so it
outlives the extension; libveil moves a file that reaches 1 MiB to
`veil.log.1`, at open or while writing. Besides core's lines, the extension
logs its start and stop steps with the stop reason, every core event
but traffic ticks (a profile update by its type only: its message holds
the user's key), and its memory footprint (`phys_footprint`) at
start and every 10 s, through `veil_log_message`. Settings → Export
log reads both files from the app (`VeilBridge.readLog`), adds
`lastDisconnectError` (see Tunnel status) and opens the share sheet with the
result as a text file.
