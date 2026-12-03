// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo && android

package main

/*
#include <jni.h>
#include <stddef.h>

// veil_jni_protect calls service.protect(fd) (VpnService.protect) from
// any thread. Direct dials run on Go threads the JVM has never seen,
// so the thread is attached for the call and detached again; it all
// happens inside this one C call, where the goroutine cannot move to
// another thread. A Java exception counts as a refusal.
static jboolean veil_jni_protect(JavaVM* vm, jobject service, jmethodID protect, jint fd) {
    JNIEnv* env = NULL;
    int attached = 0;
    jint rc = (*vm)->GetEnv(vm, (void**)&env, JNI_VERSION_1_6);
    if (rc == JNI_EDETACHED) {
        if ((*vm)->AttachCurrentThread(vm, &env, NULL) != JNI_OK) return JNI_FALSE;
        attached = 1;
    } else if (rc != JNI_OK) {
        return JNI_FALSE;
    }
    jboolean ok = (*env)->CallBooleanMethod(env, service, protect, fd);
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        ok = JNI_FALSE;
    }
    if (attached) (*vm)->DetachCurrentThread(vm);
    return ok;
}

static JavaVM* veil_jni_vm(JNIEnv* env) {
    JavaVM* vm = NULL;
    if ((*env)->GetJavaVM(env, &vm) != JNI_OK) return NULL;
    return vm;
}

// veil_jni_protect_method finds protect(int) on the service's class
// (inherited from VpnService), or NULL.
static jmethodID veil_jni_protect_method(JNIEnv* env, jobject service) {
    jclass cls = (*env)->GetObjectClass(env, service);
    jmethodID m = (*env)->GetMethodID(env, cls, "protect", "(I)Z");
    (*env)->DeleteLocalRef(env, cls);
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        return NULL;
    }
    return m;
}

static jobject veil_jni_new_global(JNIEnv* env, jobject o) { return (*env)->NewGlobalRef(env, o); }
static void veil_jni_delete_global(JNIEnv* env, jobject o) { (*env)->DeleteGlobalRef(env, o); }
*/
import "C"

import "sync"

// vpnProtector holds the VpnService that started a session, so the
// session's direct dials can call its protect(fd). It lives from
// nativeStart to nativeStop; once released it refuses every socket.
type vpnProtector struct {
	vm     *C.JavaVM
	method C.jmethodID

	mu      sync.RWMutex
	service C.jobject // a global reference; 0 once released
}

// newVPNProtector binds to service, or returns nil when it has no
// protect(int).
func newVPNProtector(env *C.JNIEnv, service C.jobject) *vpnProtector {
	vm := C.veil_jni_vm(env)
	method := C.veil_jni_protect_method(env, service)
	if vm == nil || method == nil {
		return nil
	}
	return &vpnProtector{vm: vm, method: method, service: C.veil_jni_new_global(env, service)}
}

// protect keeps the socket fd out of the VPN; see mobile.ProtectedDial.
func (p *vpnProtector) protect(fd uintptr) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.service == 0 {
		return false
	}
	return C.veil_jni_protect(p.vm, p.service, p.method, C.jint(fd)) == C.JNI_TRUE
}

// release drops the service reference; dials still in flight are then
// refused and take the tunnel.
func (p *vpnProtector) release(env *C.JNIEnv) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.service != 0 {
		C.veil_jni_delete_global(env, p.service)
		p.service = 0
	}
}

// Protectors of running sessions, by handle.
var (
	protectorsMu sync.Mutex
	protectors   = make(map[C.jlong]*vpnProtector)
)

func keepProtector(handle C.jlong, p *vpnProtector) {
	protectorsMu.Lock()
	protectors[handle] = p
	protectorsMu.Unlock()
}

// releaseProtector releases and forgets the protector of handle, if any.
func releaseProtector(env *C.JNIEnv, handle C.jlong) {
	protectorsMu.Lock()
	p := protectors[handle]
	delete(protectors, handle)
	protectorsMu.Unlock()
	if p != nil {
		p.release(env)
	}
}
