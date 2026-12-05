#!/usr/bin/env bash
# Builds libveil (core/pkg/cgo) as a static library for iOS devices and the
# arm64 simulator, and wraps both slices in ios/libveil/Libveil.xcframework.
# The PacketTunnel extension links it; Swift reaches the C ABI through
# core/pkg/cgo/include/veil.h (see PacketTunnelProvider/Veil-Bridging-Header.h).
#
# A static archive rather than a dylib: App Store rules only allow dynamic
# code inside frameworks, and the extension is the only consumer.
#
# Needs macOS with Xcode and Go.
set -euo pipefail

mobile=$(cd "$(dirname "$0")/.." && pwd)
core="$mobile/../../core"
out="$mobile/ios/libveil"

# Keep equal to IPHONEOS_DEPLOYMENT_TARGET in ios/Veil.xcodeproj.
min_ios=16.4

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# Build with a copy of Go whose internal/cpu detects AES and PMULL on iOS;
# stock Go leaves crypto in software there (see go-ios-cpu-detect.sh).
goroot=$(bash "$mobile/scripts/go-ios-cpu-detect.sh" "$work")
go_ios() { GOROOT="$goroot" GOTOOLCHAIN=local "$goroot/bin/go" "$@"; }

# slice <name> <sdk> <clang target>
slice() {
  local name=$1 sdk=$2 target=$3
  local flags
  flags="-isysroot $(xcrun --sdk "$sdk" --show-sdk-path) -target $target"
  echo "libveil: building $name"
  mkdir -p "$work/$name"
  (cd "$core" && CGO_ENABLED=1 GOOS=ios GOARCH=arm64 \
    CC="$(xcrun --sdk "$sdk" --find clang)" \
    CGO_CFLAGS="-O2 $flags" CGO_LDFLAGS="$flags" \
    go_ios build -trimpath -buildmode=c-archive -ldflags "-s -w" \
      -o "$work/$name/libveil.a" ./pkg/cgo)
  rm -f "$work/$name/libveil.h"
}

slice device iphoneos "arm64-apple-ios$min_ios"
slice simulator iphonesimulator "arm64-apple-ios$min_ios-simulator"

rm -rf "$out/Libveil.xcframework"
mkdir -p "$out"
xcodebuild -create-xcframework \
  -library "$work/device/libveil.a" \
  -library "$work/simulator/libveil.a" \
  -output "$out/Libveil.xcframework"
