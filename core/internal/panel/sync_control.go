package panel

import (
	"context"
	"net/http"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// actionCommandFailed is the audit action, by the panel, of a node command
// that the node reported failed or unsupported. It raises the
// node.action_failed notification.
const actionCommandFailed = "node.command_failed"

// recordControl stores what a protocol 2 node reported with its poll: the
// profile it runs and the results of its commands. A failed command is
// written to the audit log. Older nodes report neither.
func (p *Panel) recordControl(r *http.Request, node store.Node, req panelsync.PollRequest) error {
	if req.Protocol < 2 {
		return nil
	}
	done, err := p.Store.RecordNodeControl(r.Context(), node.ID, req.Profile, req.Results, p.now())
	if err != nil {
		return err
	}
	for _, c := range done {
		p.logger().Info("node command finished", "node", node.ID, "command", c.ID, "kind", c.Kind, "status", c.Status)
		if c.Status == panelsync.ResultOK {
			continue
		}
		rec := &auditRecord{actor: store.SystemActor, targetType: "node", targetID: node.ID, targetLabel: node.Name,
			detail: map[string]any{"command_id": c.ID, "kind": c.Kind, "status": c.Status, "error": truncateRunes(c.Error, 200)}}
		p.writeAudit(r, rec, actionCommandFailed)
	}
	return nil
}

// answerControl adds to a poll answer what a protocol 2 node is owed: the
// profile assigned to it and its queued commands, which are delivered with
// this answer. Every answer carries the panel's protocol version.
func (p *Panel) answerControl(ctx context.Context, node store.Node, req panelsync.PollRequest, resp *panelsync.PollResponse) error {
	resp.Protocol = panelsync.Protocol
	if req.Protocol < 2 {
		return nil
	}
	prof, err := p.Store.NodeProfileFor(ctx, node.ID)
	if err != nil {
		return err
	}
	cmds, err := p.Store.TakeCommands(ctx, node.ID, p.now())
	if err != nil {
		return err
	}
	resp.Profile, resp.Commands = prof, cmds
	return nil
}
