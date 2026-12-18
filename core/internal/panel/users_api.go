package panel

import (
	"context"
	"encoding/base64"
	"net/http"
	"time"

	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/users"
)

// --- users ---

type userView struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	CreatedAt   int64             `json:"created_at"`
	ExpiresAt   *int64            `json:"expires_at,omitempty"`
	QuotaBytes  *int64            `json:"quota_bytes,omitempty"`
	UsedBytes   int64             `json:"used_bytes"`
	LastSeen    *int64            `json:"last_seen,omitempty"`
	Status      users.Status      `json:"status"`
	UsageByNode []store.NodeBytes `json:"usage_by_node" nullable:"false"`
	Groups      []string          `json:"groups" nullable:"false"`
	DeviceLimit *int              `json:"device_limit"` // null = the panel default
	// EffectiveDeviceLimit is the limit nodes hold the user to: DeviceLimit
	// or the panel default, within the workspace's cap; 0 = unlimited.
	EffectiveDeviceLimit int `json:"effective_device_limit"`
	Devices              int `json:"devices"`

	Note          string              `json:"note"`
	Tags          []string            `json:"tags" nullable:"false"`
	ResetStrategy store.ResetStrategy `json:"reset_strategy"`
	NextResetAt   *int64              `json:"next_reset_at,omitempty"` // absent for a lifetime quota
	OnHoldDays    *int                `json:"on_hold_days,omitempty"`  // set while on hold
	Workspace     string              `json:"workspace"`
}

func unixPtr(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	s := t.Unix()
	return &s
}

// toUserView describes u with its per-node usage and device count, under
// the panel defaults d.
func toUserView(u store.User, usage []store.NodeBytes, devices int, d store.Defaults, now time.Time) userView {
	if usage == nil {
		usage = []store.NodeBytes{}
	}
	if u.Groups == nil {
		u.Groups = []string{}
	}
	if u.Tags == nil {
		u.Tags = []string{}
	}
	return userView{
		ID: u.ID, Name: u.Name, CreatedAt: u.CreatedAt.Unix(), ExpiresAt: unixPtr(u.ExpiresAt),
		QuotaBytes: u.Quota, UsedBytes: u.Used, LastSeen: unixPtr(u.LastSeen),
		Status: u.Status, UsageByNode: usage, Groups: u.Groups, DeviceLimit: u.DeviceLimit,
		EffectiveDeviceLimit: store.EffectiveLimit(u, d), Devices: devices,
		Note: u.Note, Tags: u.Tags, ResetStrategy: u.ResetStrategy, NextResetAt: unixPtr(store.NextReset(u, now)),
		OnHoldDays: u.OnHoldDays, Workspace: u.Workspace,
	}
}

// currentUsage is this month's per-node usage, keyed by user.
func (p *Panel) currentUsage(ctx context.Context) (map[string][]store.NodeBytes, error) {
	return p.Store.UsageByNode(ctx, p.now().UTC().Format("2006-01"))
}

// writeUser answers with u, which the caller has just read or written, and
// its per-node usage and device count.
func (p *Panel) writeUser(w http.ResponseWriter, r *http.Request, status int, u store.User) {
	usage, err := p.currentUsage(r.Context())
	if err != nil {
		p.fail(w, "usage by node", err)
		return
	}
	devices, err := p.Store.ListDevices(r.Context(), principalFrom(r.Context()).visible(), u.ID)
	if err != nil {
		p.fail(w, "list devices", err)
		return
	}
	d, err := p.Store.GetDefaults(r.Context())
	if err != nil {
		p.fail(w, "get defaults", err)
		return
	}
	writeJSON(w, status, toUserView(u, usage[u.ID], len(devices), d, p.now()))
}

func (p *Panel) handleListUsers(w http.ResponseWriter, r *http.Request) {
	sc := listScope(r, authz.UsersRead)
	list, err := p.Store.ListUsers(r.Context(), sc)
	if err != nil {
		p.fail(w, "list users", err)
		return
	}
	usage, err := p.currentUsage(r.Context())
	if err != nil {
		p.fail(w, "usage by node", err)
		return
	}
	devices, err := p.Store.DeviceCounts(r.Context(), sc)
	if err != nil {
		p.fail(w, "count devices", err)
		return
	}
	d, err := p.Store.GetDefaults(r.Context())
	if err != nil {
		p.fail(w, "get defaults", err)
		return
	}
	out := make([]userView, 0, len(list))
	for _, u := range list {
		out = append(out, toUserView(u, usage[u.ID], devices[u.ID], d, p.now()))
	}
	writeJSON(w, http.StatusOK, out)
}

// userCount is the answer of GET /api/users/count.
type userCount struct {
	Total int `json:"total"`
}

// handleCountUsers answers how many users the caller may read, without
// listing them.
func (p *Panel) handleCountUsers(w http.ResponseWriter, r *http.Request) {
	n, err := p.Store.CountUsers(r.Context(), listScope(r, authz.UsersRead))
	if err != nil {
		p.fail(w, "count users", err)
		return
	}
	writeJSON(w, http.StatusOK, userCount{n})
}

// newKeyPair returns a fresh client key pair: the public half as base64 and
// the private half sealed for storage.
func (p *Panel) newKeyPair() (pubB64 string, privSealed []byte, err error) {
	kp, err := crypto.GenerateKeypair()
	if err != nil {
		return "", nil, err
	}
	sealed, err := Seal(p.Secret, kp.Private)
	if err != nil {
		return "", nil, err
	}
	return base64.StdEncoding.EncodeToString(kp.Public), sealed, nil
}

// userRequest is the body of POST /api/users: a name, the workspace and
// the user's settings.
type userRequest struct {
	Name      string `json:"name"`
	Workspace string `json:"workspace"` // "" = the caller's only workspace, or the default one
	userFields
}

func (p *Panel) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req userRequest
	if !readJSON(w, r, &req) {
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	ws, ok := p.newObjectWorkspace(w, r, req.Workspace, authz.UsersWrite)
	if !ok || !p.checkUserFields(w, r.Context(), ws, req.userFields) {
		return
	}
	u, err := p.createUser(r.Context(), req.Name, ws, req.userFields, "")
	if p.writeOK(w, "create user", err, userNameTaken) {
		auditTarget(r, "user", u.ID, u.Name)
		auditChanges(r, userChanges(store.User{}, u))
		p.writeUser(w, r, http.StatusCreated, u)
	}
}

// createUser stores a new user called name in workspace ws with a fresh key
// pair and the given settings, which the caller has checked. status is
// users.StatusRevoked to create the user revoked, or "" for the status its
// settings give it.
func (p *Panel) createUser(ctx context.Context, name, ws string, f userFields, status users.Status) (store.User, error) {
	pub, sealed, err := p.newKeyPair()
	if err != nil {
		return store.User{}, err
	}
	u := store.User{Name: name, PubkeyB64: pub, PrivkeySealed: sealed, Workspace: ws, Status: status}
	f.apply(&u)
	// Settled as an edit is: a user created past expiry or at quota is not
	// admitted until maintenance runs.
	u.Status = store.SettleStatus(u, p.now())
	return p.Store.CreateUser(ctx, u)
}

// userWrite writes the user the request names. It answers a refusal itself
// and returns the user as written; the user's own route answers with that
// user (see answerUser), the bulk route with the outcome only.
type userWrite func(w http.ResponseWriter, r *http.Request) (store.User, bool)

// answerUser serves write as a route that answers with the user.
func (p *Panel) answerUser(w http.ResponseWriter, r *http.Request, write userWrite) {
	if u, ok := write(w, r); ok {
		p.writeUser(w, r, http.StatusOK, u)
	}
}

// userPatch is the body of PATCH /api/users/{id}: the settings to change
// and the ones to clear.
type userPatch struct {
	Status *users.Status `json:"status"`
	userFields
	ClearQuota       bool `json:"clear_quota"`
	ClearExpiry      bool `json:"clear_expiry"`
	ClearDeviceLimit bool `json:"clear_device_limit"`
	ClearOnHold      bool `json:"clear_on_hold"`
}

// checkStatus returns what is wrong with the patch's status, or "".
func (req userPatch) checkStatus() string {
	if req.Status != nil && *req.Status != users.StatusActive && *req.Status != users.StatusRevoked {
		return `status must be "active" or "revoked"`
	}
	return ""
}

// check returns what is wrong with the patch whatever user it applies to,
// or "". Groups are checked against the user's workspace separately.
func (req userPatch) check() string {
	if code := req.checkStatus(); code != "" {
		return code
	}
	return req.validate()
}

// beyondBilling reports whether the patch changes more than the billing
// fields, which needs users:write.
func (req userPatch) beyondBilling() bool {
	return req.Status != nil || req.Groups != nil || req.DeviceLimit != nil || req.Note != nil ||
		req.Tags != nil || req.ClearDeviceLimit
}

func (p *Panel) handlePatchUser(w http.ResponseWriter, r *http.Request) {
	p.answerUser(w, r, p.patchUser)
}

// patchUser applies the request's userPatch to the user it names.
func (p *Panel) patchUser(w http.ResponseWriter, r *http.Request) (store.User, bool) {
	var req userPatch
	if !readJSON(w, r, &req) {
		return store.User{}, false
	}
	if code := req.checkStatus(); code != "" {
		writeError(w, http.StatusBadRequest, code)
		return store.User{}, false
	}
	// The route admits users:billing.
	if req.beyondBilling() && !can(w, r, authz.UsersWrite) {
		return store.User{}, false
	}
	// The other fields are checked here, with the user's groups.
	ws, _ := objectWorkspace(r.Context())
	if !p.checkUserFields(w, r.Context(), ws, req.userFields) {
		return store.User{}, false
	}
	return p.updateUser(w, r, func(u *store.User) {
		if req.Status != nil {
			u.Status = *req.Status
		}
		if req.ClearQuota {
			u.Quota = nil
		}
		if req.ClearExpiry {
			u.ExpiresAt = nil
		}
		if req.ClearDeviceLimit {
			u.DeviceLimit = nil
		}
		if req.ClearOnHold {
			u.OnHoldDays = nil
		}
		req.apply(u)
	})
}

// updateUser applies edit to the user the request names, in the store's
// transaction, so edit sees the user as stored; it records the change for
// the audit log. edit must replace a slice or pointer it changes rather
// than write through it, since the user before the edit shares them.
func (p *Panel) updateUser(w http.ResponseWriter, r *http.Request, edit func(*store.User)) (store.User, bool) {
	var before store.User
	u, err := p.Store.UpdateUser(r.Context(), objectScope(r), r.PathValue("id"), p.now(), func(u *store.User) error {
		before = *u
		edit(u)
		return nil
	})
	if !p.writeOK(w, "update user", err, userNameTaken) {
		return store.User{}, false
	}
	auditTarget(r, "user", u.ID, u.Name)
	auditChanges(r, userChanges(before, u))
	return u, true
}

func (p *Panel) handleResetUsage(w http.ResponseWriter, r *http.Request) {
	p.answerUser(w, r, p.resetUsage)
}

// resetUsage zeroes a user's traffic and starts a new usage period.
func (p *Panel) resetUsage(w http.ResponseWriter, r *http.Request) (store.User, bool) {
	u, err := p.Store.ResetUsage(r.Context(), objectScope(r), r.PathValue("id"), p.now())
	if !p.storeOK(w, "reset usage", err) {
		return store.User{}, false
	}
	auditTarget(r, "user", u.ID, u.Name)
	return u, true
}

func (p *Panel) handleResetKey(w http.ResponseWriter, r *http.Request) {
	pub, sealed, err := p.newKeyPair()
	if err != nil {
		p.fail(w, "generate user key", err)
		return
	}
	u, err := p.Store.UpdateUser(r.Context(), objectScope(r), r.PathValue("id"), p.now(), func(u *store.User) error {
		u.PubkeyB64, u.PrivkeySealed = pub, sealed
		return nil
	})
	if !p.storeOK(w, "reset user key", err) {
		return
	}
	auditTarget(r, "user", u.ID, u.Name)
	p.writeUser(w, r, http.StatusOK, u)
}

func (p *Panel) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if u, err := p.Store.GetUser(r.Context(), objectScope(r), id); err == nil {
		auditTarget(r, "user", id, u.Name)
	}
	if p.storeOK(w, "delete user", p.Store.DeleteUser(r.Context(), objectScope(r), id)) {
		w.WriteHeader(http.StatusNoContent)
	}
}
