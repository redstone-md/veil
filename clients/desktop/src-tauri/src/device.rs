// The device a session announces to the node, for the user's device
// list and limit: the OS's machine ID (libveil sends only a hash of it
// with the user's key) and a name the user can recognise.

use std::fs;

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
/// dir, so the device stays the same across sessions.
fn platform_id(app: &AppHandle) -> String {
    match machine_uid::get() {
        Ok(id) if !id.trim().is_empty() => id.trim().to_owned(),
        _ => stored_id(app),
    }
}

/// The ID in `<app data dir>/device-id`, created on first use. A dir that
/// cannot be written still gets an ID, new each session.
fn stored_id(app: &AppHandle) -> String {
    let Ok(dir) = app.path().app_data_dir() else {
        return uuid::Uuid::new_v4().to_string();
    };
    let path = dir.join("device-id");
    if let Ok(id) = fs::read_to_string(&path) {
        if !id.trim().is_empty() {
            return id.trim().to_owned();
        }
    }
    let id = uuid::Uuid::new_v4().to_string();
    let saved = fs::create_dir_all(&dir).and_then(|()| fs::write(&path, &id));
    if let Err(e) = saved {
        eprintln!("device id: {e}");
    }
    id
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
