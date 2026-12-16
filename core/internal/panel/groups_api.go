package panel

import (
	"context"
	"errors"
	"net/http"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Error codes the groups, defaults and node-group routes answer with.
const (
	errGroupRequired = "group_required"
	errUnknownGroup  = "unknown_group"
	errBadLimit      = "bad_limit"
	errGroupNotEmpty = "group_not_empty"
	errDefaultGroup  = "default_group"
	errNoNodes       = "no_nodes"
	errBadRetention  = "bad_retention"
)

// checkGroupsAndLimit answers 400 and reports false when groups names a group
// that does not exist or limit is negative.
func (p *Panel) checkGroupsAndLimit(w http.ResponseWriter, ctx context.Context, groups []string, limit *int) bool {
	if limit != nil && *limit < 0 {
		writeError(w, http.StatusBadRequest, errBadLimit)
		return false
	}
	if len(groups) == 0 {
		return true
	}
	all, err := p.Store.ListGroups(ctx)
	if err != nil {
		p.fail(w, "list groups", err)
		return false
	}
	known := make(map[string]bool, len(all))
	for _, g := range all {
		known[g.ID] = true
	}
	for _, id := range groups {
		if !known[id] {
			writeError(w, http.StatusBadRequest, errUnknownGroup)
			return false
		}
	}
	return true
}

// --- groups ---

type groupView struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Nodes int    `json:"nodes"`
	Users int    `json:"users"`
}

func (p *Panel) handleListGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := p.Store.ListGroups(r.Context())
	if err != nil {
		p.fail(w, "list groups", err)
		return
	}
	nodes, err := p.Store.ListNodes(r.Context())
	if err != nil {
		p.fail(w, "list nodes", err)
		return
	}
	members, err := p.Store.ListUsers(r.Context())
	if err != nil {
		p.fail(w, "list users", err)
		return
	}
	nodeCount, userCount := map[string]int{}, map[string]int{}
	for _, n := range nodes {
		for _, id := range n.GroupIDs {
			nodeCount[id]++
		}
	}
	for _, u := range members {
		for _, id := range u.Groups {
			userCount[id]++
		}
	}
	out := make([]groupView, 0, len(groups))
	for _, g := range groups {
		out = append(out, groupView{ID: g.ID, Name: g.Name, Nodes: nodeCount[g.ID], Users: userCount[g.ID]})
	}
	writeJSON(w, http.StatusOK, out)
}

// readGroupName decodes a {name} body; an empty name is a 400.
func readGroupName(w http.ResponseWriter, r *http.Request) (string, bool) {
	var req struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &req) {
		return "", false
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return "", false
	}
	return req.Name, true
}

// groupNameOK is storeOK for a group write, where a taken name is 409.
func (p *Panel) groupNameOK(w http.ResponseWriter, op string, err error) bool {
	if errors.Is(err, store.ErrDuplicateName) {
		writeError(w, http.StatusConflict, "a group with this name already exists")
		return false
	}
	return p.storeOK(w, op, err)
}

func (p *Panel) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	name, ok := readGroupName(w, r)
	if !ok {
		return
	}
	g, err := p.Store.CreateGroup(r.Context(), name, p.now())
	if !p.groupNameOK(w, "create group", err) {
		return
	}
	auditTarget(r, "group", g.ID, g.Name)
	writeJSON(w, http.StatusCreated, groupView{ID: g.ID, Name: g.Name})
}

func (p *Panel) handleRenameGroup(w http.ResponseWriter, r *http.Request) {
	name, ok := readGroupName(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	old := p.groupLabel(r, id)
	if !p.groupNameOK(w, "rename group", p.Store.RenameGroup(r.Context(), id, name)) {
		return
	}
	auditTarget(r, "group", id, name)
	c := changes{}
	c.add("name", old, name)
	auditChanges(r, c)
	writeJSON(w, http.StatusOK, groupView{ID: id, Name: name})
}

func (p *Panel) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	auditTarget(r, "group", r.PathValue("id"), p.groupLabel(r, r.PathValue("id")))
	err := p.Store.DeleteGroup(r.Context(), r.PathValue("id"))
	switch {
	case errors.Is(err, store.ErrGroupNotEmpty):
		writeError(w, http.StatusConflict, errGroupNotEmpty)
	case errors.Is(err, store.ErrDefaultGroup):
		writeError(w, http.StatusConflict, errDefaultGroup)
	case p.storeOK(w, "delete group", err):
		w.WriteHeader(http.StatusNoContent)
	}
}

// --- defaults ---

type defaultsBody struct {
	GroupID            string              `json:"group_id"`
	DeviceLimit        int                 `json:"device_limit"`                   // 0 = unlimited
	ResetStrategy      store.ResetStrategy `json:"reset_strategy,omitempty"`       // empty on PUT = unchanged
	AuditRetentionDays int                 `json:"audit_retention_days,omitempty"` // 0 on PUT = unchanged
}

func (p *Panel) handleGetDefaults(w http.ResponseWriter, r *http.Request) {
	d, err := p.Store.GetDefaults(r.Context())
	if err != nil {
		p.fail(w, "read defaults", err)
		return
	}
	writeJSON(w, http.StatusOK, defaultsBody{
		GroupID: d.GroupID, DeviceLimit: d.DeviceLimit, ResetStrategy: d.ResetStrategy, AuditRetentionDays: d.AuditRetentionDays,
	})
}

func (p *Panel) handlePutDefaults(w http.ResponseWriter, r *http.Request) {
	var req defaultsBody
	if !readJSON(w, r, &req) {
		return
	}
	before, err := p.Store.GetDefaults(r.Context())
	if err != nil {
		p.fail(w, "read defaults", err)
		return
	}
	err = p.Store.SetDefaults(r.Context(), store.Defaults{
		GroupID: req.GroupID, DeviceLimit: req.DeviceLimit, ResetStrategy: req.ResetStrategy,
		AuditRetentionDays: req.AuditRetentionDays,
	})
	if err == nil {
		p.auditDefaults(r, before)
	}
	switch {
	case metaErrCode(err) != "":
		writeError(w, http.StatusBadRequest, metaErrCode(err))
	case errors.Is(err, store.ErrBadRetention):
		writeError(w, http.StatusBadRequest, errBadRetention)
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusBadRequest, errUnknownGroup)
	case err != nil:
		p.fail(w, "set defaults", err)
	default:
		p.handleGetDefaults(w, r)
	}
}

// --- devices ---

func (p *Panel) handleListDevices(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := p.Store.GetUser(r.Context(), id); !p.storeOK(w, "get user", err) {
		return
	}
	devices, err := p.Store.ListDevices(r.Context(), id)
	if err != nil {
		p.fail(w, "list devices", err)
		return
	}
	type deviceView struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		FirstSeen int64  `json:"first_seen"`
		LastSeen  int64  `json:"last_seen"`
		LastNode  string `json:"last_node"`
	}
	out := make([]deviceView, 0, len(devices))
	for _, d := range devices {
		out = append(out, deviceView{ID: d.ID, Name: d.Name, FirstSeen: d.FirstSeen, LastSeen: d.LastSeen, LastNode: d.LastNodeID})
	}
	writeJSON(w, http.StatusOK, out)
}

func (p *Panel) handleRemoveDevice(w http.ResponseWriter, r *http.Request) {
	err := p.Store.RemoveDevice(r.Context(), r.PathValue("id"), r.PathValue("device"))
	if p.storeOK(w, "remove device", err) {
		auditDetail(r, "device", r.PathValue("device"))
		w.WriteHeader(http.StatusNoContent)
	}
}

// --- node groups ---

// handlePatchNode sets the groups a node is in.
func (p *Panel) handlePatchNode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		GroupIDs []string `json:"group_ids"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if len(req.GroupIDs) == 0 {
		writeError(w, http.StatusBadRequest, errGroupRequired)
		return
	}
	if !p.checkGroupsAndLimit(w, r.Context(), req.GroupIDs, nil) {
		return
	}
	id := r.PathValue("id")
	before, _ := p.Store.GetNode(r.Context(), id)
	if !p.storeOK(w, "set node groups", p.Store.SetNodeGroups(r.Context(), id, req.GroupIDs)) {
		return
	}
	n, err := p.Store.GetNode(r.Context(), id)
	if p.storeOK(w, "get node", err) {
		auditTarget(r, "node", n.ID, n.Name)
		c := changes{}
		c.add("group_ids", before.GroupIDs, n.GroupIDs)
		auditChanges(r, c)
		writeJSON(w, http.StatusOK, p.toNodeView(n))
	}
}
