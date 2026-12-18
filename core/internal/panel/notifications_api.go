package panel

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/notify"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Error codes of the notification endpoints, besides those of
// notify.Check.
const (
	errBadChannelKind  = "bad_channel_kind"
	errOwnerOnly       = "owner_only"
	errNoSecret        = "channel_has_no_secret"
	errBadNotifyConfig = "bad_notification_setting"
)

// attemptView is one delivery attempt.
type attemptView struct {
	At         int64  `json:"at"`
	EventID    string `json:"event_id"`
	EventType  string `json:"event_type"`
	Target     string `json:"target,omitempty"`
	OK         bool   `json:"ok"`
	StatusCode int    `json:"status_code,omitempty"`
	Error      string `json:"error,omitempty"`
	DurationMS int64  `json:"duration_ms"`
}

func toAttemptView(a store.Attempt) attemptView {
	return attemptView{
		At: a.At.Unix(), EventID: a.EventID, EventType: a.EventType, Target: a.Target, OK: a.OK(),
		StatusCode: a.StatusCode, Error: a.Error, DurationMS: a.Duration.Milliseconds(),
	}
}

// channelView is a notification channel. Secret is set only in the answer
// that created or rotated a webhook's signing secret; a bot token is never
// answered.
type channelView struct {
	ID           string            `json:"id"`
	Kind         store.ChannelKind `json:"kind"`
	Name         string            `json:"name"`
	URL          string            `json:"url,omitempty"`
	ChatIDs      []string          `json:"chat_ids,omitempty"`
	AllowPrivate bool              `json:"allow_private"`
	Events       []string          `json:"events"` // empty = every event
	Enabled      bool              `json:"enabled"`
	Language     string            `json:"language"` // of Telegram messages
	CreatedAt    int64             `json:"created_at"`
	Last         *attemptView      `json:"last,omitempty"`
	Secret       string            `json:"secret,omitempty"`
	Workspace    string            `json:"workspace,omitempty"` // absent: every event of the panel
}

func toChannelView(c store.Channel) channelView {
	v := channelView{
		ID: c.ID, Kind: c.Kind, Name: c.Name, URL: c.URL, ChatIDs: c.ChatIDs, AllowPrivate: c.AllowPrivate,
		Events: c.Events, Enabled: c.Enabled, Language: c.Language, CreatedAt: c.CreatedAt.Unix(), Workspace: c.Workspace,
	}
	if v.Events == nil {
		v.Events = []string{}
	}
	if c.Last != nil {
		last := toAttemptView(*c.Last)
		v.Last = &last
	}
	return v
}

// channelBody creates (all fields) or edits (the fields present) a channel.
// BotToken sets a Telegram channel's bot token.
type channelBody struct {
	Kind         store.ChannelKind `json:"kind"`
	Name         *string           `json:"name"`
	URL          *string           `json:"url"`
	ChatIDs      *[]string         `json:"chat_ids"`
	AllowPrivate *bool             `json:"allow_private"`
	Events       *[]string         `json:"events"`
	Enabled      *bool             `json:"enabled"`
	BotToken     *string           `json:"bot_token"`
	Language     *string           `json:"language"`
	// Workspace, on create, limits the channel to the events of one
	// workspace's users; a workspace admin's channels always have one.
	Workspace string `json:"workspace"`
}

// apply copies the body's fields onto c and records what changed.
func (b channelBody) apply(c *store.Channel, ch changes) {
	set := func(field string, dst *string, src *string) {
		if src != nil {
			ch.add(field, *dst, strings.TrimSpace(*src))
			*dst = strings.TrimSpace(*src)
		}
	}
	set("name", &c.Name, b.Name)
	set("language", &c.Language, b.Language)
	if b.URL != nil {
		u := strings.TrimSpace(*b.URL)
		if u != c.URL {
			ch["url"] = change{webhookOrigin(c.URL), webhookOrigin(u)}
		}
		c.URL = u
	}
	if b.ChatIDs != nil {
		ch.add("chat_ids", c.ChatIDs, *b.ChatIDs)
		c.ChatIDs = *b.ChatIDs
	}
	if b.Events != nil {
		ch.add("events", c.Events, *b.Events)
		c.Events = *b.Events
	}
	if b.AllowPrivate != nil {
		ch.add("allow_private", c.AllowPrivate, *b.AllowPrivate)
		c.AllowPrivate = *b.AllowPrivate
	}
	if b.Enabled != nil {
		ch.add("enabled", c.Enabled, *b.Enabled)
		c.Enabled = *b.Enabled
	}
}

// webhookOrigin is the scheme and host of a webhook URL, as the audit log
// records it: chat services put the webhook's token in the path or query,
// and audit:read can be given to API tokens. A URL that does not parse is
// "".
func webhookOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// ownerGuard reports whether the caller may make the change from before to
// after: only an owner may let a webhook reach private networks, or point
// one that may at another address.
func ownerGuard(r *http.Request, before, after store.Channel) bool {
	if principalFrom(r.Context()).Role == authz.RoleOwner {
		return true
	}
	return after.AllowPrivate == before.AllowPrivate && (!after.AllowPrivate || after.URL == before.URL)
}

// writeChannelError answers err: 400 with its code for a validation error,
// else as storeOK does.
func (p *Panel) writeChannelError(w http.ResponseWriter, op string, err error) {
	for _, e := range []error{notify.ErrBadName, notify.ErrBadURL, notify.ErrInsecureURL, notify.ErrPrivateURL,
		notify.ErrBadChats, notify.ErrBadToken, notify.ErrBadEvents, notify.ErrBadLanguage} {
		if errors.Is(err, e) {
			writeError(w, http.StatusBadRequest, e.Error())
			return
		}
	}
	p.storeOK(w, op, err)
}

func (p *Panel) handleListChannels(w http.ResponseWriter, r *http.Request) {
	list, err := p.Store.ListChannels(r.Context(), listScope(r, authz.NotificationsManage))
	if err != nil {
		p.fail(w, "list channels", err)
		return
	}
	out := make([]channelView, 0, len(list))
	for _, c := range list {
		out = append(out, toChannelView(c))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCreateChannel adds a webhook, answering its signing secret once,
// or a Telegram channel with its bot token.
func (p *Panel) handleCreateChannel(w http.ResponseWriter, r *http.Request) {
	var req channelBody
	if !readJSON(w, r, &req) {
		return
	}
	if !req.Kind.Valid() {
		writeError(w, http.StatusBadRequest, errBadChannelKind)
		return
	}
	c := store.Channel{Kind: req.Kind, Enabled: true}
	if req.Workspace != "" || principalFrom(r.Context()).scoped() {
		ws, ok := p.newObjectWorkspace(w, r, req.Workspace, authz.NotificationsManage)
		if !ok {
			return
		}
		c.Workspace = ws
	}
	req.apply(&c, changes{})
	if err := notify.Check(&c); err != nil {
		p.writeChannelError(w, "create channel", err)
		return
	}
	if !ownerGuard(r, store.Channel{}, c) {
		writeError(w, http.StatusForbidden, errOwnerOnly)
		return
	}
	secret, err := p.channelSecret(req.Kind, req.BotToken)
	if err != nil {
		p.writeChannelError(w, "create channel", err)
		return
	}
	if c.SecretSealed, err = Seal(p.Secret, []byte(secret)); err != nil {
		p.fail(w, "seal channel secret", err)
		return
	}
	c, err = p.Store.CreateChannel(r.Context(), c, p.now())
	if err != nil {
		p.fail(w, "create channel", err)
		return
	}
	auditTarget(r, "channel", c.ID, c.Name)
	auditDetail(r, "kind", c.Kind)
	v := toChannelView(c)
	if c.Kind == store.ChannelWebhook {
		v.Secret = secret
	}
	writeJSON(w, http.StatusCreated, v)
}

// channelSecret is a new webhook's generated signing secret, or the given
// bot token of a Telegram channel.
func (p *Panel) channelSecret(kind store.ChannelKind, token *string) (string, error) {
	if kind == store.ChannelWebhook {
		return notify.NewSecret()
	}
	if token == nil {
		return "", notify.ErrBadToken
	}
	return strings.TrimSpace(*token), notify.CheckToken(strings.TrimSpace(*token))
}

func (p *Panel) handlePatchChannel(w http.ResponseWriter, r *http.Request) {
	var req channelBody
	if !readJSON(w, r, &req) {
		return
	}
	ch := changes{}
	var sealed []byte
	if req.BotToken != nil {
		token := strings.TrimSpace(*req.BotToken)
		if err := notify.CheckToken(token); err != nil {
			p.writeChannelError(w, "update channel", err)
			return
		}
		var err error
		if sealed, err = Seal(p.Secret, []byte(token)); err != nil {
			p.fail(w, "seal bot token", err)
			return
		}
	}
	errNotOwner := errors.New(errOwnerOnly)
	c, err := p.Store.UpdateChannel(r.Context(), r.PathValue("id"), func(c *store.Channel) error {
		before := *c
		req.apply(c, ch)
		if err := notify.Check(c); err != nil {
			return err
		}
		if !ownerGuard(r, before, *c) {
			return errNotOwner
		}
		if sealed != nil {
			if c.Kind != store.ChannelTelegram {
				return notify.ErrBadToken
			}
			c.SecretSealed = sealed
			ch["bot_token"] = true
		}
		return nil
	})
	if errors.Is(err, errNotOwner) {
		writeError(w, http.StatusForbidden, errOwnerOnly)
		return
	}
	if err != nil {
		p.writeChannelError(w, "update channel", err)
		return
	}
	auditTarget(r, "channel", c.ID, c.Name)
	auditChanges(r, ch)
	writeJSON(w, http.StatusOK, toChannelView(c))
}

func (p *Panel) handleDeleteChannel(w http.ResponseWriter, r *http.Request) {
	c, err := p.Store.GetChannel(r.Context(), r.PathValue("id"))
	if !p.storeOK(w, "get channel", err) {
		return
	}
	if !p.storeOK(w, "delete channel", p.Store.DeleteChannel(r.Context(), c.ID)) {
		return
	}
	auditTarget(r, "channel", c.ID, c.Name)
	w.WriteHeader(http.StatusNoContent)
}
