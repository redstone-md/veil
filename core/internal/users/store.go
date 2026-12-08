// Package users implements the embedded user database that backs
// Veil's authentication and quota enforcement.
//
// The store is a single SQLite file (pure-Go driver
// `modernc.org/sqlite`, so no CGO is required). Schema migrations
// run automatically on Open.
package users

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redstone-md/veil/core/internal/sqlitedb"
)

// Status enumerates the recognised user statuses.
type Status string

// Status values.
const (
	StatusActive        Status = "active"
	StatusRevoked       Status = "revoked"
	StatusExpired       Status = "expired"
	StatusQuotaExceeded Status = "quota_exceeded"
)

// User is one row of the users table.
type User struct {
	ID                    string
	Name                  string
	PubkeyB64             string
	CreatedAt             time.Time
	ExpiresAt             *time.Time
	QuotaBytesPerMonth    *int64
	UsedBytesCurrentMonth int64
	QuotaPeriodStart      time.Time
	LastSeen              *time.Time
	Status                Status
	Notes                 string
	Tags                  []string
	Access
}

// Access is what the panel decides about a user's reach: the groups whose
// nodes they may use and the devices they may connect from. A store that is
// no panel's replica leaves it empty, which means no device limit.
type Access struct {
	Groups      []string // group IDs, in the panel's order
	DeviceLimit int      // 0 = unlimited
	Devices     []string // accepted device IDs, lowercase hex
}

// Store is the user database handle.
type Store struct {
	db   *sql.DB
	path string

	// Per-user mutex map for accumulator updates. SQLite serialises
	// transactions on its own but in-memory accounting needs its own
	// guard so multiple sessions don't trip over each other.
	accumMu sync.Mutex
	accum   map[string]int64

	// replica caches the meta flag: the users here are a panel's.
	replica atomic.Bool
}

// Open opens (or creates) a SQLite-backed user store at path. The
// schema is migrated to the latest version automatically.
func Open(path string) (*Store, error) {
	db, err := sqlitedb.Open(path, migrations)
	if err != nil {
		return nil, fmt.Errorf("users: %w", err)
	}
	s := &Store{db: db, path: path, accum: make(map[string]int64)}
	var replica bool
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = ?`, metaReplica).Scan(&replica); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("users: read replica flag: %w", err)
	}
	s.replica.Store(replica)
	return s, nil
}

// Replica reports whether the store holds a panel's users. A replica's
// users, their status included, change only through ApplyReplica.
func (s *Store) Replica() bool { return s.replica.Load() }

// Path returns the on-disk path the store was opened from.
func (s *Store) Path() string { return s.path }

// Close closes the underlying database handle.
func (s *Store) Close() error { return s.db.Close() }

// Errors returned by Store operations.
var (
	ErrNotFound      = errors.New("users: not found")
	ErrDuplicateName = errors.New("users: name already exists")
	ErrDuplicateKey  = errors.New("users: pubkey already exists")
)

// CreateUser inserts a new user. The ID is auto-generated.
func (s *Store) CreateUser(ctx context.Context, name, pubkeyB64 string) (*User, error) {
	id, err := NewID()
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	_, err = s.db.ExecContext(ctx, `
INSERT INTO users (id, name, pubkey_b64, created_at, quota_period_start, status)
VALUES (?, ?, ?, ?, ?, 'active')`,
		id, name, pubkeyB64, now, now,
	)
	if err != nil {
		return nil, classifyInsertErr(err, name, pubkeyB64)
	}
	return s.GetUser(ctx, id)
}

// GetUser fetches a user by ID.
func (s *Store) GetUser(ctx context.Context, id string) (*User, error) {
	row := s.db.QueryRowContext(ctx, selectUserSQL+` WHERE id = ?`, id)
	return scanUser(row)
}

// GetUserByPubkey fetches a user by base64-encoded public key.
func (s *Store) GetUserByPubkey(ctx context.Context, pubkeyB64 string) (*User, error) {
	row := s.db.QueryRowContext(ctx, selectUserSQL+` WHERE pubkey_b64 = ?`, pubkeyB64)
	return scanUser(row)
}

// GetUserByName fetches a user by name.
func (s *Store) GetUserByName(ctx context.Context, name string) (*User, error) {
	row := s.db.QueryRowContext(ctx, selectUserSQL+` WHERE name = ?`, name)
	return scanUser(row)
}

// ListUsers returns every user in arbitrary order.
func (s *Store) ListUsers(ctx context.Context) ([]*User, error) {
	rows, err := s.db.QueryContext(ctx, selectUserSQL+` ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("users: list query: %w", err)
	}
	defer rows.Close()
	var out []*User
	for rows.Next() {
		u, err := scanUserRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// SetStatus updates the user's status field.
func (s *Store) SetStatus(ctx context.Context, id string, st Status) error {
	res, err := s.db.ExecContext(ctx, `UPDATE users SET status = ? WHERE id = ?`, string(st), id)
	if err != nil {
		return fmt.Errorf("users: set status: %w", err)
	}
	return notFoundIfZero(res)
}

// SetQuota sets (or clears, when bytes is nil) the per-month byte quota.
func (s *Store) SetQuota(ctx context.Context, id string, bytes *int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE users SET quota_bytes_per_month = ? WHERE id = ?`,
		nullableInt64(bytes), id)
	if err != nil {
		return fmt.Errorf("users: set quota: %w", err)
	}
	return notFoundIfZero(res)
}

// SetExpiry sets (or clears, when t is nil) the user expiry.
func (s *Store) SetExpiry(ctx context.Context, id string, t *time.Time) error {
	var v interface{}
	if t != nil {
		v = t.Unix()
	}
	res, err := s.db.ExecContext(ctx, `UPDATE users SET expires_at = ? WHERE id = ?`, v, id)
	if err != nil {
		return fmt.Errorf("users: set expiry: %w", err)
	}
	return notFoundIfZero(res)
}

// RegenKey atomically replaces the user's stored public key.
func (s *Store) RegenKey(ctx context.Context, id, pubkeyB64 string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE users SET pubkey_b64 = ? WHERE id = ?`, pubkeyB64, id)
	if err != nil {
		return classifyInsertErr(err, "", pubkeyB64)
	}
	return notFoundIfZero(res)
}

// DeleteUser removes a user row entirely.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("users: delete: %w", err)
	}
	return notFoundIfZero(res)
}

// AccumulateBytes increments the running per-month usage counter
// for a user. Callers buffer values in memory and flush periodically;
// this keeps the per-byte path cheap.
func (s *Store) AccumulateBytes(id string, n int64) {
	if n <= 0 {
		return
	}
	s.accumMu.Lock()
	s.accum[id] += n
	s.accumMu.Unlock()
}

// FlushAccumulator persists the in-memory accumulator to the database
// in a single transaction. Returns the total number of bytes flushed.
func (s *Store) FlushAccumulator(ctx context.Context) (int64, error) {
	s.accumMu.Lock()
	pending := s.accum
	s.accum = make(map[string]int64, len(pending))
	s.accumMu.Unlock()
	if len(pending) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		// Restore accum so we don't lose counts.
		s.accumMu.Lock()
		for k, v := range pending {
			s.accum[k] += v
		}
		s.accumMu.Unlock()
		return 0, fmt.Errorf("users: flush begin: %w", err)
	}
	stmt, err := tx.PrepareContext(ctx, `
UPDATE users
SET used_bytes_current_month = used_bytes_current_month + ?,
    unreported_bytes = unreported_bytes + ?,
    last_seen = ?
WHERE id = ?`)
	if err != nil {
		_ = tx.Rollback()
		return 0, fmt.Errorf("users: flush prepare: %w", err)
	}
	defer stmt.Close()
	now := time.Now().Unix()
	var total int64
	for id, n := range pending {
		if _, err := stmt.ExecContext(ctx, n, n, now, id); err != nil {
			_ = tx.Rollback()
			return 0, fmt.Errorf("users: flush update %s: %w", id, err)
		}
		total += n
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("users: flush commit: %w", err)
	}
	return total, nil
}

// ReplicaUser is one user as the panel sends it.
type ReplicaUser struct {
	ID, Name, PubkeyB64 string
	Status              Status
	QuotaBytesPerMonth  *int64
	UsedBytes           int64 // panel's global total for the current month
	ExpiresAt           *time.Time
	Access
}

// UsageBatch is usage counted here and not yet acknowledged by the panel.
type UsageBatch struct {
	Seq   int64
	Bytes map[string]int64 // user ID -> bytes
}

const (
	metaRevision = "revision"
	metaNextSeq  = "next_seq"
	metaReplica  = "replica"
)

// Revision returns the panel revision the store last applied (0 if none).
func (s *Store) Revision(ctx context.Context) (int64, error) {
	var rev int64
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, metaRevision).Scan(&rev)
	if err != nil {
		return 0, fmt.Errorf("users: read revision: %w", err)
	}
	return rev, nil
}

// BeginReplica prepares the store for a panel the node has just joined: it
// becomes a replica, and the applied revision goes back to 0 so the first
// poll fetches a full snapshot. Without that, a node moving to another panel
// would ask for a delta against the old panel's numbering. The users stay
// until that snapshot replaces them, so a node joining the same panel again
// keeps serving them.
func (s *Store) BeginReplica(ctx context.Context) error {
	return s.beginReplica(ctx, false)
}

// SwitchReplica is BeginReplica for a node moving to another panel: it also
// drops the old panel's users and the usage not yet reported to it, so none
// of those users can connect while the new panel has not answered.
func (s *Store) SwitchReplica(ctx context.Context) error {
	return s.beginReplica(ctx, true)
}

func (s *Store) beginReplica(ctx context.Context, dropUsers bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("users: begin replica: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if dropUsers {
		for _, table := range []string{"usage_outbox", "users"} {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+table); err != nil {
				return fmt.Errorf("users: drop %s: %w", table, err)
			}
		}
	}
	if err := setMeta(ctx, tx, map[string]int64{metaRevision: 0, metaReplica: 1}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("users: begin replica commit: %w", err)
	}
	s.replica.Store(true)
	return nil
}

func setMeta(ctx context.Context, tx *sql.Tx, values map[string]int64) error {
	for key, value := range values {
		if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = ? WHERE key = ?`, value, key); err != nil {
			return fmt.Errorf("users: set %s: %w", key, err)
		}
	}
	return nil
}

// ApplyReplica writes the panel's view and marks the store a replica.
// full=true replaces every user (users absent from recs are deleted);
// otherwise recs are upserts and deleted are removed. Sets the stored
// revision. Returns IDs whose status, quota or key changed, whose usage
// went down, or that were deleted. A user seen for the first time counts as
// changed.
//
// Each user's local usage is set to the panel's total plus whatever this
// node counted that the panel has not acknowledged yet, so enforcement
// starts from the global figure without losing local bytes. Usage only goes
// down when the panel resets the month, and a session's accountant still
// counts from the old figure, so such a user is reported for its sessions
// to be closed.
func (s *Store) ApplyReplica(ctx context.Context, full bool, recs []ReplicaUser, deleted []string, revision int64) (changed []string, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("users: replica begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	existing, err := loadReplicaRows(ctx, tx)
	if err != nil {
		return nil, err
	}

	remove := deleted
	if full {
		keep := make(map[string]struct{}, len(recs))
		for _, r := range recs {
			keep[r.ID] = struct{}{}
		}
		remove = nil
		for id := range existing {
			if _, ok := keep[id]; !ok {
				remove = append(remove, id)
			}
		}
	}
	// Deletes first so a recycled name or key cannot trip the unique indexes.
	for _, id := range remove {
		res, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
		if err != nil {
			return nil, fmt.Errorf("users: replica delete %s: %w", id, err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			changed = append(changed, id)
		}
	}

	now := time.Now().Unix()
	for _, r := range recs {
		var expires interface{}
		if r.ExpiresAt != nil {
			expires = r.ExpiresAt.Unix()
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO users (id, name, pubkey_b64, created_at, quota_period_start, status, quota_bytes_per_month, expires_at,
                   group_ids, device_limit, device_ids)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    name = excluded.name,
    pubkey_b64 = excluded.pubkey_b64,
    status = excluded.status,
    quota_bytes_per_month = excluded.quota_bytes_per_month,
    expires_at = excluded.expires_at,
    group_ids = excluded.group_ids,
    device_limit = excluded.device_limit,
    device_ids = excluded.device_ids`,
			r.ID, r.Name, r.PubkeyB64, now, now, string(r.Status), nullableInt64(r.QuotaBytesPerMonth), expires,
			jsonList(r.Groups), r.DeviceLimit, jsonList(r.Devices),
		); err != nil {
			return nil, classifyInsertErr(err, r.Name, r.PubkeyB64)
		}
		var used int64
		if err := tx.QueryRowContext(ctx, `
UPDATE users
SET used_bytes_current_month = ? + unreported_bytes
    + COALESCE((SELECT SUM(bytes) FROM usage_outbox WHERE user_id = users.id), 0)
WHERE id = ? RETURNING used_bytes_current_month`, r.UsedBytes, r.ID).Scan(&used); err != nil {
			return nil, fmt.Errorf("users: replica usage %s: %w", r.ID, err)
		}
		if prev, ok := existing[r.ID]; !ok || prev.enforcement != enforcementOf(r) || used < prev.used {
			changed = append(changed, r.ID)
		}
	}

	if err := setMeta(ctx, tx, map[string]int64{metaRevision: revision, metaReplica: 1}); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("users: replica commit: %w", err)
	}
	s.replica.Store(true)
	return changed, nil
}

// enforcement is the part of a user whose change affects live sessions.
type enforcement struct {
	status Status
	quota  sql.NullInt64
	pubkey string
}

// replicaRow is a stored user as ApplyReplica compares it with the panel's.
type replicaRow struct {
	enforcement
	used int64
}

func enforcementOf(r ReplicaUser) enforcement {
	e := enforcement{status: r.Status, pubkey: r.PubkeyB64}
	if r.QuotaBytesPerMonth != nil {
		e.quota = sql.NullInt64{Int64: *r.QuotaBytesPerMonth, Valid: true}
	}
	return e
}

func loadReplicaRows(ctx context.Context, tx *sql.Tx) (map[string]replicaRow, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, status, quota_bytes_per_month, pubkey_b64, used_bytes_current_month FROM users`)
	if err != nil {
		return nil, fmt.Errorf("users: replica load: %w", err)
	}
	defer rows.Close()
	out := make(map[string]replicaRow)
	for rows.Next() {
		var (
			id string
			st string
			r  replicaRow
		)
		if err := rows.Scan(&id, &st, &r.quota, &r.pubkey, &r.used); err != nil {
			return nil, fmt.Errorf("users: replica scan: %w", err)
		}
		r.status = Status(st)
		out[id] = r
	}
	return out, rows.Err()
}

// TakeUsageBatch returns the unacknowledged batch if one exists, else
// moves all unreported bytes into a new batch with the next Seq.
// Returns a batch with nil Bytes when there is nothing to report.
func (s *Store) TakeUsageBatch(ctx context.Context) (UsageBatch, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return UsageBatch{}, fmt.Errorf("users: batch begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var pending sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MIN(seq) FROM usage_outbox`).Scan(&pending); err != nil {
		return UsageBatch{}, fmt.Errorf("users: batch lookup: %w", err)
	}
	if pending.Valid {
		return readBatch(ctx, tx, pending.Int64)
	}

	var seq int64
	if err := tx.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, metaNextSeq).Scan(&seq); err != nil {
		return UsageBatch{}, fmt.Errorf("users: batch seq: %w", err)
	}
	res, err := tx.ExecContext(ctx, `
INSERT INTO usage_outbox (seq, user_id, bytes)
SELECT ?, id, unreported_bytes FROM users WHERE unreported_bytes > 0`, seq)
	if err != nil {
		return UsageBatch{}, fmt.Errorf("users: batch fill: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return UsageBatch{}, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET unreported_bytes = 0 WHERE unreported_bytes > 0`); err != nil {
		return UsageBatch{}, fmt.Errorf("users: batch clear: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = ? WHERE key = ?`, seq+1, metaNextSeq); err != nil {
		return UsageBatch{}, fmt.Errorf("users: batch advance seq: %w", err)
	}
	batch, err := readBatch(ctx, tx, seq)
	if err != nil {
		return UsageBatch{}, err
	}
	if err := tx.Commit(); err != nil {
		return UsageBatch{}, fmt.Errorf("users: batch commit: %w", err)
	}
	return batch, nil
}

func readBatch(ctx context.Context, tx *sql.Tx, seq int64) (UsageBatch, error) {
	rows, err := tx.QueryContext(ctx, `SELECT user_id, bytes FROM usage_outbox WHERE seq = ?`, seq)
	if err != nil {
		return UsageBatch{}, fmt.Errorf("users: batch read: %w", err)
	}
	defer rows.Close()
	batch := UsageBatch{Seq: seq, Bytes: make(map[string]int64)}
	for rows.Next() {
		var id string
		var n int64
		if err := rows.Scan(&id, &n); err != nil {
			return UsageBatch{}, fmt.Errorf("users: batch scan: %w", err)
		}
		batch.Bytes[id] = n
	}
	return batch, rows.Err()
}

// RebaseUsageSeq makes batch numbering resume at min or above. The
// unacknowledged batch, if numbered lower, is renumbered to min, and the next
// new batch always gets a number greater than min. It repairs a node whose
// database was lost while the panel remembers higher numbers.
func (s *Store) RebaseUsageSeq(ctx context.Context, min int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("users: rebase begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `UPDATE usage_outbox SET seq = ? WHERE seq < ?`, min, min); err != nil {
		return fmt.Errorf("users: rebase batch: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE meta SET value = MAX(value, ?) WHERE key = ?`, min+1, metaNextSeq); err != nil {
		return fmt.Errorf("users: rebase next seq: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("users: rebase commit: %w", err)
	}
	return nil
}

// AckUsageBatch discards a batch the panel has accepted. Acking an
// unknown or already-acked seq is a no-op.
func (s *Store) AckUsageBatch(ctx context.Context, seq int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM usage_outbox WHERE seq = ?`, seq); err != nil {
		return fmt.Errorf("users: ack batch: %w", err)
	}
	return nil
}

// ResetMonthlyQuotas zeroes used_bytes_current_month for every user
// whose quota_period_start is older than 30 days, advancing the
// period start forward.
func (s *Store) ResetMonthlyQuotas(ctx context.Context) error {
	cutoff := time.Now().Add(-30 * 24 * time.Hour).Unix()
	now := time.Now().Unix()
	_, err := s.db.ExecContext(ctx, `
UPDATE users
SET used_bytes_current_month = 0,
    quota_period_start = ?
WHERE quota_period_start <= ?`, now, cutoff)
	if err != nil {
		return fmt.Errorf("users: reset quotas: %w", err)
	}
	return nil
}

// CountActive returns the number of users with status = active.
func (s *Store) CountActive(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM users WHERE status = 'active'`).Scan(&n)
	if err != nil {
		return 0, err
	}
	return n, nil
}

// --- helpers ---

const selectUserSQL = `SELECT
    id, name, pubkey_b64, created_at, expires_at,
    quota_bytes_per_month, used_bytes_current_month, quota_period_start,
    last_seen, status, notes, tags,
    group_ids, device_limit, device_ids
FROM users`

type rowScanner interface {
	Scan(dest ...interface{}) error
}

func scanUser(row *sql.Row) (*User, error) {
	u, err := scanUserRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

func scanUserRow(r rowScanner) (*User, error) {
	var (
		u           User
		expires     sql.NullInt64
		quota       sql.NullInt64
		periodStart int64
		lastSeen    sql.NullInt64
		status      string
		notes       sql.NullString
		tagsRaw     sql.NullString
		created     int64
		groupsRaw   string
		devicesRaw  string
	)
	if err := r.Scan(
		&u.ID, &u.Name, &u.PubkeyB64, &created, &expires,
		&quota, &u.UsedBytesCurrentMonth, &periodStart,
		&lastSeen, &status, &notes, &tagsRaw,
		&groupsRaw, &u.DeviceLimit, &devicesRaw,
	); err != nil {
		return nil, err
	}
	u.CreatedAt = time.Unix(created, 0)
	u.QuotaPeriodStart = time.Unix(periodStart, 0)
	if expires.Valid {
		t := time.Unix(expires.Int64, 0)
		u.ExpiresAt = &t
	}
	if quota.Valid {
		v := quota.Int64
		u.QuotaBytesPerMonth = &v
	}
	if lastSeen.Valid {
		t := time.Unix(lastSeen.Int64, 0)
		u.LastSeen = &t
	}
	u.Status = Status(status)
	u.Notes = notes.String
	if tagsRaw.Valid && tagsRaw.String != "" {
		_ = json.Unmarshal([]byte(tagsRaw.String), &u.Tags)
	}
	if err := json.Unmarshal([]byte(groupsRaw), &u.Groups); err != nil {
		return nil, fmt.Errorf("users: groups of %s: %w", u.ID, err)
	}
	if err := json.Unmarshal([]byte(devicesRaw), &u.Devices); err != nil {
		return nil, fmt.Errorf("users: devices of %s: %w", u.ID, err)
	}
	return &u, nil
}

// jsonList encodes a list column; nil is stored as an empty array.
func jsonList(v []string) string {
	if len(v) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(v) // a string slice always encodes
	return string(b)
}

func classifyInsertErr(err error, name, pubkey string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "users.name"):
		return fmt.Errorf("%w: %s", ErrDuplicateName, name)
	case strings.Contains(msg, "users.pubkey_b64"):
		return fmt.Errorf("%w: %s", ErrDuplicateKey, pubkey)
	default:
		return fmt.Errorf("users: insert: %w", err)
	}
}

func notFoundIfZero(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("users: rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func nullableInt64(v *int64) interface{} {
	if v == nil {
		return nil
	}
	return *v
}

// NewID returns a random RFC 4122 version-4 UUID string.
func NewID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("users: gen id: %w", err)
	}
	// Set version 4 / variant RFC4122 bits.
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		hex.EncodeToString(b[0:4]),
		hex.EncodeToString(b[4:6]),
		hex.EncodeToString(b[6:8]),
		hex.EncodeToString(b[8:10]),
		hex.EncodeToString(b[10:16]),
	), nil
}
