// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo && android

// JNI bridge for the Android VpnService.
//
// Java declares these native methods on org.veil.mobile.VeilVpnService:
//
//	private external fun nativeStart(configText: String, tunFd: Int, ruDirect: Boolean): Long
//	private external fun nativeStop(handle: Long)
//	private external fun nativeMetrics(handle: Long): String
//	private external fun nativeRouteNetworks(entries: String, family: Int): String?
//	private external fun nativeRouteComplement(entries: String, family: Int): String?
//
// JNI binds those by symbol name following the
// `Java_<pkg>_<class>_<method>` convention. The functions in this file
// match those names (with `_` replaced for `.` in the pkg path) and
// forward to the existing veil_create + veil_mobile_start_with_tun /
// veil_destroy / veil_route_* entry points. They are instance methods:
// declared in a companion object, the symbols would change.
//
// We deliberately do NOT register an event callback from the JNI side
// — the Kotlin layer subscribes to events via a separate mechanism
// (the bridge module emits 'veil-event' to React Native by polling
// metricsJson; an event-callback variant lands in a follow-up).

package main

/*
#cgo android LDFLAGS: -llog
#include <jni.h>
#include <stdlib.h>
#include <string.h>

// Convenience: extract the C-string view of a jstring. Caller must
// release with (*env)->ReleaseStringUTFChars when done. Wrapped in
// an inline helper because the JNIEnv function-table dereference is
// awkward to spell from Go.
static inline const char* veil_jni_get_utf(JNIEnv* env, jstring s) {
    if (env == NULL || s == NULL) return NULL;
    return (*env)->GetStringUTFChars(env, s, NULL);
}
static inline void veil_jni_release_utf(JNIEnv* env, jstring s, const char* p) {
    if (env != NULL && s != NULL && p != NULL) {
        (*env)->ReleaseStringUTFChars(env, s, p);
    }
}
static inline jstring veil_jni_new_utf(JNIEnv* env, const char* p) {
    if (env == NULL || p == NULL) return NULL;
    return (*env)->NewStringUTF(env, p);
}
*/
import "C"

import (
	"unsafe"

	"github.com/redstone-md/veil/core/internal/mobile"
)

// ruDirectRules is the veil_add_direct_rules payload of the "Russian
// sites bypass the VPN" toggle.
const ruDirectRules = `{"direct_domains":["preset:ru"],"direct_cidrs":["preset:ru"]}`

// Java_org_veil_mobile_VeilVpnService_nativeStart starts a session on
// the TUN fd. ruDirect adds preset:ru to the direct rules. Direct
// flows dial sockets the calling service protects (VpnService.protect)
// before they connect, so they never loop back into the TUN.
//
//export Java_org_veil_mobile_VeilVpnService_nativeStart
func Java_org_veil_mobile_VeilVpnService_nativeStart(
	env *C.JNIEnv,
	service C.jobject,
	configText C.jstring,
	tunFd C.jint,
	ruDirect C.jboolean,
) C.jlong {
	cfgPtr := C.veil_jni_get_utf(env, configText)
	if cfgPtr == nil {
		return 0
	}
	defer C.veil_jni_release_utf(env, configText, cfgPtr)

	handle := veil_create(cfgPtr)
	if handle == 0 {
		return 0
	}
	if ruDirect == C.JNI_TRUE {
		rules := C.CString(ruDirectRules)
		rc := veil_add_direct_rules(handle, rules)
		C.free(unsafe.Pointer(rules))
		if rc != 0 {
			veil_destroy(handle)
			return 0
		}
	}
	inst := lookup(uint64(handle))
	if inst == nil {
		return 0
	}
	protector := newVPNProtector(env, service)
	if protector == nil {
		veil_destroy(handle)
		return 0
	}
	inst.mu.Lock()
	inst.directDial = mobile.ProtectedDial(protector.protect)
	inst.mu.Unlock()
	keepProtector(C.jlong(handle), protector)

	if veil_mobile_start_with_tun(handle, tunFd, nil, unsafe.Pointer(nil)) != 0 {
		veil_destroy(handle)
		releaseProtector(env, C.jlong(handle))
		return 0
	}
	return C.jlong(handle)
}

// Java_org_veil_mobile_VeilVpnService_nativeStop
//
// cgo copies parameter names into the exported C prototype, so at most
// one of them may be `_`.
//
//export Java_org_veil_mobile_VeilVpnService_nativeStop
func Java_org_veil_mobile_VeilVpnService_nativeStop(env *C.JNIEnv, _ C.jobject, handle C.jlong) {
	if handle == 0 {
		return
	}
	veil_destroy(C.uint64_t(handle))
	releaseProtector(env, handle)
}

// Java_org_veil_mobile_VeilVpnService_nativeMetrics returns the
// libveil metrics JSON (see veil_get_metrics) as a Java String.
//
//export Java_org_veil_mobile_VeilVpnService_nativeMetrics
func Java_org_veil_mobile_VeilVpnService_nativeMetrics(env *C.JNIEnv, _ C.jobject, handle C.jlong) C.jstring {
	if handle == 0 {
		idle := C.CString(`{"running":false}`)
		defer C.free(unsafe.Pointer(idle))
		return C.veil_jni_new_utf(env, idle)
	}
	raw := veil_get_metrics(C.uint64_t(handle))
	defer veil_free_string(raw)
	return C.veil_jni_new_utf(env, raw)
}

// Java_org_veil_mobile_VeilVpnService_nativeRouteNetworks returns
// veil_route_networks as a Java String, or null on bad input.
//
//export Java_org_veil_mobile_VeilVpnService_nativeRouteNetworks
func Java_org_veil_mobile_VeilVpnService_nativeRouteNetworks(env *C.JNIEnv, _ C.jobject, entries C.jstring, family C.jint) C.jstring {
	return jniRouteText(env, entries, family, veil_route_networks)
}

// Java_org_veil_mobile_VeilVpnService_nativeRouteComplement returns
// veil_route_complement as a Java String, or null on bad input.
//
//export Java_org_veil_mobile_VeilVpnService_nativeRouteComplement
func Java_org_veil_mobile_VeilVpnService_nativeRouteComplement(env *C.JNIEnv, _ C.jobject, entries C.jstring, family C.jint) C.jstring {
	return jniRouteText(env, entries, family, veil_route_complement)
}

// jniRouteText calls a veil_route_* export with a Java String and
// hands its result back as one; null in or out stays null.
func jniRouteText(env *C.JNIEnv, entries C.jstring, family C.jint, compute func(*C.char, C.int) *C.char) C.jstring {
	entriesPtr := C.veil_jni_get_utf(env, entries)
	if entriesPtr == nil {
		return 0 // cgo maps JNI references to uintptr
	}
	defer C.veil_jni_release_utf(env, entries, entriesPtr)

	raw := compute(entriesPtr, C.int(family))
	defer veil_free_string(raw)
	return C.veil_jni_new_utf(env, raw)
}
