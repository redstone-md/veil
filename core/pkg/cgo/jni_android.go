// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo && android

// JNI bridge for the Android VpnService.
//
// Java declares these native methods on org.veil.mobile.VeilVpnService:
//
//	private external fun nativeStart(configText: String, tunFd: Int, ruDirect: Boolean, trafficOptions: String, deviceJson: String): Long
//	private external fun nativeStop(handle: Long)
//	private external fun nativeMetrics(handle: Long): String
//	private external fun nativeListDevices(handle: Long): String?
//	private external fun nativeRemoveDevice(handle: Long, id: String): Int
//
// and, needing no running service, in its companion object:
//
//	@JvmStatic external fun nativeSetLogPath(path: String): Int
//	@JvmStatic external fun nativeLogSnapshot(): String
//	@JvmStatic external fun nativeLastError(): String
//	@JvmStatic external fun nativeLogMessage(message: String)
//	@JvmStatic external fun nativeVersion(): String
//
// JNI binds those by symbol name following the
// `Java_<pkg>_<class>_<method>` convention. The functions in this file
// match those names (with `_` replaced for `.` in the pkg path) and
// forward to the C ABI in veil.h. @JvmStatic makes the companion's
// methods static members of VeilVpnService, so their symbols carry the
// service's class name too.
//
// A started session's events reach the service's
// onNativeEvent(handle: Long, type: Int, json: ByteArray) on a core
// thread; see service_android.go.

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
	"errors"
	"unsafe"

	"github.com/redstone-md/veil/core/internal/mobile"
)

// ruDirectRules is the veil_add_direct_rules payload of the "Russian
// sites bypass the VPN" toggle.
const ruDirectRules = `{"direct_domains":["preset:ru"],"direct_cidrs":["preset:ru"]}`

// Java_org_veil_mobile_VeilVpnService_nativeStart starts a session on
// the TUN fd. ruDirect adds preset:ru to the direct rules;
// trafficOptions is the veil_set_traffic_options payload and
// deviceJson the veil_set_device one ("" announces no device). Direct
// flows dial sockets the calling service protects (VpnService.protect)
// before they connect, so they never loop back into the TUN. Returns 0
// on failure; nativeLastError then says why.
//
//export Java_org_veil_mobile_VeilVpnService_nativeStart
func Java_org_veil_mobile_VeilVpnService_nativeStart(
	env *C.JNIEnv,
	service C.jobject,
	configText C.jstring,
	tunFd C.jint,
	ruDirect C.jboolean,
	trafficOptions C.jstring,
	deviceJSON C.jstring,
) C.jlong {
	cfgPtr := C.veil_jni_get_utf(env, configText)
	if cfgPtr == nil {
		setLastError(errors.New("no config"))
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
	optsPtr := C.veil_jni_get_utf(env, trafficOptions)
	if optsPtr == nil {
		setLastError(errors.New("no traffic options"))
		veil_destroy(handle)
		return 0
	}
	rc := veil_set_traffic_options(handle, optsPtr)
	C.veil_jni_release_utf(env, trafficOptions, optsPtr)
	if rc != 0 {
		veil_destroy(handle)
		return 0
	}
	if devPtr := C.veil_jni_get_utf(env, deviceJSON); devPtr != nil {
		rc = 0
		if *devPtr != 0 {
			rc = veil_set_device(handle, devPtr)
		}
		C.veil_jni_release_utf(env, deviceJSON, devPtr)
		if rc != 0 {
			veil_destroy(handle)
			return 0
		}
	}
	inst := lookup(uint64(handle))
	if inst == nil {
		setLastError(errBadHandle)
		return 0
	}
	svc := newVPNService(env, service)
	if svc == nil {
		veil_destroy(handle)
		setLastError(errors.New("VpnService.protect or onNativeEvent is unavailable"))
		return 0
	}
	inst.mu.Lock()
	inst.directDial = mobile.ProtectedDial(svc.protectFD)
	inst.mu.Unlock()
	keepService(C.jlong(handle), svc)

	cb, user := svc.eventCallback(C.jlong(handle))
	if veil_mobile_start_with_tun(handle, tunFd, cb, user) != 0 {
		veil_destroy(handle)
		releaseService(env, C.jlong(handle))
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
	releaseService(env, handle)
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

// Java_org_veil_mobile_VeilVpnService_nativeListDevices: see
// veil_list_devices. Returns null on failure; nativeLastError says why.
// It waits up to 15 s for the node, so call it off the main thread.
//
//export Java_org_veil_mobile_VeilVpnService_nativeListDevices
func Java_org_veil_mobile_VeilVpnService_nativeListDevices(env *C.JNIEnv, _ C.jobject, handle C.jlong) C.jstring {
	raw := veil_list_devices(C.uint64_t(handle))
	if raw == nil {
		return 0 // cgo's jstring is a uintptr: 0 is Java's null
	}
	defer veil_free_string(raw)
	return C.veil_jni_new_utf(env, raw)
}

// Java_org_veil_mobile_VeilVpnService_nativeRemoveDevice: see
// veil_remove_device. Waits up to 15 s for the node, like
// nativeListDevices.
//
//export Java_org_veil_mobile_VeilVpnService_nativeRemoveDevice
func Java_org_veil_mobile_VeilVpnService_nativeRemoveDevice(env *C.JNIEnv, _ C.jobject, handle C.jlong, id C.jstring) C.jint {
	p := C.veil_jni_get_utf(env, id)
	defer C.veil_jni_release_utf(env, id, p)
	return C.jint(veil_remove_device(C.uint64_t(handle), p))
}

// Java_org_veil_mobile_VeilVpnService_nativeSetLogPath: see
// veil_set_log_path.
//
//export Java_org_veil_mobile_VeilVpnService_nativeSetLogPath
func Java_org_veil_mobile_VeilVpnService_nativeSetLogPath(env *C.JNIEnv, _ C.jclass, path C.jstring) C.jint {
	p := C.veil_jni_get_utf(env, path)
	defer C.veil_jni_release_utf(env, path, p)
	return C.jint(veil_set_log_path(p))
}

// Java_org_veil_mobile_VeilVpnService_nativeLogSnapshot: see
// veil_log_snapshot.
//
//export Java_org_veil_mobile_VeilVpnService_nativeLogSnapshot
func Java_org_veil_mobile_VeilVpnService_nativeLogSnapshot(env *C.JNIEnv, _ C.jclass) C.jstring {
	raw := veil_log_snapshot()
	defer veil_free_string(raw)
	return C.veil_jni_new_utf(env, raw)
}

// Java_org_veil_mobile_VeilVpnService_nativeLastError: see
// veil_last_error.
//
//export Java_org_veil_mobile_VeilVpnService_nativeLastError
func Java_org_veil_mobile_VeilVpnService_nativeLastError(env *C.JNIEnv, _ C.jclass) C.jstring {
	raw := veil_last_error()
	defer veil_free_string(raw)
	return C.veil_jni_new_utf(env, raw)
}

// Java_org_veil_mobile_VeilVpnService_nativeLogMessage: see
// veil_log_message.
//
//export Java_org_veil_mobile_VeilVpnService_nativeLogMessage
func Java_org_veil_mobile_VeilVpnService_nativeLogMessage(env *C.JNIEnv, _ C.jclass, message C.jstring) {
	p := C.veil_jni_get_utf(env, message)
	if p == nil {
		return
	}
	defer C.veil_jni_release_utf(env, message, p)
	veil_log_message(p)
}

// Java_org_veil_mobile_VeilVpnService_nativeVersion: see
// veil_version_string.
//
//export Java_org_veil_mobile_VeilVpnService_nativeVersion
func Java_org_veil_mobile_VeilVpnService_nativeVersion(env *C.JNIEnv, _ C.jclass) C.jstring {
	raw := veil_version_string()
	defer veil_free_string(raw)
	return C.veil_jni_new_utf(env, raw)
}
