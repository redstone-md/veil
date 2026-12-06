package serve

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/redstone-md/veil/core/internal/buildinfo"
	"github.com/redstone-md/veil/core/internal/config"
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
		return errors.New("panel_credential_path requires user_db_path")
	}
	return nil
}

// joinPanel turns a join token into a saved credential. A node that already
// has one keeps it and ignores the token.
func joinPanel(ctx context.Context, cfg *config.ServerConfig, joinToken string) error {
	if joinToken == "" {
		return nil
	}
	if _, err := panelsync.LoadCredential(cfg.PanelCredentialPath); err == nil {
		slog.Info("node is already joined to a panel; ignoring --join", "credential", cfg.PanelCredentialPath)
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	token, err := panelsync.DecodeJoinToken(joinToken)
	if err != nil {
		return err
	}
	cred, err := nodesync.Join(ctx, token, nil)
	if err != nil {
		return err
	}
	if err := cred.Save(cfg.PanelCredentialPath); err != nil {
		return fmt.Errorf("save panel credential: %w", err)
	}
	slog.Info("joined panel", "url", cred.URL, "node_id", cred.NodeID)
	return nil
}

// startPanelAgent begins syncing with the panel when the node has joined one.
func startPanelAgent(ctx context.Context, cfg *config.ServerConfig, srv *server, staticPub []byte) error {
	if cfg.PanelCredentialPath == "" {
		return nil
	}
	cred, err := panelsync.LoadCredential(cfg.PanelCredentialPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load panel credential: %w", err)
	}
	started := time.Now()
	agent := &nodesync.Agent{
		Store:    srv.store,
		Sessions: srv.sessions,
		Cred:     cred,
		Logger:   slog.Default(),
		Info: func() panelsync.NodeInfo {
			return nodeInfo(cfg, staticPub, srv.sessions, started)
		},
	}
	slog.Info("syncing users with panel", "url", cred.URL, "node_id", cred.NodeID)
	go agent.Run(ctx)
	return nil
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
