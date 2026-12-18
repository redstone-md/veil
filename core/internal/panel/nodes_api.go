package panel

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// --- nodes ---

// GET /api/nodes lists joined nodes, then the join tokens no node has
// redeemed yet as nodes "waiting" for their first connection. A waiting
// node's ID is its join token's ID, which starts with "join-" (see
// store.IsJoinTokenID), so it never collides with a joined node's.

// A node's state in the list.
const (
	stateOnline  = "online"  // polled within onlineWithin
	stateOffline = "offline" // joined, but has not polled lately
	stateWaiting = "waiting" // a join command no node has used yet
)

// workspaceNodeView is a node as a workspace admin sees it (ADR-0009):
// that it serves their groups, where it is and whether it is up. Its
// address, load, setup, cap and costs are the panel's, and its load is
// every tenant's.
type workspaceNodeView struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	State     string   `json:"state"`
	CreatedAt int64    `json:"created_at"`
	LastPoll  *int64   `json:"last_poll,omitempty"`
	GroupIDs  []string `json:"group_ids"`
	Country   string   `json:"country"` // ISO 3166-1 alpha-2, "" = not set
	Region    string   `json:"region"`
}

// nodeView is a node as panel-wide readers see it.
type nodeView struct {
	workspaceNodeView
	RemoteAddr string              `json:"remote_addr"`
	Info       *panelsync.NodeInfo `json:"info,omitempty"`
	RateBps    float64             `json:"rate_bps"`
	UsedMonth  int64               `json:"used_month"`
	ProfileID  string              `json:"profile_id"` // "" = none
	Profile    profileStateView    `json:"profile"`
	Traffic    trafficView         `json:"traffic"`
	Billing    *billingView        `json:"billing,omitempty"` // not under a workspace filter
}

type waitingNodeView struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	State     string   `json:"state"`
	ExpiresAt int64    `json:"expires_at"`
	GroupIDs  []string `json:"group_ids"` // the group it joins
}

// online reports whether the node polled recently. A poll in the future,
// left by the clock stepping back, does not count.
func (p *Panel) online(n store.Node) bool {
	if n.LastPoll == nil {
		return false
	}
	age := p.now().Sub(*n.LastPoll)
	return age >= 0 && age <= onlineWithin
}

// allNodes returns every node the Nodes page lists: the joined ones, and the
// join tokens still waiting for theirs.
func (p *Panel) allNodes(ctx context.Context) ([]store.Node, []store.JoinToken, error) {
	nodes, err := p.Store.ListNodes(ctx)
	if err != nil {
		return nil, nil, err
	}
	pending, err := p.Store.PendingJoinTokens(ctx, p.now())
	return nodes, pending, err
}

// toWorkspaceNodeView describes n as a workspace admin sees it.
func (p *Panel) toWorkspaceNodeView(n store.Node) workspaceNodeView {
	state := stateOffline
	if p.online(n) {
		state = stateOnline
	}
	return workspaceNodeView{
		ID: n.ID, Name: n.Name, State: state, CreatedAt: n.CreatedAt.Unix(), LastPoll: unixPtr(n.LastPoll),
		GroupIDs: n.GroupIDs, Country: n.Details.Country, Region: n.Details.Region,
	}
}

// toNodeView describes n in full; revs maps profile IDs to their
// revisions, for the state of n's profile.
func (p *Panel) toNodeView(n store.Node, revs map[string]int64) nodeView {
	if n.Info != nil && n.Info.Transports == nil {
		n.Info.Transports = []panelsync.Transport{} // the client maps over it
	}
	return nodeView{
		workspaceNodeView: p.toWorkspaceNodeView(n),
		RemoteAddr:        n.RemoteAddr, Info: n.Info, RateBps: n.RateBps, UsedMonth: n.UsedMonth,
		ProfileID: n.ProfileID, Profile: profileState(n, revs[n.ProfileID]),
		Traffic: trafficOf(n, p.now()), Billing: billingOf(n, p.now()),
	}
}

// profileRevisions maps every profile ID to its revision.
func (p *Panel) profileRevisions(ctx context.Context) (map[string]int64, error) {
	list, err := p.Store.ListNodeProfiles(ctx)
	if err != nil {
		return nil, err
	}
	revs := make(map[string]int64, len(list))
	for _, pr := range list {
		revs[pr.ID] = pr.Revision
	}
	return revs, nil
}

func (p *Panel) handleListNodes(w http.ResponseWriter, r *http.Request) {
	nodes, pending, err := p.allNodes(r.Context())
	if err != nil {
		p.fail(w, "list nodes", err)
		return
	}
	out := make([]any, 0, len(nodes)+len(pending))
	sc := listScope(r, authz.NodesRead)
	if !sc.All() {
		pending = nil // join commands are the panel's
		if nodes, err = p.nodesIn(r.Context(), sc, nodes); err != nil {
			p.fail(w, "list nodes", err)
			return
		}
	}
	if principalFrom(r.Context()).scoped() {
		for _, n := range nodes {
			out = append(out, p.toWorkspaceNodeView(n))
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	revs, err := p.profileRevisions(r.Context())
	if err != nil {
		p.fail(w, "list profiles", err)
		return
	}
	for _, n := range nodes {
		v := p.toNodeView(n, revs)
		if !sc.All() {
			v.Billing = nil // the console's workspace filter shows what a workspace sees of costs
		}
		out = append(out, v)
	}
	for _, jt := range pending {
		out = append(out, waitingNodeView{ID: jt.ID, Name: jt.Name, State: stateWaiting, ExpiresAt: jt.ExpiresAt.Unix(), GroupIDs: []string{jt.GroupID}})
	}
	writeJSON(w, http.StatusOK, out)
}

// joinCommandView is a node's join token and the command that joins the
// node with it, until expires_at.
type joinCommandView struct {
	Token     string `json:"token"`
	Command   string `json:"command"`
	ExpiresAt int64  `json:"expires_at"`
}

// writeJoinCommand answers with a join token for secret and the command that
// joins a node with it.
func (p *Panel) writeJoinCommand(w http.ResponseWriter, status int, secret string, expires time.Time) {
	token := panelsync.JoinToken{URL: p.PublicURL, PinSHA256: p.PinSHA256, Secret: secret}.Encode()
	writeJSON(w, status, joinCommandView{token, joinCommand + token, expires.Unix()})
}

// nodeRequest is the body of POST /api/nodes.
type nodeRequest struct {
	Name    string `json:"name"`
	GroupID string `json:"group_id"`
}

func (p *Panel) handleCreateNode(w http.ResponseWriter, r *http.Request) {
	var req nodeRequest
	if !readJSON(w, r, &req) {
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if req.GroupID == "" {
		writeError(w, http.StatusBadRequest, errGroupRequired)
		return
	}
	now := p.now()
	secret, err := p.Store.CreateJoinToken(r.Context(), req.Name, req.GroupID, joinTokenTTL, now)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusBadRequest, errUnknownGroup)
		return
	}
	if err != nil {
		p.fail(w, "create join token", err)
		return
	}
	auditTarget(r, "node", "", req.Name)
	auditDetail(r, "group_id", req.GroupID)
	p.writeJoinCommand(w, http.StatusCreated, secret, now.Add(joinTokenTTL))
}

// handleNewJoinCommand re-issues a waiting node's join token: the command
// given out before stops working. Joined nodes and expired tokens are 404.
func (p *Panel) handleNewJoinCommand(w http.ResponseWriter, r *http.Request) {
	jt, secret, err := p.Store.ReissueJoinToken(r.Context(), r.PathValue("id"), joinTokenTTL, p.now())
	if p.storeOK(w, "reissue join token", err) {
		auditTarget(r, "node", jt.ID, jt.Name)
		p.writeJoinCommand(w, http.StatusOK, secret, jt.ExpiresAt)
	}
}

// handleDeleteNode removes a joined node, or a waiting node's join token.
func (p *Panel) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	auditTarget(r, "node", id, p.nodeLabel(r, id))
	remove := p.Store.DeleteNode
	if store.IsJoinTokenID(id) {
		remove = p.Store.DeleteJoinToken
	}
	if p.storeOK(w, "delete node", remove(r.Context(), id)) {
		w.WriteHeader(http.StatusNoContent)
	}
}
