package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

// ErrBadGrant is an admin with both a panel-wide role and workspace roles,
// with neither, or with a role that cannot be held in a workspace.
var ErrBadGrant = errors.New("panel store: an admin has a panel-wide role or workspace roles")

// WorkspaceGrant is a role an admin holds in one workspace.
type WorkspaceGrant struct {
	Workspace string
	Role      authz.Role
}

// checkAccess enforces that an admin has a panel-wide role or workspace
// roles, never both and never neither, and sorts the grants.
func checkAccess(a *Admin) error {
	if (a.Role == "") == (len(a.Grants) == 0) {
		return ErrBadGrant
	}
	seen := map[string]bool{}
	for _, g := range a.Grants {
		if !g.Role.ValidInWorkspace() || g.Workspace == "" || seen[g.Workspace] {
			return ErrBadGrant
		}
		seen[g.Workspace] = true
	}
	slices.SortFunc(a.Grants, func(x, y WorkspaceGrant) int { return strings.Compare(x.Workspace, y.Workspace) })
	return nil
}

// writeGrants replaces the admin's workspace roles. An unknown workspace is
// ErrUnknownWorkspace.
func writeGrants(ctx context.Context, tx *sqlTx, username string, grants []WorkspaceGrant) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM admin_workspace_roles WHERE admin = ?`, username); err != nil {
		return fmt.Errorf("panel store: clear admin grants: %w", err)
	}
	for _, g := range grants {
		var one int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM workspaces WHERE id = ?`, g.Workspace).Scan(&one); err != nil {
			return fmt.Errorf("panel store: lookup workspace: %w", err)
		}
		if one == 0 {
			return fmt.Errorf("%w: %s", ErrUnknownWorkspace, g.Workspace)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO admin_workspace_roles(admin, workspace_id, role) VALUES (?, ?, ?)`,
			username, g.Workspace, string(g.Role)); err != nil {
			return fmt.Errorf("panel store: add admin grant: %w", err)
		}
	}
	return nil
}

// AdminGrants returns the workspace roles of an admin, by workspace ID.
func (s *Store) AdminGrants(ctx context.Context, username string) ([]WorkspaceGrant, error) {
	m, err := grantsByAdmin(ctx, s.db, ` WHERE admin = ?`, username)
	return m[username], err
}

// grantsByAdmin maps admins to their workspace roles. filter is a WHERE
// clause over admin_workspace_roles, or empty for every admin.
func grantsByAdmin(ctx context.Context, q execer, filter string, args ...any) (map[string][]WorkspaceGrant, error) {
	rows, err := q.QueryContext(ctx, `SELECT admin, workspace_id, role FROM admin_workspace_roles`+filter+`
ORDER BY admin, workspace_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("panel store: admin grants: %w", err)
	}
	defer rows.Close()
	out := map[string][]WorkspaceGrant{}
	for rows.Next() {
		var (
			admin string
			g     WorkspaceGrant
		)
		if err := rows.Scan(&admin, &g.Workspace, &g.Role); err != nil {
			return nil, fmt.Errorf("panel store: scan admin grant: %w", err)
		}
		out[admin] = append(out[admin], g)
	}
	return out, rows.Err()
}
