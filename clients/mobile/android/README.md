# Android — Veil VpnService

This directory is the Gradle project of the Android app: the Expo
template (`MainActivity`, `MainApplication`, Gradle files) plus the
Veil glue between the React Native UI in `clients/mobile/` and
`libveil`.

## Layout

```
android/
├── app/
│   ├── build.gradle                 ← debug builds embed the JS bundle
│   └── src/main/
│       ├── AndroidManifest.xml      ← VpnService + activity declarations
│       ├── java/org/veil/mobile/
│       │   ├── MainApplication.kt   ← registers VeilBridgePackage
│       │   ├── VeilVpnService.kt    ← TUN owner + libveil session
│       │   ├── VeilBridgeModule.kt  ← RN ↔ service bridge
│       │   └── VeilBridgePackage.kt ← ReactPackage registration
│       ├── jniLibs/<abi>/libveil.so ← built from core/pkg/cgo, not committed
│       └── res/
└── gradle.properties                ← reactNativeArchitectures = libveil ABIs
```

## Build

1. **libveil.** `../scripts/build-libveil-android.sh` cross-compiles
   `core/pkg/cgo` with the NDK for arm64-v8a, armeabi-v7a and x86_64
   (API 24, the app's `minSdkVersion`, with 16 KB page alignment) into
   `app/src/main/jniLibs/`. Set `ANDROID_NDK_HOME` to any recent NDK.
   The ABI list must match `reactNativeArchitectures` in
   `gradle.properties`.

2. **APK.** `./gradlew assembleDebug` (JDK 17+). The package and
   namespace stay `org.veil.mobile`: the JNI symbols in
   `core/pkg/cgo/jni_android.go` are named after it.

3. **Module registration.** `VeilBridgePackage` is app code, so
   autolinking does not see it; `MainApplication` adds it by hand.

4. **Permissions.** The user must grant the Android system VPN
   consent dialog the first time `start()` runs. The bridge wires
   that into `VpnService.prepare()` + `startActivityForResult()`.

## Status

Phase 4.6 — VpnService, the React Native bridge, and the JNI symbols
(`nativeStart`, `nativeStop` in `core/pkg/cgo/jni_android.go`) are in
place. The Kotlin `nativeStart` calls into
`Java_org_veil_mobile_VeilVpnService_nativeStart`, which in turn
forwards to `veil_create` + `veil_mobile_start_with_tun` — taking
ownership of the TUN fd handed in by `VpnService.Builder.establish()`.

The TUN forwarder is a [`xjasonlyu/tun2socks`](https://github.com/xjasonlyu/tun2socks)
netstack built in `core/internal/mobile/tun_pipe.go` on the TUN fd
`VpnService.Builder.establish()` returns; it opens each TCP / UDP flow
on the live session. A start failure comes back as an error (the
reason through `nativeLastError`), never as an exit of the app.
tun2socks warnings go to the core's session log with flow addresses
masked; `nativeSetLogPath` and `nativeLogSnapshot` reach that log.

The session's core events reach `VeilVpnService.onNativeEvent` on a
core thread, and the bridge forwards them to JS as `veil-event`. A
session that fails to start, ends on its own (`VEIL_EVENT_STOPPED`) or
is revoked by another VPN app takes the whole VPN down (TUN closed,
service stopped) and sends JS a STOPPED event with the reason, so
traffic never bypasses the node behind a VPN that looks up. Core ends
a session that gets no handshake in 45 s (`handshakeTimeout` in
`core/pkg/cgo/veil.go`) with its last retry error, as on iOS. The
reason is also kept in `files/veil.stop-reason` (removed at each
start), so the log export has it after the process is gone.

Each session names the phone to core (`veil_set_device`) by
`Settings.Secure.ANDROID_ID`, which core hashes before it leaves, and
"<model> · Android <version> · Veil <version>". The bridge's `devices`
and `removeDevice` reach `veil_list_devices` / `veil_remove_device`
through `nativeListDevices` / `nativeRemoveDevice` on a worker thread,
since each waits up to 15 s for the node. A session the user's device
limit holds keeps the TUN and its routes: traffic stays captured, and
goes nowhere, until a device is removed or the user disconnects. When
the phone signs itself out, the STOPPED that follows also deletes the
saved start request, so Always-on cannot dial again and take the slot
back. A profile update's link (`VEIL_EVENT_PROFILE_UPDATE`, never
logged) goes into the saved request, and the app adds the traffic
options it leaves (`updateStart`), so restarts dial the current nodes. The
service sets the session log to `files/veil.log` at every start and
writes its lifecycle steps there; Settings → Export log shares it
through a `FileProvider`.

## Russian sites bypass the VPN

The setting of that name (on by default) reaches `nativeStart` as
`ruDirect`, which adds `preset:ru` to the core's direct rules. The
core's router then decides each TUN flow: Russian networks go direct
at once, and TCP flows to web ports (80, 443, 8080, 8443) go direct
when their TLS SNI or HTTP Host names a Russian domain. The rules the
connected server requires direct apply even with the setting off. No OS routes are installed, so the TUN keeps
`0.0.0.0/0` and `::/0` on every Android version and the VPN's DNS
servers stay inside the tunnel.

A direct flow dials a socket Go creates and hands to
`VpnService.protect(fd)` on the service through JNI before it
connects, so it leaves through the physical network. If protect
refuses, the flow takes the tunnel, where a server deny policy still
applies. A server that requires Russian sites direct (`direct_required`
in the metrics) gets them direct whatever the setting says, and the
app shows the setting on and locked.

## Apps that bypass the VPN

A settings page lists the launchable apps (`VeilBridge.installedApps`)
with a switch and a search. The package names switched on reach the
service as `excludedApps`, and each goes to
`VpnService.Builder.addDisallowedApplication`, so that app's traffic
never enters the TUN; a package uninstalled since it was picked is
skipped. The list is independent of the Russian-sites setting.

On the first launch the app switches on the installed apps from a
built-in list of popular Russian apps (`RU_APPS` in
`src/excludedApps.js`; browsers are left out). It never does so again,
so the user's later choices stand.

Listing apps on Android 11+ needs package visibility. The manifest
declares a `<queries>` intent for `MAIN`/`LAUNCHER` rather than the
`QUERY_ALL_PACKAGES` permission, which Google Play restricts to
approved use cases. The app list stays on the device.

Constraints: tun2socks's engine package keeps process-wide
singleton state, so only one Veil tunnel runs in an Android
process at a time. The mobile clients only ever start one tunnel
per app, so this is not a usability limitation.
