package nodeprofile_test

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/nodeprofile"
)

func baseConfig() *config.ServerConfig {
	return &config.ServerConfig{
		Transports: []config.ServerTransport{
			{Type: config.TransportWSS, Listen: ":443", CertFile: "/etc/veil/cert.pem", KeyFile: "/etc/veil/key.pem"},
			{Type: config.TransportReality, Listen: ":8444", TargetSNI: "example.com", Tunnel: true},
		},
		Upstreams:     []config.UpstreamConfig{{Name: "exit", Link: "veil://x"}},
		StaticKeyPath: "/var/lib/veil/server.key",
		UserDBPath:    "/var/lib/veil/users.db",
		DenyDomains:   []string{"example.org"},
	}
}

func TestApplyReplacesTransportsAndKeepsTunnelsAndCertificates(t *testing.T) {
	empty := []string{}
	s := nodeprofile.Settings{
		Transports: []nodeprofile.Transport{
			{Type: "reality", Listen: ":443", TargetSNI: "www.microsoft.com"},
			{Type: "wss", Listen: ":8443", Path: "/ws"},
			{Type: "quic", Listen: ":443"},
		},
		DenyDomains: &empty,
	}
	base := baseConfig()
	cfg, err := nodeprofile.Apply(base, s)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Transports) != 4 || !cfg.Transports[3].Tunnel {
		t.Fatalf("transports = %+v, want the 3 profile ones then the tunnel", cfg.Transports)
	}
	if wss := cfg.Transports[1]; wss.CertFile != "/etc/veil/cert.pem" || wss.Path != "/ws" {
		t.Fatalf("wss = %+v, want the YAML certificate and the profile path", wss)
	}
	if len(cfg.DenyDomains) != 0 || len(base.DenyDomains) != 1 {
		t.Fatalf("deny domains = %v (base %v), want cleared in the result only", cfg.DenyDomains, base.DenyDomains)
	}
	if cfg.StaticKeyPath != base.StaticKeyPath || len(base.Transports) != 2 {
		t.Fatal("Apply changed base or dropped fields a profile does not manage")
	}
}

func TestValidateRefusesUnsafeOrBrokenSettings(t *testing.T) {
	for name, tc := range map[string]struct {
		s    nodeprofile.Settings
		want string
	}{
		"unknown type":     {nodeprofile.Settings{Transports: []nodeprofile.Transport{{Type: "masque", Listen: ":443"}}}, "transports[0].type"},
		"host name listen": {nodeprofile.Settings{Transports: []nodeprofile.Transport{{Type: "quic", Listen: "vpn.example.net:443"}}}, "transports[0].listen"},
		"port zero":        {nodeprofile.Settings{Transports: []nodeprofile.Transport{{Type: "quic", Listen: ":0"}}}, "transports[0].listen"},
		"reality no sni":   {nodeprofile.Settings{Transports: []nodeprofile.Transport{{Type: "reality", Listen: ":443"}}}, "target_sni"},
		"path on quic":     {nodeprofile.Settings{Transports: []nodeprofile.Transport{{Type: "quic", Listen: ":443", Path: "/x"}}}, "path"},
		"same tcp port": {nodeprofile.Settings{Transports: []nodeprofile.Transport{
			{Type: "wss", Listen: ":443"}, {Type: "reality", Listen: "1.2.3.4:443", TargetSNI: "a.example"},
		}}, "two listeners"},
		"bad deny cidr":      {nodeprofile.Settings{DenyCIDRs: &[]string{"300.0.0.0/8"}}, "deny lists"},
		"loopback target":    {reality("127.0.0.1:6060"), "target_addr"},
		"metadata target":    {reality("169.254.169.254:80"), "target_addr"},
		"private target":     {reality("10.0.0.5:443"), "target_addr"},
		"unspecified target": {reality("[::]:443"), "target_addr"},
		"multicast target":   {reality("224.0.0.1:443"), "target_addr"},
		"mapped loopback":    {reality("[::ffff:127.0.0.1]:443"), "target_addr"},
		"odd target host":    {reality("a_b:443"), "target_addr"},
	} {
		t.Run(name, func(t *testing.T) {
			err := tc.s.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Validate() = %v, want an error naming %q", err, tc.want)
			}
		})
	}
}

func TestApplyRefusesAProfileClashingWithATunnelListener(t *testing.T) {
	s := nodeprofile.Settings{Transports: []nodeprofile.Transport{{Type: "wss", Listen: ":8444"}}}
	if _, err := nodeprofile.Apply(baseConfig(), s); err == nil {
		t.Fatal("Apply bound a profile listener on the tunnel listener's port")
	}
}

func reality(target string) nodeprofile.Settings {
	return nodeprofile.Settings{Transports: []nodeprofile.Transport{
		{Type: "reality", Listen: ":443", TargetSNI: "www.example.com", TargetAddr: target},
	}}
}

// A profile's Reality targets are names the node resolves before it takes
// the profile: one that leads into the node's own networks is refused, and
// so is the default target, the SNI's port 443, when the SNI does.
func TestCheckTargetsRefusesNamesOfInternalAddresses(t *testing.T) {
	lookup := func(_ context.Context, _, host string) ([]netip.Addr, error) {
		switch host {
		case "www.example.com", "camo.example.com":
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		case "internal.example.com":
			return []netip.Addr{netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("127.0.0.1")}, nil
		}
		return nil, fmt.Errorf("no such host %s", host)
	}
	ctx := context.Background()
	for _, ok := range []nodeprofile.Settings{reality(""), reality("camo.example.com:8443"), reality("93.184.216.34:443"), {}} {
		if err := ok.CheckTargets(ctx, lookup); err != nil {
			t.Errorf("CheckTargets(%+v) = %v", ok.Transports, err)
		}
	}
	sni := reality("")
	sni.Transports[0].TargetSNI = "internal.example.com"
	for name, bad := range map[string]nodeprofile.Settings{
		"target": reality("internal.example.com:443"), "default target": sni, "unknown name": reality("gone.example.com:443"),
	} {
		if err := bad.CheckTargets(ctx, lookup); err == nil || !strings.Contains(err.Error(), "transports[0].target") {
			t.Errorf("%s: CheckTargets = %v, want transports[0]'s target refused", name, err)
		}
	}
}
