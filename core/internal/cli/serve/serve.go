// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Package serve wires the `veil serve` subcommand: load server
// configuration, bring up every configured transport listener,
// run the Noise XK responder handshake on each accepted connection,
// then drive a multiplexed VWP/1 session that forwards every
// accepted stream to its requested upstream target.
package serve

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/redstone-md/veil/core/internal/acme"
	"github.com/redstone-md/veil/core/internal/auth"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/forward"
	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/nodesync"
	"github.com/redstone-md/veil/core/internal/route"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/transport"
	"github.com/redstone-md/veil/core/internal/transport/masquetr"
	"github.com/redstone-md/veil/core/internal/transport/quictr"
	"github.com/redstone-md/veil/core/internal/transport/realitytr"
	"github.com/redstone-md/veil/core/internal/transport/wsstr"
	"github.com/redstone-md/veil/core/internal/users"
)

// Command returns the `veil serve` cli.Command.
func Command() *cli.Command {
	return &cli.Command{
		Name:  "serve",
		Usage: "Run a Veil server",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:     "config",
				Aliases:  []string{"c"},
				Usage:    "Path to the server YAML configuration file",
				Required: true,
			},
			&cli.StringFlag{
				Name:    "join",
				Usage:   "Join token from a panel. Used when the node has no panel_credential_path file yet, when it names another panel, or when the panel refuses the saved credential; ignored otherwise",
				Sources: cli.EnvVars("VEIL_JOIN_TOKEN"),
			},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			return run(ctx, cmd.String("config"), cmd.String("join"))
		},
	}
}

func run(ctx context.Context, cfgPath, joinToken string) error {
	cfg, err := config.LoadServer(cfgPath)
	if err != nil {
		return err
	}
	if err := checkPanelConfig(cfg, joinToken); err != nil {
		return err
	}
	deny, denyPolicy, err := buildDeny(cfg)
	if err != nil {
		return fmt.Errorf("deny_domains/deny_cidrs: %w", err)
	}

	staticKP, err := crypto.LoadOrCreateKeypair(cfg.StaticKeyPath)
	if err != nil {
		return err
	}
	slog.Info("server static key ready",
		"path", cfg.StaticKeyPath,
		"public_key_b64", crypto.EncodePublicKey(staticKP.Public),
	)

	authn, store, err := buildAuthenticator(cfg)
	if err != nil {
		return err
	}
	if store != nil {
		defer store.Close()
	}
	rejoin, err := joinPanel(ctx, cfg, store, joinToken)
	if err != nil {
		return err
	}

	acmeMgr, err := buildACME(cfg)
	if err != nil {
		return err
	}

	sessions := users.NewSessions()
	srv := &server{
		staticKP:      *staticKP,
		authn:         authn,
		store:         store,
		sessions:      sessions,
		devices:       users.NewDevices(sessions),
		directory:     &nodesync.Directory{},
		acceptTunnels: cfg.TunnelsAccepted(),
		allowPrivate:  cfg.AllowPrivateTargets,
		deny:          deny,
		denyPolicy:    denyPolicy,
	}
	if err := startPanelAgent(ctx, cfg, srv, staticKP.Public, rejoin); err != nil {
		return err
	}
	var br *bridge
	if len(cfg.Upstreams) > 0 {
		if br, err = buildBridge(cfg, staticKP.Public); err != nil {
			return err
		}
		srv.upstream = br.group
		srv.direct = br.rules
		go br.group.Run(ctx)
	}

	fanIn := transport.NewFanIn(slog.Default())
	for i, t := range cfg.Transports {
		addrs := t.Listens
		if len(addrs) == 0 {
			addrs = []string{t.Listen}
		}
		for _, addr := range addrs {
			leaf := t
			leaf.Listen = addr
			leaf.Listens = nil
			var extra [][]byte
			if t.Tunnel && t.Type == config.TransportReality {
				extra = br.realitySecrets
			}
			ln, err := buildListener(leaf, staticKP.Public, extra, acmeMgr)
			if err != nil {
				return fmt.Errorf("transport[%d] %s @ %s: %w", i, t.Type, addr, err)
			}
			if t.Tunnel {
				ln = br.tunnelListener(ln, t.Type == config.TransportReality)
			}
			label := fmt.Sprintf("%s@%s", t.Type, addr)
			fanIn.Add(label, ln)
			slog.Info("listening", append([]any{"transport", t.Type, "addr", addr}, congestionAttrs(t.Type)...)...)
		}
	}
	defer fanIn.Close()

	go func() {
		<-ctx.Done()
		_ = fanIn.Close()
	}()

	for {
		conn, err := fanIn.Accept(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			slog.Error("accept failed", "err", err)
			return err
		}
		go srv.serveConn(ctx, conn)
	}
}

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
		return realitytr.Listen(realitytr.ListenConfig{
			Addr:         t.Listen,
			Secret:       secret,
			ExtraSecrets: extraSecrets,
			TargetSNI:    t.TargetSNI,
			TargetAddr:   t.TargetAddr,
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

// server carries what every accepted connection needs.
type server struct {
	staticKP      crypto.Keypair
	authn         auth.Authenticator
	store         *users.Store
	sessions      *users.Sessions      // live sessions per user, for revocation
	devices       *users.Devices       // device limit state beyond the replica
	directory     *nodesync.Directory  // the panel's node directory, for hello
	upstream      forward.StreamOpener // bridge relay mode; nil = dial targets here
	direct        *route.Rules
	acceptTunnels bool
	allowPrivate  bool
	deny          *route.Rules       // targets this server refuses to dial
	denyPolicy    session.DenyPolicy // deny as configured, advertised to clients
}

// serveConn dispatches an accepted connection: tunnel-routed ones go
// (still encrypted) to an exit, the rest get a local session.
func (s *server) serveConn(ctx context.Context, conn transport.Conn) {
	if rc, ok := conn.(*routedConn); ok {
		if rc.group != nil {
			tunnelConn(ctx, rc.Conn, rc.group)
			return
		}
		conn = rc.Conn
	}
	s.handleConn(ctx, conn)
}

func (s *server) handleConn(ctx context.Context, conn transport.Conn) {
	staticKP, authn := s.staticKP, s.authn
	defer conn.Close()
	logger := slog.With("peer", conn.RemoteAddr().String())

	// Bound the handshake so a client that connects and stalls can't
	// pin a goroutine (slowloris). Closing the conn unblocks the read.
	hsTimer := time.AfterFunc(handshakeTimeout, func() { _ = conn.Close() })
	established, err := session.HandshakeAsResponder(conn, staticKP, s.denyPolicy)
	hsTimer.Stop()
	if err != nil {
		logger.Warn("handshake failed", "err", err)
		return
	}
	peerB64 := base64.StdEncoding.EncodeToString(established.PeerStatic)
	res, err := authn.Verify(ctx, peerB64)
	if err != nil {
		logger.Warn("auth rejected",
			"client_pubkey_b64", peerB64, "err", err)
		return
	}
	logger = logger.With("user", res.Name)
	if res.UserID != "" {
		logger = logger.With("user_id", res.UserID)
	}
	logger.Info("client authenticated")

	connCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	adm, err := s.admit(ctx, res, peerB64, established.Device, cancel, logger)
	if err != nil {
		logger.Warn("session refused", "err", err)
		return
	}
	defer adm.remove()
	if adm.limited {
		logger.Info("device limit reached; session limited to control streams", "device", established.Device.HexID())
	}

	secure := session.NewSecureChannel(conn, established)
	sess := session.New(secure, session.Options{Role: session.RoleServer, Logger: logger})

	runErr := make(chan error, 1)
	go func() { runErr <- sess.Run() }()

	fopts := s.forwardOptions(logger, conn.RemoteAddr(), adm)
	_, tunneled := conn.(*tunnelStreamConn)
	fopts.Control = s.control(res.UserID, established.Device, adm.limited, tunneled)
	fwd := forward.NewServer(sess, fopts)
	fwdErr := make(chan error, 1)
	go func() { fwdErr <- fwd.Run(connCtx) }()

	select {
	case err := <-runErr:
		if err != nil {
			logger.Info("session ended", "err", err)
		} else {
			logger.Info("session ended cleanly")
		}
	case err := <-fwdErr:
		if err != nil {
			logger.Info("forward ended", "err", err)
		}
	case <-connCtx.Done(): // cancelled by ctx or by Sessions.Close
	}
	_ = sess.Close()
	if adm.acc != nil {
		flushCtx, fcancel := context.WithTimeout(context.Background(), 5*time.Second)
		adm.acc.FlushFinal(flushCtx)
		fcancel()
	}
}

// forwardOptions configures the forwarding of an admitted session that
// arrived from via.
func (s *server) forwardOptions(logger *slog.Logger, via net.Addr, adm admission) forward.Options {
	fopts := forward.Options{
		Logger:              logger,
		Accountant:          accountantOrNil(adm.acc),
		AllowPrivateTargets: s.allowPrivate,
		Deny:                s.deny,
		Limited:             adm.limited,
	}
	if s.upstream != nil {
		fopts.Upstream = s.upstream
		if !s.direct.Empty() {
			fopts.Direct = func(a frame.Address) bool { _, ok := s.direct.Match(a); return ok }
		}
	}
	if s.acceptTunnels {
		// A bridge forwarded a whole client session: authenticate and
		// serve it exactly like a direct connection.
		fopts.Tunnel = func(ctx context.Context, st *session.Stream) {
			s.handleConn(ctx, &tunnelStreamConn{Stream: st, via: via})
		}
	}
	return fopts
}

// admission is how admit let a session in.
type admission struct {
	acc     *users.Accountant // nil without a user store
	limited bool              // control streams only: the device limit is reached
	remove  func()            // unregisters the session
}

// admit registers a session that authn has verified, so revoking the user
// or removing the device can cut it, then reads the user again. A poll can
// revoke, delete or re-key the user between the auth check and the
// registration, too late to close a session it cannot see yet; checking
// after registering means a change applied before the check refuses the
// session here, and one applied after it closes the registered session; the
// same holds for removing an admitted device. A device seen for the first
// time is left alone by a poll until Admit has decided on it. The device
// limit is checked last, so a refused session leaves no device waiting for
// the panel. A limited session holds no device slot and is registered as
// limited instead.
func (s *server) admit(ctx context.Context, res *auth.Result, peerB64 string, dev *session.Device, cancel context.CancelFunc, logger *slog.Logger) (admission, error) {
	if res.UserID == "" {
		return admission{remove: func() {}}, nil
	}
	remove := s.sessions.Add(res.UserID, dev.HexID(), cancel)
	if s.store == nil {
		return admission{remove: remove}, nil
	}
	u, err := s.store.GetUser(ctx, res.UserID)
	switch {
	case err != nil:
		remove()
		return admission{}, fmt.Errorf("look up user: %w", err)
	case u.Status != users.StatusActive || u.PubkeyB64 != peerB64:
		remove()
		return admission{}, errors.New("user changed during the handshake")
	}
	acc := users.NewAccountant(s.store, u, logger)
	if acc.QuotaExceeded() {
		remove()
		return admission{}, errors.New("user already over quota")
	}
	switch s.devices.Admit(u, dev) {
	case users.AdmitRefused:
		remove()
		return admission{}, errors.New("the user has a device limit and the client sent no device ID")
	case users.AdmitLimited:
		limited := s.sessions.AddLimited(res.UserID, cancel)
		remove()
		return admission{acc: acc, limited: true, remove: limited}, nil
	}
	return admission{acc: acc, remove: remove}, nil
}

// handshakeTimeout bounds the Noise XK handshake per connection.
const handshakeTimeout = 15 * time.Second

// accountantOrNil returns a forward.Accountant only when the
// concrete *users.Accountant is non-nil. Direct passing trips Go's
// typed-nil rule.
func accountantOrNil(a *users.Accountant) forward.Accountant {
	if a == nil {
		return nil
	}
	return a
}

// _ keeps the os import used even if the file is later trimmed.
var _ = os.Args
