//! Needs libveil next to Cargo.toml (see README). Its own test binary:
//! the journal is process-wide.

#[test]
fn rejected_create_lands_in_the_log_file() {
    let path = std::env::temp_dir().join(format!("veil-rs-journal-{}.log", std::process::id()));
    veil::set_log_path(&path).expect("set_log_path");
    assert!(veil::Veil::create("veil://reality?host=example.com").is_err());

    let log = std::fs::read_to_string(&path).expect("read log");
    let _ = std::fs::remove_file(&path);
    assert!(log.contains("libveil: create failed"), "log: {log}");
}
