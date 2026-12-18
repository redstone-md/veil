package notify

import (
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/redstone-md/veil/core/internal/forward"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Channel limits.
const (
	MaxChannelName = 64
	MaxURL         = 2048
	MaxChats       = 10
)

// Validation errors of a channel's settings. Each one's text is the error
// code the API answers.
var (
	ErrBadName     = errors.New("bad_channel_name")
	ErrBadURL      = errors.New("bad_webhook_url")
	ErrInsecureURL = errors.New("webhook_url_not_https")
	ErrPrivateURL  = errors.New("webhook_url_private")
	ErrBadChats    = errors.New("bad_chat_ids")
	ErrBadToken    = errors.New("bad_bot_token")
	ErrBadEvents   = errors.New("bad_events")
	ErrBadLanguage = errors.New("bad_language")
)

var (
	// A bot token is the bot's numeric ID, a colon and a 35-character key;
	// the key's length is not fixed by the Bot API, so any length from 30
	// is taken.
	botToken = regexp.MustCompile(`^\d{1,20}:[A-Za-z0-9_-]{30,64}$`)
	// A chat is a numeric ID (negative for groups and channels) or a
	// public channel's @username.
	chatID = regexp.MustCompile(`^(-?\d{1,20}|@[A-Za-z][A-Za-z0-9_]{4,31})$`)
)

// Check validates a channel's settings other than its secret, trimming
// its name; a channel without a language writes English.
func Check(c *store.Channel) error {
	if c.Name = strings.TrimSpace(c.Name); c.Name == "" || utf8.RuneCountInString(c.Name) > MaxChannelName {
		return ErrBadName
	}
	if c.Language == "" {
		c.Language = English
	}
	if !ValidLanguage(c.Language) {
		return ErrBadLanguage
	}
	if err := CheckEvents(c.Events); err != nil {
		return err
	}
	switch c.Kind {
	case store.ChannelWebhook:
		return CheckURL(c.URL, c.AllowPrivate)
	case store.ChannelTelegram:
		return CheckChats(c.ChatIDs)
	}
	return ErrBadURL
}

// CheckURL validates a webhook URL. It must be absolute https, or http as
// well when the channel may reach private networks; an IP literal outside
// the public internet is refused unless allowed. A name is checked when
// it is dialed.
func CheckURL(raw string, allowPrivate bool) error {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > MaxURL || u.Host == "" || u.Hostname() == "" || u.User != nil {
		return ErrBadURL
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && allowPrivate:
	case u.Scheme == "http":
		return ErrInsecureURL
	default:
		return ErrBadURL
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !allowPrivate && !forward.IsPublic(ip) {
		return ErrPrivateURL
	}
	if strings.EqualFold(u.Hostname(), "localhost") && !allowPrivate {
		return ErrPrivateURL
	}
	return nil
}

// CheckChats validates a Telegram channel's chats: one to MaxChats, each
// a chat ID or @username, without repeats.
func CheckChats(chats []string) error {
	if len(chats) == 0 || len(chats) > MaxChats {
		return ErrBadChats
	}
	seen := map[string]bool{}
	for _, c := range chats {
		if !chatID.MatchString(c) || seen[c] {
			return ErrBadChats
		}
		seen[c] = true
	}
	return nil
}

// CheckToken validates a Telegram bot token's form.
func CheckToken(token string) error {
	if !botToken.MatchString(token) {
		return ErrBadToken
	}
	return nil
}

// CheckEvents validates an event filter: known types without repeats; none
// means every event.
func CheckEvents(events []string) error {
	seen := map[string]bool{}
	for _, e := range events {
		if !KnownType(e) || seen[e] {
			return ErrBadEvents
		}
		seen[e] = true
	}
	return nil
}
