package serve

import (
	"context"
	"fmt"
	"log/slog"
	"sync/atomic"

	"github.com/redstone-md/veil/core/internal/acme"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/nodectl"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/transport"
)

// binder holds what building a listener needs beyond its configuration.
type binder struct {
	staticPub []byte
	br        *bridge
	acme      *acme.Manager
}

// generation is one set of bound listeners and the server state their
// connections share: a new profile builds a new generation.
type generation struct {
	srv   server
	fanIn *transport.FanInListener
}

// listen serves until ctx ends. Without ctl it binds base; with it, the
// configuration ctl gives, built again whenever ctl asks: the listeners
// close, the sessions on them end and clients reconnect to the new ones.
// A profile whose listeners do not bind is reported to ctl and the YAML
// binds in its place, so a bad profile never takes the node down.
func (s *server) listen(ctx context.Context, base *config.ServerConfig, ctl *nodectl.Controller, b binder) error {
	var reload <-chan struct{}
	if ctl != nil {
		reload = ctl.Reload()
	}
	for {
		g, err := s.bindCurrent(base, ctl, b)
		if err != nil {
			return err
		}
		reloaded, err := g.serve(ctx, reload)
		if !reloaded {
			return err
		}
		slog.Info("node profile changed; rebuilding listeners")
	}
}

// bindCurrent binds the configuration to run now, falling back to the YAML
// when a profile's listeners fail.
func (s *server) bindCurrent(base *config.ServerConfig, ctl *nodectl.Controller, b binder) (*generation, error) {
	cfg, p := base, (*panelsync.Profile)(nil)
	if ctl != nil {
		cfg, p = ctl.Config()
	}
	g, err := s.bind(cfg, b)
	if err != nil && p != nil {
		ctl.Bound(p, err)
		cfg, p = ctl.Config()
		g, err = s.bind(cfg, b)
	}
	if err != nil {
		return nil, err
	}
	if ctl != nil {
		ctl.Bound(p, nil)
	}
	s.current.Store(cfg)
	return g, nil
}

// bind builds cfg's deny policy and every listener of its transports.
func (s *server) bind(cfg *config.ServerConfig, b binder) (*generation, error) {
	deny, denyPolicy, err := buildDeny(cfg)
	if err != nil {
		return nil, fmt.Errorf("deny_domains/deny_cidrs: %w", err)
	}
	g := &generation{srv: *s, fanIn: transport.NewFanIn(slog.Default())}
	g.srv.deny, g.srv.denyPolicy = deny, denyPolicy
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
				extra = b.br.realitySecrets
			}
			ln, err := buildListener(leaf, b.staticPub, extra, b.acme)
			if err != nil {
				_ = g.fanIn.Close()
				return nil, fmt.Errorf("transport[%d] %s @ %s: %w", i, t.Type, addr, err)
			}
			if t.Tunnel {
				ln = b.br.tunnelListener(ln, t.Type == config.TransportReality)
			}
			g.fanIn.Add(fmt.Sprintf("%s@%s", t.Type, addr), ln)
			slog.Info("listening", append([]any{"transport", t.Type, "addr", addr}, congestionAttrs(t.Type)...)...)
		}
	}
	return g, nil
}

// serve accepts connections until ctx ends, reporting false, or reload
// fires, reporting true; either way the listeners and the generation's
// sessions are closed when it returns. While the node drains, new
// connections are closed at once and established sessions carry on.
func (g *generation) serve(ctx context.Context, reload <-chan struct{}) (bool, error) {
	genCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer g.fanIn.Close()
	var reloaded atomic.Bool
	go func() {
		select {
		case <-genCtx.Done():
		case <-reload:
			reloaded.Store(true)
			cancel()
		}
		_ = g.fanIn.Close()
	}()
	for {
		conn, err := g.fanIn.Accept(genCtx)
		if err != nil {
			if genCtx.Err() != nil {
				return reloaded.Load() && ctx.Err() == nil, nil
			}
			slog.Error("accept failed", "err", err)
			return false, err
		}
		if g.srv.draining() {
			_ = conn.Close()
			continue
		}
		go g.srv.serveConn(genCtx, conn)
	}
}
