//! Needs libveil next to Cargo.toml (see README), like the examples.

#[test]
fn rejected_link_reports_why() {
    let err = match veil::Veil::create("veil://reality?host=example.com&pbk=AAAA") {
        Ok(_) => panic!("an old-format link must be rejected"),
        Err(e) => e.to_string(),
    };
    assert!(
        err.starts_with("invalid config: sharelink: base64:"),
        "got {err:?}"
    );
}
