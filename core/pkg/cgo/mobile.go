// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

// Mobile-specific cgo entry point. The desktop and CLI code paths
// terminate at a SOCKS5 listener; mobile clients have to bridge an
// OS-supplied packet tunnel to the session instead. Both mobile
// platforms hand libveil their TUN file descriptor through
// veil_mobile_start_with_tun: Android the one
// VpnService.Builder.establish returns, iOS the utun socket behind
// its NEPacketTunnelProvider.
//
// The actual packet pump is implemented in internal/mobile/tun_pipe.go;
// this file is only the cgo / handle-management layer.

package main

/*
#include <stdint.h>
#include <stdlib.h>

typedef enum {
    VEIL_MOBILE_OK              = 0,
    VEIL_MOBILE_ERR_BAD_HANDLE  = -6,
    VEIL_MOBILE_ERR_INTERNAL    = -99
} VeilMobileError;

typedef void (*VeilEventCallback)(int type, const char* json_payload, void* user_data);
*/
import "C"

import (
	"errors"
	"unsafe"

	"github.com/redstone-md/veil/core/internal/mobile"
)

// veil_mobile_start_with_tun — Android and iOS entry point.
//
// Brings the client up exactly like veil_start and additionally
// installs an internal tun2socks pipe on the supplied TUN file
// descriptor. On Android libveil owns the fd for the lifetime of the
// session and closes it on veil_destroy; when the start fails the fd
// stays the caller's to close. On iOS the fd is the packet tunnel's
// utun socket and stays the system's: libveil works on a duplicate.
// Negative tun_fd or a bad handle returns the same error codes as
// veil_start.
//
//export veil_mobile_start_with_tun
func veil_mobile_start_with_tun(handle C.uint64_t, tunFd C.int, cb C.VeilEventCallback, user unsafe.Pointer) C.int {
	if tunFd < 0 {
		return fail(C.VEIL_MOBILE_ERR_INTERNAL, "tun start", errors.New("invalid tun fd"))
	}
	inst := lookup(uint64(handle))
	if inst == nil {
		return fail(C.VEIL_MOBILE_ERR_BAD_HANDLE, "tun start", errBadHandle)
	}
	// Direct flows need a socket kept out of the TUN: the host's
	// protected dial on Android (see the JNI nativeStart), the
	// platform's default otherwise. veil_start must know it before it
	// builds the client.
	inst.mu.Lock()
	if inst.directDial == nil {
		inst.directDial = mobile.DefaultDirectDial()
	}
	inst.inProcess = true
	inst.mu.Unlock()
	rc := veil_start(handle, cb, user)
	if rc != 0 {
		return rc
	}
	pipe, err := mobile.AttachFD(int(tunFd), inst.cli, inst.logger)
	if err != nil {
		_ = veil_stop(handle)
		return fail(C.VEIL_MOBILE_ERR_INTERNAL, "tun start", err)
	}
	inst.mu.Lock()
	inst.fdPipe = pipe
	inst.mu.Unlock()
	return C.int(C.VEIL_MOBILE_OK)
}
