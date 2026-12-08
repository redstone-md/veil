// Which routes a server host may get around the TUN tunnel. Hosts come
// from share links, and since profile updates from the panel, so a host
// is only ever its own addresses: a CIDR or a special address would send
// other traffic around the tunnel.

use std::net::{IpAddr, ToSocketAddrs};

/// The routes that keep server `host` off the tunnel: one /32 or /128
/// per address it is or resolves to, each once. A host with a prefix,
/// an empty one, and unspecified, loopback, multicast and broadcast
/// addresses get none. Resolving a name blocks; call it off the async runtime.
#[cfg_attr(not(windows), allow(dead_code))]
pub fn host_routes(host: &str) -> Vec<String> {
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
    let mut routes = Vec::new();
    for ip in addrs.into_iter().filter(|ip| routable(*ip)) {
        let route = match ip {
            IpAddr::V4(v4) => format!("{v4}/32"),
            IpAddr::V6(v6) => format!("{v6}/128"),
        };
        if !routes.contains(&route) {
            routes.push(route);
        }
    }
    routes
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
        assert_eq!(host_routes("95.216.14.70"), ["95.216.14.70/32"]);
        assert_eq!(host_routes("2a01:4f9:c010::1"), ["2a01:4f9:c010::1/128"]);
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
            assert!(host_routes(host).is_empty(), "{host:?} got a route");
        }
    }
}
