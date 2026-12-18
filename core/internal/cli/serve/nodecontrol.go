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
	"github.com/redstone-md/veil/core/internal/panelsync"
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

// sigstoreCache is where a node caches Sigstore's trusted root for
// verifying updates, beside its panel credential: a systemd unit often
// gives the service no home, or a read-only one (ProtectHome).
const sigstoreCache = "sigstore"

// openControl sets up panel control for a node that can join a panel; nil
// without panel_credential_path. cred is the credential the node joined
// with, nil when it has none; control state kept for another node is
// dropped. Restart ends run with errRestart through fail, where the
// platform can start the process again; update needs that and a binary the
// node may replace, which a container image is not.
func openControl(cfg *config.ServerConfig, cred *panelsync.Credential, fail context.CancelCauseFunc) (*nodectl.Controller, error) {
	if cfg.PanelCredentialPath == "" {
		return nil, nil
	}
	dir := filepath.Dir(cfg.PanelCredentialPath)
	ctl, err := nodectl.Open(filepath.Join(dir, stateFile), cfg)
	if err != nil {
		return nil, err
	}
	nodeID := ""
	if cred != nil {
		nodeID = cred.NodeID
	}
	ctl.Joined(nodeID)
	ctl.Journal = journal
	if canReexec {
		ctl.Restart = func() { fail(errRestart) }
		if !inContainer() {
			cache := filepath.Join(dir, sigstoreCache)
			ctl.Update = func(ctx context.Context) (string, error) { return selfUpdate(ctx, cache) }
		}
	}
	return ctl, nil
}

// selfUpdate installs the latest release over the running binary, caching
// Sigstore's trusted root in sigstoreDir; "" means the node runs it, or a
// later one, already.
func selfUpdate(ctx context.Context, sigstoreDir string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	c := update.New("")
	c.SigstoreCache = sigstoreDir
	return installLatest(ctx, c, buildinfo.Version, exe)
}

// installLatest installs c's latest release at target when it is newer than
// current, as `veil update apply --cosign` does: the asset must match the
// release's checksums.txt and carry a Sigstore signature by the release
// workflow for that tag, so a panel can neither downgrade a node nor install
// anything the project did not sign. It returns the tag installed, or "".
func installLatest(ctx context.Context, c *update.Client, current, target string) (string, error) {
	r, err := c.Latest(ctx)
	if err != nil {
		return "", err
	}
	if newer, err := update.IsNewer(r.TagName, current); err != nil || !newer {
		return "", err
	}
	asset, err := update.AssetForPlatform(r)
	if err != nil {
		return "", err
	}
	sig, err := c.Signature(ctx, r, asset)
	if err != nil {
		return "", err
	}
	if err := c.Install(ctx, r, target, sig); err != nil && !errors.Is(err, update.ErrPendingRestart) {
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
