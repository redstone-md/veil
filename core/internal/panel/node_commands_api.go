package panel

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/redstone-md/veil/core/internal/nodectl"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// Bounds of the command API.
const (
	commandHistory = 20  // commands listed per node
	maxBulkNodes   = 500 // nodes one bulk request may name
)

type commandView struct {
	ID          string `json:"id"`
	NodeID      string `json:"node_id"`
	Kind        string `json:"kind"`
	Lines       int    `json:"lines,omitempty"`
	Status      string `json:"status"`
	CreatedBy   string `json:"created_by"`
	CreatedAt   int64  `json:"created_at"`
	DeliveredAt *int64 `json:"delivered_at,omitempty"`
	FinishedAt  *int64 `json:"finished_at,omitempty"`
	Output      string `json:"output,omitempty"`
	Error       string `json:"error,omitempty"`
}

// toCommandView describes c; the output, which a log makes long, only when
// withOutput.
func toCommandView(c store.NodeCommand, withOutput bool) commandView {
	v := commandView{ID: c.ID, NodeID: c.NodeID, Kind: c.Kind, Lines: c.Lines, Status: c.Status, CreatedBy: c.CreatedBy,
		CreatedAt: c.CreatedAt, DeliveredAt: c.DeliveredAt, FinishedAt: c.FinishedAt, Error: c.Error}
	if withOutput {
		v.Output = c.Output
	}
	return v
}

type commandRequest struct {
	Kind  string `json:"kind"`
	Lines int    `json:"lines"`
}

// check reports what is wrong with the request, "" when nothing.
func (req commandRequest) check() string {
	if !slices.Contains(panelsync.CommandKinds, req.Kind) {
		return "kind must be one of " + strings.Join(panelsync.CommandKinds, ", ")
	}
	if req.Lines < 0 || req.Lines > nodectl.MaxLogLines || (req.Lines != 0 && req.Kind != panelsync.CommandLogs) {
		return fmt.Sprintf("lines is for logs only, up to %d", nodectl.MaxLogLines)
	}
	return ""
}

// Why a node refuses a command, as codes the console translates.
const (
	codeCommandUnsupported = "command_unsupported" // the node lacks the capability
	codeCommandInFlight    = "command_in_flight"   // one of this kind is still waiting
	codeUnknownNode        = "unknown_node"        // bulk only: no node has the ID
)

// errCommandRefused is a command the node cannot take: a stable code, and a
// sentence naming the node for API users.
type errCommandRefused struct{ code, msg string }

func (e errCommandRefused) Error() string { return e.msg }

// queueCommand queues req for the node with id, refusing a node that is not
// joined, has not reported, lacks the capability or has one in flight.
func (p *Panel) queueCommand(r *http.Request, id string, req commandRequest) (store.NodeCommand, store.Node, error) {
	node, err := p.Store.GetNode(r.Context(), id)
	if err != nil {
		return store.NodeCommand{}, node, err
	}
	if node.Info == nil || !hasCapability(node.Info, panelsync.CommandCapability(req.Kind)) {
		return store.NodeCommand{}, node, errCommandRefused{codeCommandUnsupported,
			fmt.Sprintf("%s cannot %s: update it to this release first", node.Name, req.Kind)}
	}
	pr := principalFrom(r.Context())
	by := pr.Admin
	if pr.viaToken() {
		by = pr.Admin + " (token " + pr.TokenName + ")"
	}
	c, err := p.Store.QueueCommand(r.Context(), id, req.Kind, req.Lines, by, p.now())
	if errors.Is(err, store.ErrCommandInFlight) {
		err = errCommandRefused{codeCommandInFlight, fmt.Sprintf("%s already has a %s command waiting", node.Name, req.Kind)}
	}
	return c, node, err
}

func (p *Panel) handleQueueCommand(w http.ResponseWriter, r *http.Request) {
	var req commandRequest
	if !readJSON(w, r, &req) {
		return
	}
	if msg := req.check(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	c, node, err := p.queueCommand(r, r.PathValue("id"), req)
	var refused errCommandRefused
	if errors.As(err, &refused) {
		writeJSON(w, http.StatusConflict, map[string]string{"code": refused.code, "error": refused.msg})
		return
	}
	if p.storeOK(w, "queue command", err) {
		auditTarget(r, "node", node.ID, node.Name)
		auditDetail(r, "kind", c.Kind)
		auditDetail(r, "command_id", c.ID)
		writeJSON(w, http.StatusCreated, toCommandView(c, false))
	}
}

// bulkCommandRequest is the body of POST /api/nodes/commands: a command
// and the nodes it goes to.
type bulkCommandRequest struct {
	commandRequest
	NodeIDs []string `json:"node_ids"`
}

// nodeOutcome is one node's outcome of a bulk command: the command queued,
// or a refusal's code, for the console, and its sentence.
type nodeOutcome struct {
	NodeID  string       `json:"node_id"`
	Command *commandView `json:"command,omitempty"`
	Code    string       `json:"code,omitempty"`
	Error   string       `json:"error,omitempty"`
}

// bulkCommandAnswer lists the outcomes by node ID.
type bulkCommandAnswer struct {
	Results []nodeOutcome `json:"results" nullable:"false"`
}

// handleBulkCommand queues one command kind on several nodes and answers
// per node, so some may be refused while the rest are queued.
func (p *Panel) handleBulkCommand(w http.ResponseWriter, r *http.Request) {
	var req bulkCommandRequest
	if !readJSON(w, r, &req) {
		return
	}
	if msg := req.check(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if len(req.NodeIDs) == 0 || len(req.NodeIDs) > maxBulkNodes {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("node_ids must name 1 to %d nodes", maxBulkNodes))
		return
	}
	out := make([]nodeOutcome, 0, len(req.NodeIDs))
	queued := 0
	for _, id := range slices.Compact(slices.Sorted(slices.Values(req.NodeIDs))) {
		c, _, err := p.queueCommand(r, id, req.commandRequest)
		var refused errCommandRefused
		switch {
		case err == nil:
			v := toCommandView(c, false)
			out, queued = append(out, nodeOutcome{NodeID: id, Command: &v}), queued+1
		case errors.As(err, &refused):
			out = append(out, nodeOutcome{NodeID: id, Code: refused.code, Error: refused.msg})
		case errors.Is(err, store.ErrNotFound):
			out = append(out, nodeOutcome{NodeID: id, Code: codeUnknownNode, Error: "no such node"})
		default:
			p.fail(w, "queue command", err)
			return
		}
	}
	auditDetail(r, "kind", req.Kind)
	auditDetail(r, "nodes", len(out))
	auditDetail(r, "queued", queued)
	writeJSON(w, http.StatusOK, bulkCommandAnswer{out})
}

func (p *Panel) handleListCommands(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := p.Store.GetNode(r.Context(), id); !p.storeOK(w, "get node", err) {
		return
	}
	list, err := p.Store.ListCommands(r.Context(), id, commandHistory, p.now())
	if err != nil {
		p.fail(w, "list commands", err)
		return
	}
	out := make([]commandView, 0, len(list))
	for _, c := range list {
		out = append(out, toCommandView(c, false))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetCommand answers one command with its output: a log, for logs.
func (p *Panel) handleGetCommand(w http.ResponseWriter, r *http.Request) {
	c, err := p.Store.GetCommand(r.Context(), r.PathValue("id"), r.PathValue("command"), p.now())
	if p.storeOK(w, "get command", err) {
		writeJSON(w, http.StatusOK, toCommandView(c, true))
	}
}
