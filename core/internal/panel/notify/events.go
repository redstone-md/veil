// Package notify turns what happens on the panel into events and delivers
// them to webhooks and Telegram chats. Events come from the audit log
// (a user created, a node joined) and from conditions the panel checks on
// its own (a user about to expire, a node that stopped polling). Each event
// goes into a persistent outbox with one delivery per destination, which a
// dispatcher sends and retries with backoff.
package notify

import (
	"encoding/json"
	"time"

	"github.com/redstone-md/veil/core/internal/users"
)

// PayloadVersion is the version of the JSON body webhooks receive. It
// changes only when a field is removed or changes meaning.
const PayloadVersion = 1

// The event types. Each one's data is the struct named next to it.
const (
	UserCreated      = "user.created"       // UserData
	UserDeleted      = "user.deleted"       // UserData with id and name only
	UserExpired      = "user.expired"       // UserData
	UserExpiring     = "user.expiring"      // ExpiringData
	UserQuotaReached = "user.quota_reached" // UserData
	UserQuotaWarning = "user.quota_warning" // QuotaWarningData
	UserHoldEnded    = "user.hold_ended"    // UserData
	NodeJoined       = "node.joined"        // NodeData
	NodeOffline      = "node.offline"       // NodeData
	NodeOnline       = "node.online"        // NodeData
	NodeOutdated     = "node.outdated"      // OutdatedData
	NodeActionFailed = "node.action_failed" // ActionFailedData
	// NodeTrafficAlert and NodeTrafficCapReached carry TrafficData,
	// NodeRenewalDue RenewalData.
	NodeTrafficAlert      = "node.traffic_alert"
	NodeTrafficCapReached = "node.traffic_cap_reached"
	NodeRenewalDue        = "node.renewal_due"
	LoginFailed           = "admin.login_failed" // LoginFailedData
	BackupFailed          = "backup.failed"      // BackupFailedData
	// Test is sent by "Send test" and is not in Types: a channel cannot
	// filter it out.
	Test = "test" // TestData
)

// EventType describes one event type for the console.
type EventType struct {
	Type   string `json:"type"`
	Domain string `json:"domain"` // user, node, admin or panel
}

// Types lists every event a channel can subscribe to, grouped by domain in
// the order the console shows them.
var Types = []EventType{
	{UserCreated, "user"}, {UserDeleted, "user"}, {UserExpiring, "user"}, {UserExpired, "user"},
	{UserQuotaWarning, "user"}, {UserQuotaReached, "user"}, {UserHoldEnded, "user"},
	{NodeJoined, "node"}, {NodeOffline, "node"}, {NodeOnline, "node"}, {NodeOutdated, "node"}, {NodeActionFailed, "node"},
	{NodeTrafficAlert, "node"}, {NodeTrafficCapReached, "node"}, {NodeRenewalDue, "node"},
	{LoginFailed, "admin"},
	{BackupFailed, "panel"},
}

// KnownType reports whether t is an event type a channel can subscribe to.
func KnownType(t string) bool {
	for _, et := range Types {
		if et.Type == t {
			return true
		}
	}
	return false
}

// Event is the JSON body of every delivery.
type Event struct {
	Version   int       `json:"version"`
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	CreatedAt time.Time `json:"created_at"`
	Data      any       `json:"data"`
}

// newEvent returns an event of typ with a fresh ID, created at at.
func newEvent(typ string, at time.Time, data any) (Event, error) {
	id, err := users.NewID()
	if err != nil {
		return Event{}, err
	}
	return Event{Version: PayloadVersion, ID: id, Type: typ, CreatedAt: at.UTC().Truncate(time.Second), Data: data}, nil
}

// encode returns the event's JSON body.
func (e Event) encode() ([]byte, error) { return json.Marshal(e) }

// UserData describes a user. A deleted user has only ID and name.
type UserData struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Status    string     `json:"status,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Quota     *int64     `json:"quota,omitempty"` // bytes per period
	Used      *int64     `json:"used,omitempty"`  // bytes this period
}

// ExpiringData is a user whose expiry is DaysLeft days away or less.
type ExpiringData struct {
	UserData
	DaysLeft int `json:"days_left"`
}

// QuotaWarningData is a user who has used Percent of their quota.
type QuotaWarningData struct {
	UserData
	Percent int `json:"percent"`
}

// NodeData describes a node.
type NodeData struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Version    string     `json:"version,omitempty"`
	LastPollAt *time.Time `json:"last_poll_at,omitempty"`
}

// OutdatedData is a node on an older release than the panel.
type OutdatedData struct {
	NodeData
	PanelVersion string `json:"panel_version"`
}

// ActionFailedData is a command a node reported failed or could not run.
type ActionFailedData struct {
	NodeData
	CommandID string `json:"command_id"`
	Kind      string `json:"kind"`
	Status    string `json:"status"` // failed or unsupported
	Error     string `json:"error"`
}

// LoginFailedData is a burst of failed sign-ins from one address.
type LoginFailedData struct {
	IP            string `json:"ip"`
	Failures      int    `json:"failures"`
	WindowMinutes int    `json:"window_minutes"`
	Username      string `json:"username"` // the name tried last
}

// BackupFailedData is a scheduled snapshot of the panel that failed.
type BackupFailedData struct {
	Dir   string `json:"dir"`
	Error string `json:"error"`
}

// TestData is the body of a test event.
type TestData struct {
	Message string `json:"message"`
}
