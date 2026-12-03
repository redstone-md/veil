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

The TUN ↔ SOCKS5 forwarder runs through
[`xjasonlyu/tun2socks/v2/engine`](https://github.com/xjasonlyu/tun2socks)
inside `core/internal/mobile/tun_pipe.go`. The engine takes the TUN
fd `VpnService.Builder.establish()` returns and dials TCP / UDP
flows through the per-session SOCKS5 listener (`127.0.0.1:1080` by
default). UDP timeout, MTU and the engine log level are at their
sensible defaults; see `tun_pipe.go` for the knobs.

Constraints: tun2socks's engine package keeps process-wide
singleton state, so only one Veil tunnel runs in an Android
process at a time. The mobile clients only ever start one tunnel
per app, so this is not a usability limitation.
