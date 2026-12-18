package serve

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"

	"github.com/redstone-md/veil/core/internal/acme"
	"github.com/redstone-md/veil/core/internal/auth"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/forward"
	"github.com/redstone-md/veil/core/internal/route"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/transport"
	"github.com/redstone-md/veil/core/internal/transport/masquetr"
	"github.com/redstone-md/veil/core/internal/transport/quictr"
	"github.com/redstone-md/veil/core/internal/transport/realitytr"
	"github.com/redstone-md/veil/core/internal/transport/wsstr"
	"github.com/redstone-md/veil/core/internal/users"
)

// buildDeny compiles the deny policy, and checks that it fits the
// handshake that advertises it to clients, who then send these
// targets direct.
func buildDeny(cfg *config.ServerConfig) (*route.Rules, session.DenyPolicy, error) {
	rules, err := route.New(cfg.DenyDomains, cfg.DenyCIDRs)
	if err != nil {
		return nil, session.DenyPolicy{}, err
	}
	policy := session.DenyPolicy{Domains: cfg.DenyDomains, CIDRs: cfg.DenyCIDRs}
	return rules, policy, policy.Check()
}

func buildAuthenticator(cfg *config.ServerConfig) (auth.Authenticator, *users.Store, error) {
	if cfg.UserDBPath != "" {
		store, err := users.Open(cfg.UserDBPath)
		if err != nil {
			return nil, nil, err
		}
		count, _ := store.CountActive(context.Background())
		slog.Info("user store opened", "path", cfg.UserDBPath, "active_users", count)
		return auth.NewStoreBackend(store), store, nil
	}
	if cfg.AuthorizedKeysPath != "" {
		fb, err := auth.LoadFile(cfg.AuthorizedKeysPath)
		if err != nil {
			return nil, nil, err
		}
		slog.Info("authorized_keys loaded", "path", fb.Path(), "count", fb.Count())
		return fb, nil, nil
	}
	return nil, nil, errors.New("no authenticator configured")
}

func buildACME(cfg *config.ServerConfig) (*acme.Manager, error) {
	if !cfg.ACME.Enabled() {
		return nil, nil
	}
	var domains []string
	seen := map[string]bool{}
	for _, t := range cfg.Transports {
		if t.Domain != "" && !seen[t.Domain] {
			domains = append(domains, t.Domain)
			seen[t.Domain] = true
		}
	}
	if len(domains) == 0 {
		slog.Info("acme configured but no transport declares a domain; skipping")
		return nil, nil
	}
	cacheDir := cfg.ACME.CacheDir
	if cacheDir == "" {
		cacheDir = "/var/lib/veil/acme"
	}
	return acme.NewManager(acme.Config{
		CacheDir: cacheDir,
		Email:    cfg.ACME.Email,
		Domains:  domains,
		Staging:  cfg.ACME.Staging,
		Logger:   slog.Default(),
	})
}

// congestionAttrs names the TCP congestion control a TCP transport's
// connections get, and warns when it is not BBR: one TCP connection
// carries a whole session, and cubic holds it far below the line on a
// lossy path (docs/PERFORMANCE.md).
func congestionAttrs(typ config.TransportType) []any {
	if typ != config.TransportReality && typ != config.TransportWSS {
		return nil
	}
	name, preferred := transport.CongestionControl()
	if name == "" {
		return nil
	}
	if !preferred {
		slog.Warn("TCP transports run without BBR; load the tcp_bbr kernel module for full speed on lossy paths", "congestion_control", name)
	}
	return []any{"congestion_control", name}
}

func buildListener(t config.ServerTransport, serverStaticPub []byte, extraSecrets [][]byte, acmeMgr *acme.Manager) (transport.Listener, error) {
	switch t.Type {
	case config.TransportQUIC:
		return quictr.Listen(t.Listen)
	case config.TransportWSS:
		tlsCfg, err := buildServerTLS(t, acmeMgr)
		if err != nil {
			return nil, err
		}
		return wsstr.Listen(wsstr.ListenConfig{
			Addr: t.Listen,
			Path: t.Path,
			TLS:  tlsCfg,
		})
	case config.TransportReality:
		secret, err := realitytr.DeriveAuthSecret(serverStaticPub)
		if err != nil {
			return nil, err
		}
		var target *net.Dialer
		if t.PublicTargetOnly {
			target = &net.Dialer{Control: forward.PublicOnly}
		}
		return realitytr.Listen(realitytr.ListenConfig{
			Addr:         t.Listen,
			Secret:       secret,
			ExtraSecrets: extraSecrets,
			TargetSNI:    t.TargetSNI,
			TargetAddr:   t.TargetAddr,
			Dialer:       target,
			Logger:       slog.Default(),
		})
	case config.TransportMASQUE:
		if t.TargetAddr == "" {
			return nil, fmt.Errorf("masque transport: target_addr is required (loopback host:port of the inner QUIC listener)")
		}
		return masquetr.Listen(masquetr.ListenConfig{
			Addr:       t.Listen,
			Path:       t.Path,
			TargetAddr: t.TargetAddr,
			CertFile:   t.CertFile,
			KeyFile:    t.KeyFile,
			Logger:     slog.Default(),
		})
	default:
		return nil, fmt.Errorf("unknown transport type %q", t.Type)
	}
}

func buildServerTLS(t config.ServerTransport, acmeMgr *acme.Manager) (*tls.Config, error) {
	if t.CertFile != "" && t.KeyFile != "" {
		return wsstr.LoadTLSConfig(t.CertFile, t.KeyFile)
	}
	if acmeMgr != nil && t.Domain != "" {
		slog.Info("acme cert in use", "transport", t.Type, "domain", t.Domain)
		return acmeMgr.TLSConfig(), nil
	}
	host, _, err := net.SplitHostPort(t.Listen)
	if err != nil {
		host = "localhost"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	slog.Warn("self-signed TLS cert in use",
		"transport", t.Type,
		"hint", "set cert_file/key_file or configure acme with a domain for production",
		"cn", host,
	)
	return wsstr.SelfSignedTLSConfig(host)
}
