// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo && android

package main

/*
#include <jni.h>
#include <stddef.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

typedef void (*VeilEventCallback)(int type, const char* json_payload, void* user_data);

// veil_jni_attach gives the calling thread a JNIEnv. Core calls back on
// Go threads the JVM has never seen, so such a thread is attached;
// *attached tells the caller to detach it again, within the same C
// call, where the goroutine cannot move to another thread.
static JNIEnv* veil_jni_attach(JavaVM* vm, int* attached) {
    JNIEnv* env = NULL;
    *attached = 0;
    jint rc = (*vm)->GetEnv(vm, (void**)&env, JNI_VERSION_1_6);
    if (rc == JNI_EDETACHED) {
        if ((*vm)->AttachCurrentThread(vm, &env, NULL) != JNI_OK) return NULL;
        *attached = 1;
    } else if (rc != JNI_OK) {
        return NULL;
    }
    return env;
}

// veil_jni_protect calls service.protect(fd) (VpnService.protect) from
// any thread. A Java exception counts as a refusal.
static jboolean veil_jni_protect(JavaVM* vm, jobject service, jmethodID protect, jint fd) {
    int attached;
    JNIEnv* env = veil_jni_attach(vm, &attached);
    if (env == NULL) return JNI_FALSE;
    jboolean ok = (*env)->CallBooleanMethod(env, service, protect, fd);
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        ok = JNI_FALSE;
    }
    if (attached) (*vm)->DetachCurrentThread(vm);
    return ok;
}

// veil_jni_event calls service.onNativeEvent(handle, type, json) from
// any thread. The JSON goes over as UTF-8 bytes: NewStringUTF wants
// modified UTF-8, which Go's encoder does not produce.
static void veil_jni_event(JavaVM* vm, jobject service, jmethodID onEvent,
                           jlong handle, int type, const char* json, int n) {
    int attached;
    JNIEnv* env = veil_jni_attach(vm, &attached);
    if (env == NULL) return;
    jbyteArray bytes = (*env)->NewByteArray(env, n);
    if (bytes != NULL) {
        (*env)->SetByteArrayRegion(env, bytes, 0, n, (const jbyte*)json);
        (*env)->CallVoidMethod(env, service, onEvent, handle, (jint)type, bytes);
        (*env)->DeleteLocalRef(env, bytes);
    }
    if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
    if (attached) (*vm)->DetachCurrentThread(vm);
}

static JavaVM* veil_jni_vm(JNIEnv* env) {
    JavaVM* vm = NULL;
    if ((*env)->GetJavaVM(env, &vm) != JNI_OK) return NULL;
    return vm;
}

// veil_jni_method finds an instance method on the service's class, or
// NULL.
static jmethodID veil_jni_method(JNIEnv* env, jobject service, const char* name, const char* sig) {
    jclass cls = (*env)->GetObjectClass(env, service);
    jmethodID m = (*env)->GetMethodID(env, cls, name, sig);
    (*env)->DeleteLocalRef(env, cls);
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        return NULL;
    }
    return m;
}

static jobject veil_jni_new_global(JNIEnv* env, jobject o) { return (*env)->NewGlobalRef(env, o); }
static void veil_jni_delete_global(JNIEnv* env, jobject o) { (*env)->DeleteGlobalRef(env, o); }

// A session's event callback gets its handle back as user_data.
extern void veilJNIEvent(int type, char* json, void* user);
static void veil_jni_on_event(int type, const char* json, void* user) {
    veilJNIEvent(type, (char*)json, user);
}
static VeilEventCallback veil_jni_event_callback(void) { return veil_jni_on_event; }
static void* veil_jni_handle_user(jlong handle) { return (void*)(intptr_t)handle; }
static jlong veil_jni_user_handle(void* user) { return (jlong)(intptr_t)user; }
*/
import "C"

import (
	"sync"
	"unsafe"
)

// vpnService holds the VpnService that started a session: the session's
// direct dials call its protect(fd), and its events go to its
// onNativeEvent(handle, type, json). It lives from nativeStart to
// nativeStop; once released it refuses every socket and drops events.
type vpnService struct {
	vm      *C.JavaVM
	protect C.jmethodID
	onEvent C.jmethodID

	// Held for reading across each call into Java, so release waits
	// for calls in flight. Java must not stop the session from within
	// such a call: release would wait on itself.
	mu      sync.RWMutex
	service C.jobject // a global reference; 0 once released
}

// newVPNService binds to service, or returns nil when it lacks
// protect(int) or onNativeEvent(long, int, byte[]).
func newVPNService(env *C.JNIEnv, service C.jobject) *vpnService {
	vm := C.veil_jni_vm(env)
	protect := jniMethod(env, service, "protect", "(I)Z")
	onEvent := jniMethod(env, service, "onNativeEvent", "(JI[B)V")
	if vm == nil || protect == nil || onEvent == nil {
		return nil
	}
	return &vpnService{vm: vm, protect: protect, onEvent: onEvent, service: C.veil_jni_new_global(env, service)}
}

func jniMethod(env *C.JNIEnv, service C.jobject, name, sig string) C.jmethodID {
	cName, cSig := C.CString(name), C.CString(sig)
	defer C.free(unsafe.Pointer(cName))
	defer C.free(unsafe.Pointer(cSig))
	return C.veil_jni_method(env, service, cName, cSig)
}

// protectFD keeps the socket fd out of the VPN; see mobile.ProtectedDial.
func (s *vpnService) protectFD(fd uintptr) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.service == 0 {
		return false
	}
	return C.veil_jni_protect(s.vm, s.service, s.protect, C.jint(fd)) == C.JNI_TRUE
}

// event hands the service one of its session's events.
func (s *vpnService) event(handle C.jlong, typ C.int, json *C.char) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.service == 0 {
		return
	}
	C.veil_jni_event(s.vm, s.service, s.onEvent, handle, typ, json, C.int(C.strlen(json)))
}

// release drops the service reference; dials still in flight are then
// refused and take the tunnel, and later events are dropped.
func (s *vpnService) release(env *C.JNIEnv) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.service != 0 {
		C.veil_jni_delete_global(env, s.service)
		s.service = 0
	}
}

// Services of running sessions, by handle.
var (
	servicesMu sync.Mutex
	services   = make(map[C.jlong]*vpnService)
)

func keepService(handle C.jlong, s *vpnService) {
	servicesMu.Lock()
	services[handle] = s
	servicesMu.Unlock()
}

func serviceOf(handle C.jlong) *vpnService {
	servicesMu.Lock()
	defer servicesMu.Unlock()
	return services[handle]
}

// releaseService releases and forgets the service of handle, if any.
func releaseService(env *C.JNIEnv, handle C.jlong) {
	servicesMu.Lock()
	s := services[handle]
	delete(services, handle)
	servicesMu.Unlock()
	if s != nil {
		s.release(env)
	}
}

// eventCallback is the VeilEventCallback, with its user_data, that
// delivers handle's events to the service kept for it.
func eventCallback(handle C.jlong) (C.VeilEventCallback, unsafe.Pointer) {
	return C.veil_jni_event_callback(), C.veil_jni_handle_user(handle)
}

//export veilJNIEvent
func veilJNIEvent(typ C.int, json *C.char, user unsafe.Pointer) {
	handle := C.veil_jni_user_handle(user)
	if s := serviceOf(handle); s != nil {
		s.event(handle, typ, json)
	}
}
