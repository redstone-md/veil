// Package authz is the panel's authorization model: the permissions an API
// route can require, the built-in roles that grant them, and the rules for
// what an API token may carry. It is the one place the matrix is defined;
// the API enforces it per route and the console reads it from /api/roles.
//
// A role is granted panel-wide, or in one workspace (a tenant); see
// workspace.go and ADR-0009.
package authz

import (
	"slices"
)

// Permission names one kind of action on the panel, as "area:verb".
type Permission string

// The panel's permissions.
const (
	OverviewRead Permission = "overview:read"
	UsersRead    Permission = "users:read"
	UsersLinks   Permission = "users:links"   // read a user's connection link, which holds the private key
	UsersBilling Permission = "users:billing" // change quota, expiry and on-hold, reset traffic
	UsersWrite   Permission = "users:write"   // everything about a user but deleting it
	UsersDelete  Permission = "users:delete"
	GroupsRead   Permission = "groups:read"
	GroupsWrite  Permission = "groups:write"
	NodesRead    Permission = "nodes:read"
	NodesWrite   Permission = "nodes:write"
	// NodesManage runs a node remotely: profiles of its settings, restart,
	// update, drain and reading its log.
	NodesManage   Permission = "nodes:manage"
	SettingsRead  Permission = "settings:read"
	SettingsWrite Permission = "settings:write"
	AdminsManage  Permission = "admins:manage" // list, add, change and remove admins below owner
	OwnersManage  Permission = "owners:manage" // grant the owner role, or change or remove an owner
	TokensManage  Permission = "tokens:manage"
	AuditRead     Permission = "audit:read"   // read and export the audit log
	MetricsRead   Permission = "metrics:read" // scrape /metrics, for a Prometheus token
	// NotificationsManage configures webhooks and Telegram notifications,
	// whose secrets and bot tokens it handles.
	NotificationsManage Permission = "notifications:manage"
	// WorkspacesManage creates, renames and removes workspaces and sets
	// their quotas. It is never granted inside a workspace.
	WorkspacesManage Permission = "workspaces:manage"
	// BackupsManage schedules, takes, downloads and deletes snapshots of
	// the whole panel database, sealed keys and password hashes included.
	// Only owners hold it, never in a workspace, and no token can.
	BackupsManage Permission = "backups:manage"
)

// All is every permission, in the order the console lists them.
var All = []Permission{
	OverviewRead, UsersRead, UsersLinks, UsersBilling, UsersWrite, UsersDelete,
	GroupsRead, GroupsWrite, NodesRead, NodesWrite, NodesManage, SettingsRead, SettingsWrite,
	AdminsManage, OwnersManage, TokensManage, AuditRead, MetricsRead, NotificationsManage, WorkspacesManage,
	BackupsManage,
}

// Valid reports whether p is a known permission.
func (p Permission) Valid() bool { return slices.Contains(All, p) }

// TokenGrantable reports whether an API token may carry p. Managing admins
// and tokens stays with people signed in to the console, so a leaked token
// can never mint more access or lock its owners out; so do notification
// channels, which hold signing secrets and bot tokens and can send panel
// events anywhere, and backups, which carry the whole database.
func (p Permission) TokenGrantable() bool {
	return p != AdminsManage && p != OwnersManage && p != TokensManage && p != NotificationsManage && p != BackupsManage
}

// implies lists what a permission brings along: writing something means
// reading it, and a full user edit covers the billing fields.
var implies = map[Permission][]Permission{
	UsersLinks:    {UsersRead},
	UsersBilling:  {UsersRead},
	UsersWrite:    {UsersRead, UsersBilling},
	UsersDelete:   {UsersRead},
	GroupsWrite:   {GroupsRead},
	NodesWrite:    {NodesRead},
	NodesManage:   {NodesRead},
	SettingsWrite: {SettingsRead},
	OwnersManage:  {AdminsManage},
}

// Set is a set of permissions.
type Set map[Permission]bool

// NewSet returns the set of perms with everything they imply.
func NewSet(perms ...Permission) Set {
	s := Set{}
	var add func(p Permission)
	add = func(p Permission) {
		if s[p] {
			return
		}
		s[p] = true
		for _, q := range implies[p] {
			add(q)
		}
	}
	for _, p := range perms {
		add(p)
	}
	return s
}

// Has reports whether p is in the set.
func (s Set) Has(p Permission) bool { return s[p] }

// Covers reports whether every permission of other is in s.
func (s Set) Covers(other Set) bool {
	for p := range other {
		if !s[p] {
			return false
		}
	}
	return true
}

// Intersect returns the permissions in both s and other.
func (s Set) Intersect(other Set) Set {
	out := Set{}
	for p := range s {
		if other[p] {
			out[p] = true
		}
	}
	return out
}

// List returns the set's permissions in the order of All.
func (s Set) List() []Permission {
	out := make([]Permission, 0, len(s))
	for _, p := range All {
		if s[p] {
			out = append(out, p)
		}
	}
	return out
}
