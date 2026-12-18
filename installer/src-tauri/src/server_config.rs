// Veil Installer — server.yaml for the SSH install.
//
// Renders the configuration the wizard's choices describe: which
// transports listen where, the Reality target, the optional domain and
// Let's Encrypt contact, and where the server keeps its state.

use anyhow::{anyhow, bail, Result};
use serde::{Deserialize, Serialize};

/// The server.yaml choices the wizard offers.
#[derive(Deserialize)]
pub struct ServerSettings {
    /// The host name clients reach the server at, and the WSS certificate's
    /// name. Empty: the address the installer connected to.
    #[serde(default)]
    pub domain: String,
    /// Let's Encrypt contact address. Set together with domain and WSS, the
    /// WSS certificate comes from Let's Encrypt (HTTP-01 on port 80);
    /// otherwise WSS serves a self-signed one.
    #[serde(default)]
    pub acme_email: String,
    pub reality: bool,
    pub quic: bool,
    pub wss: bool,
    /// host:port Reality splices probes to; its host is the SNI clients send.
    pub reality_target: String,
}

/// One listener the installed server binds.
#[derive(Debug, Clone, Copy, PartialEq, Serialize)]
pub struct Listener {
    pub transport: &'static str,
    pub proto: &'static str,
    pub port: u16,
}

/// The listeners of the transports settings turns on, in the order clients
/// try them: Reality first (docs/INSTALL.md, step 2a). WSS moves off 443 to
/// 2053, a port Cloudflare also proxies, when Reality holds TCP 443.
pub fn listeners(settings: &ServerSettings) -> Vec<Listener> {
    let wss_port = if settings.reality { 2053 } else { 443 };
    [
        (settings.reality, "reality", "tcp", 443),
        (settings.quic, "quic", "udp", 443),
        (settings.wss, "wss", "tcp", wss_port),
    ]
    .into_iter()
    .filter(|(on, ..)| *on)
    .map(|(_, transport, proto, port)| Listener {
        transport,
        proto,
        port,
    })
    .collect()
}

/// The path WSS accepts upgrades on.
const WSS_PATH: &str = "/ws";

/// "reality tcp/443, quic udp/443": the listeners for a step's detail.
pub fn describe(listeners: &[Listener]) -> String {
    listeners
        .iter()
        .map(|l| format!("{} {}/{}", l.transport, l.proto, l.port))
        .collect::<Vec<_>>()
        .join(", ")
}

/// The server's Noise static key, created on its first start.
const STATIC_KEY_PATH: &str = "/var/lib/veil/server.key";

/// Where a node with a panel, joined or its own, keeps its credential.
pub const PANEL_CREDENTIAL_PATH: &str = "/var/lib/veil/panel.json";

/// The user database: the server's own users, or those it syncs from a panel.
pub const USER_DB_PATH: &str = "/var/lib/veil/users.db";

/// The host clients reach: the domain, or else host, the address the
/// installer connected to.
pub fn public_host<'a>(settings: &'a ServerSettings, host: &'a str) -> Result<&'a str> {
    let domain = settings.domain.trim();
    yaml_host(if domain.is_empty() { host } else { domain })
}

/// server.yaml for the settings, every value checked so it cannot break out
/// of its YAML line. It names public_host always, so a panel's links point
/// at the server rather than a wildcard listen address; a node with a
/// panel, joined or its own, also keeps its credential in the state
/// directory, which the unit lets it write. host is the address the
/// installer reached the server at.
pub fn render(settings: &ServerSettings, with_panel: bool, host: &str) -> Result<String> {
    let listeners = listeners(settings);
    if listeners.is_empty() {
        bail!("turn on at least one transport");
    }
    let public_host = public_host(settings, host)?;
    let domain = settings.domain.trim();
    let email = settings.acme_email.trim();
    if !email.is_empty() {
        yaml_email(email)?;
        if domain.is_empty() || !settings.wss {
            bail!("a Let's Encrypt email needs a domain and WSS, the transport the certificate is for");
        }
    }

    let mut yaml = String::from("transports:\n");
    for l in &listeners {
        yaml.push_str(&format!(
            "  - type: {}\n    listen: \"0.0.0.0:{}\"\n",
            l.transport, l.port
        ));
        match l.transport {
            "reality" => {
                let (sni, port) = reality_target(&settings.reality_target)?;
                yaml.push_str(&format!(
                    "    target_sni: \"{sni}\"\n    target_addr: \"{sni}:{port}\"\n"
                ));
            }
            "wss" => {
                yaml.push_str(&format!("    path: \"{WSS_PATH}\"\n"));
                if !domain.is_empty() {
                    yaml.push_str(&format!("    domain: \"{domain}\"\n"));
                }
            }
            _ => {}
        }
    }
    if !email.is_empty() {
        yaml.push_str(&format!("acme:\n  email: \"{email}\"\n"));
    }
    yaml.push_str(&format!(
        "static_key_path: \"{STATIC_KEY_PATH}\"\nuser_db_path: \"{USER_DB_PATH}\"\n"
    ));
    if with_panel {
        yaml.push_str(&format!(
            "panel_credential_path: \"{PANEL_CREDENTIAL_PATH}\"\n"
        ));
    }
    yaml.push_str(&format!("public_host: \"{public_host}\"\n"));
    Ok(yaml)
}

/// The SNI host and port of a Reality target written `host:port`.
fn reality_target(target: &str) -> Result<(&str, u16)> {
    let target = target.trim();
    let (host, port) = target
        .rsplit_once(':')
        .ok_or_else(|| anyhow!("reality target {target:?}: expected host:port"))?;
    let port = port
        .parse()
        .map_err(|_| anyhow!("reality target {target:?}: bad port"))?;
    Ok((yaml_host(host)?, port))
}

/// host after checking it is a host name or an IP address, so it cannot
/// break out of its YAML line.
fn yaml_host(host: &str) -> Result<&str> {
    let ok = !host.is_empty()
        && host
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || matches!(b, b'.' | b'-' | b':'));
    if !ok {
        bail!("{host:?}: expected a host name or an IP address");
    }
    Ok(host)
}

/// email after checking it looks like an address and cannot break out of
/// its YAML line.
fn yaml_email(email: &str) -> Result<&str> {
    let ok = email
        .split_once('@')
        .is_some_and(|(user, domain)| !user.is_empty() && domain.contains('.'))
        && email
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || b"@.+-_".contains(&b));
    if !ok {
        bail!("{email:?}: expected an email address");
    }
    Ok(email)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn settings() -> ServerSettings {
        ServerSettings {
            domain: String::new(),
            acme_email: String::new(),
            reality: true,
            quic: true,
            wss: true,
            reality_target: "www.microsoft.com:443".into(),
        }
    }

    #[test]
    fn standalone_config_keeps_its_users_on_the_server() {
        let yaml = render(&settings(), false, "203.0.113.7").unwrap();
        assert_eq!(
            yaml,
            "transports:\n\
             \x20 - type: reality\n\
             \x20   listen: \"0.0.0.0:443\"\n\
             \x20   target_sni: \"www.microsoft.com\"\n\
             \x20   target_addr: \"www.microsoft.com:443\"\n\
             \x20 - type: quic\n\
             \x20   listen: \"0.0.0.0:443\"\n\
             \x20 - type: wss\n\
             \x20   listen: \"0.0.0.0:2053\"\n\
             \x20   path: \"/ws\"\n\
             static_key_path: \"/var/lib/veil/server.key\"\n\
             user_db_path: \"/var/lib/veil/users.db\"\n\
             public_host: \"203.0.113.7\"\n"
        );
    }

    #[test]
    fn domain_and_email_get_wss_a_lets_encrypt_certificate() {
        let mut s = settings();
        s.domain = "vpn.example.net".into();
        s.acme_email = "ops@example.net".into();
        let yaml = render(&s, true, "203.0.113.7").unwrap();
        assert!(
            yaml.contains("    path: \"/ws\"\n    domain: \"vpn.example.net\"\n"),
            "{yaml}"
        );
        assert!(
            yaml.contains("acme:\n  email: \"ops@example.net\"\n"),
            "{yaml}"
        );
        assert!(
            yaml.contains("panel_credential_path: \"/var/lib/veil/panel.json\"\n"),
            "{yaml}"
        );
        assert!(
            yaml.ends_with("public_host: \"vpn.example.net\"\n"),
            "{yaml}"
        );

        s.wss = false;
        assert!(
            render(&s, false, "203.0.113.7").is_err(),
            "an email with no WSS"
        );
    }

    #[test]
    fn listeners_never_share_a_port_or_take_the_panels() {
        for bits in 1..8u8 {
            let s = ServerSettings {
                reality: bits & 1 != 0,
                quic: bits & 2 != 0,
                wss: bits & 4 != 0,
                ..settings()
            };
            let ls = listeners(&s);
            for (i, a) in ls.iter().enumerate() {
                assert!(
                    a.port != 8443 && a.port != 80,
                    "{a:?} takes the panel's or ACME's port"
                );
                for b in &ls[i + 1..] {
                    assert!(
                        (a.proto, a.port) != (b.proto, b.port),
                        "{a:?} and {b:?} collide"
                    );
                }
            }
        }
        let wss_only = ServerSettings {
            reality: false,
            quic: false,
            ..settings()
        };
        assert_eq!(describe(&listeners(&wss_only)), "wss tcp/443");
    }

    #[test]
    fn settings_that_could_break_the_yaml_are_refused() {
        let none = ServerSettings {
            reality: false,
            quic: false,
            wss: false,
            ..settings()
        };
        assert!(render(&none, false, "h.example").is_err());
        for bad in ["", "evil\nacme: x", "a b", "host\"", "h#x"] {
            assert!(
                render(&settings(), false, bad).is_err(),
                "host {bad:?} accepted"
            );
            let s = ServerSettings {
                domain: format!("x{bad}y"),
                ..settings()
            };
            if !bad.is_empty() {
                assert!(
                    render(&s, false, "h.example").is_err(),
                    "domain {bad:?} accepted"
                );
            }
        }
        for bad in ["www.microsoft.com", "www.microsoft.com:http", "a\"b:443"] {
            let s = ServerSettings {
                reality_target: bad.into(),
                ..settings()
            };
            assert!(
                render(&s, false, "h.example").is_err(),
                "target {bad:?} accepted"
            );
        }
        for bad in ["ops", "ops@local", "o\"ps@example.net", "ops@exa mple.net"] {
            let s = ServerSettings {
                domain: "vpn.example.net".into(),
                acme_email: bad.into(),
                ..settings()
            };
            assert!(
                render(&s, false, "h.example").is_err(),
                "email {bad:?} accepted"
            );
        }
    }
}
