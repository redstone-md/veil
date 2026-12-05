// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package transport

import (
	"net"
	"syscall"
	"time"
)

// PathStats is what the congestion control under a Conn reports about
// its path: the OS for a TCP socket (Reality, WSS), quic-go for QUIC.
// Fields a transport cannot see stay zero.
type PathStats struct {
	SRTT, RTTVar time.Duration
	Cwnd         uint32 // congestion window, bytes
	SendWnd      uint32 // the peer's advertised receive window, bytes
	RecvWnd      uint32 // the receive window we advertise, bytes
	Unsent       uint32 // bytes waiting in the send buffer
	RetransBytes uint64 // bytes sent again (TCP) or lost (QUIC), in total
	RecvBytes    uint64 // bytes received, in total
	RecvBuf      int    // SO_RCVBUF, bytes (Linux reports twice the size set)
	SendBuf      int    // SO_SNDBUF, bytes
}

// PathStatser is a Conn that can report its PathStats.
type PathStatser interface {
	// PathStats reports the path now; false when it cannot.
	PathStats() (PathStats, bool)
}

// TCPPathStats asks the OS about the TCP socket under c, unwrapping
// TLS and other conns that expose theirs through NetConn. False where
// c reaches no socket or the OS has no such query.
func TCPPathStats(c net.Conn) (PathStats, bool) {
	for {
		if sc, ok := c.(syscall.Conn); ok {
			rc, err := sc.SyscallConn()
			if err != nil {
				return PathStats{}, false
			}
			var stats PathStats
			got := false
			if err := rc.Control(func(fd uintptr) { stats, got = tcpPathStats(int(fd)) }); err != nil {
				return PathStats{}, false
			}
			return stats, got
		}
		inner, ok := c.(interface{ NetConn() net.Conn })
		if !ok {
			return PathStats{}, false
		}
		c = inner.NetConn()
	}
}
