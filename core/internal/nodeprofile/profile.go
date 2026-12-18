// Package nodeprofile is the part of a node's server configuration a panel
// may manage: which transports listen where, Reality's camouflage target,
// the WSS path and the deny lists. The panel validates a profile with
// Settings.Validate before storing it, and the node merges it over its YAML
// with Apply, which runs the same checks and then the server's own.
//
// Keys, file paths, certificates, the panel credential, bridge upstreams and
// tunnel listeners are never part of a profile, and a Reality target must
// lie outside the node's own networks, checked when the profile arrives
// (CheckTargets) and on every connection to it (PublicTargetOnly on the
// listeners Apply returns): a profile cannot read secrets off a node, or
// reach its local services through the probes Reality splices to the
// target, or cut the node off from its panel, which it reaches with
// outbound polls that no listener setting affects.
package nodeprofile

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/forward"
	"github.com/redstone-md/veil/core/internal/route"
	"github.com/redstone-md/veil/core/internal/session"
)

// MaxTransports caps a profile's listeners.
const MaxTransports = 16

// Settings is a profile's content. Fields left out keep the node's YAML:
// no transports keeps its transports, a nil deny list keeps its list, and
// an empty one clears it.
type Settings struct {
	Transports  []Transport `json:"transports,omitempty"`
	DenyDomains *[]string   `json:"deny_domains,omitempty"`
	DenyCIDRs   *[]string   `json:"deny_cidrs,omitempty"`
}

// Transport is one listener of a profile.
type Transport struct {
	// Type is "quic", "wss" or "reality".
	Type string `json:"type"`
	// Listen is the host:port to bind; the host may be empty or an IP.
	Listen string `json:"listen"`
	// Path is the WSS upgrade path.
	Path string `json:"path,omitempty"`
	// TargetSNI and TargetAddr are Reality's camouflage host name and the
	// address probes are spliced to (default "<TargetSNI>:443").
	TargetSNI  string `json:"target_sni,omitempty"`
	TargetAddr string `json:"target_addr,omitempty"`
}

// hostname matches a DNS name: dot-separated labels of letters, digits and
// inner hyphens.
var hostname = regexp.MustCompile(`^(?i:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)(?:\.(?i:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?))*$`)

// Validate checks every field. Errors name the field the way the console
// shows it, as "transports[1].listen".
func (s Settings) Validate() error {
	if len(s.Transports) > MaxTransports {
		return fmt.Errorf("transports: at most %d", MaxTransports)
	}
	for i, t := range s.Transports {
		if err := t.validate(); err != nil {
			return fmt.Errorf("transports[%d].%w", i, err)
		}
	}
	if err := checkListeners(s.serverTransports()); err != nil {
		return err
	}
	return s.validateDeny()
}

func (t Transport) validate() error {
	switch config.TransportType(t.Type) {
	case config.TransportQUIC, config.TransportWSS, config.TransportReality:
	default:
		return fmt.Errorf("type: %q is not quic, wss or reality", t.Type)
	}
	if err := checkListen(t.Listen); err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	if t.Path != "" {
		if t.Type != string(config.TransportWSS) {
			return errors.New("path: only a wss transport has a path")
		}
		if !strings.HasPrefix(t.Path, "/") || len(t.Path) > 128 || strings.ContainsAny(t.Path, " \t\r\n?#") {
			return errors.New("path: must start with / and hold no spaces, ? or #, up to 128 characters")
		}
	}
	if t.Type != string(config.TransportReality) {
		if t.TargetSNI != "" || t.TargetAddr != "" {
			return errors.New("target_sni: only a reality transport has a target")
		}
		return nil
	}
	if len(t.TargetSNI) > 253 || !hostname.MatchString(t.TargetSNI) || net.ParseIP(t.TargetSNI) != nil {
		return errors.New("target_sni: a host name such as www.microsoft.com is required")
	}
	if t.TargetAddr != "" {
		host, port, err := net.SplitHostPort(t.TargetAddr)
		if err != nil || host == "" || !validPort(port) {
			return errors.New("target_addr: must be host:port")
		}
		if addr, err := netip.ParseAddr(host); err == nil {
			if !forward.IsPublic(addr) {
				return errors.New("target_addr: must be a public address, not one of the node's own networks")
			}
		} else if len(host) > 253 || !hostname.MatchString(host) {
			return errors.New("target_addr: the host must be a host name or an IP address")
		}
	}
	return nil
}

// target is where Reality splices the probes of t: TargetAddr, or the
// SNI's port 443.
func (t Transport) target() string {
	if t.TargetAddr != "" {
		return t.TargetAddr
	}
	return net.JoinHostPort(t.TargetSNI, "443")
}

// LookupNetIP resolves a host name, as net.Resolver.LookupNetIP does.
type LookupNetIP func(ctx context.Context, network, host string) ([]netip.Addr, error)

// CheckTargets resolves the host name of each Reality target in s and
// refuses one that does not resolve or leads to an address Validate
// refuses as a literal: probes are spliced to the target, so a name of a
// node-local or private service would expose it to anyone who connects.
// The node runs it before taking a profile; Validate stays free of DNS,
// since the panel resolves names differently than the node does. A name
// can be pointed elsewhere after this check, so the listeners Apply
// returns also refuse such addresses on every connection
// (config.ServerTransport.PublicTargetOnly); this check reports the
// target to the panel up front.
func (s Settings) CheckTargets(ctx context.Context, lookup LookupNetIP) error {
	for i, t := range s.Transports {
		if t.Type != string(config.TransportReality) {
			continue
		}
		host, _, err := net.SplitHostPort(t.target())
		if err != nil {
			return fmt.Errorf("transports[%d].target: %w", i, err)
		}
		if _, err := netip.ParseAddr(host); err == nil {
			continue // Validate checked it
		}
		addrs, err := lookup(ctx, "ip", host)
		if err != nil {
			return fmt.Errorf("transports[%d].target: %w", i, err)
		}
		for _, a := range addrs {
			if !forward.IsPublic(a) {
				return fmt.Errorf("transports[%d].target: %s leads into the node's own networks", i, host)
			}
		}
	}
	return nil
}

// checkListen accepts ":port" and "ip:port".
func checkListen(listen string) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return errors.New("must be :port or ip:port")
	}
	if host != "" && net.ParseIP(host) == nil {
		return errors.New("the host must be empty or an IP address")
	}
	if !validPort(port) {
		return errors.New("the port must be 1 to 65535")
	}
	return nil
}

func validPort(port string) bool {
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1 && n <= 65535
}

func (s Settings) validateDeny() error {
	domains, cidrs := s.denyLists(nil, nil)
	if _, err := route.New(domains, cidrs); err != nil {
		return fmt.Errorf("deny lists: %w", err)
	}
	if err := (session.DenyPolicy{Domains: domains, CIDRs: cidrs}).Check(); err != nil {
		return fmt.Errorf("deny lists: %w", err)
	}
	return nil
}

// denyLists returns the profile's deny lists, or the given ones where the
// profile keeps them.
func (s Settings) denyLists(domains, cidrs []string) ([]string, []string) {
	if s.DenyDomains != nil {
		domains = *s.DenyDomains
	}
	if s.DenyCIDRs != nil {
		cidrs = *s.DenyCIDRs
	}
	return domains, cidrs
}

func (s Settings) serverTransports() []config.ServerTransport {
	out := make([]config.ServerTransport, 0, len(s.Transports))
	for _, t := range s.Transports {
		out = append(out, config.ServerTransport{
			Type: config.TransportType(t.Type), Listen: t.Listen, Path: t.Path,
			TargetSNI: t.TargetSNI, TargetAddr: t.TargetAddr, PublicTargetOnly: true,
		})
	}
	return out
}

// Apply returns base with s merged over it. Profile transports replace the
// YAML's, except tunnel listeners, which bridges configure in YAML and which
// stay; a profile WSS listener takes the certificate, key and ACME domain of
// the YAML's first WSS listener, and every profile listener has
// PublicTargetOnly set. The result passes Validate and the server's
// own config checks, or Apply returns the error and base is untouched.
func Apply(base *config.ServerConfig, s Settings) (*config.ServerConfig, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	cfg := *base
	if len(s.Transports) > 0 {
		cfg.Transports = mergeTransports(base.Transports, s.serverTransports())
	}
	cfg.DenyDomains, cfg.DenyCIDRs = s.denyLists(base.DenyDomains, base.DenyCIDRs)
	if err := checkListeners(cfg.Transports); err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func mergeTransports(yaml, profile []config.ServerTransport) []config.ServerTransport {
	var wss *config.ServerTransport
	for i := range yaml {
		if yaml[i].Type == config.TransportWSS && !yaml[i].Tunnel {
			wss = &yaml[i]
			break
		}
	}
	out := slices.Clone(profile)
	for i := range out {
		if out[i].Type == config.TransportWSS && wss != nil {
			out[i].CertFile, out[i].KeyFile, out[i].Domain = wss.CertFile, wss.KeyFile, wss.Domain
		}
	}
	for _, t := range yaml {
		if t.Tunnel {
			out = append(out, t)
		}
	}
	return out
}

// checkListeners refuses two listeners on one port of one protocol when
// their hosts overlap: the same host, or a wildcard and anything.
func checkListeners(ts []config.ServerTransport) error {
	type bound struct{ network, host, port string }
	var seen []bound
	for _, t := range ts {
		network := "tcp"
		if t.Type == config.TransportQUIC || t.Type == config.TransportMASQUE {
			network = "udp"
		}
		for _, l := range t.Addrs() {
			host, port, err := net.SplitHostPort(l)
			if err != nil {
				continue // the server's own checks report it
			}
			if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
				host = ""
			}
			for _, b := range seen {
				if b.network == network && b.port == port && (b.host == host || b.host == "" || host == "") {
					return fmt.Errorf("transports: two listeners on %s port %s", network, port)
				}
			}
			seen = append(seen, bound{network, host, port})
		}
	}
	return nil
}
