package authz

import "slices"

// WorkspaceRoles are the roles an admin can hold inside a workspace. Owner
// is panel-wide only: it manages the other owners.
var WorkspaceRoles = []Role{RoleAdmin, RoleOperator, RoleViewer, RoleBilling}

// workspacePerms are the permissions a workspace grant can carry: what
// concerns the workspace's own users, groups, admins, tokens, audit
// entries and notification channels, and reading nodes and panel defaults.
// Running nodes, changing panel settings, scraping metrics, managing
// owners and managing workspaces stay with panel-wide roles.
var workspacePerms = NewSet(
	OverviewRead, UsersRead, UsersLinks, UsersBilling, UsersWrite, UsersDelete,
	GroupsRead, GroupsWrite, NodesRead, SettingsRead,
	AdminsManage, TokensManage, AuditRead, NotificationsManage,
)

// ValidInWorkspace reports whether r can be granted inside a workspace.
func (r Role) ValidInWorkspace() bool { return slices.Contains(WorkspaceRoles, r) }

// WorkspacePermissions returns what r grants inside a workspace: its
// permissions that a workspace grant can carry. A role that cannot be
// granted in a workspace grants nothing there.
func (r Role) WorkspacePermissions() Set {
	if !r.ValidInWorkspace() {
		return Set{}
	}
	return r.Permissions().Intersect(workspacePerms)
}

// InWorkspace reports whether p can be held inside a workspace.
func (p Permission) InWorkspace() bool { return workspacePerms[p] }
