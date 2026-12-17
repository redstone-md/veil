package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Notification outbox limits: the delivery log keeps the latest
// AttemptsKept attempts per channel, and an event whose deliveries are all
// finished is dropped after EventRetention.
const (
	AttemptsKept   = 100
	EventRetention = 30 * 24 * time.Hour
)

// Mark names a condition that is announced once: kind is usually the event
// type, subject the user or node, and mark what makes it new (the expiry
// date of an expiry warning, the period of a quota warning).
type Mark struct {
	Kind, Subject, Mark string
}

// OutboxEvent is an event to deliver. Payload is the JSON body every
// channel receives. With Once set, the event is enqueued only if the mark
// was not already set, and sets it; with Clears set, only if that mark was
// set, and clears it.
type OutboxEvent struct {
	ID        string
	Type      string
	CreatedAt time.Time
	Payload   []byte
	Once      *Mark
	Clears    *Mark
	// Workspace is the workspace of the user the event concerns, "" for
	// a node or the panel; channels of another workspace skip it.
	Workspace string
}

// Delivery is one event due at one destination.
type Delivery struct {
	ID        int64
	EventID   string
	EventType string
	Payload   []byte
	Channel   Channel
	Target    string // the Telegram chat, or "" for a webhook
	Attempts  int    // made so far
}

// Attempt is one entry of a channel's delivery log. StatusCode is 0 when no
// answer came back.
type Attempt struct {
	ID         int64
	ChannelID  string
	EventID    string
	EventType  string
	Target     string
	At         time.Time
	StatusCode int
	Error      string
	Duration   time.Duration
}

// OK reports whether the attempt was delivered.
func (a Attempt) OK() bool { return a.Error == "" && a.StatusCode >= 200 && a.StatusCode < 300 }

// EnqueueEvents stores events and a delivery for each enabled channel that
// takes them, in one transaction, and moves the audit watermark to auditID
// when it is not 0. It returns how many events were stored; an event whose
// mark says it was already announced is skipped.
func (s *Store) EnqueueEvents(ctx context.Context, events []OutboxEvent, auditID int64) (int, error) {
	stored := 0
	err := s.inTx(ctx, func(tx *sqlTx) error {
		stored = 0
		channels, err := enabledChannels(ctx, tx)
		if err != nil {
			return err
		}
		for _, e := range events {
			ok, err := applyMarks(ctx, tx, e)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			if err := insertEvent(ctx, tx, e, channels); err != nil {
				return err
			}
			stored++
		}
		if auditID == 0 {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = ? WHERE key = 'notify_audit_id'`, auditID); err != nil {
			return fmt.Errorf("panel store: move notify watermark: %w", err)
		}
		return nil
	})
	return stored, err
}

// applyMarks sets or clears e's mark and reports whether e is to be stored.
func applyMarks(ctx context.Context, tx *sqlTx, e OutboxEvent) (bool, error) {
	var (
		res sql.Result
		err error
	)
	switch {
	case e.Once != nil:
		res, err = tx.ExecContext(ctx, `INSERT INTO notify_marks(kind, subject, mark, at) VALUES (?, ?, ?, ?)
ON CONFLICT DO NOTHING`, e.Once.Kind, e.Once.Subject, e.Once.Mark, e.CreatedAt.Unix())
	case e.Clears != nil:
		res, err = tx.ExecContext(ctx, `DELETE FROM notify_marks WHERE kind = ? AND subject = ? AND mark = ?`,
			e.Clears.Kind, e.Clears.Subject, e.Clears.Mark)
	default:
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("panel store: notify mark: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func enabledChannels(ctx context.Context, tx *sqlTx) ([]Channel, error) {
	rows, err := tx.QueryContext(ctx, selectChannelSQL+` WHERE enabled = 1`)
	if err != nil {
		return nil, fmt.Errorf("panel store: enabled channels: %w", err)
	}
	defer rows.Close()
	var out []Channel
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, fmt.Errorf("panel store: scan channel: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func insertEvent(ctx context.Context, tx *sqlTx, e OutboxEvent, channels []Channel) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO notify_events(id, type, created_at, payload, workspace_id) VALUES (?, ?, ?, ?, ?)`,
		e.ID, e.Type, e.CreatedAt.Unix(), string(e.Payload), nullIfEmpty(e.Workspace)); err != nil {
		return fmt.Errorf("panel store: add event: %w", err)
	}
	for _, c := range channels {
		if !c.takes(e.Type, e.Workspace) {
			continue
		}
		for _, target := range c.targets() {
			if _, err := tx.ExecContext(ctx, `INSERT INTO notify_deliveries(event_id, channel_id, target, next_at) VALUES (?, ?, ?, ?)`,
				e.ID, c.ID, target, e.CreatedAt.Unix()); err != nil {
				return fmt.Errorf("panel store: add delivery: %w", err)
			}
		}
	}
	return nil
}

// DueDeliveries returns up to limit deliveries whose next attempt is due at
// now, on enabled channels, oldest first.
func (s *Store) DueDeliveries(ctx context.Context, now time.Time, limit int) ([]Delivery, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT d.id, d.event_id, e.type, e.payload, d.channel_id, d.target, d.attempts
FROM notify_deliveries d JOIN notify_events e ON e.id = d.event_id
JOIN notify_channels c ON c.id = d.channel_id AND c.enabled = 1
WHERE d.next_at IS NOT NULL AND d.next_at <= ? ORDER BY d.next_at, d.id LIMIT ?`, now.Unix(), limit)
	if err != nil {
		return nil, fmt.Errorf("panel store: due deliveries: %w", err)
	}
	var out []Delivery
	for rows.Next() {
		var (
			d       Delivery
			payload string
		)
		if err := rows.Scan(&d.ID, &d.EventID, &d.EventType, &payload, &d.Channel.ID, &d.Target, &d.Attempts); err != nil {
			rows.Close()
			return nil, fmt.Errorf("panel store: scan delivery: %w", err)
		}
		d.Payload = []byte(payload)
		out = append(out, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("panel store: due deliveries: %w", err)
	}
	for i := range out {
		if out[i].Channel, err = getChannel(ctx, s.db, out[i].Channel.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// RecordAttempt adds a to its channel's log and trims the log to
// AttemptsKept. With a delivery ID, it also counts the attempt on that
// delivery: retry at next, or finish it when next is nil (state "delivered"
// when a succeeded, else "failed"). A delivery the channel no longer has
// is left alone.
func (s *Store) RecordAttempt(ctx context.Context, a Attempt, deliveryID int64, next *time.Time) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO notify_attempts(channel_id, event_id, event_type, target, at, status_code, error, duration_ms)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, a.ChannelID, a.EventID, a.EventType, a.Target, a.At.Unix(), a.StatusCode, a.Error,
			a.Duration.Milliseconds()); err != nil {
			return fmt.Errorf("panel store: add attempt: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
DELETE FROM notify_attempts WHERE channel_id = ? AND id <= (
    SELECT id FROM notify_attempts WHERE channel_id = ? ORDER BY id DESC LIMIT 1 OFFSET ?)`,
			a.ChannelID, a.ChannelID, AttemptsKept); err != nil {
			return fmt.Errorf("panel store: trim attempts: %w", err)
		}
		if deliveryID == 0 {
			return nil
		}
		state := "pending"
		switch {
		case next != nil:
		case a.OK():
			state = "delivered"
		default:
			state = "failed"
		}
		if _, err := tx.ExecContext(ctx, `UPDATE notify_deliveries SET attempts = attempts + 1, next_at = ?, state = ?
WHERE id = ? AND next_at IS NOT NULL`, unixOrNull(next), state, deliveryID); err != nil {
			return fmt.Errorf("panel store: update delivery: %w", err)
		}
		return nil
	})
}

// ListAttempts returns a channel's delivery log, newest first; an unknown
// channel is ErrNotFound.
func (s *Store) ListAttempts(ctx context.Context, channelID string, limit int) ([]Attempt, error) {
	if _, err := getChannel(ctx, s.db, channelID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, selectAttemptSQL+` WHERE channel_id = ? ORDER BY id DESC LIMIT ?`, channelID, limit)
	if err != nil {
		return nil, fmt.Errorf("panel store: list attempts: %w", err)
	}
	defer rows.Close()
	out := []Attempt{}
	for rows.Next() {
		a, err := scanAttempt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) lastAttempt(ctx context.Context, channelID string) (*Attempt, error) {
	a, err := scanAttempt(s.db.QueryRowContext(ctx, selectAttemptSQL+` WHERE channel_id = ? ORDER BY id DESC LIMIT 1`, channelID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

const selectAttemptSQL = `SELECT id, channel_id, event_id, event_type, target, at, status_code, error, duration_ms FROM notify_attempts`

func scanAttempt(row rowScanner) (Attempt, error) {
	var (
		a      Attempt
		at, ms int64
	)
	err := row.Scan(&a.ID, &a.ChannelID, &a.EventID, &a.EventType, &a.Target, &at, &a.StatusCode, &a.Error, &ms)
	if errors.Is(err, sql.ErrNoRows) {
		return Attempt{}, err
	}
	if err != nil {
		return Attempt{}, fmt.Errorf("panel store: scan attempt: %w", err)
	}
	a.At, a.Duration = time.Unix(at, 0), time.Duration(ms)*time.Millisecond
	return a, nil
}
