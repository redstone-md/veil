package authz

import "slices"

// Role is a built-in set of permissions an admin holds.
type Role string

// The built-in roles, from most to least access.
const (
	// RoleOwner can do everything, including managing other owners.
	RoleOwner Role = "owner"
	// RoleAdmin can do everything but grant, change or remove the owner role.
	RoleAdmin Role = "admin"
	// RoleOperator runs the service day to day: users, nodes and groups,
	// with no say over admins, API tokens or panel settings, and no view of
	// the audit log, which records what every admin does.
	RoleOperator Role = "operator"
	// RoleViewer sees everything an operator sees, except users' private
	// links, and changes nothing.
	RoleViewer Role = "viewer"
	// RoleBilling reads like a viewer and manages what a customer pays for:
	// traffic limits, expiry and on-hold days, and traffic resets.
	RoleBilling Role = "billing"
)

// Roles lists the built-in roles in the order the console shows them.
var Roles = []Role{RoleOwner, RoleAdmin, RoleOperator, RoleViewer, RoleBilling}

// readAll is what every role can see.
var readAll = []Permission{OverviewRead, UsersRead, GroupsRead, NodesRead, SettingsRead}

// grants is the permission matrix. Each role lists its permissions; NewSet
// adds the implied ones.
var grants = map[Role][]Permission{
	RoleOwner: All,
	RoleAdmin: {
		OverviewRead, UsersLinks, UsersWrite, UsersDelete, GroupsWrite, NodesWrite, NodesManage,
		SettingsWrite, AdminsManage, TokensManage, AuditRead, MetricsRead, NotificationsManage, WorkspacesManage,
	},
	RoleOperator: {OverviewRead, UsersLinks, UsersWrite, UsersDelete, GroupsWrite, NodesWrite, NodesManage, SettingsRead},
	RoleViewer:   readAll,
	RoleBilling:  append(slices.Clone(readAll), UsersBilling),
}

// Valid reports whether r is a built-in role.
func (r Role) Valid() bool { return slices.Contains(Roles, r) }

// Permissions returns the permissions the role grants; an unknown role
// grants none.
func (r Role) Permissions() Set { return NewSet(grants[r]...) }

// Can reports whether the role grants p.
func (r Role) Can(p Permission) bool { return r.Permissions().Has(p) }
