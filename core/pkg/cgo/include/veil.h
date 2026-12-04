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
 *     veil_log_snapshot() and veil_last_error() are heap-allocated by
 *     Veil; the caller MUST free them via veil_free_string.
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
     * session (veil_mobile_start_with_tun, veil_ne_start) also ends
     * this way when it gets no handshake within 45 s. */
    VEIL_EVENT_STOPPED          = 6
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
 * veil_set_traffic_options — set the user's traffic shaping and cover
 *               traffic on a handle before veil_start, over the
 *               profile's own. options_json is
 *               {"mimicry":"browse","decoy":true}: mimicry is a profile
 *               ("", "browse", "video", "messaging", "search"; the apps'
 *               setting value "msg" is "messaging"), decoy turns cover
 *               traffic on; a key left out is off. Returns
 *               VEIL_OK, VEIL_ERR_INVALID_CONFIG for a payload that
 *               doesn't parse or an unknown profile,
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
int        veil_start(VeilHandle handle, VeilEventCallback cb, void* user_data);
int        veil_stop(VeilHandle handle);
void       veil_destroy(VeilHandle handle);

/*
 * Observation.
 *
 * veil_get_metrics — JSON snapshot { running, bytes_tx, bytes_rx,
 *                    connected, transport, remote, cipher, rtt_ms,
 *                    uptime_s, streams, reconnects, rate_tx_bps,
 *                    rate_rx_bps, direct_required }. direct_required:
 *                    the connected server denies a known preset (preset:ru), whose targets
 *                    therefore go direct regardless of the rules from
 *                    veil_add_direct_rules. Keys are additive across releases;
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
/* Why the last failing create, direct-rules, traffic-options, start or log-path call failed, naming no address; "" if none since the last veil_create. Free with veil_free_string. */
char*       veil_last_error(void);

/*
 * Memory.
 */
void        veil_free_string(char* s);

/*
 * Mobile / TUN integration.
 *
 * The mobile clients (clients/mobile/) have to bridge an OS-supplied
 * packet tunnel to the Veil session. Two integration shapes are
 * provided since the two mobile platforms expose tunnels very
 * differently.
 *
 * --- Android (file-descriptor model) ---
 *
 * veil_mobile_start_with_tun — like veil_start, plus a TUN file
 *   descriptor that libveil owns for the lifetime of the session.
 *   libveil drives a tun2socks pipe between the fd and its internal
 *   SOCKS5 listener so packets the OS writes to the TUN flow through
 *   the Veil session and back. Returns the same error codes as
 *   veil_start; on success the handle behaves identically to a
 *   handle returned by veil_start.
 *
 * --- iOS (callback model) ---
 *
 * NEPacketTunnelProvider does not give the host a TUN fd; it gives
 * read/write callbacks on a NEPacketTunnelFlow. Three calls bridge
 * that into libveil:
 *
 *   veil_ne_start         — start the session and register a callback
 *                           libveil calls when it has a packet to
 *                           deliver to the OS. Flows the direct
 *                           rules match (veil_add_direct_rules, or
 *                           required by the server) are routed by IP,
 *                           TLS SNI or HTTP Host and dialed from a
 *                           plain socket of the provider process,
 *                           which iOS keeps out of the tunnel.
 *   veil_ne_ingest_packet — push one IP packet from the OS into the
 *                           libveil tun2socks pipe.
 *   veil_ne_emit_callback — function-pointer signature libveil invokes
 *                           when it produces a packet for the OS.
 *
 * Both shapes are no-ops for the SOCKS5-only desktop / CLI flows;
 * they exist only for the mobile bring-up.
 */
typedef void (*VeilEmitPacketCallback)(const uint8_t* data, int len, int family, void* user_data);

int  veil_mobile_start_with_tun(VeilHandle handle, int tun_fd, VeilEventCallback cb, void* user_data);

int  veil_ne_start(VeilHandle handle, VeilEventCallback cb, VeilEmitPacketCallback emit, void* user_data);
int  veil_ne_ingest_packet(VeilHandle handle, const uint8_t* data, int len, int family);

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
