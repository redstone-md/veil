package panel

import (
	"context"
	"slices"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// nodesIn returns the nodes that serve a group of the workspaces in sc,
// each showing only those groups. Nodes belong to the panel; a workspace
// admin sees, read-only, the ones their users connect through, and not
// which other workspaces share them or what the nodes carry for every
// tenant (ADR-0009): for one, a node keeps only its location and when it
// last polled. With every workspace in sc, nodes come back as they are.
func (p *Panel) nodesIn(ctx context.Context, sc store.Scope, nodes []store.Node) ([]store.Node, error) {
	if sc.All() {
		return nodes, nil
	}
	groups, err := p.Store.ListGroups(ctx, sc)
	if err != nil {
		return nil, err
	}
	ours := make(map[string]bool, len(groups))
	for _, g := range groups {
		ours[g.ID] = true
	}
	tenant := principalFrom(ctx).scoped()
	var out []store.Node
	for _, n := range nodes {
		n.GroupIDs = slices.DeleteFunc(slices.Clone(n.GroupIDs), func(id string) bool { return !ours[id] })
		if len(n.GroupIDs) == 0 {
			continue
		}
		if tenant {
			n = store.Node{
				ID: n.ID, Name: n.Name, CreatedAt: n.CreatedAt, LastPoll: n.LastPoll, GroupIDs: n.GroupIDs,
				Details: store.NodeDetails{Country: n.Details.Country, Region: n.Details.Region},
			}
		}
		out = append(out, n)
	}
	return out, nil
}

// monthBytesIn returns this UTC month's bytes of the workspaces in sc: the
// whole fleet's when sc is every workspace.
func (p *Panel) monthBytesIn(ctx context.Context, sc store.Scope) (int64, error) {
	if sc.All() {
		return p.Store.MonthBytes(ctx, p.now())
	}
	list, err := p.Store.ListWorkspaces(ctx, sc, p.now())
	var total int64
	for _, ws := range list {
		total += ws.Usage.TrafficBytes
	}
	return total, err
}
