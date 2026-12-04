// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

package main

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/client"
)

// TestRoutedEventsSurviveStackGrowth: a session's event reaches its Go
// handler while the handler grows the stack and collects, as the JNI
// bridge's call into Java can. Were the callback's user_data the handle
// cast to a pointer, copying onEvent's frame would crash the process
// with "invalid pointer found on stack".
func TestRoutedEventsSurviveStackGrowth(t *testing.T) {
	const handle = 1
	var got []string
	inst := &instance{}
	inst.cb, inst.user = routeEvents(handle, func(typ int, json string) {
		growStack(4096)
		runtime.GC()
		got = append(got, json)
	})
	defer unrouteEvents(handle)

	inst.onEvent(client.Event{Type: client.EventConnected, Transport: "quic"})
	inst.onEvent(client.Event{Type: client.EventTraffic, BytesTx: 1})

	if len(got) != 2 || !strings.Contains(got[0], `"transport":"quic"`) {
		t.Fatalf("handler got %q", got)
	}
}

// TestNoEventAfterTheCallbackIsDropped: dropping a session's callback,
// as veil_destroy does, waits out an event in delivery and lets none
// through after, so the host may free the callback's user_data then.
func TestNoEventAfterTheCallbackIsDropped(t *testing.T) {
	const handle = 2
	inDelivery, release := make(chan struct{}), make(chan struct{})
	delivered := 0
	inst := &instance{}
	inst.cb, inst.user = routeEvents(handle, func(int, string) {
		delivered++
		if delivered == 1 {
			close(inDelivery)
			<-release
		}
	})
	defer unrouteEvents(handle)

	go inst.onEvent(client.Event{Type: client.EventConnected})
	<-inDelivery
	dropped := make(chan struct{})
	go func() { inst.dropCallback(); close(dropped) }()
	select {
	case <-dropped:
		t.Fatal("the callback was dropped while an event was in delivery")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	<-dropped

	inst.onEvent(client.Event{Type: client.EventDisconnected})
	if delivered != 1 {
		t.Fatalf("%d events delivered, want 1", delivered)
	}
}

// growStack recurses deep enough that the goroutine's stack is copied
// to a larger one, which checks every pointer on it.
func growStack(depth int) int {
	var pad [256]byte
	pad[depth%len(pad)] = byte(depth)
	if depth == 0 {
		return 0
	}
	n := growStack(depth-1) + int(pad[depth%len(pad)])
	runtime.KeepAlive(&pad)
	return n
}
