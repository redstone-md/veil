// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

// Package cgo exposes the Veil client as a C-callable shared library
// (libveil.{so,dll,dylib}). Build it with:
//
//	go build -buildmode=c-shared -o libveil.so ./pkg/cgo
//
// The header file emitted alongside the binary mirrors the public
// surface declared in veil.h (kept hand-written so the documented
// ABI does not drift with cgo's auto-generated declarations).
//
// Memory rules:
//   - Strings returned by veil_get_metrics, veil_version_string,
//     veil_log_snapshot, veil_last_error and veil_list_devices MUST be
//     released by the caller via veil_free_string.
//   - The opaque VeilHandle is an integer; it is safe to copy.
//   - Event-callback pointers must remain valid for the lifetime of
//     the started handle.
//
// Thread safety: every exported function is safe for concurrent use
// across handles. Operations on a single handle serialise internally.
package main

/*
#include <stdint.h>
#include <stdlib.h>

typedef enum {
    VEIL_OK = 0,
    VEIL_ERR_INVALID_CONFIG = -1,
    VEIL_ERR_TRANSPORT_FAILED = -2,
    VEIL_ERR_AUTH_FAILED = -3,
    VEIL_ERR_NOT_RUNNING = -4,
    VEIL_ERR_ALREADY_RUNNING = -5,
    VEIL_ERR_BAD_HANDLE = -6,
    VEIL_ERR_INTERNAL = -99
} VeilError;

typedef enum {
    VEIL_EVENT_CONNECTED = 1,
    VEIL_EVENT_DISCONNECTED = 2,
    VEIL_EVENT_ERROR = 3,
    VEIL_EVENT_TRAFFIC = 4,
    VEIL_EVENT_TRANSPORT_SWITCH = 5,
    VEIL_EVENT_STOPPED = 6,
    VEIL_EVENT_DEVICE_LIMIT = 7,
    VEIL_EVENT_PROFILE_UPDATE = 8,
    VEIL_EVENT_NO_NODES = 9
} VeilEventType;

typedef void (*VeilEventCallback)(int type, const char* json_payload, void* user_data);

// Bridge that lets the Go side dispatch into a function pointer
// without violating the cgo no-Go-pointers rule.
static inline void veil_invoke_event_cb(VeilEventCallback cb, int t, const char* j, void* u) {
    if (cb) cb(t, j, u);
}
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"gopkg.in/yaml.v3"

	"github.com/redstone-md/veil/core/internal/buildinfo"
	"github.com/redstone-md/veil/core/internal/client"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/mobile"
	"github.com/redstone-md/veil/core/internal/outbound"
	"github.com/redstone-md/veil/core/internal/sharelink"
)

// The VeilError codes for the other files: a C name resolves only in the
// file whose preamble declares it, and only this one declares the enum.
const (
	codeOK             C.int = C.VEIL_OK
	codeInvalidConfig  C.int = C.VEIL_ERR_INVALID_CONFIG
	codeNotRunning     C.int = C.VEIL_ERR_NOT_RUNNING
	codeAlreadyRunning C.int = C.VEIL_ERR_ALREADY_RUNNING
	codeBadHandle      C.int = C.VEIL_ERR_BAD_HANDLE
	codeInternal       C.int = C.VEIL_ERR_INTERNAL
)

// instance is the runtime side of one VeilHandle.
type instance struct {
	// cfg is the profile. A running client writes a node directory
	// from the panel into it (client.EventProfileUpdate), so the next
	// veil_start connects with that.
	cfg    *config.ClientConfig
	logger *slog.Logger
	// choice is the node and transport choice of
	// veil_set_traffic_options; device is veil_set_device's.
	choice client.NodeChoice
	device *deviceJSON

	// The host's event callback. cbMu is held for reading across each
	// call into it, so dropCallback waits out a call in progress.
	cb   C.VeilEventCallback
	user unsafe.Pointer
	cbMu sync.RWMutex

	mu      sync.Mutex
	cli     *client.Client
	cancel  context.CancelFunc
	running atomic.Bool

	// directDial, when set before veil_start, opens the client's
	// direct flows (a TUN session's socket kept out of its own TUN).
	directDial outbound.DialFunc

	// inProcess, when set before veil_start, runs the client without
	// its SOCKS5 listener: a TUN session carries traffic in-process,
	// and on iOS another app may hold the loopback port. Such a
	// session also ends if its first handshake takes longer than
	// handshakeTimeout. Its streams' windows grow out of
	// inProcessRecvBudget.
	inProcess bool

	// What the events have said so far: whether a handshake was made,
	// and the latest retry error.
	handshaken atomic.Bool
	retryErr   atomic.Pointer[string]

	// Mobile-only: the TUN pipe attached via veil_mobile_start_with_tun
	// (Android and iOS). nil for desktop / CLI sessions.
	//
	// wintun is attached on Windows desktop sessions via
	// veil_desktop_start_with_wintun; nil on every other path. Has
	// type interface{} so this struct stays buildable on non-Windows
	// platforms (the concrete type lives in mobile/wintun_windows.go).
	fdPipe *mobile.FDPipe
	wintun interface{ Close() }
}

// Registry of live instances keyed by handle.
var (
	regMu     sync.RWMutex
	registry  = make(map[uint64]*instance)
	nextHndle uint64
)

func newHandle(inst *instance) uint64 {
	regMu.Lock()
	defer regMu.Unlock()
	for {
		nextHndle++
		if nextHndle == 0 {
			continue // skip zero so it can act as a sentinel
		}
		if _, taken := registry[nextHndle]; !taken {
			registry[nextHndle] = inst
			return nextHndle
		}
	}
}

func lookup(h uint64) *instance {
	regMu.RLock()
	defer regMu.RUnlock()
	return registry[h]
}

func drop(h uint64) {
	regMu.Lock()
	delete(registry, h)
	regMu.Unlock()
}

// loadConfig accepts a JSON, YAML, or veil:// share-link payload.
// Auto-detect: leading "veil://" → share-link decode; leading '{' →
// JSON; otherwise YAML. The share-link branch matches the CLI's
// `connect --link` behaviour so SDK callers (desktop / mobile / Node /
// Python / Rust) can hand the same one-line string straight to
// veil_create without an extra decode step.
func loadConfig(payload string) (*config.ClientConfig, error) {
	trimmed := []byte(payload)
	if len(trimmed) >= 7 && string(trimmed[:7]) == "veil://" {
		c, err := sharelink.Decode(string(trimmed))
		if err != nil {
			return nil, err
		}
		return c, c.Validate()
	}
	if len(trimmed) > 0 && trimmed[0] == '{' {
		var c config.ClientConfig
		if err := json.Unmarshal(trimmed, &c); err == nil {
			return &c, c.Validate()
		}
	}
	var c config.ClientConfig
	if err := yaml.Unmarshal(trimmed, &c); err != nil {
		return nil, err
	}
	return &c, c.Validate()
}

// veil_create — parse the supplied config (JSON, YAML or veil://
// link) and return an opaque handle. Returns 0 on failure;
// veil_last_error then says why.
//
//export veil_create
func veil_create(cfgPtr *C.char) C.uint64_t {
	h, _ := create(C.GoString(cfgPtr))
	return C.uint64_t(h)
}

// create backs veil_create. It clears the last error, records a
// rejection as the new one, and has the journal redact the inline
// private key of an accepted config.
func create(payload string) (uint64, error) {
	clearLastError()
	cfg, err := loadConfig(payload)
	if err != nil {
		err = fmt.Errorf("invalid config: %w", err)
		fail(C.VEIL_ERR_INVALID_CONFIG, "create", err)
		return 0, err
	}
	journal.Redact(cfg.StaticKeyInlineB64)
	logger.Info("libveil: config loaded", "version", buildinfo.Version, "nodes", len(cfg.NodeList()))
	return newHandle(&instance{cfg: cfg, logger: logger}), nil
}

// veil_set_log_path — also append the journal to the file at path,
// keeping earlier runs; empty or NULL stops the file sink.
//
//export veil_set_log_path
func veil_set_log_path(path *C.char) C.int {
	if err := journal.SetPath(C.GoString(path)); err != nil {
		return fail(C.VEIL_ERR_INTERNAL, "log path", err)
	}
	return C.VEIL_OK
}

// veil_log_message — add one line of the host's own to the journal,
// such as a tunnel lifecycle step, at info level.
//
//export veil_log_message
func veil_log_message(message *C.char) {
	logHost(C.GoString(message))
}

// logHost backs veil_log_message; from=host tells its lines from core's.
func logHost(message string) {
	logger.Info(message, "from", "host")
}

// veil_log_snapshot — the in-memory journal, oldest line first.
// Caller MUST free with veil_free_string.
//
//export veil_log_snapshot
func veil_log_snapshot() *C.char {
	return C.CString(journal.Snapshot())
}

// veil_last_error — why the last failing create, direct-rules, device, start or
// log-path call failed; "" if none since the last veil_create. Caller
// MUST free with veil_free_string.
//
//export veil_last_error
func veil_last_error() *C.char {
	return C.CString(lastError())
}

// veil_last_error_code — the VeilError code of the failure veil_last_error
// describes, VEIL_OK if none, for the calls that fail by returning NULL.
//
//export veil_last_error_code
func veil_last_error_code() C.int {
	return lastErrorCode()
}

// veil_add_direct_rules — add the user's own direct-routing rules to a
// handle that has not started yet. rules_json is
// {"direct_domains":[...],"direct_cidrs":[...]}; the profile's own
// rules stay.
//
//export veil_add_direct_rules
func veil_add_direct_rules(handle C.uint64_t, rulesJSON *C.char) C.int {
	inst := lookup(uint64(handle))
	if inst == nil {
		return fail(C.VEIL_ERR_BAD_HANDLE, "direct rules", errBadHandle)
	}
	inst.mu.Lock()
	defer inst.mu.Unlock()
	if inst.running.Load() {
		return fail(C.VEIL_ERR_ALREADY_RUNNING, "direct rules", errRunning)
	}
	if err := addDirectRules(inst.cfg, C.GoString(rulesJSON)); err != nil {
		return fail(C.VEIL_ERR_INVALID_CONFIG, "direct rules", err)
	}
	return C.VEIL_OK
}

// veil_set_traffic_options — set the user's traffic shaping, cover
// traffic, transport and node choice on a handle that has not started
// yet, over the profile's own. options_json is
// {"mimicry":"browse","decoy":true,"transport":"reality","group":"Germany","node":"<id>"};
// a key left out is off.
//
//export veil_set_traffic_options
func veil_set_traffic_options(handle C.uint64_t, optionsJSON *C.char) C.int {
	inst := lookup(uint64(handle))
	if inst == nil {
		return fail(C.VEIL_ERR_BAD_HANDLE, "traffic options", errBadHandle)
	}
	inst.mu.Lock()
	defer inst.mu.Unlock()
	if inst.running.Load() {
		return fail(C.VEIL_ERR_ALREADY_RUNNING, "traffic options", errRunning)
	}
	choice, err := setTrafficOptions(inst.cfg, C.GoString(optionsJSON))
	if err != nil {
		return fail(C.VEIL_ERR_INVALID_CONFIG, "traffic options", err)
	}
	inst.choice = choice
	return C.VEIL_OK
}

// veil_start — bring the client up. The callback (may be NULL)
// receives JSON-encoded VeilEvent payloads. user_data is passed back
// unchanged.
//
//export veil_start
func veil_start(handle C.uint64_t, cb C.VeilEventCallback, user unsafe.Pointer) C.int {
	inst := lookup(uint64(handle))
	if inst == nil {
		return fail(C.VEIL_ERR_BAD_HANDLE, "start", errBadHandle)
	}
	inst.mu.Lock()
	if inst.running.Load() {
		inst.mu.Unlock()
		return fail(C.VEIL_ERR_ALREADY_RUNNING, "start", errRunning)
	}
	inst.cbMu.Lock()
	inst.cb = cb
	inst.user = user
	inst.cbMu.Unlock()
	inst.cli = client.New(inst.cfg, inst.logger,
		client.ListenerFunc(inst.onEvent))
	inst.cli.SetDirectDialer(inst.directDial)
	inst.cli.SetNodeChoice(inst.choice)
	if d := inst.device; d != nil {
		inst.cli.SetDevice(d.ID, d.Name)
	}
	if inst.inProcess {
		inst.cli.DisableSOCKS5()
		inst.cli.LimitReceive(inProcessRecvBudget)
	}
	ctx, cancel := context.WithCancel(context.Background())
	inst.cancel = cancel
	inst.handshaken.Store(false)
	inst.retryErr.Store(nil)
	inst.running.Store(true)
	inst.mu.Unlock()

	go inst.run(ctx)
	return C.VEIL_OK
}

// run drives the started client until it ends. Unless ctx was
// cancelled (veil_stop), the session ended on its own and will not
// come back: the reason becomes the last error and the host gets
// VEIL_EVENT_STOPPED, so it can take its tunnel down.
func (inst *instance) run(ctx context.Context) {
	runCtx := ctx
	if inst.inProcess {
		var stop context.CancelFunc
		runCtx, stop = inst.handshakeDeadline(ctx)
		defer stop()
	}
	err := inst.cli.Run(runCtx)
	inst.running.Store(false)
	if ctx.Err() != nil {
		return
	}
	if cause := context.Cause(runCtx); cause != nil {
		err = cause
	}
	if err == nil {
		err = errors.New("session ended")
	}
	reason := setLastError(err)
	inst.logger.Error("libveil: session ended", "err", err)
	inst.onEvent(client.Event{Type: client.EventStopped, Message: reason})
}

// inProcessRecvBudget is how far a mobile session's stream windows may
// grow in total past their initial 256 KiB each, and one stream gets
// at most half of it: 2 MiB, about 300 Mbit/s for a single flow at a
// 50 ms path. A speed test's dozens of flows need little growth on top
// of their initial windows, and with 8 MiB the queues held the Go heap
// at the iOS extension's memory limit.
const inProcessRecvBudget = 4 << 20

// handshakeTimeout is how long a mobile session may go without its
// first handshake. Each attempt starts the link's transports
// transport.AttemptDelay apart and the last gives up within 20 s of
// its start, about 21 s for four, so this spans at least two full
// attempts.
// Mobile hosts take their tunnel down on the STOPPED that follows
// rather than keep one that carries nothing.
var handshakeTimeout = 45 * time.Second

// handshakeDeadline is ctx, cancelled with a cause naming the latest
// retry error if no handshake is made within handshakeTimeout. stop
// releases it.
func (inst *instance) handshakeDeadline(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(ctx)
	timer := time.AfterFunc(handshakeTimeout, func() {
		if inst.handshaken.Load() {
			return
		}
		why := "the server did not answer"
		if p := inst.retryErr.Load(); p != nil {
			why = *p
		}
		cancel(fmt.Errorf("no handshake with the server in %s: %s", handshakeTimeout, why))
	})
	return ctx, func() {
		timer.Stop()
		cancel(nil)
	}
}

// veil_stop — request a graceful shutdown of a running client.
//
//export veil_stop
func veil_stop(handle C.uint64_t) C.int {
	inst := lookup(uint64(handle))
	if inst == nil {
		return C.VEIL_ERR_BAD_HANDLE
	}
	inst.mu.Lock()
	cancel := inst.cancel
	cli := inst.cli
	inst.mu.Unlock()
	if !inst.running.Load() {
		return C.VEIL_ERR_NOT_RUNNING
	}
	if cli != nil {
		cli.Stop()
	}
	if cancel != nil {
		cancel()
	}
	return C.VEIL_OK
}

// veil_destroy — free all resources associated with a handle. The
// handle MUST NOT be used after this call. Stops the client first
// if it is still running. Once it returns, the event callback is not
// called again, so its user_data may be freed.
//
//export veil_destroy
func veil_destroy(handle C.uint64_t) {
	inst := lookup(uint64(handle))
	if inst == nil {
		return
	}
	if inst.running.Load() {
		veil_stop(handle)
	}
	inst.dropCallback()
	inst.mu.Lock()
	fd := inst.fdPipe
	wt := inst.wintun
	inst.fdPipe = nil
	inst.wintun = nil
	inst.mu.Unlock()
	if fd != nil {
		fd.Close()
	}
	if wt != nil {
		wt.Close()
	}
	drop(uint64(handle))
}

// veil_get_metrics — return a JSON-encoded snapshot of the client's
// runtime metrics. The caller MUST free the returned pointer with
// veil_free_string.
//
//export veil_get_metrics
func veil_get_metrics(handle C.uint64_t) *C.char {
	inst := lookup(uint64(handle))
	if inst == nil {
		return C.CString(`{"error":"bad handle"}`)
	}
	inst.mu.Lock()
	cli := inst.cli
	inst.mu.Unlock()
	if cli == nil {
		return C.CString(`{"running":false}`)
	}
	return C.CString(cli.MetricsJSON())
}

// veil_free_string — release a string previously returned by Veil.
//
//export veil_free_string
func veil_free_string(s *C.char) {
	if s != nil {
		C.free(unsafe.Pointer(s))
	}
}

// veil_version_string — return the Veil version string. Caller
// MUST free with veil_free_string.
//
//export veil_version_string
func veil_version_string() *C.char {
	v := struct {
		Version string `json:"version"`
		Commit  string `json:"commit"`
		Date    string `json:"date"`
	}{
		Version: buildinfo.Version,
		Commit:  buildinfo.Commit,
		Date:    buildinfo.Date,
	}
	b, _ := json.Marshal(v)
	return C.CString(string(b))
}

// onEvent notes what e says about the handshake and dispatches it
// into the C callback if any.
func (inst *instance) onEvent(e client.Event) {
	switch e.Type {
	case client.EventConnected:
		inst.handshaken.Store(true)
	case client.EventError:
		inst.retryErr.Store(&e.Message)
	}
	inst.cbMu.RLock()
	defer inst.cbMu.RUnlock()
	if inst.cb == nil {
		return
	}
	payload, err := json.Marshal(e)
	if err != nil {
		return
	}
	cstr := C.CString(string(payload))
	C.veil_invoke_event_cb(inst.cb, C.int(e.Type), cstr, inst.user)
	// We free the payload after the callback returns. Callers that
	// need to retain the string MUST copy it before the callback
	// returns; this matches the documented contract.
	C.free(unsafe.Pointer(cstr))
}

// dropCallback ends event delivery: it waits out a callback in
// progress, and none follows. The callback must not destroy its own
// handle, which would wait on itself.
func (inst *instance) dropCallback() {
	inst.cbMu.Lock()
	inst.cb = nil
	inst.user = nil
	inst.cbMu.Unlock()
}

// main is required for buildmode=c-shared but is never invoked.
func main() {}
