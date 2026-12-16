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
	"strings"
	"time"

	"github.com/redstone-md/veil/core/internal/panelsync"
)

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
	// ProfileID is the node profile assigned, "" for none; ProfileStatus
	// the node's last report of the profile it runs, nil before a
	// protocol 2 node reported.
	ProfileID     string
	ProfileStatus *panelsync.ProfileStatus
}

// --- nodes and joining ---

const selectNodeSQL = `SELECT id, name, created_at, last_poll, last_seq, info, remote_addr, rate_bps, used_month,
    (SELECT COALESCE(group_concat(group_id), '') FROM (
        SELECT ng.group_id FROM node_groups ng JOIN groups g ON g.id = ng.group_id
        WHERE ng.node_id = nodes.id ORDER BY g.created_at, g.id)),
    full_sync_rev, COALESCE(profile_id, ''), profile_status FROM nodes`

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
		pstatus  sql.NullString
	)
	err := r.Scan(&n.ID, &n.Name, &created, &lastPoll, &n.LastSeq, &info, &n.RemoteAddr, &n.RateBps, &n.UsedMonth,
		&groups, &fullSync, &n.ProfileID, &pstatus)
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
	if pstatus.Valid {
		n.ProfileStatus = new(panelsync.ProfileStatus)
		if err := json.Unmarshal([]byte(pstatus.String), n.ProfileStatus); err != nil {
			return Node{}, fmt.Errorf("panel store: decode profile status: %w", err)
		}
	}
	if info.Valid {
		n.Info = new(panelsync.NodeInfo)
		if err := json.Unmarshal([]byte(info.String), n.Info); err != nil {
			return Node{}, fmt.Errorf("panel store: decode node info: %w", err)
		}
	}
	return n, nil
}
