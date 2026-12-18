package panel

import (
	"errors"
	"net/http"

	"github.com/redstone-md/veil/core/internal/panel/notify"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// attemptsShown is how many delivery attempts the log endpoint answers.
const attemptsShown = 50

// handleRotateSecret gives a webhook a new signing secret, answered once.
// The old one stops working at once.
func (p *Panel) handleRotateSecret(w http.ResponseWriter, r *http.Request) {
	secret, err := notify.NewSecret()
	if err != nil {
		p.fail(w, "generate secret", err)
		return
	}
	sealed, err := Seal(p.Secret, []byte(secret))
	if err != nil {
		p.fail(w, "seal secret", err)
		return
	}
	errTelegram := errors.New(errNoSecret)
	c, err := p.Store.UpdateChannel(r.Context(), r.PathValue("id"), func(c *store.Channel) error {
		if c.Kind != store.ChannelWebhook {
			return errTelegram
		}
		c.SecretSealed = sealed
		return nil
	})
	if errors.Is(err, errTelegram) {
		writeError(w, http.StatusBadRequest, errNoSecret)
		return
	}
	if !p.storeOK(w, "rotate secret", err) {
		return
	}
	auditTarget(r, "channel", c.ID, c.Name)
	v := toChannelView(c)
	v.Secret = secret
	writeJSON(w, http.StatusOK, v)
}

// handleTestChannel sends a test event to the channel at once, enabled or
// not, and answers how each target took it.
func (p *Panel) handleTestChannel(w http.ResponseWriter, r *http.Request) {
	c, err := p.Store.GetChannel(r.Context(), r.PathValue("id"))
	if !p.storeOK(w, "get channel", err) {
		return
	}
	attempts, err := p.notifications().Test(r.Context(), c)
	if err != nil {
		p.fail(w, "test channel", err)
		return
	}
	out := make([]attemptView, 0, len(attempts))
	for _, a := range attempts {
		out = append(out, toAttemptView(a))
	}
	auditTarget(r, "channel", c.ID, c.Name)
	writeJSON(w, http.StatusOK, testAttempts{out})
}

// testAttempts is the answer of a channel's test: its delivery attempts.
type testAttempts struct {
	Attempts []attemptView `json:"attempts" nullable:"false"`
}

// handleListAttempts answers a channel's latest delivery attempts.
func (p *Panel) handleListAttempts(w http.ResponseWriter, r *http.Request) {
	list, err := p.Store.ListAttempts(r.Context(), r.PathValue("id"), attemptsShown)
	if !p.storeOK(w, "list attempts", err) {
		return
	}
	out := make([]attemptView, 0, len(list))
	for _, a := range list {
		out = append(out, toAttemptView(a))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleEventTypes lists the events a channel can subscribe to.
func (p *Panel) handleEventTypes(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, notify.Types)
}

// notifySettingsBody is GET and PUT /api/notifications/settings. On PUT a
// zero field keeps its value.
type notifySettingsBody struct {
	ExpiryDays     int `json:"expiry_warning_days"`
	QuotaPercent   int `json:"quota_warning_percent"`
	OfflineMinutes int `json:"node_offline_minutes"`
}

func (p *Panel) handleGetNotifySettings(w http.ResponseWriter, r *http.Request) {
	n, err := p.Store.GetNotifySettings(r.Context())
	if err != nil {
		p.fail(w, "read notification settings", err)
		return
	}
	writeJSON(w, http.StatusOK, notifySettingsBody(n))
}

func (p *Panel) handlePutNotifySettings(w http.ResponseWriter, r *http.Request) {
	var req notifySettingsBody
	if !readJSON(w, r, &req) {
		return
	}
	before, err := p.Store.GetNotifySettings(r.Context())
	if err != nil {
		p.fail(w, "read notification settings", err)
		return
	}
	err = p.Store.SetNotifySettings(r.Context(), store.NotifySettings(req))
	if errors.Is(err, store.ErrBadNotifySetting) {
		writeError(w, http.StatusBadRequest, errBadNotifyConfig)
		return
	}
	if err != nil {
		p.fail(w, "set notification settings", err)
		return
	}
	after, err := p.Store.GetNotifySettings(r.Context())
	if err != nil {
		p.fail(w, "read notification settings", err)
		return
	}
	c := changes{}
	c.add("expiry_warning_days", before.ExpiryDays, after.ExpiryDays)
	c.add("quota_warning_percent", before.QuotaPercent, after.QuotaPercent)
	c.add("node_offline_minutes", before.OfflineMinutes, after.OfflineMinutes)
	auditChanges(r, c)
	writeJSON(w, http.StatusOK, notifySettingsBody(after))
}
