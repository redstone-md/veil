package serve

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/redstone-md/veil/core/internal/buildinfo"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/nodectl"
	"github.com/redstone-md/veil/core/internal/nodesync"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

// checkPanelConfig rejects a panel setup that has nowhere to keep users.
func checkPanelConfig(cfg *config.ServerConfig, joinToken string) error {
	if cfg.PanelCredentialPath == "" {
		if joinToken != "" {
			return errors.New("--join needs panel_credential_path in the config")
		}
		return nil
	}
	if cfg.UserDBPath == "" {
		return errors.New("a node joined to a panel keeps its users in user_db_path: set it in the config (keys in authorized_keys_path do not move to the panel)")
	}
	return nil
}

// joinPanel applies the join token the node was started with. A node with
// no saved credential joins with it, and fails to start if it cannot. A node
// that has one keeps it, except when the token names another panel (its URL
// or certificate pin differ): the node then moves there, dropping the old
// panel's users, or stays where it is with them if the move fails. A token for the panel the node already uses is
// returned as rejoin, for the agent to redeem if that panel refuses the
// saved credential; a node removed in the panel and added again comes back
// that way. A restart with a spent or unreadable token therefore keeps
// working.
func joinPanel(ctx context.Context, cfg *config.ServerConfig, store *users.Store, joinToken string) (rejoin *panelsync.JoinToken, err error) {
	if joinToken == "" {
		return nil, nil
	}
	cred, err := panelsync.LoadCredential(cfg.PanelCredentialPath)
	switch {
	case errors.Is(err, os.ErrNotExist):
		token, err := panelsync.DecodeJoinToken(joinToken)
		if err != nil {
			return nil, err
		}
		// A replica that lost its credential holds some panel's users,
		// perhaps not this one's: drop them as a move does.
		var how joinWith = nodesync.Enroll
		if store.Replica() {
			how = nodesync.Move
		}
		return nil, join(ctx, cfg, store, token, how)
	case err != nil:
		return nil, err
	}
	token, err := panelsync.DecodeJoinToken(joinToken)
	if err != nil {
		slog.Warn("ignoring a join token that does not decode; the node stays joined", "err", err)
		return nil, nil
	}
	if !samePanel(cred, token) {
		slog.Info("join token names another panel; moving to it", "from", cred.URL, "to", token.URL)
		if err := join(ctx, cfg, store, token, nodesync.Move); err != nil {
			slog.Error("could not join the other panel; staying on the current one", "url", cred.URL, "err", err)
		}
		return nil, nil
	}
	slog.Info("node is joined to this panel; the join token is used only if the panel refuses the saved credential",
		"credential", cfg.PanelCredentialPath)
	return &token, nil
}

// joinWith is nodesync.Enroll or nodesync.Move.
type joinWith func(context.Context, panelsync.JoinToken, *users.Store, string) (panelsync.Credential, error)

// join joins the panel token names with how and saves the credential.
func join(ctx context.Context, cfg *config.ServerConfig, store *users.Store, token panelsync.JoinToken, how joinWith) error {
	cred, err := how(ctx, token, store, cfg.PanelCredentialPath)
	if err != nil {
		return err
	}
	slog.Info("joined panel", "url", cred.URL, "node_id", cred.NodeID)
	return nil
}

// samePanel reports whether token points at the panel cred was issued by.
func samePanel(cred panelsync.Credential, token panelsync.JoinToken) bool {
	return strings.TrimRight(cred.URL, "/") == strings.TrimRight(token.URL, "/") &&
		strings.EqualFold(cred.PinSHA256, token.PinSHA256)
}

// savedCredential loads the credential the node joined its panel with; nil
// without one, or without panel_credential_path.
func savedCredential(cfg *config.ServerConfig) (*panelsync.Credential, error) {
	if cfg.PanelCredentialPath == "" {
		return nil, nil
	}
	cred, err := panelsync.LoadCredential(cfg.PanelCredentialPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load panel credential: %w", err)
	}
	return &cred, nil
}

// startPanelAgent begins syncing with the panel the node joined, reaching it
// the way link says; nothing when it has joined none.
func startPanelAgent(ctx context.Context, cfg *config.ServerConfig, srv *server, staticPub []byte, link panelLink, ctl *nodectl.Controller) {
	cred := link.cred
	if cred == nil {
		return
	}
	journal.Redact(cred.NodeSecret)
	started := time.Now()
	agent := &nodesync.Agent{
		Store:     srv.store,
		Sessions:  srv.sessions,
		Devices:   srv.devices,
		Directory: srv.directory,
		Cred:      *cred,
		Client:    link.client,
		Logger:    slog.Default(),
		Info: func() panelsync.NodeInfo {
			info := nodeInfo(srv.current.Load(), staticPub, srv.sessions, started)
			if ctl != nil {
				info.Capabilities, info.Draining = ctl.Capabilities(), ctl.Draining()
			}
			return info
		},
	}
	if ctl != nil {
		agent.Control = ctl
	}
	if link.rejoin != nil {
		agent.Rejoin = func(ctx context.Context) (panelsync.Credential, error) {
			joined, err := nodesync.Enroll(ctx, *link.rejoin, srv.store, cfg.PanelCredentialPath)
			if err == nil && ctl != nil {
				ctl.Joined(joined.NodeID)
			}
			return joined, err
		}
	}
	slog.Info("syncing users with panel", "url", cred.URL, "node_id", cred.NodeID)
	go agent.Run(ctx)
}

func nodeInfo(cfg *config.ServerConfig, staticPub []byte, sessions *users.Sessions, started time.Time) panelsync.NodeInfo {
	info := panelsync.NodeInfo{
		Version:         buildinfo.Version,
		UptimeS:         int64(time.Since(started).Seconds()),
		Sessions:        sessions.Count(),
		PublicHost:      cfg.PublicHost,
		StaticPubkeyB64: base64.StdEncoding.EncodeToString(staticPub),
	}
	for _, ep := range cfg.Endpoints(cfg.PublicHost) {
		info.Transports = append(info.Transports, panelsync.Transport{
			Type: string(ep.Type), Addr: ep.Addr, SNI: ep.SNI, Path: ep.Path,
		})
	}
	return info
}
