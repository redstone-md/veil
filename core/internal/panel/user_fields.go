package panel

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Error codes for user settings the store refuses; the console maps them to
// messages.
const (
	errBadQuota    = "bad_quota"
	errBadNote     = "bad_note"
	errBadTags     = "bad_tags"
	errBadStrategy = "bad_reset_strategy"
	errBadHold     = "bad_on_hold"
	errHoldExpiry  = "on_hold_with_expiry"
)

// userFields are the user settings that creating, editing and importing a
// user share. A nil field leaves the setting as it is (or at its default on
// create); Tags given as an empty list clears them.
type userFields struct {
	QuotaBytes    *int64               `json:"quota_bytes"`
	ExpiresAt     *int64               `json:"expires_at"`
	Groups        []string             `json:"groups"`
	DeviceLimit   *int                 `json:"device_limit"`
	Note          *string              `json:"note"`
	Tags          []string             `json:"tags"`
	ResetStrategy *store.ResetStrategy `json:"reset_strategy"`
	OnHoldDays    *int                 `json:"on_hold_days"`
}

// apply writes the given fields onto u. An expiry ends a hold and a hold
// clears the expiry: the two are alternatives.
func (f userFields) apply(u *store.User) {
	if f.QuotaBytes != nil {
		u.Quota = f.QuotaBytes
	}
	if f.ExpiresAt != nil {
		t := time.Unix(*f.ExpiresAt, 0)
		u.ExpiresAt, u.OnHoldDays = &t, nil
	}
	if f.Groups != nil {
		u.Groups = f.Groups
	}
	if f.DeviceLimit != nil {
		u.DeviceLimit = f.DeviceLimit
	}
	if f.Note != nil {
		u.Note = *f.Note
	}
	if f.Tags != nil {
		u.Tags = f.Tags
	}
	if f.ResetStrategy != nil {
		u.ResetStrategy = *f.ResetStrategy
	}
	if f.OnHoldDays != nil {
		u.OnHoldDays, u.ExpiresAt = f.OnHoldDays, nil
	}
}

// validate returns the error code of the first invalid field, or "". Groups
// are checked against the store separately.
func (f userFields) validate() string {
	probe := store.User{ResetStrategy: store.ResetMonth}
	f.Groups = nil
	f.apply(&probe)
	switch {
	case f.QuotaBytes != nil && *f.QuotaBytes < 0:
		return errBadQuota
	case f.ExpiresAt != nil && f.OnHoldDays != nil:
		return errHoldExpiry
	}
	return metaErrCode(store.CheckMeta(&probe))
}

// metaErrCode maps the store's validation errors to API error codes; any
// other error, nil included, gives "".
func metaErrCode(err error) string {
	switch {
	case errors.Is(err, store.ErrBadNote):
		return errBadNote
	case errors.Is(err, store.ErrBadTags):
		return errBadTags
	case errors.Is(err, store.ErrBadStrategy):
		return errBadStrategy
	case errors.Is(err, store.ErrBadHold):
		return errBadHold
	case errors.Is(err, store.ErrBadLimit):
		return errBadLimit
	}
	return ""
}

// checkUserFields answers 400 and returns false when f is invalid or names
// a group that is not in workspace ws, the user's. A user whose workspace
// is unknown yet (an edit of a missing user) is checked against no groups.
func (p *Panel) checkUserFields(w http.ResponseWriter, ctx context.Context, ws string, f userFields) bool {
	if code := f.validate(); code != "" {
		writeError(w, http.StatusBadRequest, code)
		return false
	}
	return p.checkGroupsAndLimit(w, ctx, store.InWorkspaces(ws), f.Groups, f.DeviceLimit)
}

// userWriteOK reports whether a user write succeeded; otherwise it has
// answered: 409 for a taken name or a workspace quota reached, 400 for
// invalid settings, 404 for an unknown user, 500 for anything else.
func (p *Panel) userWriteOK(w http.ResponseWriter, op string, err error) bool {
	if errors.Is(err, store.ErrDuplicateName) {
		writeError(w, http.StatusConflict, "a user with this name already exists")
		return false
	}
	if code, status := quotaErrCode(err); code != "" {
		writeError(w, status, code)
		return false
	}
	if code := metaErrCode(err); code != "" {
		writeError(w, http.StatusBadRequest, code)
		return false
	}
	return p.storeOK(w, op, err)
}

// userChanges lists the settings that differ between two versions of a
// user, for the audit log. The note is long free text, so only the fact
// that it changed is kept; the keys never appear.
func userChanges(before, after store.User) changes {
	c := changes{}
	c.add("name", before.Name, after.Name)
	c.add("status", before.Status, after.Status)
	c.add("quota_bytes", before.Quota, after.Quota)
	c.add("expires_at", unixPtr(before.ExpiresAt), unixPtr(after.ExpiresAt))
	c.add("groups", before.Groups, after.Groups)
	c.add("device_limit", before.DeviceLimit, after.DeviceLimit)
	c.add("tags", before.Tags, after.Tags)
	c.add("reset_strategy", before.ResetStrategy, after.ResetStrategy)
	c.add("on_hold_days", before.OnHoldDays, after.OnHoldDays)
	c.fieldOnly("note", before.Note, after.Note)
	return c
}
