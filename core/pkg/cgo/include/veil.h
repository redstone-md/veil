/*
 * Veil VPN — public C ABI.
 *
 * Copyright 2026 Veil VPN Project Contributors
 * Licensed under the Apache License, Version 2.0
 *
 * This header documents the stable C surface of libveil. The shared
 * library (libveil.so / libveil.dylib / veil.dll) is built from
 * pkg/cgo/ in this repository.
 *
 * Memory ownership rules:
 *   - Strings returned by veil_get_metrics(), veil_version_string(),
 *     veil_log_snapshot(), veil_last_error() and veil_list_devices() are
 *     heap-allocated by Veil; the caller MUST free them via
 *     veil_free_string.
 *   - Configuration strings handed to veil_create() are copied
 *     internally; the caller may free them immediately after the
 *     call returns.
 *   - The void* user_data carried through callbacks is opaque to
 *     Veil; lifetime is the caller's responsibility.
 *
 * Threading rules:
 *   - All functions are safe to call from any thread.
 *   - The event callback is invoked from a Veil-owned goroutine. Do
 *     NOT block in the callback; copy the payload and dispatch into
 *     the consumer's UI thread for any non-trivial work.
 *
 * ABI versioning: this header reflects the v1 ABI. Breaking changes
 * are signalled by a major version bump of the library and a new
 * header. Within v1, additions are backwards-compatible (new types
 * appended, new functions appended).
 */

#ifndef VEIL_H
#define VEIL_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

/* Opaque handle. Compare to 0 to detect failure. */
typedef uint64_t VeilHandle;

/* Error codes. Negative for errors, 0 for success. */
typedef enum {
    VEIL_OK                 = 0,
    VEIL_ERR_INVALID_CONFIG = -1,
    VEIL_ERR_TRANSPORT_FAILED = -2,
    VEIL_ERR_AUTH_FAILED    = -3,
    VEIL_ERR_NOT_RUNNING    = -4,
    VEIL_ERR_ALREADY_RUNNING = -5,
    VEIL_ERR_BAD_HANDLE     = -6,
    VEIL_ERR_INTERNAL       = -99
} VeilError;

/* Event taxonomy. The numeric values are part of the ABI; do not
 * renumber. */
typedef enum {
    VEIL_EVENT_CONNECTED        = 1,
    VEIL_EVENT_DISCONNECTED     = 2,
    VEIL_EVENT_ERROR            = 3,
    VEIL_EVENT_TRAFFIC          = 4,
    VEIL_EVENT_TRANSPORT_SWITCH = 5,
    /* The session ended on its own (not through veil_stop) and will
     * not reconnect; "message" and veil_last_error say why. A mobile
     * session (veil_mobile_start_with_tun) also ends
     * this way when it gets no handshake within 45 s, and any session
     * once veil_remove_device removed this device. */
    VEIL_EVENT_STOPPED          = 6,
    /* The user's device limit is reached: the node keeps this session
     * only to list and remove devices (veil_list_devices,
     * veil_remove_device). Sent once per such session, after its
     * CONNECTED; a CONNECTED without it means the device is admitted. */
    VEIL_EVENT_DEVICE_LIMIT     = 7,
    /* The panel sent a new list of nodes. "message" is the profile's
     * veil:// link carrying it, user key included: store it in place of
     * the old link. The handle connects with it from then on. */
    VEIL_EVENT_PROFILE_UPDATE   = 8,
    /* Whether the subscription has a node to connect to; a chosen group
     * or node it no longer has is read as Auto. "message" "1": none, and
     * the client waits for that to change (keep the stored link); "0":
     * it has one again. */
    VEIL_EVENT_NO_NODES         = 9
} VeilEventType;

/*
 * Callback signature for runtime events.
 *
 *   type         — one of VeilEventType
 *   json_payload — JSON-encoded event body. Valid only for the
 *                  duration of the callback. Its "message" names no
 *                  address; "remote" is the server's.
 *   user_data    — opaque pointer passed to veil_start.
 */
typedef void (*VeilEventCallback)(
    int type,
    const char* json_payload,
    void* user_data);

/*
 * Lifecycle.
 *
 * veil_create — parse the supplied configuration (JSON or YAML
 *               text, or a veil:// share link; auto-detected by
 *               leading characters) and return a non-zero handle on
 *               success, 0 on failure. veil_last_error says why.
 *
 * veil_add_direct_rules — add the user's own direct-routing rules to
 *               a handle before veil_start. rules_json is
 *               {"direct_domains":[...],"direct_cidrs":[...]} with the
 *               entries client.yaml's routing block takes, presets
 *               included ("preset:ru"). The profile's own rules stay;
 *               share links never carry any. Returns VEIL_OK,
 *               VEIL_ERR_INVALID_CONFIG for rules that don't parse,
 *               VEIL_ERR_ALREADY_RUNNING once started, or
 *               VEIL_ERR_BAD_HANDLE.
 *
 * veil_set_traffic_options — set the user's traffic shaping, cover
 *               traffic, transport and nodes on a handle before
 *               veil_start, over the profile's own. options_json is
 *               {"mimicry":"browse","decoy":true,"transport":"reality",
 *               "group":"Germany","node":"<node id>"}:
 *               mimicry is a profile ("", "browse", "video",
 *               "messaging", "search"; the apps' setting value "msg"
 *               is "messaging"), decoy turns cover traffic on,
 *               transport keeps only the endpoints of that type
 *               ("reality", "quic", ...) and, in a multi-node profile,
 *               only the nodes that have one; group connects through
 *               the nodes of that group ("" = Auto, every node) and node
 *               pins one node by ID, over group; a group or node the
 *               profile lacks (one a profile update dropped) is read as
 *               Auto. A key left out is off, and no transport races
 *               every endpoint. Each call starts from the profile, not
 *               the last call. Returns VEIL_OK, VEIL_ERR_INVALID_CONFIG
 *               for a payload that doesn't parse, an unknown profile, or
 *               a transport no chosen node has an endpoint for,
 *               VEIL_ERR_ALREADY_RUNNING once started, or
 *               VEIL_ERR_BAD_HANDLE.
 *
 * veil_set_device — name the device this handle's handshakes announce,
 *               before veil_start. device_json is
 *               {"id":"<platform id>","name":"Pixel 8 · Android 15 · Veil 0.6.0"}:
 *               id is the platform's stable identifier for the device
 *               (never sent: the node gets a hash of it and the user's
 *               key), name what the user's device list shows (cut to
 *               64 bytes). Without it no device is announced, and a
 *               node that limits the user's devices refuses the session.
 *               Returns VEIL_OK, VEIL_ERR_INVALID_CONFIG for a payload
 *               that doesn't parse or has an empty id,
 *               VEIL_ERR_ALREADY_RUNNING once started, or
 *               VEIL_ERR_BAD_HANDLE.
 *
 * veil_start  — bring the client up. Spawns internal goroutines
 *               that handle the transport, session, SOCKS5 listener
 *               and decoy engine. cb may be NULL to opt out of
 *               events; user_data is opaque.
 *
 * veil_stop   — request graceful shutdown. Returns when the stop
 *               request is queued, not when shutdown is complete.
 *
 * veil_destroy — release every resource associated with the handle.
 *                Calls veil_stop first if the handle is still
 *                running. The handle MUST NOT be used after this.
 *                It waits out an event callback in progress, and the
 *                callback is not called once it returns, so user_data
 *                may be freed then. A callback MUST NOT destroy its own
 *                handle.
 */
VeilHandle veil_create(const char* config_text);
int        veil_add_direct_rules(VeilHandle handle, const char* rules_json);
int        veil_set_traffic_options(VeilHandle handle, const char* options_json);
int        veil_set_device(VeilHandle handle, const char* device_json);
int        veil_start(VeilHandle handle, VeilEventCallback cb, void* user_data);
int        veil_stop(VeilHandle handle);
void       veil_destroy(VeilHandle handle);

/*
 * Observation.
 *
 * veil_get_metrics — JSON snapshot { running, bytes_tx, bytes_rx,
 *                    connected, transport, remote, cipher, rtt_ms,
 *                    uptime_s, streams, reconnects, rate_tx_bps,
 *                    rate_rx_bps, direct_required, device_limit }.
 *                    direct_required: the connected server denies a
 *                    known preset (preset:ru), whose targets therefore
 *                    go direct regardless of the rules from
 *                    veil_add_direct_rules. device_limit: the session
 *                    is held at the user's device limit
 *                    (VEIL_EVENT_DEVICE_LIMIT), for a host that missed
 *                    the event. Keys are additive across releases;
 *                    ignore the ones you don't know.
 *                    Caller MUST free the returned string with
 *                    veil_free_string.
 *
 * veil_version_string — JSON { version, commit, date } describing
 *                       the loaded library. Free with
 *                       veil_free_string.
 */
char*       veil_get_metrics(VeilHandle handle);
char*       veil_version_string(void);

/*
 * Devices of the user, asked of the connected node; a session the device
 * limit holds (VEIL_EVENT_DEVICE_LIMIT) answers these too. Each call
 * waits up to 15 s for the node.
 *
 * veil_list_devices — JSON array of { id, name, last_seen (unix
 *                     seconds), current (this device) }, [] for none;
 *                     NULL on failure, with veil_last_error saying why
 *                     and veil_last_error_code giving
 *                     VEIL_ERR_NOT_RUNNING with no session,
 *                     VEIL_ERR_INTERNAL when the node did not answer, or
 *                     VEIL_ERR_BAD_HANDLE. Free with veil_free_string.
 *
 * veil_remove_device — free the slot of the device id (as listed).
 *                     Removing this device signs it out: its session
 *                     ends (VEIL_EVENT_DISCONNECTED, then
 *                     VEIL_EVENT_STOPPED) and does not reconnect, so it
 *                     does not take the slot back. Removing another
 *                     device from a session held by the device limit
 *                     reconnects at once, so this device can be admitted
 *                     to the slot. Returns VEIL_OK, VEIL_ERR_NOT_RUNNING
 *                     with no session, VEIL_ERR_INTERNAL when the node
 *                     refuses (an unknown id) or does not answer, or
 *                     VEIL_ERR_BAD_HANDLE.
 */
char*       veil_list_devices(VeilHandle handle);
int         veil_remove_device(VeilHandle handle, const char* id);

/*
 * Diagnostics. One session log per process, kept on the device. It
 * never holds private keys, veil:// links or the destinations of user
 * traffic. The file keeps earlier runs; once it reaches 1 MiB, when
 * veil_set_log_path opens it or while lines are written, it moves to
 * "<path>.1" (replacing that file) and a new one starts.
 */
/* Also append the log to the file at path (created if missing); NULL or "" stops the file. Returns VEIL_OK or VEIL_ERR_INTERNAL. */
int         veil_set_log_path(const char* path);
/* Add one line of the host's own (a lifecycle step, a stop reason) to the log at info level, marked from=host. */
void        veil_log_message(const char* message);
/* The in-memory log (newest 256 KiB), oldest line first. Free with veil_free_string. */
char*       veil_log_snapshot(void);
/* Why the last failing create, direct-rules, traffic-options, device, start or log-path call failed, naming no address; "" if none since the last veil_create. Free with veil_free_string. */
char*       veil_last_error(void);
/* The VeilError code of the failure veil_last_error describes, VEIL_OK if none; for the calls that fail by returning NULL (veil_list_devices). Both are process-global: read them right after the failing call, on the same thread, before another call can replace them. */
int         veil_last_error_code(void);

/*
 * Memory.
 */
void        veil_free_string(char* s);

/*
 * Mobile / TUN integration.
 *
 * The mobile clients (clients/mobile/) bridge an OS-supplied packet
 * tunnel to the Veil session by handing libveil its file descriptor.
 *
 * veil_mobile_start_with_tun — like veil_start, plus a TUN file
 *   descriptor. libveil reads and writes the fd itself through an
 *   in-process tun2socks netstack, carrying each flow over the Veil
 *   session, or direct when the rules from veil_add_direct_rules (or
 *   the server's) match it by IP, TLS SNI or HTTP Host. Set the TUN's
 *   MTU to 1380, the netstack's. Returns the same error codes as
 *   veil_start; on success the handle behaves identically to a
 *   handle returned by veil_start. While traffic flows, the log gets
 *   a line every 10 s with the TUN's packet and byte rates, CPU, GC
 *   and memory figures and the transport path's RTT and windows.
 *
 *   Android: the fd VpnService.Builder.establish returns. libveil
 *     owns it for the lifetime of the session and closes it on
 *     veil_destroy; when the start fails it stays the caller's. Direct
 *     flows need the protected dial the JNI entry point installs;
 *     without one they take the tunnel.
 *   iOS: the utun socket behind the NEPacketTunnelProvider, found by
 *     its UTUN_OPT_IFNAME. It stays the system's: libveil works on a
 *     duplicate. Direct flows leave through plain sockets of the
 *     provider process, which iOS keeps out of the tunnel.
 */
int  veil_mobile_start_with_tun(VeilHandle handle, int tun_fd, VeilEventCallback cb, void* user_data);

/*
 * Windows desktop: open a Wintun adapter named adapter_name and
 * attach it through the gVisor netstack. Requires Administrator
 * privileges. wintun.dll must sit next to the loading binary or on
 * %PATH%. Returns the same error codes as veil_start. Once the call
 * returns success, the calling host is responsible for assigning the
 * adapter an IPv4 address and inserting the default route — libveil
 * does not touch routing or addresses.
 */
int  veil_desktop_start_with_wintun(VeilHandle handle, const char* adapter_name, int mtu, VeilEventCallback cb, void* user_data);

#ifdef __cplusplus
} /* extern "C" */
#endif

#endif /* VEIL_H */
