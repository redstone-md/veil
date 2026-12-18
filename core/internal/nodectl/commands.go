package nodectl

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/redstone-md/veil/core/internal/applog"
	"github.com/redstone-md/veil/core/internal/buildinfo"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// updateTimeout bounds a self-update: the download and checks of a release.
const updateTimeout = 10 * time.Minute

// Run carries out cmd. Quick commands finish before Run returns; an update
// runs in the background. Every command leaves a result for the next poll,
// and restart and a successful update then restart the process.
func (c *Controller) Run(cmd panelsync.Command) {
	c.logger().Info("panel command", "id", cmd.ID, "kind", cmd.Kind)
	switch cmd.Kind {
	case panelsync.CommandLogs:
		if c.Journal == nil {
			c.unsupported(cmd)
			return
		}
		c.finish(panelsync.CommandResult{ID: cmd.ID, Status: panelsync.ResultOK, Output: Tail(c.Journal, cmd.Lines)})
	case panelsync.CommandDrain, panelsync.CommandUndrain:
		drain := cmd.Kind == panelsync.CommandDrain
		c.mu.Lock()
		c.st.Drained = drain
		c.mu.Unlock()
		c.logger().Info("draining changed", "draining", drain)
		c.finish(panelsync.CommandResult{ID: cmd.ID, Status: panelsync.ResultOK})
	case panelsync.CommandRestart:
		if c.Restart == nil {
			c.unsupported(cmd)
			return
		}
		c.finish(panelsync.CommandResult{ID: cmd.ID, Status: panelsync.ResultOK, Output: "restarting"})
		c.Restart()
	case panelsync.CommandUpdate:
		if c.Update == nil || c.Restart == nil {
			c.unsupported(cmd)
			return
		}
		go c.update(cmd)
	default:
		c.unsupported(cmd)
	}
}

func (c *Controller) update(cmd panelsync.Command) {
	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()
	tag, err := c.Update(ctx)
	switch {
	case err != nil:
		c.finish(panelsync.CommandResult{ID: cmd.ID, Status: panelsync.ResultFailed, Error: applog.ErrorText(err)})
	case tag == "":
		c.finish(panelsync.CommandResult{ID: cmd.ID, Status: panelsync.ResultOK,
			Output: fmt.Sprintf("already on the latest release (%s)", buildinfo.Version)})
	default:
		c.finish(panelsync.CommandResult{ID: cmd.ID, Status: panelsync.ResultOK,
			Output: fmt.Sprintf("installed %s; restarting", tag)})
		c.Restart()
	}
}

func (c *Controller) unsupported(cmd panelsync.Command) {
	c.finish(panelsync.CommandResult{ID: cmd.ID, Status: panelsync.ResultUnsupported,
		Error: fmt.Sprintf("this node cannot %s", cmd.Kind)})
}

// finish keeps r, on disk too, until the panel acknowledges it.
func (c *Controller) finish(r panelsync.CommandResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.st.Results = append(c.st.Results, r)
	c.saveLocked()
}

// Results returns the results the panel has not acknowledged.
func (c *Controller) Results() []panelsync.CommandResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.st.Results)
}

// Delivered drops sent, the results a poll the panel answered carried.
func (c *Controller) Delivered(sent []panelsync.CommandResult) {
	if len(sent) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.st.Results = slices.DeleteFunc(c.st.Results, func(r panelsync.CommandResult) bool {
		return slices.ContainsFunc(sent, func(s panelsync.CommandResult) bool { return s.ID == r.ID })
	})
	c.saveLocked()
}
