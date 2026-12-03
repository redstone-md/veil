// Veil iOS — Swift ↔ C bridging header.
//
// Re-exports the libveil C ABI so the Swift side of the
// PacketTunnelProvider extension can call into it without an
// extra clang module map.
//
// libveil is linked statically into the extension from
// ios/libveil/Libveil.xcframework (built by
// scripts/build-libveil-ios.sh). The PacketTunnel target sets
// SWIFT_OBJC_BRIDGING_HEADER to this file and adds
// core/pkg/cgo/include to HEADER_SEARCH_PATHS so "veil.h" resolves.

#ifndef Veil_Bridging_Header_h
#define Veil_Bridging_Header_h

#include "veil.h"

#endif /* Veil_Bridging_Header_h */
