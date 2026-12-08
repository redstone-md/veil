// Veil desktop — system-wide TUN mode (Windows / Wintun).
//
// The flow when the user toggles into TUN mode:
//
//   1. Verify we're running as Administrator. Wintun adapter creation
//      requires it; without elevation Wintun returns ERROR_ACCESS_DENIED
//      and the session never starts. We surface this as a clear error
//      to the UI rather than letting the request silently fail.
//
//   2. Hand the configuration string to libveil's
//      veil_desktop_start_with_wintun (added in core/pkg/cgo/desktop_windows.go),
//      which opens "Veil" Wintun adapter, attaches the gVisor netstack
//      via the existing CallbackPipe, and starts the SOCKS5 listener
//      bound to 127.0.0.1:1080.
//
//   3. Once the adapter is open, assign it 10.42.0.2/24 and add a
//      default route (0.0.0.0/0) through it via netsh + route. We
//      intentionally exempt the SOCKS5 path (127.0.0.1) and the
//      Veil server's IP itself from the TUN routes — without that
//      exemption libveil's own outbound dial would loop through its
//      own TUN.
//
//   4. On disconnect, tear the routes back down and let the libveil
//      destroy path close the adapter.

use std::net::IpAddr;
use std::os::raw::{c_char, c_int, c_void};
use std::os::windows::process::CommandExt;
use std::process::Command;
use std::sync::{Arc, Mutex};

use serde::{Deserialize, Serialize};
use tauri::{AppHandle, Emitter, Manager};
use veil::{DirectRules, TrafficOptions, Veil};

// CREATE_NO_WINDOW — keep child processes (netsh, route, net) from
// flashing a console window on the user's screen during TUN bring-up.
const CREATE_NO_WINDOW: u32 = 0x0800_0000;

const ADAPTER_NAME: &str = "Veil";
const TUN_IP: &str = "10.42.0.2";
const TUN_MASK: &str = "255.255.255.0";
const TUN_GATEWAY: &str = "10.42.0.1";

#[derive(Default)]
pub struct TunState {
    pub inner: Mutex<Option<TunSession>>,
}

pub struct TunSession {
    pub veil: Arc<TunVeil>,
    /// CIDRs we explicitly routed through the original gateway. Kept
    /// so the stop path knows what to clean up.
    pub bypass_routes: Vec<String>,
    pub original_gateway: Option<String>,
}

/// The TUN session's Veil and the heap context its event trampoline
/// reads. Shared, so a device-list call can run without the session
/// lock. The last owner to let go destroys the Veil (veil_stop +
/// veil_destroy, after which no event fires) and only then frees the
/// context, so no late callback reads freed memory.
pub struct TunVeil {
    veil: Option<Veil>,
    cb_ctx: *mut TunCallbackContext,
}

// SAFETY: cb_ctx is created before the Veil starts, only read by the
// libveil trampoline, and freed in Drop after the Veil is destroyed;
// the Veil itself is Send + Sync.
unsafe impl Send for TunVeil {}
unsafe impl Sync for TunVeil {}

impl std::ops::Deref for TunVeil {
    type Target = Veil;
    fn deref(&self) -> &Veil {
        self.veil.as_ref().expect("the Veil lives until drop")
    }
}

impl Drop for TunVeil {
    fn drop(&mut self) {
        drop(self.veil.take());
        // SAFETY: the box came from Box::into_raw in tun_start, and the
        // Veil that called back through it is destroyed.
        unsafe { drop(Box::from_raw(self.cb_ctx)) };
    }
}

struct TunCallbackContext {
    app: AppHandle,
}

#[derive(Debug, Serialize, Deserialize, Clone, Default)]
struct UiEvent {
    #[serde(rename = "type")]
    kind: i32,
    #[serde(default)]
    message: String,
    #[serde(default)]
    transport: String,
    #[serde(default)]
    remote: String,
    #[serde(default)]
    bytes_tx: i64,
    #[serde(default)]
    bytes_rx: i64,
}

unsafe extern "C" fn tun_event_trampoline(kind: c_int, json: *const c_char, user: *mut c_void) {
    if user.is_null() {
        return;
    }
    let ctx = &*(user as *const TunCallbackContext);
    // libveil's payload mirrors the SDK Event struct; reuse its keys
    // exactly so the JS frontend's existing "veil-event" decoder
    // doesn't need a special case for the TUN path.
    let mut ev = UiEvent { kind: kind as i32, ..Default::default() };
    if !json.is_null() {
        if let Ok(s) = std::ffi::CStr::from_ptr(json).to_str() {
            if let Ok(parsed) = serde_json::from_str::<UiEvent>(s) {
                ev = UiEvent { kind: kind as i32, ..parsed };
            }
        }
    }
    let app = ctx.app.clone();
    let kind_i = kind as i32;
    // Hop onto the async runtime so the Tauri IPC emit isn't called
    // from the Go scheduler thread (mirrors what veil_start does).
    tauri::async_runtime::spawn(async move {
        let _ = app.emit("veil-event", ev);
        // Fail-safe: once libveil stops for good (Stopped, 6) while
        // routes are still installed, tear them down ourselves.
        // Without this the Wintun adapter stays the OS default route
        // and all outbound traffic blackholes until the user hits
        // Disconnect. Errors (3) and drops (2) are not final: core
        // retries, and the server's bypass route keeps that working.
        if kind_i == 6 {
            auto_teardown(&app).await;
        }
    });
}

/// Pull the live TUN session out of state and run tun_stop on it.
/// Idempotent — if no session is parked, returns silently.
async fn auto_teardown(app: &AppHandle) {
    use tauri::Manager;
    let session = {
        let ts = app.state::<TunState>();
        let mut g = ts.inner.lock().expect("TunState mutex poisoned");
        g.take()
    };
    if let Some(session) = session {
        // Run on blocking pool — tun_stop calls netsh / route which
        // would block the async runtime worker otherwise.
        let _ = tauri::async_runtime::spawn_blocking(move || tun_stop(session)).await;
    }
}

#[derive(Debug, Serialize)]
pub struct TunStatus {
    pub active: bool,
    pub adapter: String,
    pub tun_ip: String,
    pub bypass_count: usize,
    pub original_gateway: Option<String>,
}

#[derive(Debug, Deserialize, Default)]
pub struct TunStartArgs {
    /// JSON or YAML or veil:// share link.
    pub config_text: String,
    /// CIDRs (or single IPs) the user wants kept off the tunnel —
    /// LAN, gaming services, etc.
    #[serde(default)]
    pub bypass_cidrs: Vec<String>,
    /// Server hosts, IPs or names. Each gets a route to its own
    /// IPv4 addresses only (server_routes), so libveil's own
    /// outbound dial doesn't loop through its own TUN. Pass the
    /// host of every endpoint of every node in the active config.
    #[serde(default)]
    pub server_ips: Vec<String>,
    /// The user's own direct rules, handed to the core like in SOCKS5
    /// mode. The core routes TUN flows by them; no OS route is added.
    #[serde(default)]
    pub direct_rules: Option<DirectRules>,
    /// The user's traffic shaping and cover traffic, as in SOCKS5 mode.
    pub traffic_options: TrafficOptions,
}

extern "C" {
    fn veil_desktop_start_with_wintun(
        handle: u64,
        adapter_name: *const std::os::raw::c_char,
        mtu: i32,
        cb: Option<unsafe extern "C" fn(i32, *const std::os::raw::c_char, *mut std::os::raw::c_void)>,
        user: *mut std::os::raw::c_void,
    ) -> i32;
}

/// One bring-up step. Frontend listens on the "tun-progress" event
/// and renders the label as the connection-status sub-line.
#[derive(Debug, Clone, Serialize)]
pub struct TunProgress {
    /// 1-based step index.
    pub step: u32,
    /// Total steps so the UI can render "3/7".
    pub total: u32,
    /// Short imperative phrase: "Probing default gateway".
    pub label: &'static str,
}

const STAGES: u32 = 6;

fn emit(app: &AppHandle, step: u32, label: &'static str) {
    let _ = app.emit("tun-progress", TunProgress { step, total: STAGES, label });
}

/// Start a TUN-mode session. Returns Err with an actionable message
/// when prerequisites are missing. Emits a "tun-progress" Tauri event
/// at every stage so the UI can render a multi-step progress strip.
pub fn tun_start(app: &AppHandle, args: TunStartArgs) -> Result<(TunStatus, TunSession), String> {
    if !is_elevated() {
        // Frontend usually catches this case via the `elevation_status`
        // pre-flight + UAC prompt, but if anything reaches here with-
        // out admin (e.g. a tray-triggered connect) we still bubble a
        // useful message rather than the raw wintun ERROR_ACCESS_DENIED.
        return Err(
            "TUN mode needs admin rights. The app should pop a UAC \
             prompt automatically — if it didn't, restart Veil with \
             elevated privileges."
                .into(),
        );
    }
    if !wintun_dll_present() {
        return Err(
            "wintun.dll was not found next to the app. \
             Download it from https://www.wintun.net/ and drop wintun.dll into the install folder."
                .into(),
        );
    }

    // 0. Capture the OS's existing default gateway BEFORE we install
    //    the Wintun-pointing default; we need it for every bypass
    //    route we install in step 2.
    emit(app, 1, "Probing default gateway");
    let original_gw = original_default_gateway();
    let original_gw_str = original_gw
        .clone()
        .ok_or_else(|| "Could not determine the existing default gateway. Are you online?".to_string())?;

    // 1. Create the Veil — same path as SOCKS5 mode.
    emit(app, 2, "Initializing tunnel core");
    let v = crate::create_veil(app, &args.config_text, args.direct_rules.as_ref(), &args.traffic_options)?;

    // 2. Install the bypass routes BEFORE the Wintun default — they
    //    have metric=1 so they always win over the metric=5 default:
    //    server IPs (without them libveil's outbound dial loops through
    //    its own TUN) plus user-supplied "always direct" CIDRs. A route
    //    that fails goes to the Log tab, but doesn't abort the connect.
    emit(app, 3, "Installing bypass routes");
    let mut bypass: Vec<String> = Vec::new();
    if let Err(e) = route_servers(&args.server_ips, &original_gw_str, &mut bypass) {
        crate::host_log(app, e);
    }
    for c in &args.bypass_cidrs {
        let c = c.trim();
        if c.is_empty() { continue; }
        let cidr = if c.contains('/') { c.into() } else { format!("{c}/32") };
        if let Err(e) = add_route_once(cidr, &original_gw_str, &mut bypass) {
            crate::host_log(app, format!("bypass route: {e}"));
        }
    }

    // 3. Pull the raw handle out so we can call the desktop-only
    //    Wintun entry point. The handle is stable for the lifetime
    //    of the Veil; we still bind veil_start through the SDK so
    //    Drop runs the matching veil_stop / veil_destroy.
    emit(app, 4, "Creating Wintun adapter");
    let handle = v.raw_handle();
    let adapter_c = std::ffi::CString::new(ADAPTER_NAME).unwrap();
    // Heap-allocate the callback context so its address is stable
    // across the FFI call. TunVeil's Drop frees it once the Veil is
    // destroyed and no further events can fire.
    let cb_ctx = Box::into_raw(Box::new(TunCallbackContext { app: app.clone() }));
    let rc = unsafe {
        veil_desktop_start_with_wintun(
            handle,
            adapter_c.as_ptr(),
            1380,
            Some(tun_event_trampoline),
            cb_ctx as *mut c_void,
        )
    };
    if rc != 0 {
        // Free the context we never got to use, then unwind the
        // bypass routes before bubbling the error up.
        unsafe { drop(Box::from_raw(cb_ctx)); }
        for cidr in &bypass {
            let _ = del_bypass_route(cidr, &original_gw_str);
        }
        return Err(format!("wintun start: {}", veil::Error::from_rc(rc)));
    }
    let veil = Arc::new(TunVeil {
        veil: Some(v),
        cb_ctx,
    });

    // 4. Assign the adapter an IP and install the default route.
    emit(app, 5, "Configuring routes & DNS");
    configure_adapter()?;
    emit(app, 6, "Tunnel up");

    // Synthesize a Connected event so the UI moves out of the
    // "connecting" state immediately, in case libveil hasn't fired
    // its own kind=1 event by the time we return.
    let _ = app.emit("veil-event", UiEvent { kind: 1, ..Default::default() });

    let status = TunStatus {
        active: true,
        adapter: ADAPTER_NAME.into(),
        tun_ip: TUN_IP.into(),
        bypass_count: bypass.len(),
        original_gateway: Some(original_gw_str.clone()),
    };
    let session = TunSession {
        veil,
        bypass_routes: bypass,
        original_gateway: Some(original_gw_str),
    };
    Ok((status, session))
}

/// Route the hosts of nodes a profile update added mid-session around
/// the tunnel, as tun_start did for the first ones; tun_stop removes
/// them with the rest. Those already routed are skipped; Err names the
/// hosts left without a route (route_servers).
pub fn add_bypass(session: &mut TunSession, hosts: &[String]) -> Result<(), String> {
    let gw = session
        .original_gateway
        .as_deref()
        .ok_or("no gateway to route the new servers through")?;
    route_servers(hosts, gw, &mut session.bypass_routes)
}

/// Routes each server host's addresses (server_routes) around the
/// tunnel through gateway, recording the installed routes in `routes`.
/// Err names every host whose lookup or route failed: core may dial
/// it, and the dial would loop into the tunnel.
fn route_servers(hosts: &[String], gateway: &str, routes: &mut Vec<String>) -> Result<(), String> {
    let failed: Vec<String> = hosts
        .iter()
        .filter_map(|host| {
            route_host(host, gateway, routes)
                .err()
                .map(|e| format!("{host}: {e}"))
        })
        .collect();
    if failed.is_empty() {
        Ok(())
    } else {
        Err(format!("no bypass route for {}", failed.join("; ")))
    }
}

/// route_servers for one host; Err joins the failures of its routes.
fn route_host(host: &str, gateway: &str, routes: &mut Vec<String>) -> Result<(), String> {
    let errors: Vec<String> = server_routes(host)?
        .into_iter()
        .filter_map(|cidr| add_route_once(cidr, gateway, routes).err())
        .collect();
    if errors.is_empty() {
        Ok(())
    } else {
        Err(errors.join("; "))
    }
}

/// Routes cidr around the tunnel through gateway unless `routes` has it
/// already, and records it there so tun_stop removes it.
fn add_route_once(cidr: String, gateway: &str, routes: &mut Vec<String>) -> Result<(), String> {
    if !routes.contains(&cidr) {
        add_bypass_route(&cidr, gateway)?;
        routes.push(cidr);
    }
    Ok(())
}

/// The bypass routes for a server host: a /32 for each of its own IPv4
/// addresses (bypass::server_addrs). The adapter captures IPv4 only (it
/// gets no IPv6 address or route), so IPv6 already goes around the
/// tunnel and needs no route. Err when the name does not resolve.
fn server_routes(host: &str) -> Result<Vec<String>, String> {
    let addrs = crate::bypass::server_addrs(host).map_err(|e| format!("lookup: {e}"))?;
    Ok(addrs
        .into_iter()
        .filter_map(|ip| match ip {
            IpAddr::V4(v4) => Some(format!("{v4}/32")),
            IpAddr::V6(_) => None,
        })
        .collect())
}

/// Tear down a previously-started TUN session. Removes every bypass
/// route we installed, lets the Wintun adapter close via the libveil
/// destroy path, and finally cleans the explicit default route.
pub fn tun_stop(session: TunSession) -> Result<(), String> {
    // 1. Drop user-installed bypass routes first so the routing
    //    table doesn't leak entries between sessions.
    if let Some(gw) = session.original_gateway.as_deref() {
        for cidr in &session.bypass_routes {
            let _ = del_bypass_route(cidr, gw);
        }
    }
    // 2. Restore the default route. The adapter teardown removes
    //    routes through it implicitly, but we run the explicit
    //    cleanup so a torn-down session leaves the table clean.
    let _ = restore_routes();
    // 3. Stop the Veil and let go of it. The last owner (this one,
    //    or a device-list call still running) destroys it — WintunPipe
    //    → adapter handle released — and then frees its callback
    //    context (TunVeil's Drop).
    let _ = session.veil.stop();
    drop(session.veil);
    Ok(())
}

fn configure_adapter() -> Result<(), String> {
    // Assign IP + subnet via netsh interface ipv4 set address.
    sh(
        "netsh",
        &[
            "interface", "ipv4", "set", "address",
            &format!("name={ADAPTER_NAME}"),
            "static", TUN_IP, TUN_MASK, TUN_GATEWAY,
        ],
    )?;
    // Bring it up — netsh usually does this implicitly but be loud.
    let _ = sh(
        "netsh",
        &[
            "interface", "set", "interface",
            &format!("name={ADAPTER_NAME}"),
            "admin=enabled",
        ],
    );
    // Default route through the Veil adapter (low metric so it wins
    // over the existing default). It stays at the device limit: traffic
    // waits in the tunnel rather than leaving it on a node's word.
    sh(
        "route",
        &["add", "0.0.0.0", "mask", "0.0.0.0", TUN_GATEWAY, "metric", "5"],
    )?;
    // 1.1.1.1 / 9.9.9.9 DNS so the OS resolver doesn't hang on a
    // route-loop.
    sh(
        "netsh",
        &[
            "interface", "ipv4", "set", "dns",
            &format!("name={ADAPTER_NAME}"),
            "static", "1.1.1.1", "primary",
        ],
    )?;
    let _ = sh(
        "netsh",
        &[
            "interface", "ipv4", "add", "dns",
            &format!("name={ADAPTER_NAME}"),
            "9.9.9.9", "index=2",
        ],
    );
    Ok(())
}

fn restore_routes() -> Result<(), String> {
    // The default route via 10.42.0.1 disappears together with the
    // adapter when Wintun closes; explicit `route delete` is a safety
    // net for the rare case where the adapter survives the process.
    let _ = sh("route", &["delete", "0.0.0.0", TUN_GATEWAY]);
    Ok(())
}

fn add_bypass_route(cidr: &str, gateway: &str) -> Result<(), String> {
    let (dest, mask) = parse_cidr(cidr)?;
    sh("route", &["add", &dest, "mask", &mask, gateway, "metric", "1"])
}

fn del_bypass_route(cidr: &str, gateway: &str) -> Result<(), String> {
    let (dest, mask) = parse_cidr(cidr)?;
    sh("route", &["delete", &dest, "mask", &mask, gateway])
}

fn parse_cidr(cidr: &str) -> Result<(String, String), String> {
    if let Some((ip, prefix)) = cidr.split_once('/') {
        let bits: u8 = prefix.parse().map_err(|_| format!("bad CIDR prefix in {cidr}"))?;
        if bits > 32 {
            return Err(format!("CIDR prefix > 32 in {cidr}"));
        }
        Ok((ip.into(), prefix_to_mask(bits)))
    } else {
        Ok((cidr.into(), "255.255.255.255".into()))
    }
}

fn prefix_to_mask(prefix: u8) -> String {
    let mask: u32 = if prefix == 0 { 0 } else { (!0u32) << (32 - prefix) };
    let octets = mask.to_be_bytes();
    format!("{}.{}.{}.{}", octets[0], octets[1], octets[2], octets[3])
}

/// Best-effort current default gateway. Parses `route print 0.0.0.0`.
fn original_default_gateway() -> Option<String> {
    let out = Command::new("route")
        .args(["print", "0.0.0.0"])
        .creation_flags(CREATE_NO_WINDOW)
        .output()
        .ok()?;
    let text = String::from_utf8_lossy(&out.stdout);
    for line in text.lines() {
        let parts: Vec<&str> = line.split_whitespace().collect();
        // Active Routes section rows: dest mask gateway interface metric
        if parts.len() >= 4 && parts[0] == "0.0.0.0" && parts[1] == "0.0.0.0" {
            // Skip rows that point AT our own Wintun (TUN_GATEWAY) — we
            // want the gateway that existed BEFORE we added the TUN
            // default.
            if parts[2] == TUN_GATEWAY {
                continue;
            }
            return Some(parts[2].into());
        }
    }
    None
}

fn sh(cmd: &str, args: &[&str]) -> Result<(), String> {
    let out = Command::new(cmd)
        .args(args)
        .creation_flags(CREATE_NO_WINDOW)
        .output()
        .map_err(|e| format!("exec {cmd}: {e}"))?;
    if !out.status.success() {
        return Err(format!(
            "{cmd} {args:?} failed: {}",
            String::from_utf8_lossy(&out.stderr).trim()
        ));
    }
    Ok(())
}

fn is_elevated() -> bool {
    // Cheap check: `net session` only succeeds when running with
    // admin rights — same probe as the wintun adapter create needs.
    Command::new("net")
        .args(["session"])
        .creation_flags(CREATE_NO_WINDOW)
        .output()
        .map(|o| o.status.success())
        .unwrap_or(false)
}

// is_elevated_pub re-exports the local probe so lib.rs can answer
// the `elevation_status` Tauri command without duplicating the
// `net session` round-trip.
pub fn is_elevated_pub() -> bool { is_elevated() }

fn wintun_dll_present() -> bool {
    if let Ok(exe) = std::env::current_exe() {
        if let Some(dir) = exe.parent() {
            if dir.join("wintun.dll").exists() {
                return true;
            }
        }
    }
    // Fall back to LoadLibrary semantics: file in PATH.
    if let Some(path) = std::env::var_os("PATH") {
        for d in std::env::split_paths(&path) {
            if d.join("wintun.dll").exists() {
                return true;
            }
        }
    }
    false
}

