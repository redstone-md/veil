package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/redstone-md/veil/core/internal/users"
)

// ChannelKind is where a notification channel delivers.
type ChannelKind string

// The channel kinds.
const (
	ChannelWebhook  ChannelKind = "webhook"
	ChannelTelegram ChannelKind = "telegram"
)

// Valid reports whether k is a known kind.
func (k ChannelKind) Valid() bool { return k == ChannelWebhook || k == ChannelTelegram }

// Channel is one notification destination: a webhook endpoint or a
// Telegram bot with its chats. SecretSealed is the webhook's signing secret
// or the bot token, sealed by the caller; the store never sees it in the
// clear.
type Channel struct {
	ID           string
	Kind         ChannelKind
	Name         string
	URL          string   // webhook
	ChatIDs      []string // Telegram
	SecretSealed []byte
	AllowPrivate bool     // the webhook may reach private and loopback addresses
	Events       []string // event types; empty means every event
	Enabled      bool
	CreatedAt    time.Time
	// Language is what a Telegram channel's messages are written in, "en"
	// or "ru"; "" is stored as "en".
	Language string
	// Workspace limits the channel to the events of one workspace's users;
	// "" takes every event. It is set when the channel is created.
	Workspace string
	// Last is the channel's latest delivery attempt, if any; set by
	// ListChannels and GetChannel.
	Last *Attempt
}

// Wants reports whether the channel takes events of type typ.
func (c Channel) Wants(typ string) bool { return len(c.Events) == 0 || slices.Contains(c.Events, typ) }

// takes reports whether the channel takes events of type typ concerning
// workspace ("" for events about nodes or the panel).
func (c Channel) takes(typ, workspace string) bool {
	return c.Wants(typ) && (c.Workspace == "" || c.Workspace == workspace)
}

// targets lists where one event goes on c: each chat of a Telegram channel,
// or the webhook itself as "".
func (c Channel) targets() []string {
	if c.Kind == ChannelTelegram {
		return c.ChatIDs
	}
	return []string{""}
}

const selectChannelSQL = `SELECT id, kind, name, url, chat_ids, secret_sealed, allow_private, events, enabled, created_at,
    COALESCE(workspace_id, ''), language FROM notify_channels`

func scanChannel(row rowScanner) (Channel, error) {
	var (
		c              Channel
		chats, events  string
		private, onOff int
		created        int64
	)
	if err := row.Scan(&c.ID, &c.Kind, &c.Name, &c.URL, &chats, &c.SecretSealed, &private, &events, &onOff, &created, &c.Workspace, &c.Language); err != nil {
		return Channel{}, err
	}
	if err := json.Unmarshal([]byte(chats), &c.ChatIDs); err != nil {
		return Channel{}, fmt.Errorf("panel store: decode chat ids: %w", err)
	}
	if err := json.Unmarshal([]byte(events), &c.Events); err != nil {
		return Channel{}, fmt.Errorf("panel store: decode channel events: %w", err)
	}
	c.AllowPrivate, c.Enabled, c.CreatedAt = private != 0, onOff != 0, time.Unix(created, 0)
	return c, nil
}

// CreateChannel stores c, assigning its ID and creation time.
func (s *Store) CreateChannel(ctx context.Context, c Channel, now time.Time) (Channel, error) {
	id, err := users.NewID()
	if err != nil {
		return Channel{}, err
	}
	c.ID, c.CreatedAt = id, time.Unix(now.Unix(), 0)
	if err := writeChannel(ctx, s.db, c, true); err != nil {
		return Channel{}, err
	}
	return c, nil
}

// writeChannel inserts c, or replaces the stored channel with its ID.
func writeChannel(ctx context.Context, q execer, c Channel, insert bool) error {
	chats, _ := json.Marshal(nonNil(c.ChatIDs))
	events, _ := json.Marshal(nonNil(c.Events))
	language := c.Language
	if language == "" {
		language = "en"
	}
	query := `UPDATE notify_channels SET kind = ?, name = ?, url = ?, chat_ids = ?, secret_sealed = ?, allow_private = ?,
    events = ?, enabled = ?, language = ?, created_at = ? WHERE id = ?`
	args := []any{c.Kind, c.Name, c.URL, string(chats), c.SecretSealed,
		boolInt(c.AllowPrivate), string(events), boolInt(c.Enabled), language, c.CreatedAt.Unix(), c.ID}
	if insert {
		query = `INSERT INTO notify_channels(kind, name, url, chat_ids, secret_sealed, allow_private, events, enabled, language,
    created_at, id, workspace_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
		args = append(args, nullIfEmpty(c.Workspace))
	}
	_, err := q.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("panel store: write channel: %w", err)
	}
	return nil
}

// ListChannels returns the channels of the workspaces in sc with their
// latest attempt, oldest first. Only AllWorkspaces lists the channels of
// the panel itself.
func (s *Store) ListChannels(ctx context.Context, sc Scope) ([]Channel, error) {
	where, args := sc.where("workspace_id")
	rows, err := s.db.QueryContext(ctx, selectChannelSQL+` WHERE `+where+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("panel store: list channels: %w", err)
	}
	var out []Channel
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("panel store: scan channel: %w", err)
		}
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("panel store: list channels: %w", err)
	}
	for i := range out {
		if out[i].Last, err = s.lastAttempt(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// GetChannel returns one channel with its latest attempt; an unknown ID is
// ErrNotFound.
func (s *Store) GetChannel(ctx context.Context, id string) (Channel, error) {
	c, err := getChannel(ctx, s.db, id)
	if err != nil {
		return Channel{}, err
	}
	c.Last, err = s.lastAttempt(ctx, id)
	return c, err
}

func getChannel(ctx context.Context, q execer, id string) (Channel, error) {
	c, err := scanChannel(q.QueryRowContext(ctx, selectChannelSQL+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Channel{}, ErrNotFound
	}
	if err != nil {
		return Channel{}, fmt.Errorf("panel store: get channel: %w", err)
	}
	return c, nil
}

// UpdateChannel applies edit to a stored channel in one transaction and
// returns the result. Disabling a channel, or narrowing where it delivers,
// drops its pending deliveries that no longer apply. An unknown ID is
// ErrNotFound; an error from edit is returned as is.
func (s *Store) UpdateChannel(ctx context.Context, id string, edit func(*Channel) error) (Channel, error) {
	var out Channel
	err := s.inTx(ctx, func(tx *sqlTx) error {
		c, err := getChannel(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := edit(&c); err != nil {
			return err
		}
		c.ID = id
		if err := writeChannel(ctx, tx, c, false); err != nil {
			return err
		}
		if err := dropStale(ctx, tx, c); err != nil {
			return err
		}
		out = c
		return nil
	})
	return out, err
}

// dropStale stops the pending deliveries of c that it would no longer make:
// all of them when it is disabled, else those to a removed chat or of an
// event type it no longer takes.
func dropStale(ctx context.Context, tx *sqlTx, c Channel) error {
	rows, err := tx.QueryContext(ctx, `
SELECT d.id, d.target, e.type FROM notify_deliveries d JOIN notify_events e ON e.id = d.event_id
WHERE d.channel_id = ? AND d.next_at IS NOT NULL`, c.ID)
	if err != nil {
		return fmt.Errorf("panel store: pending deliveries: %w", err)
	}
	var stale []int64
	for rows.Next() {
		var (
			id           int64
			target, kind string
		)
		if err := rows.Scan(&id, &target, &kind); err != nil {
			rows.Close()
			return fmt.Errorf("panel store: scan delivery: %w", err)
		}
		if !c.Enabled || !c.Wants(kind) || !slices.Contains(c.targets(), target) {
			stale = append(stale, id)
		}
	}
	rows.Close()
	for _, id := range stale {
		if _, err := tx.ExecContext(ctx, `UPDATE notify_deliveries SET next_at = NULL, state = 'dropped' WHERE id = ?`, id); err != nil {
			return fmt.Errorf("panel store: drop delivery: %w", err)
		}
	}
	return rows.Err()
}

// DeleteChannel removes a channel with its deliveries and log; an unknown ID
// is ErrNotFound.
func (s *Store) DeleteChannel(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM notify_channels WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("panel store: delete channel: %w", err)
	}
	return notFoundIfZero(res)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
