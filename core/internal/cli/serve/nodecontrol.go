package serve

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/redstone-md/veil/core/internal/applog"
	"github.com/redstone-md/veil/core/internal/buildinfo"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/diag"
	"github.com/redstone-md/veil/core/internal/nodectl"
	"github.com/redstone-md/veil/core/internal/update"
)

// journal keeps the server's recent log for the panel's logs command.
var journal = applog.New(nodectl.JournalBytes)

// keepLogsInJournal makes the default logger write to journal as well as
// to stderr, which it does as main's does: in text, at VEIL_LOG_LEVEL. The
// journal's own handler redacts destinations and the addresses in errors.
// The log package writes through the default logger, so its lines arrive
// too.
func keepLogsInJournal() {
	level := diag.LogLevelFromEnv(slog.LevelInfo)
	slog.SetDefault(slog.New(slog.NewMultiHandler(
		slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}),
		journal.Logger(level).Handler(),
	)))
}

// errRestart ends run when the panel asked the node to restart; the serve
// command then starts the process again.
var errRestart = errors.New("restart requested by the panel")

// stateFile is where a node keeps its panel control state, beside its
// panel credential.
const stateFile = "node-state.json"

// openControl sets up panel control for a node that can join a panel; nil
// without panel_credential_path. Restart ends run with errRestart through
// fail, where the platform can start the process again; update needs that
// and a binary the node may replace, which a container image is not.
func openControl(cfg *config.ServerConfig, fail context.CancelCauseFunc) (*nodectl.Controller, error) {
	if cfg.PanelCredentialPath == "" {
		return nil, nil
	}
	ctl, err := nodectl.Open(filepath.Join(filepath.Dir(cfg.PanelCredentialPath), stateFile), cfg)
	if err != nil {
		return nil, err
	}
	ctl.Journal = journal
	if canReexec {
		ctl.Restart = func() { fail(errRestart) }
		if !inContainer() {
			ctl.Update = selfUpdate
		}
	}
	return ctl, nil
}

// selfUpdate installs the latest release over the running binary, as `veil
// update apply` does; "" means the node already runs it.
func selfUpdate(ctx context.Context) (string, error) {
	c := update.New("")
	r, err := c.Latest(ctx)
	if err != nil {
		return "", err
	}
	if !update.IsNewer(r.TagName, buildinfo.Version) {
		return "", nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if err := c.Install(ctx, r, exe); err != nil && !errors.Is(err, update.ErrPendingRestart) {
		return "", err
	}
	return r.TagName, nil
}

// inContainer reports whether the process runs in a Docker or Podman
// container, whose binary comes from the image and is updated by pulling a
// new one.
func inContainer() bool {
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return true
	}
	_, err := os.Stat("/run/.containerenv")
	return err == nil
}
