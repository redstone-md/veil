package serve

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"

	"github.com/urfave/cli/v3"

	clipanel "github.com/redstone-md/veil/core/internal/cli/panel"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/nodesync"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

const (
	panelFlag       = "panel"
	panelFlagPrefix = "panel-"
	// defaultPanelListen keeps the panel off 443, which Reality usually holds.
	defaultPanelListen = ":8443"
)

// panelFlags are --panel and the `veil panel serve` flags, led by "panel-".
func panelFlags() []cli.Flag {
	return append([]cli.Flag{&cli.BoolFlag{
		Name:  panelFlag,
		Usage: "Also run a panel in this process and join this node to it; more nodes can join it later",
	}}, clipanel.Flags(panelFlagPrefix, defaultPanelListen)...)
}

// embeddedConfig is the panel to run in this process, nil without --panel.
func embeddedConfig(cmd *cli.Command) *clipanel.Config {
	if !cmd.Bool(panelFlag) {
		return nil
	}
	c := clipanel.ConfigFrom(cmd, panelFlagPrefix)
	return &c
}

// localPanel is a panel serving from this process.
type localPanel struct {
	rt   *clipanel.Runtime
	dial string // where this node reaches the panel's sync API
	stop context.CancelFunc
	done chan struct{}
}

// startLocalPanel opens the panel pc describes and serves it until ctx ends
// or Close. A panel that stops with an error cancels ctx with that error, so
// the server exits with it.
func startLocalPanel(ctx context.Context, fail context.CancelCauseFunc, cfg *config.ServerConfig, pc clipanel.Config, joinToken string) (*localPanel, error) {
	if joinToken != "" {
		return nil, errors.New("--panel and --join exclude each other: with --panel the node joins the panel it runs")
	}
	// A remote node's host is where it polls from; this one polls over
	// loopback, so clients' links need it named.
	if cfg.PublicHost == "" {
		return nil, errors.New("--panel needs public_host in the config, the host clients reach this server at, unless a transport sets domain")
	}
	if pc.PublicURL == "" {
		u, err := derivePublicURL(pc.Listen, cfg.PublicHost)
		if err != nil {
			return nil, err
		}
		pc.PublicURL = u
	}
	dial, err := loopbackDial(pc.Listen)
	if err != nil {
		return nil, err
	}
	rt, err := clipanel.Open(ctx, pc)
	if err != nil {
		return nil, fmt.Errorf("panel: %w", err)
	}
	ctx, stop := context.WithCancel(ctx)
	lp := &localPanel{rt: rt, dial: dial, stop: stop, done: make(chan struct{})}
	go func() {
		defer close(lp.done)
		if err := rt.Serve(ctx); err != nil {
			fail(fmt.Errorf("panel: %w", err))
		}
	}()
	return lp, nil
}

// Close stops the panel and closes its database once it has drained.
func (lp *localPanel) Close() {
	lp.stop()
	<-lp.done
	_ = lp.rt.Close()
}

// derivePublicURL builds the panel URL from the server's public_host and the
// panel's port, for setups that name the host once.
func derivePublicURL(listen, host string) (string, error) {
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", fmt.Errorf("--panel-listen %q: %w", listen, err)
	}
	return (&url.URL{Scheme: "https", Host: net.JoinHostPort(host, port)}).String(), nil
}

// loopbackDial is the address that reaches a listener on listen from this
// host: a wildcard host becomes loopback.
func loopbackDial(listen string) (string, error) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", fmt.Errorf("--panel-listen %q: %w", listen, err)
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port), nil
}

// panelLink is the node's membership of its panel: cred is the credential it
// joined with, nil when it has none; rejoin is the join token kept for a
// remote panel, client the loopback client for the panel in this process.
type panelLink struct {
	cred   *panelsync.Credential
	rejoin *panelsync.JoinToken
	client *http.Client
}

// linkPanel joins the node to its panel: the one in this process when local
// is set, else the one joinToken names.
func linkPanel(ctx context.Context, cfg *config.ServerConfig, store *users.Store, joinToken string, local *localPanel) (panelLink, error) {
	if local == nil {
		rejoin, err := joinPanel(ctx, cfg, store, joinToken)
		if err != nil {
			return panelLink{}, err
		}
		cred, err := savedCredential(cfg)
		return panelLink{cred: cred, rejoin: rejoin}, err
	}
	cred, err := enrollLocal(ctx, local.rt.Panel, store, cfg.PanelCredentialPath, nodeName(cfg))
	if err != nil {
		return panelLink{}, fmt.Errorf("join the panel in this process: %w", err)
	}
	return panelLink{cred: &cred, client: nodesync.ClientVia(cred, local.dial)}, nil
}

// nodeName names this node in its own panel.
func nodeName(cfg *config.ServerConfig) string {
	if cfg.PublicHost != "" {
		return cfg.PublicHost
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "this server"
}

// stopCause is why run's context ended: nil while it runs and for a
// shutdown, the panel's error when the panel in this process failed.
func stopCause(ctx context.Context) error {
	err := context.Cause(ctx)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil
	}
	return err
}
