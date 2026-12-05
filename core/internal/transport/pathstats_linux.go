// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build linux

package transport

import (
	"time"

	"golang.org/x/sys/unix"
)

// tcpPathStats reads TCP_INFO (Android included), whose times are in
// µs and whose cwnd is in segments. Kernels older than a field leave
// it zero.
func tcpPathStats(fd int) (PathStats, bool) {
	info, err := unix.GetsockoptTCPInfo(fd, unix.IPPROTO_TCP, unix.TCP_INFO)
	if err != nil {
		return PathStats{}, false
	}
	return PathStats{
		SRTT:         time.Duration(info.Rtt) * time.Microsecond,
		RTTVar:       time.Duration(info.Rttvar) * time.Microsecond,
		Cwnd:         info.Snd_cwnd * info.Snd_mss,
		SendWnd:      info.Snd_wnd,
		RecvWnd:      info.Rcv_wnd,
		Unsent:       info.Notsent_bytes,
		RetransBytes: info.Bytes_retrans,
		RecvBytes:    info.Bytes_received,
		RecvBuf:      socketBuffer(fd, unix.SO_RCVBUF),
		SendBuf:      socketBuffer(fd, unix.SO_SNDBUF),
	}, true
}
