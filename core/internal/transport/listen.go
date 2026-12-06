// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package transport

import (
	"net"
	"syscall"
)

// notSentLowat caps the data a server socket holds that the network
// has not yet taken. One TCP connection carries a whole session, so
// everything queued in the kernel delays every stream behind it: at
// the default, up to the 4 MiB send buffer, a ping waited 300 ms
// behind a download. Data in flight does not count against it, so it
// leaves throughput alone; the session's own queue (maxPendingWrite)
// holds the rest.
const notSentLowat = 128 << 10

// Listen opens the TCP listener of a server transport (Reality, WSS).
// Where the OS supports it, each connection it accepts keeps at most
// notSentLowat unsent bytes in the kernel and, on Linux, asks for BBR
// (see CongestionControl).
func Listen(addr string) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	return tunedListener{ln}, nil
}

type tunedListener struct{ net.Listener }

func (l tunedListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	if sc, ok := c.(syscall.Conn); ok {
		if raw, err := sc.SyscallConn(); err == nil {
			// Best effort: an untuned socket still works.
			_ = raw.Control(tuneServerConn)
		}
	}
	return c, nil
}
