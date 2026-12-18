package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redstone-md/veil/core/internal/nodeprofile"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// ErrProfileInUse means a node profile is still assigned to nodes.
var ErrProfileInUse = errors.New("panel store: profile is assigned to nodes")

// NodeProfile is a named set of node settings the panel pushes to the nodes
// it is assigned to. Revision grows with every change of Settings.
type NodeProfile struct {
	ID, Name    string
	Settings    nodeprofile.Settings
	Revision    int64
	CreatedAt   int64 // unix seconds
	UpdatedAt   int64
	NodeIDs     []string // the nodes it is assigned to
	rawSettings string
}

// profileIDPrefix starts every node profile ID.
const profileIDPrefix = "prof-"

// CreateNodeProfile stores a new profile at revision 1. The caller has
// validated s. A taken name is ErrDuplicateName.
func (s *Store) CreateNodeProfile(ctx context.Context, name string, settings nodeprofile.Settings, now time.Time) (NodeProfile, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return NodeProfile{}, fmt.Errorf("panel store: generate profile id: %w", err)
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return NodeProfile{}, err
	}
	p := NodeProfile{ID: profileIDPrefix + hex.EncodeToString(b[:]), Name: name, Settings: settings,
		Revision: 1, CreatedAt: now.Unix(), UpdatedAt: now.Unix()}
	_, err = s.db.ExecContext(ctx, `INSERT INTO node_profiles(id, name, settings, revision, created_at, updated_at)
        VALUES (?, ?, ?, 1, ?, ?)`, p.ID, name, string(raw), p.CreatedAt, p.UpdatedAt)
	if err := classifyProfileErr(s.db.d, err, name); err != nil {
		return NodeProfile{}, err
	}
	return p, nil
}

// UpdateNodeProfile renames a profile and replaces its settings, each when
// given; new settings that differ take the next revision. An unknown ID is
// ErrNotFound, a taken name ErrDuplicateName.
func (s *Store) UpdateNodeProfile(ctx context.Context, id string, name *string, settings *nodeprofile.Settings, now time.Time) (NodeProfile, error) {
	err := s.inTx(ctx, func(tx *sqlTx) error {
		cur, err := getNodeProfile(ctx, tx, id)
		if err != nil {
			return err
		}
		if name != nil {
			cur.Name = *name
		}
		raw := cur.rawSettings
		if settings != nil {
			b, err := json.Marshal(*settings)
			if err != nil {
				return err
			}
			if string(b) != raw {
				raw = string(b)
				cur.Revision++
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE node_profiles SET name = ?, settings = ?, revision = ?, updated_at = ? WHERE id = ?`,
			cur.Name, raw, cur.Revision, now.Unix(), id)
		return classifyProfileErr(tx.d, err, cur.Name)
	})
	if err != nil {
		return NodeProfile{}, err
	}
	return s.GetNodeProfile(ctx, id)
}

// DeleteNodeProfile removes a profile no node is assigned; one in use is
// ErrProfileInUse.
func (s *Store) DeleteNodeProfile(ctx context.Context, id string) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE profile_id = ?`, id).Scan(&n); err != nil {
			return fmt.Errorf("panel store: count profile nodes: %w", err)
		}
		if n > 0 {
			return ErrProfileInUse
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM node_profiles WHERE id = ?`, id)
		if err != nil {
			return fmt.Errorf("panel store: delete profile: %w", err)
		}
		return notFoundIfZero(res)
	})
}

// GetNodeProfile returns one profile; an unknown ID is ErrNotFound.
func (s *Store) GetNodeProfile(ctx context.Context, id string) (NodeProfile, error) {
	return getNodeProfile(ctx, s.db, id)
}

const selectProfileSQL = `SELECT id, name, settings, revision, created_at, updated_at,
    (SELECT COALESCE(string_agg(n.id, ',' ORDER BY n.id), '') FROM nodes n WHERE n.profile_id = node_profiles.id) FROM node_profiles`

func getNodeProfile(ctx context.Context, q execer, id string) (NodeProfile, error) {
	return scanNodeProfile(q.QueryRowContext(ctx, selectProfileSQL+` WHERE id = ?`, id))
}

// ListNodeProfiles returns every profile by name.
func (s *Store) ListNodeProfiles(ctx context.Context) ([]NodeProfile, error) {
	rows, err := s.db.QueryContext(ctx, selectProfileSQL+` ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("panel store: list profiles: %w", err)
	}
	defer rows.Close()
	var out []NodeProfile
	for rows.Next() {
		p, err := scanNodeProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func scanNodeProfile(r rowScanner) (NodeProfile, error) {
	var p NodeProfile
	var nodes string
	err := r.Scan(&p.ID, &p.Name, &p.rawSettings, &p.Revision, &p.CreatedAt, &p.UpdatedAt, &nodes)
	if errors.Is(err, sql.ErrNoRows) {
		return NodeProfile{}, ErrNotFound
	}
	if err != nil {
		return NodeProfile{}, fmt.Errorf("panel store: scan profile: %w", err)
	}
	if err := json.Unmarshal([]byte(p.rawSettings), &p.Settings); err != nil {
		return NodeProfile{}, fmt.Errorf("panel store: decode profile settings: %w", err)
	}
	p.NodeIDs = []string{}
	if nodes != "" {
		p.NodeIDs = strings.Split(nodes, ",") // node IDs are UUIDs
	}
	return p, nil
}

// SetNodeProfile assigns profileID to a node, "" for none. An unknown node
// or profile is ErrNotFound.
func (s *Store) SetNodeProfile(ctx context.Context, nodeID, profileID string) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		var ref any
		if profileID != "" {
			if _, err := getNodeProfile(ctx, tx, profileID); err != nil {
				return err
			}
			ref = profileID
		}
		res, err := tx.ExecContext(ctx, `UPDATE nodes SET profile_id = ? WHERE id = ?`, ref, nodeID)
		if err != nil {
			return fmt.Errorf("panel store: set node profile: %w", err)
		}
		return notFoundIfZero(res)
	})
}

// NodeProfileFor returns the profile assigned to a node as the poll answer
// carries it, nil for none.
func (s *Store) NodeProfileFor(ctx context.Context, nodeID string) (*panelsync.Profile, error) {
	var id sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT profile_id FROM nodes WHERE id = ?`, nodeID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !id.Valid) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("panel store: node profile: %w", err)
	}
	p, err := s.GetNodeProfile(ctx, id.String)
	if err != nil {
		return nil, err
	}
	return &panelsync.Profile{ID: p.ID, Revision: p.Revision, Settings: p.Settings}, nil
}

func classifyProfileErr(d *dialect, err error, name string) error {
	switch {
	case err == nil:
		return nil
	case d.isUnique(err, "node_profiles.name"):
		return fmt.Errorf("%w: %s", ErrDuplicateName, name)
	default:
		return fmt.Errorf("panel store: write profile: %w", err)
	}
}
