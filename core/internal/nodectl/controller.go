// Package nodectl is the node's side of panel control: it keeps the profile
// the panel assigned and tells the server when its listeners must be built
// again, runs the commands the panel queues (restart, update, logs, drain),
// and holds their results until the panel has them.
//
// Profiles apply by rebuilding listeners in the running process, not by
// editing the YAML: the YAML stays the operator's, the profile is kept in a
// state file beside the panel credential, and a profile that fails to bind
// leaves the node on its YAML, reporting the error, instead of down.
package nodectl

import (
	"context"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/redstone-md/veil/core/internal/applog"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/nodeprofile"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// Controller is a node's panel control. Its exported function fields are
// optional and set before the agent starts; each one missing takes away the
// capability it backs, except Lookup, which falls back to the system
// resolver.
type Controller struct {
	// Journal holds the recent log, for the logs command.
	Journal *applog.Journal
	// Restart ends the server so that its process starts again.
	Restart func()
	// Update installs the latest release, returning its tag, or "" when
	// it is not newer than the running one.
	Update func(ctx context.Context) (string, error)
	// Lookup resolves the host names of a new profile's Reality targets
	// (nodeprofile.Settings.CheckTargets).
	Lookup nodeprofile.LookupNetIP
	Logger *slog.Logger

	base   *config.ServerConfig
	path   string
	reload chan struct{}

	mu      sync.Mutex
	st      state
	merged  *config.ServerConfig // st.Profile over base, when it applies
	applied *panelsync.Profile   // bound now; nil = the YAML alone
}

// Open loads the state kept at path over base, the node's YAML. A kept
// profile that base no longer takes, the YAML having changed since, is
// recorded failed, and the node runs its YAML.
func Open(path string, base *config.ServerConfig) (*Controller, error) {
	st, err := loadState(path)
	if err != nil {
		return nil, err
	}
	c := &Controller{base: base, path: path, st: st, reload: make(chan struct{}, 1)}
	if p := c.wanted(); p != nil {
		if c.merged, err = nodeprofile.Apply(base, p.Settings); err != nil {
			c.fail(p, err)
		}
	}
	return c, nil
}

func (c *Controller) logger() *slog.Logger {
	if c.Logger != nil {
		return c.Logger
	}
	return slog.Default()
}

// Reload fires when the listeners must be built again from Config.
func (c *Controller) Reload() <-chan struct{} { return c.reload }

// Config returns the configuration to bind now and the profile it applies,
// nil when it is the YAML alone: the assigned profile over the YAML, unless
// that revision failed.
func (c *Controller) Config() (*config.ServerConfig, *panelsync.Profile) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p := c.wanted(); p != nil {
		return c.merged, p
	}
	return c.base, nil
}

// wanted is the profile to run: the assigned one unless it failed. The
// caller holds c.mu.
func (c *Controller) wanted() *panelsync.Profile {
	p := c.st.Profile
	if p == nil || (c.st.Failed != nil && sameProfile(p, c.st.Failed.ID, c.st.Failed.Revision)) {
		return nil
	}
	return p
}

// Bound reports how binding Config's listeners went for profile p. An
// error marks p failed, and the caller binds Config again, which is then
// the YAML alone.
func (c *Controller) Bound(p *panelsync.Profile, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil && p != nil {
		c.fail(p, err)
		c.applied = nil
		return
	}
	c.applied = p
}

// fail records that p could not be applied. The caller holds c.mu.
func (c *Controller) fail(p *panelsync.Profile, err error) {
	c.logger().Error("node profile not applied", "profile", p.ID, "revision", p.Revision, "err", err)
	c.st.Failed = &panelsync.ProfileStatus{ID: p.ID, Revision: p.Revision, Error: err.Error()}
	c.saveLocked()
}

// SetProfile takes the profile the panel assigns, nil for none. A new
// revision is checked against the YAML, and its Reality targets are
// resolved (nodeprofile.Settings.CheckTargets); one that passes replaces
// the listeners through Reload, one that does not is reported failed and
// changes nothing: the node keeps the profile it had, across restarts
// too. A revision the node already has, or has already refused, is
// ignored. The agent calls it from its one goroutine; the checks run
// without c.mu, which a lookup must not hold up.
func (c *Controller) SetProfile(p *panelsync.Profile) {
	if !c.isNew(p) {
		return
	}
	var (
		merged *config.ServerConfig
		err    error
	)
	if p != nil {
		merged, err = c.check(p.Settings)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		if c.wanted() == nil { // what it had failed too: it stays on the YAML
			c.st.Profile = nil
		}
		c.fail(p, err)
		return
	}
	if p != nil {
		c.logger().Info("node profile received", "profile", p.ID, "revision", p.Revision)
	}
	c.st.Profile, c.st.Failed, c.merged = p, nil, merged
	c.saveLocked()
	c.reloadIfStale()
}

// reloadIfStale fires Reload when the listeners bound are not the profile
// to run. The caller holds c.mu.
func (c *Controller) reloadIfStale() {
	if want := c.wanted(); (want == nil) != (c.applied == nil) || (want != nil && !sameProfile(c.applied, want.ID, want.Revision)) {
		select {
		case c.reload <- struct{}{}:
		default:
		}
	}
}

// Joined names the node the controller serves: its ID in the panel
// credential, "" without one. It is called once the node has joined, at
// start and when it joins again. The state kept for another node, its
// profile, draining and command results, belonged to that node's panel
// and is dropped: no panel would otherwise undo it, so a node moved to a
// panel that cannot undrain stays drained.
func (c *Controller) Joined(nodeID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.st.Node == nodeID {
		return
	}
	if st := c.st; st.Profile != nil || st.Failed != nil || st.Drained || len(st.Results) > 0 {
		c.logger().Info("joined as another node; dropping the profile, draining and command results kept for the previous one")
	}
	c.st, c.merged = state{Node: nodeID}, nil
	c.saveLocked()
	c.reloadIfStale()
}

// isNew reports whether p is a revision the node has neither taken nor
// refused.
func (c *Controller) isNew(p *panelsync.Profile) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	cur, failed := c.st.Profile, c.st.Failed
	known := (cur == nil && p == nil) || (cur != nil && p != nil && sameProfile(cur, p.ID, p.Revision)) ||
		(failed != nil && p != nil && sameProfile(p, failed.ID, failed.Revision))
	return !known
}

// targetLookupTimeout bounds resolving a new profile's Reality targets.
const targetLookupTimeout = 10 * time.Second

// check runs a new profile's checks, Apply's over the YAML and then its
// targets', and returns the profile over the YAML.
func (c *Controller) check(s nodeprofile.Settings) (*config.ServerConfig, error) {
	merged, err := nodeprofile.Apply(c.base, s)
	if err != nil {
		return nil, err
	}
	lookup := c.Lookup
	if lookup == nil {
		lookup = net.DefaultResolver.LookupNetIP
	}
	ctx, cancel := context.WithTimeout(context.Background(), targetLookupTimeout)
	defer cancel()
	if err := s.CheckTargets(ctx, lookup); err != nil {
		return nil, err
	}
	return merged, nil
}

// Status is the profile the node runs, or the one that failed.
func (c *Controller) Status() *panelsync.ProfileStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	if f := c.st.Failed; f != nil {
		s := *f
		return &s
	}
	if c.applied == nil {
		return &panelsync.ProfileStatus{}
	}
	return &panelsync.ProfileStatus{ID: c.applied.ID, Revision: c.applied.Revision}
}

// Draining reports whether the node refuses new sessions.
func (c *Controller) Draining() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.st.Drained
}

// Capabilities lists what the node can do on command.
func (c *Controller) Capabilities() []string {
	caps := []string{panelsync.CapProfile, panelsync.CapDrain}
	if c.Journal != nil {
		caps = append(caps, panelsync.CapLogs)
	}
	if c.Restart != nil {
		caps = append(caps, panelsync.CapRestart)
		if c.Update != nil {
			caps = append(caps, panelsync.CapUpdate)
		}
	}
	return caps
}

// saveLocked writes the state, logging a failure: the node keeps working
// from memory and tries again with the next change. The caller holds c.mu.
func (c *Controller) saveLocked() {
	if err := c.st.save(c.path); err != nil {
		c.logger().Error("save node state", "err", err)
	}
}
