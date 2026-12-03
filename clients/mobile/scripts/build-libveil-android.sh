#!/usr/bin/env bash
# Cross-compiles libveil (core/pkg/cgo) for every ABI the Android app ships
# and writes android/app/src/main/jniLibs/<abi>/libveil.so, where Gradle
# packages it into the APK. VeilVpnService loads it with
# System.loadLibrary("veil").
#
# Needs Go and the Android NDK. Point ANDROID_NDK_HOME (or ANDROID_NDK_ROOT)
# at the NDK. Runs on Linux and macOS hosts.
set -euo pipefail

mobile=$(cd "$(dirname "$0")/.." && pwd)
core="$mobile/../../core"
out="$mobile/android/app/src/main/jniLibs"

ndk="${ANDROID_NDK_HOME:-${ANDROID_NDK_ROOT:-}}"
if [ ! -d "$ndk" ]; then
  echo "ANDROID_NDK_HOME must point at the Android NDK" >&2
  exit 1
fi

case "$(uname -s)" in
  Linux)  host=linux-x86_64 ;;
  Darwin) host=darwin-x86_64 ;;
  *) echo "unsupported build host: $(uname -s)" >&2; exit 1 ;;
esac
toolchain="$ndk/toolchains/llvm/prebuilt/$host/bin"

# The NDK clang target API level; keep it equal to the app's minSdkVersion.
api=24

for abi in arm64-v8a armeabi-v7a x86_64; do
  goarm=""
  case $abi in
    arm64-v8a)   goarch=arm64 triple=aarch64-linux-android ;;
    armeabi-v7a) goarch=arm   triple=armv7a-linux-androideabi goarm=7 ;;
    x86_64)      goarch=amd64 triple=x86_64-linux-android ;;
  esac
  echo "libveil: building $abi"
  mkdir -p "$out/$abi"
  # 16 KB pages: Android 15+ devices may use them, and Play requires it.
  (cd "$core" && CGO_ENABLED=1 GOOS=android GOARCH=$goarch GOARM=$goarm \
    CC="$toolchain/$triple$api-clang" \
    go build -trimpath -buildmode=c-shared \
      -ldflags "-s -w -extldflags=-Wl,-z,max-page-size=16384" \
      -o "$out/$abi/libveil.so" ./pkg/cgo)
  # The cgo header is not needed next to the .so; veil.h is the contract.
  rm -f "$out/$abi/libveil.h"
done
