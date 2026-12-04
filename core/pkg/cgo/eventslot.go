// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

package main

/*
#include <stdint.h>
#include <stdlib.h>

typedef void (*VeilEventCallback)(int type, const char* json_payload, void* user_data);

extern void veilRoutedEvent(int type, char* json, void* user);
static void veil_routed_event(int type, const char* json, void* user) {
    veilRoutedEvent(type, (char*)json, user);
}
static VeilEventCallback veil_routed_event_callback(void) { return veil_routed_event; }
*/
import "C"

import (
	"sync"
	"unsafe"
)

// Event routes deliver a session's events to a Go handler, for hosts
// whose callback lives in Go (the Android JNI bridge). The callback's
// user_data is a C slot holding the session handle: user_data is a
// pointer to Go, and a handle cast to one is a small integer that the
// runtime rejects as a bad pointer when it copies a stack holding it.
type eventRoute struct {
	slot    *C.uint64_t
	handler func(typ int, json string)
}

var (
	routesMu sync.Mutex
	routes   = make(map[uint64]eventRoute)
)

// routeEvents returns the callback and user_data to start handle with,
// so its events reach handler on core's threads.
func routeEvents(handle uint64, handler func(typ int, json string)) (C.VeilEventCallback, unsafe.Pointer) {
	slot := (*C.uint64_t)(C.malloc(C.size_t(unsafe.Sizeof(C.uint64_t(0)))))
	*slot = C.uint64_t(handle)
	routesMu.Lock()
	routes[handle] = eventRoute{slot: slot, handler: handler}
	routesMu.Unlock()
	return C.veil_routed_event_callback(), unsafe.Pointer(slot)
}

// unrouteEvents frees handle's route. Call it only once veil_destroy
// has returned for handle, which ends its callbacks.
func unrouteEvents(handle uint64) {
	routesMu.Lock()
	route, ok := routes[handle]
	delete(routes, handle)
	routesMu.Unlock()
	if ok {
		C.free(unsafe.Pointer(route.slot))
	}
}

//export veilRoutedEvent
func veilRoutedEvent(typ C.int, json *C.char, user unsafe.Pointer) {
	handle := uint64(*(*C.uint64_t)(user))
	routesMu.Lock()
	route, ok := routes[handle]
	routesMu.Unlock()
	if ok {
		route.handler(int(typ), C.GoString(json))
	}
}
