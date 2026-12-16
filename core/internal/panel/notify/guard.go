package notify

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// requestTimeout bounds one delivery, from dialing to the end of the answer.
const requestTimeout = 10 * time.Second

// ErrPrivateAddress is a destination address a channel may not reach
// without "allow private network".
var ErrPrivateAddress = errors.New("destination is a private, loopback or link-local address")

// nonPublic lists ranges outside the public internet that the netip
// predicates do not cover.
var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), // benchmarking
	netip.MustParsePrefix("240.0.0.0/4"),   // reserved, and broadcast
	netip.MustParsePrefix("64:ff9b::/96"),  // NAT64, which reaches any IPv4 address
}

// IsPublic reports whether ip is a unicast address on the public internet.
func IsPublic(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, p := range nonPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// guardAddress is a net.Dialer Control function that refuses non-public
// addresses. It runs after name resolution, on the address actually dialed,
// so a name that resolves to an internal address, or is changed to one
// between checks, is refused too.
func guardAddress(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("notify: dial %s: %w", address, err)
	}
	if !IsPublic(ip) {
		return ErrPrivateAddress
	}
	return nil
}

// newClient returns the HTTP client deliveries use. Unless allowPrivate,
// it dials public addresses only. It ignores proxy settings, which would
// put the proxy's address under the guard instead of the destination's, and
// does not follow redirects, so an answer cannot send the panel elsewhere.
func newClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: requestTimeout}
	if !allowPrivate {
		dialer.Control = guardAddress
	}
	return &http.Client{
		Timeout: requestTimeout,
		Transport: &http.Transport{
			DialContext:         dialer.DialContext,
			ForceAttemptHTTP2:   true,
			TLSHandshakeTimeout: requestTimeout,
			MaxIdleConns:        16,
			IdleConnTimeout:     90 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
