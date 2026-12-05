// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build darwin

package transport

import (
	"time"

	"golang.org/x/sys/unix"
)

// tcpPathStats reads TCP_CONNECTION_INFO, whose times are in ms.
func tcpPathStats(fd int) (PathStats, bool) {
	info, err := unix.GetsockoptTCPConnectionInfo(fd, unix.IPPROTO_TCP, unix.TCP_CONNECTION_INFO)
	if err != nil {
		return PathStats{}, false
	}
	return PathStats{
		SRTT:         time.Duration(info.Srtt) * time.Millisecond,
		RTTVar:       time.Duration(info.Rttvar) * time.Millisecond,
		Cwnd:         info.Snd_cwnd,
		SendWnd:      info.Snd_wnd,
		RecvWnd:      info.Rcv_wnd,
		Unsent:       info.Snd_sbbytes,
		RetransBytes: info.Txretransmitbytes,
		RecvBytes:    info.Rxbytes,
		RecvBuf:      socketBuffer(fd, unix.SO_RCVBUF),
		SendBuf:      socketBuffer(fd, unix.SO_SNDBUF),
	}, true
}
