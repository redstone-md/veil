// Veil VPN — safe Rust bindings for libveil.
//
// libveil is a C-shared library produced from the upstream Go core
// (`go build -buildmode=c-shared -o libveil.* ./pkg/cgo`). The
// public surface mirrors `core/pkg/cgo/include/veil.h`; this crate
// adds the Rust ergonomics (RAII handles, typed events, Result-
// returning operations, callbacks as closures).
//
// Linking: at build time the consumer must point cargo at libveil.
// The simplest setup is to drop libveil.so / libveil.dylib /
// veil.dll next to the final binary and let the dynamic loader find
// it; for static linking, build libveil with -buildmode=c-archive
// instead and configure cargo with -lveil + the path.

use std::{
    ffi::{c_char, c_int, c_void, CStr, CString},
    fmt,
    path::Path,
    sync::{Arc, Mutex},
};

use serde::{Deserialize, Serialize};
use thiserror::Error;

mod ffi;

/// All errors surfaced by the Rust bindings.
#[derive(Debug, Error)]
pub enum Error {
    /// libveil reported a non-zero error code; `message` is its
    /// `veil_last_error` text.
    #[error("{message}")]
    Lib { code: LibCode, message: String },
    /// libveil rejected the configuration at create time; carries
    /// its reason (e.g. "invalid config: sharelink: base64: ...").
    #[error("{0}")]
    InvalidConfig(String),
    /// The Veil instance has already been destroyed.
    #[error("instance destroyed")]
    Destroyed,
    /// A returned string was not valid UTF-8.
    #[error("invalid utf-8 from libveil: {0}")]
    Utf8(#[from] std::str::Utf8Error),
    /// A returned JSON payload could not be parsed.
    #[error("invalid json from libveil: {0}")]
    Json(#[from] serde_json::Error),
}

/// libveil error codes, mirroring the values in veil.h.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
#[repr(i32)]
pub enum LibCode {
    InvalidConfig = -1,
    TransportFailed = -2,
    AuthFailed = -3,
    NotRunning = -4,
    AlreadyRunning = -5,
    BadHandle = -6,
    Internal = -99,
    Other(i32),
}

impl LibCode {
    fn from_raw(code: i32) -> Self {
        match code {
            -1 => Self::InvalidConfig,
            -2 => Self::TransportFailed,
            -3 => Self::AuthFailed,
            -4 => Self::NotRunning,
            -5 => Self::AlreadyRunning,
            -6 => Self::BadHandle,
            -99 => Self::Internal,
            _ => Self::Other(code),
        }
    }
}

impl Error {
    /// The error for a non-zero libveil return code, carrying
    /// libveil's own reason. Public for callers that reach a raw
    /// entry point through [`Veil::raw_handle`].
    pub fn from_rc(rc: i32) -> Self {
        match last_error() {
            Some(message) => Error::Lib {
                code: LibCode::from_raw(rc),
                message,
            },
            None => Self::from_code(rc),
        }
    }

    /// The error for a return code alone, for calls libveil records
    /// no reason for, so stale text from an earlier call is never shown.
    fn from_code(rc: i32) -> Self {
        let code = LibCode::from_raw(rc);
        Error::Lib {
            code,
            message: format!("libveil error: {code:?}"),
        }
    }
}

/// libveil's text for the last failing call, if it recorded one.
fn last_error() -> Option<String> {
    // SAFETY: veil_last_error returns an owned string or null.
    let raw = unsafe { ffi::veil_last_error() };
    if raw.is_null() {
        return None;
    }
    unsafe { take_string(raw) }.ok().filter(|s| !s.is_empty())
}

/// Also append libveil's process-wide session log to the file at
/// `path` (created if missing). A file that reaches 1 MiB, at open or
/// while lines are written, moves to `<path>.1`, so a full export is
/// `<path>.1` then `<path>`. Call it at every session start, before
/// [`Veil::create`].
pub fn set_log_path(path: &Path) -> Result<(), Error> {
    let cstr = path
        .to_str()
        .and_then(|p| CString::new(p).ok())
        .ok_or_else(|| Error::Lib {
            code: LibCode::Internal,
            message: format!("log path {} is not valid UTF-8", path.display()),
        })?;
    // SAFETY: cstr stays alive for the duration of the call.
    match unsafe { ffi::veil_set_log_path(cstr.as_ptr()) } {
        0 => Ok(()),
        rc => Err(Error::from_rc(rc)),
    }
}

/// Categories of runtime events emitted by a running Veil instance.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
#[repr(i32)]
pub enum EventType {
    Connected = 1,
    Disconnected = 2,
    Error = 3,
    Traffic = 4,
    TransportSwitch = 5,
    /// The session ended on its own and will not reconnect; `message`
    /// says why.
    Stopped = 6,
    /// The user's device limit is reached: the session only lists and
    /// removes devices. A later `Connected` without it means admitted.
    DeviceLimit = 7,
    /// The panel sent a new node list; `message` is the profile's new
    /// `veil://` link, to store in place of the old one.
    ProfileUpdate = 8,
    /// Whether the subscription has a node to connect to; a chosen
    /// group or node it no longer has is read as Auto. `message` `"1"`:
    /// none (keep the stored link); `"0"`: one again.
    NoNodes = 9,
}

impl EventType {
    fn from_raw(code: i32) -> Option<Self> {
        Some(match code {
            1 => Self::Connected,
            2 => Self::Disconnected,
            3 => Self::Error,
            4 => Self::Traffic,
            5 => Self::TransportSwitch,
            6 => Self::Stopped,
            7 => Self::DeviceLimit,
            8 => Self::ProfileUpdate,
            9 => Self::NoNodes,
            _ => return None,
        })
    }
}

/// Parsed event payload delivered to user callbacks. Its `Debug` output
/// leaves out a `ProfileUpdate`'s `message`, which carries the user's key.
#[derive(Clone, Default, Deserialize, Serialize)]
pub struct Event {
    #[serde(rename = "type", default)]
    pub kind: i32,
    #[serde(default)]
    pub message: String,
    #[serde(default)]
    pub transport: String,
    #[serde(default)]
    pub remote: String,
    #[serde(default)]
    pub bytes_tx: i64,
    #[serde(default)]
    pub bytes_rx: i64,
}

impl Event {
    /// Returns the event kind as a typed enum, when recognised.
    pub fn typed(&self) -> Option<EventType> {
        EventType::from_raw(self.kind)
    }
}

impl fmt::Debug for Event {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        let message = if self.typed() == Some(EventType::ProfileUpdate) {
            "<redacted>"
        } else {
            self.message.as_str()
        };
        f.debug_struct("Event")
            .field("kind", &self.kind)
            .field("message", &message)
            .field("transport", &self.transport)
            .field("remote", &self.remote)
            .field("bytes_tx", &self.bytes_tx)
            .field("bytes_rx", &self.bytes_rx)
            .finish()
    }
}

/// Snapshot of a running Veil instance's metrics.
#[derive(Debug, Clone, Deserialize, Serialize)]
pub struct Metrics {
    pub running: bool,
    #[serde(default)]
    pub bytes_tx: i64,
    #[serde(default)]
    pub bytes_rx: i64,
    /// A session is currently established (false while reconnecting).
    #[serde(default)]
    pub connected: bool,
    /// Transport of the live session ("reality", "quic", "wss", ...).
    #[serde(default)]
    pub transport: String,
    /// Remote address of the live session.
    #[serde(default)]
    pub remote: String,
    /// Negotiated transport AEAD ("aes-256-gcm" or "chacha20-poly1305").
    #[serde(default)]
    pub cipher: String,
    /// Smoothed session round-trip time in milliseconds (0 = no sample yet).
    #[serde(default)]
    pub rtt_ms: f64,
    /// Seconds since the current session came up.
    #[serde(default)]
    pub uptime_s: i64,
    /// Open multiplexed streams on the live session.
    #[serde(default)]
    pub streams: i64,
    /// Sessions lost and re-established since start.
    #[serde(default)]
    pub reconnects: i64,
    /// Bytes per second over the last second, client → server.
    #[serde(default)]
    pub rate_tx_bps: i64,
    /// Bytes per second over the last second, server → client.
    #[serde(default)]
    pub rate_rx_bps: i64,
    /// The connected server denies a known preset (`preset:ru`), so its targets go direct
    /// whatever the local direct rules say.
    #[serde(default)]
    pub direct_required: bool,
}

/// Targets dialed from the user's own address instead of through the
/// tunnel; the same entries as client.yaml's `routing` block, presets
/// included (`"preset:ru"`).
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
pub struct DirectRules {
    #[serde(default)]
    pub direct_domains: Vec<String>,
    #[serde(default)]
    pub direct_cidrs: Vec<String>,
}

/// The user's traffic shaping, cover traffic, transport and nodes, over
/// the profile's own. `mimicry` is a profile (`""` for off, `"browse"`,
/// `"video"`, `"messaging"` or the apps' `"msg"`, `"search"`); `decoy`
/// turns cover traffic on; `transport` (`"reality"`, `"quic"`, ...)
/// keeps only the endpoints of that type, and the nodes that have one,
/// `""` races them all; `group` connects through that group's nodes
/// (`""` = Auto, every node); `node` pins one node by ID, over `group`.
/// A group or node the profile lacks is read as Auto.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
pub struct TrafficOptions {
    #[serde(default)]
    pub mimicry: String,
    #[serde(default)]
    pub decoy: bool,
    #[serde(default)]
    pub transport: String,
    #[serde(default)]
    pub group: String,
    #[serde(default)]
    pub node: String,
}

/// The device a session announces: `id` is the platform's stable
/// identifier for it (libveil sends only a hash of it and the user's
/// key), `name` what the user's device list shows.
#[derive(Debug, Clone, Default, Deserialize, Serialize)]
pub struct Device {
    pub id: String,
    pub name: String,
}

/// One of the user's devices, as the connected node lists them.
#[derive(Debug, Clone, Default, PartialEq, Eq, Deserialize, Serialize)]
pub struct DeviceInfo {
    /// The ID to pass to [`Veil::remove_device`].
    pub id: String,
    #[serde(default)]
    pub name: String,
    /// Unix seconds of its last session on that node, 0 if unknown.
    #[serde(default)]
    pub last_seen: i64,
    /// This device.
    #[serde(default)]
    pub current: bool,
}

/// libveil version metadata.
#[derive(Debug, Clone, Deserialize, Serialize)]
pub struct Version {
    pub version: String,
    pub commit: String,
    pub date: String,
}

/// Type-erased event callback invoked on libveil's reporter goroutine.
///
/// The callback runs on a Veil-internal thread; consumers MUST NOT
/// block. Marshall the event into your own runtime (channel, async
/// task, UI thread) and return promptly.
pub type EventHandler = Arc<dyn Fn(Event) + Send + Sync + 'static>;

/// A live Veil client instance. Drop stops the client (if running)
/// and releases all native resources.
pub struct Veil {
    handle: ffi::VeilHandle,
    callback: Mutex<Option<EventHandler>>,
}

unsafe impl Send for Veil {}
unsafe impl Sync for Veil {}

impl Veil {
    /// Construct a Veil client from a JSON or YAML configuration
    /// string. The format is auto-detected.
    pub fn create(config_text: &str) -> Result<Self, Error> {
        let cstr = CString::new(config_text)
            .map_err(|_| Error::InvalidConfig("invalid config: contains a NUL byte".into()))?;
        // SAFETY: cstr stays alive for the duration of the call.
        let handle = unsafe { ffi::veil_create(cstr.as_ptr()) };
        if handle == 0 {
            return Err(Error::InvalidConfig(
                last_error().unwrap_or_else(|| "invalid config".into()),
            ));
        }
        Ok(Veil {
            handle,
            callback: Mutex::new(None),
        })
    }

    /// Add the user's own direct-routing rules before `start`. The
    /// profile's own rules stay; share links never carry any.
    pub fn add_direct_rules(&self, rules: &DirectRules) -> Result<(), Error> {
        let json = serde_json::to_string(rules)?;
        let cstr = CString::new(json)
            .map_err(|_| Error::InvalidConfig("direct rules: contain a NUL byte".into()))?;
        // SAFETY: cstr stays alive for the duration of the call.
        let rc = unsafe { ffi::veil_add_direct_rules(self.handle, cstr.as_ptr()) };
        if rc == 0 {
            Ok(())
        } else {
            Err(Error::from_rc(rc))
        }
    }

    /// Set the user's traffic shaping, cover traffic and transport
    /// before `start`, over the profile's own.
    pub fn set_traffic_options(&self, options: &TrafficOptions) -> Result<(), Error> {
        let json = serde_json::to_string(options)?;
        let cstr = CString::new(json)
            .map_err(|_| Error::InvalidConfig("traffic options: contain a NUL byte".into()))?;
        // SAFETY: cstr stays alive for the duration of the call.
        let rc = unsafe { ffi::veil_set_traffic_options(self.handle, cstr.as_ptr()) };
        if rc == 0 {
            Ok(())
        } else {
            Err(Error::from_rc(rc))
        }
    }

    /// Name the device this instance's sessions announce, before
    /// `start`. An empty `id` is refused.
    pub fn set_device(&self, device: &Device) -> Result<(), Error> {
        let json = serde_json::to_string(device)?;
        let cstr = CString::new(json)
            .map_err(|_| Error::InvalidConfig("device: contains a NUL byte".into()))?;
        // SAFETY: cstr stays alive for the duration of the call.
        let rc = unsafe { ffi::veil_set_device(self.handle, cstr.as_ptr()) };
        if rc == 0 {
            Ok(())
        } else {
            Err(Error::from_rc(rc))
        }
    }

    /// The user's devices, asked of the connected node. Fails with
    /// `LibCode::NotRunning` with no session, or `LibCode::Internal` when
    /// the node does not answer within 15 s.
    pub fn devices(&self) -> Result<Vec<DeviceInfo>, Error> {
        // SAFETY: veil_list_devices returns an owned string or null.
        let raw = unsafe { ffi::veil_list_devices(self.handle) };
        if raw.is_null() {
            // SAFETY: plain read of libveil's last failure code.
            return Err(Error::from_rc(unsafe { ffi::veil_last_error_code() }));
        }
        let json = unsafe { take_string(raw)? };
        Ok(serde_json::from_str(&json)?)
    }

    /// Free the slot of the device `id` (from [`Veil::devices`]).
    /// Removing this device signs it out: its session ends
    /// (`Disconnected`, then `Stopped`) and does not reconnect, so it
    /// does not take the slot back. Removing another device from a
    /// session held by the device limit reconnects at once.
    pub fn remove_device(&self, id: &str) -> Result<(), Error> {
        let cstr = CString::new(id)
            .map_err(|_| Error::InvalidConfig("device id: contains a NUL byte".into()))?;
        // SAFETY: cstr stays alive for the duration of the call.
        let rc = unsafe { ffi::veil_remove_device(self.handle, cstr.as_ptr()) };
        if rc == 0 {
            Ok(())
        } else {
            Err(Error::from_rc(rc))
        }
    }

    /// Start the client. The supplied callback (if any) receives
    /// every runtime event.
    pub fn start(&self, callback: Option<EventHandler>) -> Result<(), Error> {
        // Stash the callback so the C trampoline can find it.
        {
            let mut slot = self.callback.lock().expect("callback poisoned");
            *slot = callback;
        }
        // Pass `self` as the user_data so the trampoline can locate
        // the callback. The handle's lifetime is bounded by Drop on
        // Veil, which calls veil_stop before veil_destroy.
        let user = self as *const Veil as *mut c_void;
        // SAFETY: trampoline reads through user only while the Veil
        // instance is alive; Drop tears the callback down before the
        // instance disappears.
        let rc = unsafe { ffi::veil_start(self.handle, Some(event_trampoline), user) };
        if rc == 0 {
            Ok(())
        } else {
            Err(Error::from_rc(rc))
        }
    }

    /// Request a graceful stop. Returns immediately; shutdown
    /// completes on a background thread.
    pub fn stop(&self) -> Result<(), Error> {
        let rc = unsafe { ffi::veil_stop(self.handle) };
        if rc == 0 {
            Ok(())
        } else {
            // veil_stop records no reason, so the code is all there is.
            Err(Error::from_code(rc))
        }
    }

    /// Snapshot of the client's runtime metrics.
    pub fn metrics(&self) -> Result<Metrics, Error> {
        let raw = unsafe { ffi::veil_get_metrics(self.handle) };
        if raw.is_null() {
            return Err(Error::Lib {
                code: LibCode::Internal,
                message: "libveil returned no metrics".into(),
            });
        }
        let json = unsafe { take_string(raw)? };
        Ok(serde_json::from_str(&json)?)
    }

    /// Raw libveil handle for callers that need to reach a
    /// platform-specific entry point not yet wrapped here (e.g. the
    /// Windows desktop's `veil_desktop_start_with_wintun`). The
    /// returned value is only meaningful while this `Veil` instance
    /// is alive — `Drop` invalidates it.
    pub fn raw_handle(&self) -> u64 {
        self.handle
    }

    /// Library version metadata (does not require a started instance).
    pub fn library_version() -> Result<Version, Error> {
        let raw = unsafe { ffi::veil_version_string() };
        if raw.is_null() {
            return Err(Error::Lib {
                code: LibCode::Internal,
                message: "libveil returned no version".into(),
            });
        }
        let json = unsafe { take_string(raw)? };
        Ok(serde_json::from_str(&json)?)
    }
}

impl Drop for Veil {
    fn drop(&mut self) {
        // Stop and destroy in that order; veil_destroy is a no-op
        // for an already-zeroed handle so a second drop is harmless.
        unsafe {
            let _ = ffi::veil_stop(self.handle);
            ffi::veil_destroy(self.handle);
        }
        // Drop the callback last so the trampoline can never observe
        // a destroyed Veil.
        let mut slot = self.callback.lock().expect("callback poisoned");
        *slot = None;
    }
}

/// Trampoline reachable from C. user_data is the *const Veil we
/// supplied at start time.
unsafe extern "C" fn event_trampoline(kind: c_int, json: *const c_char, user: *mut c_void) {
    if user.is_null() || json.is_null() {
        return;
    }
    // SAFETY: caller (the Veil core) guarantees user_data is the
    // pointer we registered in veil.start; lifetime is bounded by
    // Drop on Veil which clears the callback before the instance
    // disappears.
    let veil = unsafe { &*(user as *const Veil) };
    let cb = match veil.callback.lock() {
        Ok(g) => g.clone(),
        Err(_) => return,
    };
    let Some(cb) = cb else { return };
    let json_str = match unsafe { CStr::from_ptr(json) }.to_str() {
        Ok(s) => s,
        Err(_) => return,
    };
    let mut ev: Event = serde_json::from_str(json_str).unwrap_or_default();
    if ev.kind == 0 {
        ev.kind = kind as i32;
    }
    cb(ev);
}

/// Take ownership of a libveil-allocated string and free the
/// original after copying the bytes into Rust-owned memory.
unsafe fn take_string(raw: *mut c_char) -> Result<String, std::str::Utf8Error> {
    let s = unsafe { CStr::from_ptr(raw) }.to_str()?.to_owned();
    unsafe { ffi::veil_free_string(raw) };
    Ok(s)
}
