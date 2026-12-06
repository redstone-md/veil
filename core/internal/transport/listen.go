// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package transport

import (
	"net"
	"syscall"
)

// Listen opens the TCP listener of a server transport (Reality, WSS).
// Each connection it accepts is tuned as tuneConn says.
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
			_ = raw.Control(tuneConn)
		}
	}
	return c, nil
}
