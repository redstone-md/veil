package panel

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"time"

	"github.com/redstone-md/veil/core/internal/crypto"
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
	UsageByNode []store.NodeBytes `json:"usage_by_node"`
	Groups      []string          `json:"groups"`
	DeviceLimit *int              `json:"device_limit"` // null = the panel default
	Devices     int               `json:"devices"`
}

func unixPtr(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	s := t.Unix()
	return &s
}

func toUserView(u store.User, usage []store.NodeBytes, devices int) userView {
	if usage == nil {
		usage = []store.NodeBytes{}
	}
	if u.Groups == nil {
		u.Groups = []string{}
	}
	return userView{
		ID: u.ID, Name: u.Name, CreatedAt: u.CreatedAt.Unix(), ExpiresAt: unixPtr(u.ExpiresAt),
		QuotaBytes: u.Quota, UsedBytes: u.Used, LastSeen: unixPtr(u.LastSeen),
		Status: u.Status, UsageByNode: usage, Groups: u.Groups, DeviceLimit: u.DeviceLimit, Devices: devices,
	}
}

// currentUsage is this month's per-node usage, keyed by user.
func (p *Panel) currentUsage(ctx context.Context) (map[string][]store.NodeBytes, error) {
	return p.Store.UsageByNode(ctx, p.now().UTC().Format("2006-01"))
}

// writeUser answers with u and its per-node usage.
func (p *Panel) writeUser(w http.ResponseWriter, r *http.Request, status int, u store.User) {
	usage, err := p.currentUsage(r.Context())
	if err != nil {
		p.fail(w, "usage by node", err)
		return
	}
	devices, err := p.Store.ListDevices(r.Context(), u.ID)
	if err != nil {
		p.fail(w, "list devices", err)
		return
	}
	writeJSON(w, status, toUserView(u, usage[u.ID], len(devices)))
}

func (p *Panel) handleListUsers(w http.ResponseWriter, r *http.Request) {
	list, err := p.Store.ListUsers(r.Context())
	if err != nil {
		p.fail(w, "list users", err)
		return
	}
	usage, err := p.currentUsage(r.Context())
	if err != nil {
		p.fail(w, "usage by node", err)
		return
	}
	out := make([]userView, 0, len(list))
	for _, u := range list {
		devices, err := p.Store.ListDevices(r.Context(), u.ID)
		if err != nil {
			p.fail(w, "list devices", err)
			return
		}
		out = append(out, toUserView(u, usage[u.ID], len(devices)))
	}
	writeJSON(w, http.StatusOK, out)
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

func validQuota(q *int64) bool { return q == nil || *q >= 0 }

func (p *Panel) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string   `json:"name"`
		QuotaBytes  *int64   `json:"quota_bytes"`
		ExpiresAt   *int64   `json:"expires_at"`
		Groups      []string `json:"groups"`
		DeviceLimit *int     `json:"device_limit"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if !validQuota(req.QuotaBytes) {
		writeError(w, http.StatusBadRequest, "quota_bytes cannot be negative")
		return
	}
	if !p.checkGroupsAndLimit(w, r.Context(), req.Groups, req.DeviceLimit) {
		return
	}
	pub, sealed, err := p.newKeyPair()
	if err != nil {
		p.fail(w, "generate user key", err)
		return
	}
	u := store.User{Name: req.Name, PubkeyB64: pub, PrivkeySealed: sealed, Quota: req.QuotaBytes, Groups: req.Groups, DeviceLimit: req.DeviceLimit}
	if req.ExpiresAt != nil {
		t := time.Unix(*req.ExpiresAt, 0)
		u.ExpiresAt = &t
	}
	// Settled as an edit is: a user created past expiry or at quota is not
	// admitted until maintenance runs.
	u.Status = store.SettleStatus(u, p.now())
	u, err = p.Store.CreateUser(r.Context(), u)
	if errors.Is(err, store.ErrDuplicateName) {
		writeError(w, http.StatusConflict, "a user with this name already exists")
		return
	}
	if err != nil {
		p.fail(w, "create user", err)
		return
	}
	p.writeUser(w, r, http.StatusCreated, u)
}

func (p *Panel) handlePatchUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status      *users.Status `json:"status"`
		QuotaBytes  *int64        `json:"quota_bytes"`
		ClearQuota  bool          `json:"clear_quota"`
		ExpiresAt   *int64        `json:"expires_at"`
		ClearExpiry bool          `json:"clear_expiry"`

		Groups           []string `json:"groups"`
		DeviceLimit      *int     `json:"device_limit"`
		ClearDeviceLimit bool     `json:"clear_device_limit"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Status != nil && *req.Status != users.StatusActive && *req.Status != users.StatusRevoked {
		writeError(w, http.StatusBadRequest, `status must be "active" or "revoked"`)
		return
	}
	if !validQuota(req.QuotaBytes) {
		writeError(w, http.StatusBadRequest, "quota_bytes cannot be negative")
		return
	}
	if !p.checkGroupsAndLimit(w, r.Context(), req.Groups, req.DeviceLimit) {
		return
	}
	u, err := p.Store.UpdateUser(r.Context(), r.PathValue("id"), p.now(), func(u *store.User) error {
		if req.Status != nil {
			u.Status = *req.Status
		}
		if req.Groups != nil {
			u.Groups = req.Groups
		}
		switch {
		case req.ClearQuota:
			u.Quota = nil
		case req.QuotaBytes != nil:
			u.Quota = req.QuotaBytes
		}
		switch {
		case req.ClearExpiry:
			u.ExpiresAt = nil
		case req.ExpiresAt != nil:
			t := time.Unix(*req.ExpiresAt, 0)
			u.ExpiresAt = &t
		}
		switch {
		case req.ClearDeviceLimit:
			u.DeviceLimit = nil
		case req.DeviceLimit != nil:
			u.DeviceLimit = req.DeviceLimit
		}
		return nil
	})
	if !p.storeOK(w, "update user", err) {
		return
	}
	p.writeUser(w, r, http.StatusOK, u)
}

func (p *Panel) handleResetKey(w http.ResponseWriter, r *http.Request) {
	pub, sealed, err := p.newKeyPair()
	if err != nil {
		p.fail(w, "generate user key", err)
		return
	}
	u, err := p.Store.UpdateUser(r.Context(), r.PathValue("id"), p.now(), func(u *store.User) error {
		u.PubkeyB64, u.PrivkeySealed = pub, sealed
		return nil
	})
	if !p.storeOK(w, "reset user key", err) {
		return
	}
	p.writeUser(w, r, http.StatusOK, u)
}

func (p *Panel) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	if p.storeOK(w, "delete user", p.Store.DeleteUser(r.Context(), r.PathValue("id"))) {
		w.WriteHeader(http.StatusNoContent)
	}
}
