package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redstone-md/veil/core/internal/users"
)

// SystemActor is the actor of changes the panel makes on its own, such as a
// usage period that ends or an on-hold user's first connection.
const SystemActor = "system"

// Audit retention bounds, in days.
const (
	DefaultAuditRetentionDays = 365
	MaxAuditRetentionDays     = 3650
)

// MaxAuditPage is the most entries ListAudit returns at once.
const MaxAuditPage = 1000

// AuditEntry is one audit log record. Detail is a JSON object the caller
// built; the store keeps it as given.
type AuditEntry struct {
	ID          int64
	At          time.Time
	Actor       string // admin username, SystemActor, or "" for an unknown caller
	TokenID     string // set when the admin acted through an API token
	TokenName   string
	IP          string
	Action      string // a stable code such as "user.create"
	TargetType  string
	TargetID    string
	TargetLabel string
	Detail      json.RawMessage
	Workspace   string // the workspace the entry concerns; "" for the panel itself
}

// AuditFilter selects audit entries. Zero fields match everything.
type AuditFilter struct {
	Actor  string // an admin username or API token ID
	Action string // an action code, or "family.*" (such as "user.*") for every action of a family
	Target string // a target ID
	Since  *time.Time
	Until  *time.Time
	Before int64 // cursor: only entries with a smaller ID
	Limit  int   // 1..MaxAuditPage; anything else means MaxAuditPage
	// Scope is the workspaces whose entries are listed. Unlike the other
	// fields its zero value matches nothing; AllWorkspaces adds the
	// entries that concern the panel itself.
	Scope Scope
}

// auditFenceKey is the PostgreSQL advisory lock that keeps AuditAfter from
// reading past an audit entry still being written. PostgreSQL numbers an
// entry when it is inserted but shows it only when its transaction
// commits, so entry 101 can be visible while 100 is not; a reader that
// moved the notification watermark to 101 would skip 100 for good.
// Writers take the fence shared, so they never wait for each other, and
// hold it until they commit; the reader takes it exclusively, which waits
// out every writer in flight, and reads with a snapshot taken after that.
// An entry numbered later belongs to a writer that took the fence after
// the reader, so it is numbered above everything the reader returns.
const auditFenceKey = 0x7665696c_61756474 // "veilaudt"

// AddAudit appends e to the audit log.
func (s *Store) AddAudit(ctx context.Context, e AuditEntry) error {
	return s.inTx(ctx, func(tx *sqlTx) error { return addAudit(ctx, tx, e) })
}

// addAudit appends e to the audit log in tx, behind the audit fence on
// PostgreSQL (see auditFenceKey).
func addAudit(ctx context.Context, tx *sqlTx, e AuditEntry) error {
	if tx.d.postgres() {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock_shared(?)`, int64(auditFenceKey)); err != nil {
			return fmt.Errorf("panel store: audit fence: %w", err)
		}
	}
	detail := string(e.Detail)
	if detail == "" {
		detail = "{}"
	}
	_, err := tx.ExecContext(ctx, `
INSERT INTO audit_log(at, actor, token_id, token_name, ip, action, target_type, target_id, target_label, detail, workspace_id)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.At.Unix(), e.Actor, e.TokenID, e.TokenName, e.IP, e.Action, e.TargetType, e.TargetID, e.TargetLabel, detail,
		nullIfEmpty(e.Workspace))
	if err != nil {
		return fmt.Errorf("panel store: add audit entry: %w", err)
	}
	return nil
}

// systemAudit records a change the panel made on its own to a user.
func systemAudit(ctx context.Context, tx *sqlTx, now time.Time, action string, u User, detail map[string]any) error {
	b, err := json.Marshal(detail)
	if err != nil {
		return fmt.Errorf("panel store: encode audit detail: %w", err)
	}
	return addAudit(ctx, tx, AuditEntry{
		At: now, Actor: SystemActor, Action: action, TargetType: "user", TargetID: u.ID, TargetLabel: u.Name, Detail: b,
		Workspace: u.Workspace,
	})
}

// ListAudit returns the entries f selects, newest first.
func (s *Store) ListAudit(ctx context.Context, f AuditFilter) ([]AuditEntry, error) {
	scope, args := f.Scope.where("workspace_id")
	where := []string{scope}
	if f.Actor != "" {
		where, args = append(where, `(actor = ? OR token_id = ?)`), append(args, f.Actor, f.Actor)
	}
	if prefix, ok := strings.CutSuffix(f.Action, ".*"); ok {
		where, args = append(where, `substr(action, 1, ?) = ?`), append(args, len(prefix)+1, prefix+".")
	} else if f.Action != "" {
		where, args = append(where, `action = ?`), append(args, f.Action)
	}
	if f.Target != "" {
		where, args = append(where, `target_id = ?`), append(args, f.Target)
	}
	if f.Since != nil {
		where, args = append(where, `at >= ?`), append(args, f.Since.Unix())
	}
	if f.Until != nil {
		where, args = append(where, `at <= ?`), append(args, f.Until.Unix())
	}
	if f.Before > 0 {
		where, args = append(where, `id < ?`), append(args, f.Before)
	}
	if f.Limit < 1 || f.Limit > MaxAuditPage {
		f.Limit = MaxAuditPage
	}
	query := `SELECT ` + auditCols + ` FROM audit_log WHERE ` + strings.Join(where, ` AND `)
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY id DESC LIMIT `+strconv.Itoa(f.Limit), args...)
	if err != nil {
		return nil, fmt.Errorf("panel store: list audit: %w", err)
	}
	defer rows.Close()
	return scanAuditRows(rows)
}

// auditCols are the columns scanAuditRows reads.
const auditCols = `id, at, actor, token_id, token_name, ip, action, target_type, target_id, target_label, detail,
    COALESCE(workspace_id, '')`

// scanAuditRows reads audit entries from rows that select auditCols.
func scanAuditRows(rows *sql.Rows) ([]AuditEntry, error) {
	var out []AuditEntry
	for rows.Next() {
		var (
			e      AuditEntry
			at     int64
			detail string
		)
		if err := rows.Scan(&e.ID, &at, &e.Actor, &e.TokenID, &e.TokenName, &e.IP, &e.Action,
			&e.TargetType, &e.TargetID, &e.TargetLabel, &detail, &e.Workspace); err != nil {
			return nil, fmt.Errorf("panel store: scan audit entry: %w", err)
		}
		e.At, e.Detail = time.Unix(at, 0), json.RawMessage(detail)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("panel store: list audit: %w", err)
	}
	return out, nil
}

// PruneAudit deletes the entries older than the retention setting at now
// and returns how many it removed.
func (s *Store) PruneAudit(ctx context.Context, now time.Time) (int64, error) {
	days, err := auditRetention(ctx, s.db)
	if err != nil {
		return 0, err
	}
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour)
	res, err := s.db.ExecContext(ctx, `DELETE FROM audit_log WHERE at < ?`, cutoff.Unix())
	if err != nil {
		return 0, fmt.Errorf("panel store: prune audit: %w", err)
	}
	return res.RowsAffected()
}

// auditRetention reads how many days audit entries are kept.
func auditRetention(ctx context.Context, q execer) (int, error) {
	var days int
	err := q.QueryRowContext(ctx,
		`SELECT COALESCE(CAST((SELECT value FROM settings WHERE key = 'audit_retention_days') AS INTEGER), ?)`,
		DefaultAuditRetentionDays).Scan(&days)
	if err != nil {
		return 0, fmt.Errorf("panel store: read audit retention: %w", err)
	}
	return days, nil
}

// statusChange is the detail of a status the panel changed on its own.
func statusChange(from, to users.Status) map[string]any {
	return map[string]any{"changes": map[string]any{"status": map[string]any{"from": from, "to": to}}}
}

// nullIfEmpty stores "" as NULL, for optional references.
func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
