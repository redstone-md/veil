// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package transport

import (
	"errors"
	"net"
	"testing"
	"time"
)

func TestSizeBufferHalvesUntilTheKernelAccepts(t *testing.T) {
	refuseAbove := func(limit int) func(int) error {
		return func(size int) error {
			if size > limit {
				return errors.New("ENOBUFS")
			}
			return nil
		}
	}
	for _, tc := range []struct {
		name  string
		limit int
		want  int
	}{
		{"target accepted", 8 << 20, socketBufferTarget},
		{"steps down", 3 << 20, 2 << 20},
		{"floor accepted", SocketBufferFloor, SocketBufferFloor},
		{"floor refused", SocketBufferFloor - 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sizeBuffer(refuseAbove(tc.limit)); got != tc.want {
				t.Fatalf("sizeBuffer with limit %d = %d, want %d", tc.limit, got, tc.want)
			}
		})
	}
}

// TestNewDialerSizesBuffersWhereTheOSNeedsIt: on darwin the dialed
// socket ends up with at least the floor in both buffers.
func TestNewDialerSizesBuffersWhereTheOSNeedsIt(t *testing.T) {
	if !SizesSocketBuffers {
		t.Skip("this OS autotunes its buffers")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		if c, err := ln.Accept(); err == nil {
			defer c.Close()
			_, _ = c.Read(make([]byte, 1))
		}
	}()
	c, err := NewDialer(time.Second).Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	stats, ok := TCPPathStats(c)
	if !ok {
		t.Fatal("no stats for a TCP socket")
	}
	if stats.RecvBuf < SocketBufferFloor || stats.SendBuf < SocketBufferFloor {
		t.Fatalf("buffers rcv=%d snd=%d, want both at least %d", stats.RecvBuf, stats.SendBuf, SocketBufferFloor)
	}
}
