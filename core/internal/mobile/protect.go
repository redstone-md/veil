// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package mobile

import (
	"context"
	"fmt"
	"net"
	"syscall"

	"github.com/redstone-md/veil/core/internal/outbound"
)

var (
	errNotProtected = fmt.Errorf("mobile: the VPN refused to protect a direct socket: %w", outbound.ErrNoBypass)
	errNoProtector  = fmt.Errorf("mobile: no way to keep a direct socket out of the TUN: %w", outbound.ErrNoBypass)
)

// Unprotected is the direct dial of a TUN session whose host offers no
// way to protect sockets. It refuses each one with an error wrapping
// outbound.ErrNoBypass, so the flows the router sends direct take the
// tunnel instead of looping back into the TUN.
func Unprotected(context.Context, string, string) (net.Conn, error) {
	return nil, errNoProtector
}

// ProtectedDial returns the direct dial of an Android VpnService
// session. Each socket is handed to protect (VpnService.protect) after
// it is created and before it connects, so it leaves through the
// user's own network instead of looping back into the TUN. A socket
// protect refuses is closed without connecting, with an error wrapping
// outbound.ErrNoBypass, so the flow takes the tunnel.
func ProtectedDial(protect func(fd uintptr) bool) outbound.DialFunc {
	dialer := net.Dialer{Control: func(_, _ string, rc syscall.RawConn) error {
		protected := false
		if err := rc.Control(func(fd uintptr) { protected = protect(fd) }); err != nil {
			return err
		}
		if !protected {
			return errNotProtected
		}
		return nil
	}}
	return dialer.DialContext
}
