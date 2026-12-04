// libveil's session log on disk: `<app data dir>/veil.log`, with the
// older part in `veil.log.1` once the file passes 1 MiB.

use std::{
    fs, io,
    path::{Path, PathBuf},
};

use tauri::{AppHandle, Manager};

fn log_path(app: &AppHandle) -> Result<PathBuf, String> {
    let dir = app
        .path()
        .app_data_dir()
        .map_err(|e| format!("app data dir: {e}"))?;
    fs::create_dir_all(&dir).map_err(|e| format!("create {}: {e}", dir.display()))?;
    Ok(dir.join("veil.log"))
}

/// Point libveil's log at the app data dir. Runs at every session
/// start, before the config is parsed, so a rejected link is logged
/// too. A failure only costs the file, never the connect.
pub fn open(app: &AppHandle) {
    let opened = log_path(app).and_then(|p| veil::set_log_path(&p).map_err(|e| e.to_string()));
    if let Err(e) = opened {
        eprintln!("session log: {e}");
    }
}

/// Settings → Export log: save the whole log to `dest`.
#[tauri::command]
pub async fn export_log(app: AppHandle, dest: PathBuf) -> Result<(), String> {
    write_export(&log_path(&app)?, &dest)
}

/// Write `<log>.1` then `<log>` to `dest`, oldest line first.
fn write_export(log: &Path, dest: &Path) -> Result<(), String> {
    let mut older = log.as_os_str().to_owned();
    older.push(".1");
    let mut out = read_if_present(Path::new(&older))?;
    out.extend(read_if_present(log)?);
    if out.is_empty() {
        return Err("nothing logged yet; connect once first".into());
    }
    fs::write(dest, out).map_err(|e| format!("write {}: {e}", dest.display()))
}

fn read_if_present(path: &Path) -> Result<Vec<u8>, String> {
    match fs::read(path) {
        Ok(bytes) => Ok(bytes),
        Err(e) if e.kind() == io::ErrorKind::NotFound => Ok(Vec::new()),
        Err(e) => Err(format!("read {}: {e}", path.display())),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn export_puts_the_older_part_first() {
        let dir = std::env::temp_dir().join(format!("veil-export-{}", std::process::id()));
        fs::create_dir_all(&dir).unwrap();
        let log = dir.join("veil.log");
        fs::write(dir.join("veil.log.1"), "older\n").unwrap();
        fs::write(&log, "newer\n").unwrap();
        let dest = dir.join("export.log");

        write_export(&log, &dest).unwrap();

        assert_eq!(fs::read_to_string(&dest).unwrap(), "older\nnewer\n");
        fs::remove_dir_all(&dir).unwrap();
    }
}
