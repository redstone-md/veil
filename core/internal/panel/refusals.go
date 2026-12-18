package panel

import (
	"errors"
	"net/http"
	"slices"

	"github.com/redstone-md/veil/core/internal/panel/notify"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// refusal is how the API answers an error that refuses a write for a
// reason the caller can act on: a status, and the error code the console
// turns into a message.
type refusal struct {
	err    error
	status int
	code   string
}

// refusals answers the errors the store and the notification checks
// refuse writes with, and a link's missing key. A taken name is worded per
// kind of thing, so each write passes its own refusal for
// store.ErrDuplicateName.
var refusals = []refusal{
	// Invalid settings.
	{store.ErrBadNote, http.StatusBadRequest, errBadNote},
	{store.ErrBadTags, http.StatusBadRequest, errBadTags},
	{store.ErrBadStrategy, http.StatusBadRequest, errBadStrategy},
	{store.ErrBadHold, http.StatusBadRequest, errBadHold},
	{store.ErrBadLimit, http.StatusBadRequest, errBadLimit},
	{store.ErrBadRetention, http.StatusBadRequest, errBadRetention},
	{store.ErrBadQuota, http.StatusBadRequest, errBadQuotaValue},

	// Workspace quotas and boundaries (ADR-0009).
	{store.ErrQuotaUsers, http.StatusConflict, errQuotaUsers},
	{store.ErrQuotaTraffic, http.StatusConflict, errQuotaTraffic},
	{store.ErrQuotaGroups, http.StatusConflict, errQuotaGroups},
	{store.ErrQuotaDevices, http.StatusBadRequest, errQuotaDevices},
	{store.ErrGroupWorkspace, http.StatusBadRequest, errUnknownGroup},
	{store.ErrNoWorkspaceGroup, http.StatusBadRequest, errGroupRequired},
	{store.ErrUnknownWorkspace, http.StatusBadRequest, errUnknownWorkspace},

	// Deletions the store refuses.
	{store.ErrWorkspaceNotEmpty, http.StatusConflict, errWorkspaceNotEmpty},
	{store.ErrDefaultWorkspace, http.StatusConflict, errDefaultWorkspace},
	{store.ErrGroupNotEmpty, http.StatusConflict, errGroupNotEmpty},
	{store.ErrDefaultGroup, http.StatusConflict, errDefaultGroup},

	// A link of a user whose key the panel lacks.
	{errNoKey, http.StatusConflict, errNoPrivateKey},

	// Notification channels: each error's text is its code.
	notifyRefusal(notify.ErrBadName),
	notifyRefusal(notify.ErrBadURL),
	notifyRefusal(notify.ErrInsecureURL),
	notifyRefusal(notify.ErrPrivateURL),
	notifyRefusal(notify.ErrBadChats),
	notifyRefusal(notify.ErrBadToken),
	notifyRefusal(notify.ErrBadEvents),
	notifyRefusal(notify.ErrBadLanguage),
}

func notifyRefusal(err error) refusal { return refusal{err, http.StatusBadRequest, err.Error()} }

// Codes of an item a bulk write could not apply, where the single write
// answers without one: an unknown ID (an empty 404), or a failure of the
// panel's own (500), which is logged.
const (
	errNotFound = "not_found"
	errInternal = "internal_error"
)

// refusalOf finds the answer to err among own, then refusals.
func refusalOf(err error, own ...refusal) (refusal, bool) {
	if err == nil {
		return refusal{}, false
	}
	for _, r := range slices.Concat(own, refusals) {
		if errors.Is(err, r.err) {
			return r, true
		}
	}
	return refusal{}, false
}

// writeOK reports whether a write, or a link, succeeded; otherwise it has
// answered: a refusal's status and code, looking in own first, else as
// storeOK does.
func (p *Panel) writeOK(w http.ResponseWriter, op string, err error, own ...refusal) bool {
	if r, ok := refusalOf(err, own...); ok {
		writeError(w, r.status, r.code)
		return false
	}
	return p.storeOK(w, op, err)
}
