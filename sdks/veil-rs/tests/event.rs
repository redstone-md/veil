//! Needs libveil next to Cargo.toml (see README), like the examples.

use veil::{Event, EventType};

#[test]
fn debug_leaves_out_a_profile_updates_link() {
    let update = Event {
        kind: EventType::ProfileUpdate as i32,
        message: "veil://secret-user-key".into(),
        ..Event::default()
    };
    let shown = format!("{update:?}");
    assert!(!shown.contains("secret-user-key"), "{shown}");

    let error = Event {
        kind: EventType::Error as i32,
        message: "handshake failed".into(),
        ..Event::default()
    };
    assert!(format!("{error:?}").contains("handshake failed"));
}
