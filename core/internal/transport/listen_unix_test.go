// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build darwin || linux

package transport

import (
	"net"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestListenCapsUnsentData: an accepted connection carries
// notSentLowat.
func TestListenCapsUnsentData(t *testing.T) {
	var lowat int
	var err error
	acceptedConn(t, func(fd uintptr) { lowat, err = unix.GetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_NOTSENT_LOWAT) })
	if err != nil || lowat != notSentLowat {
		t.Fatalf("TCP_NOTSENT_LOWAT = %d (%v), want %d", lowat, err, notSentLowat)
	}
}

// TestNewDialerCapsUnsentData: a dialed connection carries
// notSentLowat too.
func TestNewDialerCapsUnsentData(t *testing.T) {
	var lowat int
	var err error
	dialedConn(t, func(fd uintptr) { lowat, err = unix.GetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_NOTSENT_LOWAT) })
	if err != nil || lowat != notSentLowat {
		t.Fatalf("TCP_NOTSENT_LOWAT = %d (%v), want %d", lowat, err, notSentLowat)
	}
}

// dialedConn dials a plain listener with NewDialer and runs read on the
// dialed socket.
func dialedConn(t *testing.T, read func(fd uintptr)) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	c, err := NewDialer(time.Second).Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	control(t, c, read)
}

// acceptedConn accepts one connection from Listen and runs read on its
// socket.
func acceptedConn(t *testing.T, read func(fd uintptr)) {
	t.Helper()
	ln, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	client, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	control(t, c, read)
}

func control(t *testing.T, c net.Conn, read func(fd uintptr)) {
	t.Helper()
	raw, err := c.(syscall.Conn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	if err := raw.Control(read); err != nil {
		t.Fatal(err)
	}
}
