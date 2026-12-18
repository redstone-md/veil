package panel

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/redstone-md/veil/core/internal/nodeprofile"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// --- node profiles ---

type profileView struct {
	ID        string               `json:"id"`
	Name      string               `json:"name"`
	Settings  nodeprofile.Settings `json:"settings"`
	Revision  int64                `json:"revision"`
	CreatedAt int64                `json:"created_at"`
	UpdatedAt int64                `json:"updated_at"`
	NodeIDs   []string             `json:"node_ids"`
}

func toProfileView(p store.NodeProfile) profileView {
	return profileView{ID: p.ID, Name: p.Name, Settings: p.Settings, Revision: p.Revision,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, NodeIDs: p.NodeIDs}
}

// The state of a node's profile, as the console shows it.
const (
	profileNone        = "none"        // no profile, and the node runs its YAML
	profileApplied     = "applied"     // the node runs the assigned revision
	profilePending     = "pending"     // the node has not reported the assigned revision yet
	profileFailed      = "failed"      // the node could not apply the assigned revision
	profileUnsupported = "unsupported" // the node is older than profiles
)

type profileStateView struct {
	State    string `json:"state"`
	Revision int64  `json:"revision,omitempty"` // the revision the node reported
	Error    string `json:"error,omitempty"`
}

// profileState compares the profile assigned to n, at revision rev, with
// what n last reported.
func profileState(n store.Node, rev int64) profileStateView {
	st := n.ProfileStatus
	if n.Info != nil && !hasCapability(n.Info, panelsync.CapProfile) {
		st = nil // an older release runs there now
		if n.ProfileID != "" {
			return profileStateView{State: profileUnsupported}
		}
	}
	if st == nil {
		st = &panelsync.ProfileStatus{}
	}
	v := profileStateView{Revision: st.Revision, Error: st.Error}
	switch {
	case n.ProfileID == "" && st.ID == "":
		v.State = profileNone
	case n.ProfileID == st.ID && rev == st.Revision && st.Error != "":
		v.State = profileFailed
	case n.ProfileID == st.ID && rev == st.Revision:
		v.State = profileApplied
	default:
		v.State, v.Error = profilePending, ""
	}
	return v
}

func hasCapability(info *panelsync.NodeInfo, capability string) bool {
	return slices.Contains(info.Capabilities, capability)
}

func (p *Panel) handleListProfiles(w http.ResponseWriter, r *http.Request) {
	list, err := p.Store.ListNodeProfiles(r.Context())
	if err != nil {
		p.fail(w, "list profiles", err)
		return
	}
	out := make([]profileView, 0, len(list))
	for _, pr := range list {
		out = append(out, toProfileView(pr))
	}
	writeJSON(w, http.StatusOK, out)
}

type profileRequest struct {
	Name     *string               `json:"name"`
	Settings *nodeprofile.Settings `json:"settings"`
}

// validProfile checks a profile request, answering 400 when it fails. A new
// profile needs both fields.
func validProfile(w http.ResponseWriter, req *profileRequest, create bool) bool {
	if req.Name != nil {
		*req.Name = strings.TrimSpace(*req.Name)
	}
	switch {
	case (create || req.Name != nil) && (req.Name == nil || *req.Name == "" || len(*req.Name) > 64):
		writeError(w, http.StatusBadRequest, "name is required, up to 64 characters")
	case create && req.Settings == nil:
		writeError(w, http.StatusBadRequest, "settings are required")
	default:
		if req.Settings == nil {
			return true
		}
		if err := req.Settings.Validate(); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return false
		}
		return true
	}
	return false
}

func (p *Panel) writeProfileErr(w http.ResponseWriter, op string, err error) {
	if errors.Is(err, store.ErrDuplicateName) {
		writeError(w, http.StatusConflict, "a profile with this name already exists")
		return
	}
	p.storeOK(w, op, err)
}

func (p *Panel) handleCreateProfile(w http.ResponseWriter, r *http.Request) {
	var req profileRequest
	if !readJSON(w, r, &req) || !validProfile(w, &req, true) {
		return
	}
	pr, err := p.Store.CreateNodeProfile(r.Context(), *req.Name, *req.Settings, p.now())
	if err != nil {
		p.writeProfileErr(w, "create profile", err)
		return
	}
	auditTarget(r, "profile", pr.ID, pr.Name)
	writeJSON(w, http.StatusCreated, toProfileView(pr))
}

func (p *Panel) handlePatchProfile(w http.ResponseWriter, r *http.Request) {
	var req profileRequest
	if !readJSON(w, r, &req) || !validProfile(w, &req, false) {
		return
	}
	id := r.PathValue("id")
	before, err := p.Store.GetNodeProfile(r.Context(), id)
	if !p.storeOK(w, "get profile", err) {
		return
	}
	pr, err := p.Store.UpdateNodeProfile(r.Context(), id, req.Name, req.Settings, p.now())
	if err != nil {
		p.writeProfileErr(w, "update profile", err)
		return
	}
	auditTarget(r, "profile", pr.ID, pr.Name)
	c := changes{}
	c.add("name", before.Name, pr.Name)
	c.add("revision", before.Revision, pr.Revision)
	auditChanges(r, c)
	writeJSON(w, http.StatusOK, toProfileView(pr))
}

func (p *Panel) handleDeleteProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	before, err := p.Store.GetNodeProfile(r.Context(), id)
	if !p.storeOK(w, "get profile", err) {
		return
	}
	err = p.Store.DeleteNodeProfile(r.Context(), id)
	if errors.Is(err, store.ErrProfileInUse) {
		writeError(w, http.StatusConflict, "this profile is assigned to nodes; assign them another profile or none first")
		return
	}
	if p.storeOK(w, "delete profile", err) {
		auditTarget(r, "profile", id, before.Name)
		w.WriteHeader(http.StatusNoContent)
	}
}

// profileChoice is the body of PUT /api/nodes/{id}/profile.
type profileChoice struct {
	ProfileID *string `json:"profile_id"`
}

// handleSetNodeProfile assigns a profile to a joined node, or none with a
// null or empty profile_id.
func (p *Panel) handleSetNodeProfile(w http.ResponseWriter, r *http.Request) {
	var req profileChoice
	if !readJSON(w, r, &req) {
		return
	}
	id, profileID := r.PathValue("id"), ""
	if req.ProfileID != nil {
		profileID = *req.ProfileID
	}
	var profile store.NodeProfile
	if profileID != "" {
		var err error
		profile, err = p.Store.GetNodeProfile(r.Context(), profileID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, "unknown profile")
			return
		}
		if err != nil {
			p.fail(w, "get profile", err)
			return
		}
	}
	node, err := p.Store.GetNode(r.Context(), id)
	if !p.storeOK(w, "get node", err) || !p.storeOK(w, "set node profile", p.Store.SetNodeProfile(r.Context(), id, profileID)) {
		return
	}
	auditTarget(r, "node", node.ID, node.Name)
	c := changes{}
	c.add("profile_id", node.ProfileID, profileID)
	auditChanges(r, c)
	node.ProfileID = profileID
	writeJSON(w, http.StatusOK, p.toNodeView(node, map[string]int64{profileID: profile.Revision}))
}
