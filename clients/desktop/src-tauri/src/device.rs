// The device a session announces to the node, for the user's device
// list and limit: the OS's machine ID (libveil sends only a hash of it
// with the user's key) and a name the user can recognise.

use std::fs;
use std::sync::OnceLock;

use tauri::{AppHandle, Manager};
use veil::Device;

/// Longest name core keeps, in bytes.
const NAME_MAX: usize = 64;

/// This computer as a session announces it.
pub fn this_device(app: &AppHandle) -> Device {
    Device {
        id: platform_id(app),
        name: device_name(app),
    }
}

/// The OS's machine ID; failing that, a random one kept in the app data
/// dir, so the device stays the same across sessions; failing both, a
/// random one for this launch, which the Log tab warns of: every launch
/// then counts as a new device and takes a slot of the user's limit.
fn platform_id(app: &AppHandle) -> String {
    if let Ok(id) = machine_uid::get() {
        if !id.trim().is_empty() {
            return id.trim().to_owned();
        }
    }
    stored_id(app).unwrap_or_else(|e| {
        crate::host_log(
            app,
            format!("device ID not saved ({e}): this computer counts as a new device each launch"),
        );
        launch_id()
    })
}

/// The ID in `<app data dir>/device-id`, created on first use.
fn stored_id(app: &AppHandle) -> Result<String, String> {
    let dir = app
        .path()
        .app_data_dir()
        .map_err(|e| format!("app data dir: {e}"))?;
    let path = dir.join("device-id");
    if let Ok(id) = fs::read_to_string(&path) {
        if !id.trim().is_empty() {
            return Ok(id.trim().to_owned());
        }
    }
    let id = uuid::Uuid::new_v4().to_string();
    fs::create_dir_all(&dir)
        .and_then(|()| fs::write(&path, &id))
        .map_err(|e| format!("write {}: {e}", path.display()))?;
    Ok(id)
}

/// A random ID kept until the app quits, so the sessions of one launch
/// share a slot.
fn launch_id() -> String {
    static ID: OnceLock<String> = OnceLock::new();
    ID.get_or_init(|| uuid::Uuid::new_v4().to_string()).clone()
}

/// "<host name, or the OS without one> · <OS edition, or OS and version> ·
/// Veil <version>", cut to NAME_MAX bytes.
fn device_name(app: &AppHandle) -> String {
    let os = os_info::get();
    let host = gethostname::gethostname()
        .to_string_lossy()
        .trim()
        .to_owned();
    let host = if host.is_empty() {
        os.os_type().to_string()
    } else {
        host
    };
    let system = match os.edition() {
        Some(edition) => edition.to_owned(),
        None => format!("{} {}", os.os_type(), os.version()),
    };
    let version = &app.package_info().version;
    truncate(format!("{host} · {system} · Veil {version}"), NAME_MAX)
}

/// s cut to at most max bytes, on a character boundary.
fn truncate(mut s: String, max: usize) -> String {
    if s.len() > max {
        let mut end = max;
        while !s.is_char_boundary(end) {
            end -= 1;
        }
        s.truncate(end);
    }
    s
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn truncate_keeps_whole_characters() {
        assert_eq!(truncate("abc".into(), 64), "abc");
        // "·" is two bytes: cutting inside it drops it whole.
        assert_eq!(truncate("ab·cd".into(), 3), "ab");
        assert_eq!(truncate("ab·cd".into(), 4), "ab·");
    }
}
