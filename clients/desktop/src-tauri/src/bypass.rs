// Which addresses of a server host may be routed around the TUN tunnel.
// Hosts come from share links, and since profile updates from the panel,
// so a host is only ever its own addresses: a CIDR or a special address
// would send other traffic around the tunnel.

use std::net::{IpAddr, ToSocketAddrs};

/// The addresses server `host` is or resolves to, each once, for routes
/// of their own. The tunnel captures IPv4 only, so the caller keeps just
/// the IPv4 ones, as /32 (see tun.rs). A host with a prefix, an empty
/// one, and unspecified, loopback, multicast and broadcast addresses
/// give none.
/// Resolving a name blocks; call it off the async runtime.
#[cfg_attr(not(windows), allow(dead_code))]
pub fn server_addrs(host: &str) -> Vec<IpAddr> {
    // An empty name resolves to this machine's own addresses.
    if host.contains('/') || host.trim().is_empty() {
        return Vec::new();
    }
    let addrs: Vec<IpAddr> = match host.parse::<IpAddr>() {
        Ok(ip) => vec![ip],
        Err(_) => (host, 0)
            .to_socket_addrs()
            .map(|it| it.map(|a| a.ip()).collect())
            .unwrap_or_default(),
    };
    let mut out = Vec::new();
    for ip in addrs.into_iter().filter(|ip| routable(*ip)) {
        if !out.contains(&ip) {
            out.push(ip);
        }
    }
    out
}

/// Whether ip can be a server's own address.
fn routable(ip: IpAddr) -> bool {
    let broadcast = matches!(ip, IpAddr::V4(v4) if v4.is_broadcast());
    !(ip.is_unspecified() || ip.is_loopback() || ip.is_multicast() || broadcast)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_server_address_routes_only_itself() {
        let ip = |s: &str| s.parse::<IpAddr>().unwrap();
        assert_eq!(server_addrs("95.216.14.70"), [ip("95.216.14.70")]);
        assert_eq!(server_addrs("2a01:4f9:c010::1"), [ip("2a01:4f9:c010::1")]);
    }

    #[test]
    fn prefixes_and_special_addresses_get_no_route() {
        for host in [
            "0.0.0.0/0",
            "1.0.0.0/8",
            "95.216.14.70/32",
            "::/0",
            "0.0.0.0",
            "::",
            "127.0.0.1",
            "::1",
            "224.0.0.1",
            "ff02::1",
            "255.255.255.255",
            "localhost",
            "",
            " ",
        ] {
            assert!(server_addrs(host).is_empty(), "{host:?} got an address");
        }
    }
}
