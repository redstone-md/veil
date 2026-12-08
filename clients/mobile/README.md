# Veil mobile

React Native (Expo SDK 58, bare workflow) client for Veil VPN — iOS +
Android, sharing a single JS UI on top of platform-specific tunnel
implementations.

## Layout

```
clients/mobile/
├── App.js                     ← providers, back handling, screen switch
├── src/
│   ├── screens/               ← connect, settings, profiles, devices, bypassed apps
│   ├── ui/                    ← Material 3 theme, icons, list rows, switch
│   ├── veil.js                ← native bridge
│   ├── appStore.js            ← UI state, navigation, metrics polling
│   ├── store.js               ← profile + settings persistence
│   ├── devices.js             ← device list order, panel profile updates
│   ├── tunnelStatus.js        ← what the status shows, from core and host reports
│   ├── format.js              ← session time, rates and latency as shown
│   ├── excludedApps.js        ← Android apps that bypass the VPN
│   └── logExport.js           ← text of the exported session log
├── android/                   ← Gradle project: VpnService + JNI bridge
├── ios/                       ← Xcode project: app + PacketTunnel extension
└── scripts/                   ← build libveil from core for each platform
```

## Native projects are committed

`android/` and `ios/` started as `expo prebuild` output and are now
maintained by hand, as in any bare React Native app. We chose this over
generating them in CI (Expo's continuous native generation) because
the app is mostly native glue: a VpnService, a Network Extension target
with its own entitlements, and a statically linked Go library. Under
continuous native generation each of those would need a config plugin
that rewrites the Gradle and Xcode projects on every build, which is
harder to read and to debug than the projects themselves. The cost is
that an Expo SDK upgrade means applying the template diff by hand, or
re-running `expo prebuild` in a scratch copy and merging the result.
Because of that, `app.json` only feeds a fresh prebuild; native
settings live in the native projects.

## Build

Both platforms need Node 22 and Go (the version in `core/go.mod`);
libveil is always compiled from `core/` rather than checked in.

```bash
cd clients/mobile
npm ci
npm test        # JS unit tests (node --test)
```

**Android** (Linux or macOS host, Android SDK, JDK 17+, NDK):

```bash
ANDROID_NDK_HOME=$ANDROID_HOME/ndk/<version> scripts/build-libveil-android.sh
cd android && ./gradlew assembleDebug   # or: npx expo run:android
```

The debug APK embeds the JS bundle, so it runs on a phone without
Metro: `android/app/build/outputs/apk/debug/app-debug.apk`.

**iOS** (macOS with Xcode and CocoaPods):

```bash
scripts/build-libveil-ios.sh            # → ios/libveil/Libveil.xcframework
cd ios && pod install
xcodebuild build -workspace Veil.xcworkspace -scheme Veil \
  -destination 'generic/platform=iOS' CODE_SIGNING_ALLOWED=NO
```

To run on a device, open `ios/Veil.xcworkspace`, pick a team for the
`Veil` and `PacketTunnel` targets and enable the App Group and Network
Extension capabilities on both. The simulator builds and runs the UI,
but iOS does not run packet tunnels there.

Re-run the libveil script after changing `core/`. See
[`android/README.md`](android/README.md) and
[`ios/README.md`](ios/README.md) for the platform details.

CI (`.github/workflows/mobile.yml`) runs exactly these steps for every
change to `clients/mobile/` or `core/` and uploads the debug APK as the
`veil-android-debug-apk` artifact.

## Architecture

The JS UI talks to a thin `src/veil.js` bridge whose calls follow the
names of `@veil/node`:

```js
import * as veil from "./src/veil";

// profile: { config, group, pinnedNode }, config its veil:// link
await veil.start(profile, {
  ruDirect: true,                      // Russian sites bypass the VPN
  excludedApps: ["ru.ozon.app.android"], // Android: these apps bypass it entirely
  mimicry: "browse",                   // traffic shaping: "", "browse", "video", "msg"
  decoy: false,                        // cover traffic while idle
});
const off = veil.onEvent((e) => { ... });
const m = JSON.parse(await veil.metricsJson());
await veil.stop();
await veil.exportLog();  // share sheet with the session log
```

On Android this dispatches into `VeilBridgeModule` →
`VeilVpnService` → `libveil.so` via JNI. On iOS it dispatches into
the React Native module → `NETunnelProviderManager` →
`PacketTunnelProvider` → the statically linked libveil via the bridging header.

In both cases the tunnel runs in a separate OS-managed process so
the UI can be killed without dropping the connection.

## Status

Phase 4.6 — the JS surface, profile + settings persistence, and the
platform-side tunnel paths are wired end-to-end:

* `core/pkg/cgo/mobile.go` exposes `veil_mobile_start_with_tun`,
  which takes the platform's TUN file descriptor on both.
* `core/pkg/cgo/jni_android.go` provides the JNI symbols the Kotlin
  `VeilVpnService.nativeStart` / `nativeStop` external functions
  bind to.
* `clients/mobile/ios/PacketTunnelProvider/` finds the tunnel's utun
  socket and hands it to libveil through `VeilSession.swift`.
* `clients/mobile/ios/VeilBridge/` is the host-app React Native
  module wrapping `NETunnelProviderManager` (install / start / stop
  / sendProviderMessage for metrics + version). While the tunnel is
  up or coming up it drains core's events from the extension once a
  second onto the JS event channel, and reports STOPPED with the
  extension's reason when the tunnel goes down unasked.

**Android** and **iOS** are both end-to-end functional through the
same pipe, `core/internal/mobile/tun_pipe.go` (FDPipe). It builds a
tun2socks gVisor netstack (`xjasonlyu/tun2socks/v2/core.CreateStack`,
MTU 1380 like the tunnel) that reads and writes the TUN fd itself and
opens each TCP / UDP flow on the live session, or direct when the
core's router matches it (see [`android/README.md`](android/README.md)).
While traffic flows it logs one `mobile: tun throughput` line every
10 s: the TUN's packet and byte rates, CPU as a share of one core, GC
runs and pause, heap and process memory, goroutines and, for the
session's transport, smoothed RTT, congestion and receive windows,
unsent and retransmitted bytes.

  * Android hands over the fd `VpnService.Builder.establish()`
    returns; gVisor's fdbased endpoint drives it.

  * iOS hands over the utun socket behind its NEPacketTunnelProvider,
    as WireGuard for iOS does; wireguard-go's utun device drives a
    duplicate of it, adding and stripping utun's 4-byte address
    family header. No packet passes through Swift.

tun2socks's internal state (`tunnel.T()`) is process-wide, so a
package-level flag keeps two pipes from coexisting. Mobile clients
only ever run one tunnel per process, so the constraint is not a
usability limitation.
