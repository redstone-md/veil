package store

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/redstone-md/veil/core/internal/panelsync"
)

// ErrCommandInFlight means the node already has a command of that kind
// queued or delivered.
var ErrCommandInFlight = errors.New("panel store: a command of this kind is in flight")

// The states of a node command besides the node's results (panelsync.Result*).
const (
	CommandQueued    = "queued"    // waiting for the node's next poll
	CommandDelivered = "delivered" // sent in a poll answer, no result yet
	CommandExpired   = "expired"   // not picked up or answered in time
)

// How long a command may wait for its node: queued ones for a poll, and
// delivered ones for a result. An update downloads a release first.
const (
	CommandQueuedTTL    = 10 * time.Minute
	CommandDeliveredTTL = 15 * time.Minute
	commandRetention    = 30 * 24 * time.Hour
	maxCommandOutput    = 64 << 10
	maxCommandError     = 1 << 10
)

// NodeCommand is one command for a node and what became of it.
type NodeCommand struct {
	ID, NodeID, Kind string
	Lines            int
	Status           string
	CreatedBy        string
	CreatedAt        int64 // unix seconds
	DeliveredAt      *int64
	FinishedAt       *int64
	Output, Error    string
}

const (
	commandColumns   = `id, node_id, kind, lines, status, created_by, created_at, delivered_at, finished_at, output, error`
	selectCommandSQL = `SELECT ` + commandColumns + ` FROM node_commands`
)

// QueueCommand adds a command for a node. An unknown node is ErrNotFound; a
// command of the same kind still queued or delivered is ErrCommandInFlight.
func (s *Store) QueueCommand(ctx context.Context, nodeID, kind string, lines int, by string, now time.Time) (NodeCommand, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return NodeCommand{}, fmt.Errorf("panel store: generate command id: %w", err)
	}
	c := NodeCommand{ID: "cmd-" + hex.EncodeToString(b[:]), NodeID: nodeID, Kind: kind, Lines: lines,
		Status: CommandQueued, CreatedBy: by, CreatedAt: now.Unix()}
	err := s.inTx(ctx, func(tx *sqlTx) error {
		if err := expireCommands(ctx, tx, now); err != nil {
			return err
		}
		var one int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM nodes WHERE id = ?`, nodeID).Scan(&one); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("panel store: find node: %w", err)
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO node_commands(id, node_id, kind, lines, status, created_by, created_at)
            VALUES (?, ?, ?, ?, ?, ?, ?)`, c.ID, nodeID, kind, lines, CommandQueued, by, c.CreatedAt)
		if tx.d.isUnique(err, "") {
			return ErrCommandInFlight
		}
		if err != nil {
			return fmt.Errorf("panel store: queue command: %w", err)
		}
		return nil
	})
	return c, err
}

// expireCommands ends the commands that waited too long for their node.
func expireCommands(ctx context.Context, tx *sqlTx, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE node_commands SET status = ?, finished_at = ?
        WHERE (status = ? AND created_at <= ?) OR (status = ? AND delivered_at <= ?)`,
		CommandExpired, now.Unix(),
		CommandQueued, now.Add(-CommandQueuedTTL).Unix(),
		CommandDelivered, now.Add(-CommandDeliveredTTL).Unix())
	if err != nil {
		return fmt.Errorf("panel store: expire commands: %w", err)
	}
	return nil
}

// TakeCommands returns a node's queued commands, oldest first, and marks
// them delivered: each is sent once.
func (s *Store) TakeCommands(ctx context.Context, nodeID string, now time.Time) ([]panelsync.Command, error) {
	var out []panelsync.Command
	err := s.inTx(ctx, func(tx *sqlTx) error {
		out = nil
		if err := expireCommands(ctx, tx, now); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `UPDATE node_commands SET status = ?, delivered_at = ?
            WHERE node_id = ? AND status = ? RETURNING `+commandColumns,
			CommandDelivered, now.Unix(), nodeID, CommandQueued)
		if err != nil {
			return fmt.Errorf("panel store: take commands: %w", err)
		}
		defer rows.Close()
		var taken []NodeCommand
		for rows.Next() {
			c, err := scanCommand(rows)
			if err != nil {
				return err
			}
			taken = append(taken, c)
		}
		// RETURNING promises no order.
		slices.SortFunc(taken, func(a, b NodeCommand) int {
			return cmp.Or(cmp.Compare(a.CreatedAt, b.CreatedAt), cmp.Compare(a.ID, b.ID))
		})
		for _, c := range taken {
			out = append(out, panelsync.Command{ID: c.ID, Kind: c.Kind, Lines: c.Lines})
		}
		return rows.Err()
	})
	return out, err
}

// RecordNodeControl stores what a protocol 2 node reported: the profile it
// runs and its command results. A result counts only for a command of this
// node that was delivered, or expired waiting for it; others are ignored.
// It returns the commands the results finished.
func (s *Store) RecordNodeControl(ctx context.Context, nodeID string, status *panelsync.ProfileStatus, results []panelsync.CommandResult, now time.Time) ([]NodeCommand, error) {
	var done []NodeCommand
	err := s.inTx(ctx, func(tx *sqlTx) error {
		done = nil
		if status != nil {
			raw, err := json.Marshal(status)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE nodes SET profile_status = ? WHERE id = ?`, string(raw), nodeID); err != nil {
				return fmt.Errorf("panel store: record profile status: %w", err)
			}
		}
		for _, r := range results {
			st := r.Status
			if st != panelsync.ResultOK && st != panelsync.ResultUnsupported {
				st = panelsync.ResultFailed
			}
			c, err := scanCommand(tx.QueryRowContext(ctx, `UPDATE node_commands SET status = ?, output = ?, error = ?, finished_at = ?
                WHERE id = ? AND node_id = ? AND status IN (?, ?) RETURNING `+commandColumns,
				st, truncate(r.Output, maxCommandOutput), truncate(r.Error, maxCommandError), now.Unix(),
				r.ID, nodeID, CommandDelivered, CommandExpired))
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			done = append(done, c)
		}
		return nil
	})
	return done, err
}

// truncate keeps the end of s within n bytes: the newest log lines. It
// cuts on a character boundary and stores invalid UTF-8 and NUL bytes as
// U+FFFD, which PostgreSQL text columns would refuse, failing the node's
// polls until the result was gone.
func truncate(s string, n int) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "\uFFFD")
	if len(s) <= n {
		return s
	}
	i := len(s) - n
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:]
}

// ListCommands returns a node's newest commands, at most limit.
func (s *Store) ListCommands(ctx context.Context, nodeID string, limit int, now time.Time) ([]NodeCommand, error) {
	if err := s.inTx(ctx, func(tx *sqlTx) error { return expireCommands(ctx, tx, now) }); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, selectCommandSQL+` WHERE node_id = ? ORDER BY created_at DESC, id LIMIT ?`, nodeID, limit)
	if err != nil {
		return nil, fmt.Errorf("panel store: list commands: %w", err)
	}
	defer rows.Close()
	out := []NodeCommand{}
	for rows.Next() {
		c, err := scanCommand(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetCommand returns one command of a node; anything else is ErrNotFound.
func (s *Store) GetCommand(ctx context.Context, nodeID, id string, now time.Time) (NodeCommand, error) {
	if err := s.inTx(ctx, func(tx *sqlTx) error { return expireCommands(ctx, tx, now) }); err != nil {
		return NodeCommand{}, err
	}
	return scanCommand(s.db.QueryRowContext(ctx, selectCommandSQL+` WHERE node_id = ? AND id = ?`, nodeID, id))
}

// PruneCommands drops finished commands older than 30 days.
func (s *Store) PruneCommands(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM node_commands WHERE status NOT IN (?, ?) AND created_at < ?`,
		CommandQueued, CommandDelivered, now.Add(-commandRetention).Unix())
	if err != nil {
		return fmt.Errorf("panel store: prune commands: %w", err)
	}
	return nil
}

func scanCommand(r rowScanner) (NodeCommand, error) {
	var c NodeCommand
	var delivered, finished sql.NullInt64
	err := r.Scan(&c.ID, &c.NodeID, &c.Kind, &c.Lines, &c.Status, &c.CreatedBy, &c.CreatedAt, &delivered, &finished, &c.Output, &c.Error)
	if errors.Is(err, sql.ErrNoRows) {
		return NodeCommand{}, ErrNotFound
	}
	if err != nil {
		return NodeCommand{}, fmt.Errorf("panel store: scan command: %w", err)
	}
	if delivered.Valid {
		c.DeliveredAt = &delivered.Int64
	}
	if finished.Valid {
		c.FinishedAt = &finished.Int64
	}
	return c, nil
}
