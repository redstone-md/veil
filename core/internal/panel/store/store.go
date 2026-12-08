// Package store is the panel's SQLite database: users (with sealed private
// keys), nodes, groups, devices, join tokens, per-node usage and admin
// logins.
//
// Every user change takes the next value of one global revision counter, so
// a node that remembers the last revision it applied can ask for exactly
// what changed since. Deleted users leave a tombstone at their deletion
// revision for the same reason.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/sqlitedb"
	"github.com/redstone-md/veil/core/internal/users"
)

// Errors returned by Store operations.
var (
	ErrNotFound       = errors.New("panel store: not found")
	ErrDuplicateName  = errors.New("panel store: name already exists")
	ErrDuplicateKey   = errors.New("panel store: pubkey already exists")
	ErrTokenUsed      = errors.New("panel store: join token already used")
	ErrTokenExpired   = errors.New("panel store: join token expired")
	ErrBadCredentials = errors.New("panel store: invalid credentials")
	ErrBadUsage       = errors.New("panel store: negative usage value")
	ErrBadLimit       = errors.New("panel store: negative device limit")
	ErrGroupNotEmpty  = errors.New("panel store: group has nodes")
	ErrDefaultGroup   = errors.New("panel store: group is the default for new users")
	ErrNoGroups       = errors.New("panel store: a node needs a group")
)

// User is one panel user.
type User struct {
	ID, Name, PubkeyB64 string
	PrivkeySealed       []byte
	CreatedAt           time.Time
	ExpiresAt           *time.Time
	Quota               *int64
	Used                int64 // current month, all nodes
	LastSeen            *time.Time
	Status              users.Status
	Revision            int64
	DeviceLimit         *int     // nil = panel default, 0 = unlimited
	Groups              []string // group IDs; written by CreateUser and UpdateUser
}

// Node is one joined node.
type Node struct {
	ID, Name   string
	CreatedAt  time.Time
	LastPoll   *time.Time
	LastSeq    int64
	Info       *panelsync.NodeInfo
	RemoteAddr string
	RateBps    float64 // bytes/s over the last poll interval
	UsedMonth  int64
	GroupIDs   []string // in ListGroups order; never empty
	// FullSync: the node is owed a full snapshot of its groups. FullSyncRev
	// is the revision one was answered at, 0 = not yet; the node confirms it
	// by polling from at least that revision, and until then gets it again.
	FullSync    bool
	FullSyncRev int64
}

// Store is the panel database handle.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) the panel database at path, migrating it to the
// latest schema. The database holds sealed user keys and the admin password
// hash, so a missing parent directory is created root-only (0700) and the
// database files are made owner-only (0600) whatever their mode was.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("panel store: %w", err)
	}
	if err := restrictDBFiles(path); err != nil {
		return nil, fmt.Errorf("panel store: %w", err)
	}
	db, err := sqlitedb.Open(path, migrations)
	if err != nil {
		return nil, fmt.Errorf("panel store: %w", err)
	}
	return &Store{db: db}, nil
}

// restrictDBFiles creates the database file owner-only when it is missing
// and sets an existing one, with its -wal and -shm files, to 0600. SQLite
// would create the database under the umask, and creates the other two with
// the database's mode.
func restrictDBFiles(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(p, 0o600); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Close closes the underlying database handle.
func (s *Store) Close() error { return s.db.Close() }

// execer is the part of *sql.DB and *sql.Tx the helpers need.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// inTx runs fn in a write transaction (BEGIN IMMEDIATE) and commits it when
// fn returns nil.
func (s *Store) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("panel store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("panel store: commit: %w", err)
	}
	return nil
}

// --- users ---

const selectUserSQL = `SELECT id, name, pubkey_b64, privkey_sealed, created_at, expires_at,
    quota, used, last_seen, status, revision, device_limit FROM users`

// CreateUser inserts u, assigning its ID, creation time and revision. An
// empty Status becomes active, and a user without Groups joins the default
// group. An unknown group is ErrNotFound.
func (s *Store) CreateUser(ctx context.Context, u User) (User, error) {
	id, err := users.NewID()
	if err != nil {
		return User{}, err
	}
	u.ID = id
	u.CreatedAt = time.Now()
	if u.Status == "" {
		u.Status = users.StatusActive
	}
	if err := checkLimit(u.DeviceLimit); err != nil {
		return User{}, err
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if u.Revision, err = nextRevision(ctx, tx); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
INSERT INTO users (id, name, pubkey_b64, privkey_sealed, created_at, expires_at, quota, used, last_seen, status, revision, device_limit)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			u.ID, u.Name, u.PubkeyB64, u.PrivkeySealed, u.CreatedAt.Unix(), unixOrNull(u.ExpiresAt),
			u.Quota, u.Used, unixOrNull(u.LastSeen), string(u.Status), u.Revision, u.DeviceLimit)
		if err := classifyUserErr(err, u); err != nil {
			return err
		}
		if len(u.Groups) == 0 {
			d, err := getDefaults(ctx, tx)
			if err != nil {
				return err
			}
			u.Groups = []string{d.GroupID}
		}
		if err := insertUserGroups(ctx, tx, u.ID, u.Groups); err != nil {
			return err
		}
		u.Groups, err = userGroups(ctx, tx, u.ID)
		return err
	})
	if err != nil {
		return User{}, err
	}
	u.CreatedAt = time.Unix(u.CreatedAt.Unix(), 0)
	return u, nil
}

// UpdateUser applies fn to the stored user and writes the result back at a
// new revision. ID, CreatedAt and Revision cannot be changed by fn. The
// status written is settled at now (see SettleStatus), so fn states the
// operator's intent, active or revoked, and a quota or expiry change takes
// effect at once. Groups fn sets replace the user's, an unknown one being
// ErrNotFound. If fn returns an error nothing is written.
func (s *Store) UpdateUser(ctx context.Context, id string, now time.Time, fn func(*User) error) (User, error) {
	var out User
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		u, err := scanUser(tx.QueryRowContext(ctx, selectUserSQL+` WHERE id = ?`, id))
		if err != nil {
			return err
		}
		if u.Groups, err = userGroups(ctx, tx, id); err != nil {
			return err
		}
		groups := slices.Clone(u.Groups)
		if err := fn(&u); err != nil {
			return err
		}
		if err := checkLimit(u.DeviceLimit); err != nil {
			return err
		}
		u.ID = id
		u.Status = SettleStatus(u, now)
		if u.Revision, err = nextRevision(ctx, tx); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
UPDATE users SET name = ?, pubkey_b64 = ?, privkey_sealed = ?, expires_at = ?, quota = ?,
    used = ?, last_seen = ?, status = ?, revision = ?, device_limit = ? WHERE id = ?`,
			u.Name, u.PubkeyB64, u.PrivkeySealed, unixOrNull(u.ExpiresAt), u.Quota,
			u.Used, unixOrNull(u.LastSeen), string(u.Status), u.Revision, u.DeviceLimit, id)
		if err := classifyUserErr(err, u); err != nil {
			return err
		}
		if !slices.Equal(u.Groups, groups) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM user_groups WHERE user_id = ?`, id); err != nil {
				return fmt.Errorf("panel store: clear user groups: %w", err)
			}
			if err := insertUserGroups(ctx, tx, id, u.Groups); err != nil {
				return err
			}
			if u.Groups, err = userGroups(ctx, tx, id); err != nil {
				return err
			}
		}
		out = u
		return nil
	})
	return out, err
}

// DeleteUser removes the user and records a tombstone at a new revision.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
		if err != nil {
			return fmt.Errorf("panel store: delete user: %w", err)
		}
		if err := notFoundIfZero(res); err != nil {
			return err
		}
		rev, err := nextRevision(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO tombstones(id, revision) VALUES (?, ?)`, id, rev); err != nil {
			return fmt.Errorf("panel store: tombstone: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM node_usage WHERE user_id = ?`, id); err != nil {
			return fmt.Errorf("panel store: delete user usage: %w", err)
		}
		return nil
	})
}

// GetUser fetches a user by ID.
func (s *Store) GetUser(ctx context.Context, id string) (User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx, selectUserSQL+` WHERE id = ?`, id))
	if err != nil {
		return User{}, err
	}
	if u.Groups, err = s.UserGroups(ctx, id); err != nil {
		return User{}, err
	}
	return u, nil
}

// ListUsers returns every user, oldest first.
func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	return queryUsers(ctx, s.db, selectUserSQL+` ORDER BY created_at, id`)
}

// Changes returns what changed after revision since for node nodeID, plus
// the current revision; the node's groups are read with them, so a change
// of groups is either in the answer or at a later revision. A changed user
// in one of the node's groups is in changed; one in none of them is in
// deleted, so a node drops a user who left its groups (a user it never held
// is a no-op there). since == 0 means a full sync: every user of the groups
// and no deletions. An unknown node has no groups.
func (s *Store) Changes(ctx context.Context, since int64, nodeID string) (changed []User, deleted []string, revision int64, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		if revision, err = currentRevision(ctx, tx); err != nil {
			return err
		}
		groupIDs, err := nodeGroups(ctx, tx, nodeID)
		if err != nil {
			return err
		}
		all, err := queryUsers(ctx, tx, selectUserSQL+` WHERE revision > ? ORDER BY revision`, since)
		if err != nil {
			return err
		}
		for _, u := range all {
			switch {
			case SharesGroup(u.Groups, groupIDs):
				changed = append(changed, u)
			case since > 0:
				deleted = append(deleted, u.ID)
			}
		}
		if since == 0 {
			return nil
		}
		rows, err := tx.QueryContext(ctx, `SELECT id FROM tombstones WHERE revision > ? ORDER BY revision`, since)
		if err != nil {
			return fmt.Errorf("panel store: tombstones: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return fmt.Errorf("panel store: scan tombstone: %w", err)
			}
			deleted = append(deleted, id)
		}
		return rows.Err()
	})
	return changed, deleted, revision, err
}

func currentRevision(ctx context.Context, q execer) (int64, error) {
	var rev int64
	if err := q.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'revision'`).Scan(&rev); err != nil {
		return 0, fmt.Errorf("panel store: read revision: %w", err)
	}
	return rev, nil
}

// nextRevision increments and returns the global revision. Call it inside the
// transaction that writes the change it numbers.
func nextRevision(ctx context.Context, tx *sql.Tx) (int64, error) {
	var rev int64
	err := tx.QueryRowContext(ctx, `UPDATE meta SET value = value + 1 WHERE key = 'revision' RETURNING value`).Scan(&rev)
	if err != nil {
		return 0, fmt.Errorf("panel store: bump revision: %w", err)
	}
	return rev, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanUser(r rowScanner) (User, error) {
	var (
		u                        User
		created                  int64
		expires, quota, lastSeen sql.NullInt64
		limit                    sql.NullInt64
		status                   string
	)
	err := r.Scan(&u.ID, &u.Name, &u.PubkeyB64, &u.PrivkeySealed, &created, &expires,
		&quota, &u.Used, &lastSeen, &status, &u.Revision, &limit)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("panel store: scan user: %w", err)
	}
	u.CreatedAt = time.Unix(created, 0)
	u.ExpiresAt = timeOrNil(expires)
	u.LastSeen = timeOrNil(lastSeen)
	if quota.Valid {
		u.Quota = &quota.Int64
	}
	u.Status = users.Status(status)
	u.DeviceLimit = intOrNil(limit)
	return u, nil
}

// queryUsers runs a users query and loads each user's Groups.
func queryUsers(ctx context.Context, q execer, query string, args ...any) ([]User, error) {
	out, err := scanUsers(ctx, q, query, args...)
	if err != nil || len(out) == 0 {
		return out, err
	}
	groups, err := groupsByUser(ctx, q, "")
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Groups = groups[out[i].ID]
	}
	return out, nil
}

func scanUsers(ctx context.Context, q execer, query string, args ...any) ([]User, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("panel store: query users: %w", err)
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func classifyUserErr(err error, u User) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "users.name"):
		return fmt.Errorf("%w: %s", ErrDuplicateName, u.Name)
	case strings.Contains(msg, "users.pubkey_b64"):
		return fmt.Errorf("%w: %s", ErrDuplicateKey, u.PubkeyB64)
	default:
		return fmt.Errorf("panel store: write user: %w", err)
	}
}

// --- nodes and joining ---

const selectNodeSQL = `SELECT id, name, created_at, last_poll, last_seq, info, remote_addr, rate_bps, used_month,
    (SELECT COALESCE(group_concat(group_id), '') FROM (
        SELECT ng.group_id FROM node_groups ng JOIN groups g ON g.id = ng.group_id
        WHERE ng.node_id = nodes.id ORDER BY g.created_at, g.id)),
    full_sync_rev FROM nodes`

// newSecret returns a random 32-byte secret as base64url (no padding) along
// with the SHA-256 hash that is stored in its place.
func newSecret() (secret string, hash []byte, err error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", nil, fmt.Errorf("panel store: generate secret: %w", err)
	}
	secret = base64.RawURLEncoding.EncodeToString(b[:])
	return secret, hashSecret(secret), nil
}

func hashSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// joinTokenPrefix starts every join token ID. Node IDs are UUIDs, so the two
// never collide and an ID alone says which kind it names.
const joinTokenPrefix = "join-"

// IsJoinTokenID reports whether id names a join token rather than a node.
func IsJoinTokenID(id string) bool { return strings.HasPrefix(id, joinTokenPrefix) }

// JoinToken is an issued join token. Only its hash is stored, so the secret
// cannot be shown again; re-issuing is the way to a new command.
type JoinToken struct {
	ID, Name  string
	GroupID   string // the group the node joins
	CreatedAt time.Time
	ExpiresAt time.Time
}

// CreateJoinToken issues a single-use token for a node called name, which
// joins group groupID. The returned secret is shown once; only its hash is
// stored. An unknown group is ErrNotFound.
func (s *Store) CreateJoinToken(ctx context.Context, name, groupID string, ttl time.Duration, now time.Time) (secret string, err error) {
	id, err := users.NewID()
	if err != nil {
		return "", err
	}
	secret, hash, err := newSecret()
	if err != nil {
		return "", err
	}
	res, err := s.db.ExecContext(ctx, `
INSERT INTO join_tokens(id, secret_hash, name, created_at, expires_at, group_id)
SELECT ?, ?, ?, ?, ?, id FROM groups WHERE id = ?`,
		joinTokenPrefix+id, hash, name, now.Unix(), now.Add(ttl).Unix(), groupID)
	if err != nil {
		return "", fmt.Errorf("panel store: create join token: %w", err)
	}
	if err := notFoundIfZero(res); err != nil {
		return "", fmt.Errorf("%w: group %s", err, groupID)
	}
	return secret, nil
}

// pendingSQL matches join tokens that no node has redeemed and that have not
// expired at the bound time, with the expiry rule RedeemJoinToken applies.
const pendingSQL = `used_at IS NULL AND expires_at >= ?`

// PendingJoinTokens returns the tokens still waiting for a node at now,
// oldest first.
func (s *Store) PendingJoinTokens(ctx context.Context, now time.Time) ([]JoinToken, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, COALESCE(group_id, ''), created_at, expires_at FROM join_tokens WHERE `+pendingSQL+` ORDER BY created_at, id`,
		now.Unix())
	if err != nil {
		return nil, fmt.Errorf("panel store: list join tokens: %w", err)
	}
	defer rows.Close()
	var out []JoinToken
	for rows.Next() {
		var (
			jt               JoinToken
			created, expires int64
		)
		if err := rows.Scan(&jt.ID, &jt.Name, &jt.GroupID, &created, &expires); err != nil {
			return nil, fmt.Errorf("panel store: scan join token: %w", err)
		}
		jt.CreatedAt, jt.ExpiresAt = time.Unix(created, 0), time.Unix(expires, 0)
		out = append(out, jt)
	}
	return out, rows.Err()
}

// ReissueJoinToken replaces the secret of a pending token with a fresh one
// valid for ttl from now, keeping its ID, name and group. The old secret stops
// working in the same write. A token that is unknown, redeemed or expired
// yields ErrNotFound.
func (s *Store) ReissueJoinToken(ctx context.Context, id string, ttl time.Duration, now time.Time) (JoinToken, string, error) {
	secret, hash, err := newSecret()
	if err != nil {
		return JoinToken{}, "", err
	}
	jt := JoinToken{ID: id, CreatedAt: time.Unix(now.Unix(), 0), ExpiresAt: time.Unix(now.Add(ttl).Unix(), 0)}
	err = s.db.QueryRowContext(ctx,
		`UPDATE join_tokens SET secret_hash = ?, created_at = ?, expires_at = ?
		 WHERE id = ? AND `+pendingSQL+` RETURNING name, COALESCE(group_id, '')`,
		hash, jt.CreatedAt.Unix(), jt.ExpiresAt.Unix(), id, now.Unix(),
	).Scan(&jt.Name, &jt.GroupID)
	if errors.Is(err, sql.ErrNoRows) {
		return JoinToken{}, "", ErrNotFound
	}
	if err != nil {
		return JoinToken{}, "", fmt.Errorf("panel store: reissue join token: %w", err)
	}
	return jt, secret, nil
}

// DeleteJoinToken removes a token that no node has redeemed, so its secret
// stops working. A redeemed or unknown token yields ErrNotFound.
func (s *Store) DeleteJoinToken(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM join_tokens WHERE id = ? AND used_at IS NULL`, id)
	if err != nil {
		return fmt.Errorf("panel store: delete join token: %w", err)
	}
	return notFoundIfZero(res)
}

// RedeemJoinToken exchanges a join token's secret for a new node in the
// token's group and the node's secret, marking the token used. It fails with ErrNotFound, ErrTokenUsed or
// ErrTokenExpired and creates nothing in those cases.
func (s *Store) RedeemJoinToken(ctx context.Context, secret string, now time.Time) (Node, string, error) {
	var (
		node       Node
		nodeSecret string
	)
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		want := hashSecret(secret)
		var (
			hash    []byte
			name    string
			groupID string
			expires int64
			usedAt  sql.NullInt64
		)
		err := tx.QueryRowContext(ctx,
			`SELECT secret_hash, name, group_id, expires_at, used_at FROM join_tokens WHERE secret_hash = ?`, want,
		).Scan(&hash, &name, &groupID, &expires, &usedAt)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && subtle.ConstantTimeCompare(hash, want) != 1) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("panel store: lookup join token: %w", err)
		}
		if usedAt.Valid {
			return ErrTokenUsed
		}
		if now.Unix() > expires {
			return ErrTokenExpired
		}

		id, err := users.NewID()
		if err != nil {
			return err
		}
		var secretHash []byte
		if nodeSecret, secretHash, err = newSecret(); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO nodes(id, name, created_at, secret_hash) VALUES (?, ?, ?, ?)`,
			id, name, now.Unix(), secretHash); err != nil {
			return fmt.Errorf("panel store: create node: %w", err)
		}
		if err := insertNodeGroups(ctx, tx, id, []string{groupID}); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE join_tokens SET used_at = ?, node_id = ? WHERE secret_hash = ?`,
			now.Unix(), id, want); err != nil {
			return fmt.Errorf("panel store: mark join token used: %w", err)
		}
		node = Node{ID: id, Name: name, CreatedAt: time.Unix(now.Unix(), 0), GroupIDs: []string{groupID}}
		return nil
	})
	if err != nil {
		return Node{}, "", err
	}
	return node, nodeSecret, nil
}

// AuthNode returns the node when nodeSecret matches. An unknown node and a
// wrong secret both yield ErrBadCredentials.
func (s *Store) AuthNode(ctx context.Context, nodeID, nodeSecret string) (Node, error) {
	var hash []byte
	err := s.db.QueryRowContext(ctx, `SELECT secret_hash FROM nodes WHERE id = ?`, nodeID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return Node{}, ErrBadCredentials
	}
	if err != nil {
		return Node{}, fmt.Errorf("panel store: lookup node: %w", err)
	}
	if subtle.ConstantTimeCompare(hash, hashSecret(nodeSecret)) != 1 {
		return Node{}, ErrBadCredentials
	}
	n, err := s.GetNode(ctx, nodeID)
	if errors.Is(err, ErrNotFound) { // deleted since the lookup
		return Node{}, ErrBadCredentials
	}
	return n, err
}

// GetNode returns one node; an unknown ID is ErrNotFound.
func (s *Store) GetNode(ctx context.Context, id string) (Node, error) {
	return scanNode(s.db.QueryRowContext(ctx, selectNodeSQL+` WHERE id = ?`, id))
}

// ListNodes returns every node, oldest first.
func (s *Store) ListNodes(ctx context.Context) ([]Node, error) {
	rows, err := s.db.QueryContext(ctx, selectNodeSQL+` ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("panel store: list nodes: %w", err)
	}
	defer rows.Close()
	var out []Node
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// DeleteNode removes a node and its per-node usage rows.
func (s *Store) DeleteNode(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("panel store: delete node: %w", err)
	}
	return notFoundIfZero(res)
}

func scanNode(r rowScanner) (Node, error) {
	var (
		n        Node
		created  int64
		lastPoll sql.NullInt64
		info     sql.NullString
		groups   string
		fullSync sql.NullInt64
	)
	err := r.Scan(&n.ID, &n.Name, &created, &lastPoll, &n.LastSeq, &info, &n.RemoteAddr, &n.RateBps, &n.UsedMonth,
		&groups, &fullSync)
	if errors.Is(err, sql.ErrNoRows) {
		return Node{}, ErrNotFound
	}
	if err != nil {
		return Node{}, fmt.Errorf("panel store: scan node: %w", err)
	}
	n.CreatedAt = time.Unix(created, 0)
	n.LastPoll = timeOrNil(lastPoll)
	if groups != "" {
		n.GroupIDs = strings.Split(groups, ",") // group IDs are hex, never holding a comma
	}
	n.FullSync, n.FullSyncRev = fullSync.Valid, fullSync.Int64
	if info.Valid {
		n.Info = new(panelsync.NodeInfo)
		if err := json.Unmarshal([]byte(info.String), n.Info); err != nil {
			return Node{}, fmt.Errorf("panel store: decode node info: %w", err)
		}
	}
	return n, nil
}

// RecordPoll stores a node's check-in. Usage is applied once per seq: a
// request whose Seq is not greater than the node's LastSeq changes no usage,
// so a retried batch is not counted twice. Applied usage is added to each
// existing user's Used, to the node's per-month usage and UsedMonth, and sets
// RateBps from the bytes over the time since the previous poll. All sums
// saturate at math.MaxInt64. A poll that carries no usage resets RateBps to
// 0; a replayed batch leaves it alone. Info, LastPoll and RemoteAddr are
// always updated. A negative usage value fails the whole call with
// ErrBadUsage and writes nothing.
//
// In the same transaction, every user in the batch who is active, has a
// quota and has used at least that much is set to quota_exceeded at a new
// revision and listed in exceeded. Because the flip is atomic with the usage,
// a lost response cannot leave such a user active. A poll that arrives in a
// new UTC month first runs the monthly reset (see Maintain), so its bytes
// count in the new month.
func (s *Store) RecordPoll(ctx context.Context, nodeID string, req panelsync.PollRequest, remote string, now time.Time) (exceeded []string, err error) {
	for _, n := range req.Usage {
		if n < 0 {
			return nil, ErrBadUsage
		}
	}
	info, err := json.Marshal(req.Info)
	if err != nil {
		return nil, fmt.Errorf("panel store: encode node info: %w", err)
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if err := rollIfNewMonth(ctx, tx, now); err != nil {
			return err
		}
		var (
			lastSeq  int64
			lastPoll sql.NullInt64
			rate     float64
			usedMo   int64
		)
		err := tx.QueryRowContext(ctx, `SELECT last_seq, last_poll, rate_bps, used_month FROM nodes WHERE id = ?`, nodeID).
			Scan(&lastSeq, &lastPoll, &rate, &usedMo)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("panel store: lookup node: %w", err)
		}

		var total int64
		switch {
		case req.Seq > lastSeq && len(req.Usage) > 0:
			if total, exceeded, err = applyUsage(ctx, tx, nodeID, req.Usage, now); err != nil {
				return err
			}
			rate = 0
			if lastPoll.Valid {
				if secs := float64(now.Unix() - lastPoll.Int64); secs > 0 {
					rate = float64(total) / secs
				}
			}
			lastSeq = req.Seq
		case req.Seq == 0:
			rate = 0
		}
		_, err = tx.ExecContext(ctx, `
UPDATE nodes SET last_seq = ?, used_month = ?, rate_bps = ?,
    info = ?, last_poll = ?, remote_addr = ? WHERE id = ?`,
			lastSeq, satAdd(usedMo, total), rate, string(info), now.Unix(), remote, nodeID)
		if err != nil {
			return fmt.Errorf("panel store: update node: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return exceeded, nil
}

// applyUsage adds one batch to the users and node_usage tables and marks
// users at or over quota as exceeded. It returns the bytes applied and those
// users.
func applyUsage(ctx context.Context, tx *sql.Tx, nodeID string, usage map[string]int64, now time.Time) (total int64, exceeded []string, err error) {
	month := now.UTC().Format("2006-01")
	for _, userID := range slices.Sorted(maps.Keys(usage)) {
		n := usage[userID]
		if n <= 0 {
			continue
		}
		var (
			used   int64
			quota  sql.NullInt64
			status string
		)
		err := tx.QueryRowContext(ctx, `SELECT used, quota, status FROM users WHERE id = ?`, userID).
			Scan(&used, &quota, &status)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return 0, nil, fmt.Errorf("panel store: lookup usage user: %w", err)
		}
		used = satAdd(used, n)
		if _, err := tx.ExecContext(ctx, `UPDATE users SET used = ?, last_seen = ? WHERE id = ?`,
			used, now.Unix(), userID); err != nil {
			return 0, nil, fmt.Errorf("panel store: add user usage: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO node_usage(node_id, user_id, month, bytes) VALUES (?, ?, ?, ?)
ON CONFLICT(node_id, user_id, month) DO UPDATE SET bytes = MIN(bytes, ? - excluded.bytes) + excluded.bytes`,
			nodeID, userID, month, n, int64(math.MaxInt64)); err != nil {
			return 0, nil, fmt.Errorf("panel store: add node usage: %w", err)
		}
		total = satAdd(total, n)
		if users.Status(status) == users.StatusActive && quota.Valid && used >= quota.Int64 {
			rev, err := nextRevision(ctx, tx)
			if err != nil {
				return 0, nil, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE users SET status = ?, revision = ? WHERE id = ?`,
				string(users.StatusQuotaExceeded), rev, userID); err != nil {
				return 0, nil, fmt.Errorf("panel store: mark quota exceeded: %w", err)
			}
			exceeded = append(exceeded, userID)
		}
	}
	return total, exceeded, nil
}

// satAdd adds two non-negative counters, capping at math.MaxInt64.
func satAdd(a, b int64) int64 {
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

// --- admins ---

// CreateAdmin adds an admin login. An existing username is ErrDuplicateName.
func (s *Store) CreateAdmin(ctx context.Context, username, password string) error {
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO admins(username, password_hash, created_at) VALUES (?, ?, ?)`,
		username, hash, time.Now().Unix())
	if err != nil {
		if strings.Contains(err.Error(), "admins.username") {
			return fmt.Errorf("%w: %s", ErrDuplicateName, username)
		}
		return fmt.Errorf("panel store: insert admin: %w", err)
	}
	return nil
}

// SetAdminPassword replaces an existing admin's password.
func (s *Store) SetAdminPassword(ctx context.Context, username, password string) error {
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE admins SET password_hash = ? WHERE username = ?`, hash, username)
	if err != nil {
		return fmt.Errorf("panel store: set admin password: %w", err)
	}
	return notFoundIfZero(res)
}

// VerifyAdmin returns nil when the username and password match. An unknown
// user and a wrong password both yield ErrBadCredentials.
func (s *Store) VerifyAdmin(ctx context.Context, username, password string) error {
	var hash []byte
	err := s.db.QueryRowContext(ctx, `SELECT password_hash FROM admins WHERE username = ?`, username).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		// Spend the same bcrypt time so response timing does not reveal
		// which usernames exist.
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
		return ErrBadCredentials
	}
	if err != nil {
		return fmt.Errorf("panel store: lookup admin: %w", err)
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil {
		return ErrBadCredentials
	}
	return nil
}

var dummyHash = sync.OnceValue(func() []byte {
	h, _ := bcrypt.GenerateFromPassword([]byte("veil"), bcrypt.DefaultCost)
	return h
})

func hashPassword(password string) ([]byte, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("panel store: bcrypt: %w", err)
	}
	return hash, nil
}

// --- helpers ---

func notFoundIfZero(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("panel store: rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func unixOrNull(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Unix()
}

func timeOrNil(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := time.Unix(v.Int64, 0)
	return &t
}
