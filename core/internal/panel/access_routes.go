package panel

import (
	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// routeRule is what a route requires of its caller. An empty perm admits
// anyone signed in; consoleOnly refuses API tokens, for actions that belong
// to a person at the console; panelOnly refuses workspace admins, for what
// concerns the whole panel. object names the kind of thing the {id} path
// value is: the route then also needs perm in that thing's workspace, and
// a workspace admin gets 404 for one outside their workspaces (see
// guardObject). enroll admits a session that may only set up a second
// factor (see ADR-0010); every other route refuses one.
type routeRule struct {
	perm        authz.Permission
	consoleOnly bool
	panelOnly   bool
	object      string
	enroll      bool
}

// publicRoutes need no credentials: the sign-in steps, each of which
// proves who is signing in on its own, and the version.
var publicRoutes = map[string]bool{
	"POST /api/login":              true,
	"GET /api/version":             true,
	"GET /api/auth/methods":        true,
	"POST /api/auth/2fa":           true,
	"POST /api/auth/passkey/begin": true,
	"POST /api/auth/passkey":       true,
	"POST /api/auth/oidc/start":    true,
	// A redirect from the identity provider: a GET, so outside the JSON
	// rule; the state it carries must match the cookie its start set.
	"GET /api/auth/oidc/callback": true,
}

// routeRules is the permission table: every authenticated route and what it
// requires. A route missing here is refused with 403 (TestEveryRouteHasARule
// keeps the two lists in step).
var routeRules = map[string]routeRule{
	"POST /api/logout":      {consoleOnly: true, enroll: true},
	"GET /api/me":           {enroll: true},
	"POST /api/me/password": {consoleOnly: true},
	"GET /api/roles":        {},

	"GET /api/me/2fa":                       {consoleOnly: true, enroll: true},
	"POST /api/me/2fa/totp":                 {consoleOnly: true, enroll: true},
	"POST /api/me/2fa/totp/confirm":         {consoleOnly: true, enroll: true},
	"POST /api/me/2fa/totp/disable":         {consoleOnly: true},
	"POST /api/me/2fa/recovery-codes":       {consoleOnly: true},
	"POST /api/me/passkeys/begin":           {consoleOnly: true, enroll: true},
	"POST /api/me/passkeys":                 {consoleOnly: true, enroll: true},
	"DELETE /api/me/passkeys/{id}":          {consoleOnly: true},
	"POST /api/me/oidc/link":                {consoleOnly: true},
	"DELETE /api/me/oidc/{id}":              {consoleOnly: true},
	"GET /api/auth/settings":                {perm: authz.OwnersManage, consoleOnly: true, panelOnly: true},
	"PUT /api/auth/settings":                {perm: authz.OwnersManage, consoleOnly: true, panelOnly: true},
	"POST /api/admins/{username}/2fa/reset": {perm: authz.OwnersManage, consoleOnly: true, panelOnly: true},

	"GET /api/admins":                      {perm: authz.AdminsManage, consoleOnly: true}, // a workspace admin sees theirs
	"POST /api/admins":                     {perm: authz.AdminsManage, consoleOnly: true},
	"PATCH /api/admins/{username}":         {perm: authz.AdminsManage, consoleOnly: true},
	"POST /api/admins/{username}/password": {perm: authz.AdminsManage, consoleOnly: true},
	"DELETE /api/admins/{username}":        {perm: authz.AdminsManage, consoleOnly: true},
	"GET /api/tokens":                      {perm: authz.TokensManage, consoleOnly: true},
	"POST /api/tokens":                     {perm: authz.TokensManage, consoleOnly: true},
	"DELETE /api/tokens/{id}":              {perm: authz.TokensManage, consoleOnly: true},

	"GET /api/workspaces":         {}, // the caller's own workspaces
	"POST /api/workspaces":        {perm: authz.WorkspacesManage, panelOnly: true},
	"PATCH /api/workspaces/{id}":  {perm: authz.WorkspacesManage, panelOnly: true},
	"DELETE /api/workspaces/{id}": {perm: authz.WorkspacesManage, panelOnly: true},

	"GET /api/overview":                       {perm: authz.OverviewRead},
	"GET /api/usage":                          {}, // the scope's read permission, checked by the handler
	"GET /api/usage/top":                      {perm: authz.UsersRead},
	"GET /api/users":                          {perm: authz.UsersRead},
	"POST /api/users":                         {perm: authz.UsersWrite},
	"GET /api/users/export":                   {perm: authz.UsersRead},
	"POST /api/users/import":                  {perm: authz.UsersWrite},
	"PATCH /api/users/{id}":                   {perm: authz.UsersBilling, object: store.ObjectUser}, // fields past billing need users:write
	"POST /api/users/{id}/reset-key":          {perm: authz.UsersWrite, object: store.ObjectUser},
	"POST /api/users/{id}/reset-usage":        {perm: authz.UsersBilling, object: store.ObjectUser},
	"DELETE /api/users/{id}":                  {perm: authz.UsersDelete, object: store.ObjectUser},
	"GET /api/users/{id}/link":                {perm: authz.UsersLinks, object: store.ObjectUser},
	"GET /api/users/{id}/devices":             {perm: authz.UsersRead, object: store.ObjectUser},
	"DELETE /api/users/{id}/devices/{device}": {perm: authz.UsersWrite, object: store.ObjectUser},
	"GET /api/groups":                         {perm: authz.GroupsRead},
	"POST /api/groups":                        {perm: authz.GroupsWrite},
	"PATCH /api/groups/{id}":                  {perm: authz.GroupsWrite, object: store.ObjectGroup},
	"DELETE /api/groups/{id}":                 {perm: authz.GroupsWrite, object: store.ObjectGroup},
	"GET /api/defaults":                       {perm: authz.SettingsRead},
	"PUT /api/defaults":                       {perm: authz.SettingsWrite, panelOnly: true},
	"GET /api/nodes":                          {perm: authz.NodesRead}, // a workspace admin sees the nodes of their groups
	"POST /api/nodes":                         {perm: authz.NodesWrite, panelOnly: true},
	"PATCH /api/nodes/{id}":                   {perm: authz.NodesWrite, panelOnly: true},
	"PUT /api/nodes/{id}/details":             {perm: authz.NodesManage, panelOnly: true},
	"GET /api/nodes/billing":                  {perm: authz.NodesRead, panelOnly: true}, // costs are the panel's
	"DELETE /api/nodes/{id}":                  {perm: authz.NodesWrite, panelOnly: true},
	"POST /api/nodes/{id}/join-command":       {perm: authz.NodesWrite, panelOnly: true},
	"PUT /api/nodes/{id}/profile":             {perm: authz.NodesManage, panelOnly: true},
	"GET /api/nodes/{id}/commands":            {perm: authz.NodesManage, panelOnly: true},
	"POST /api/nodes/{id}/commands":           {perm: authz.NodesManage, panelOnly: true},
	"GET /api/nodes/{id}/commands/{command}":  {perm: authz.NodesManage, panelOnly: true}, // a logs command's output is the node's log
	"POST /api/nodes/commands":                {perm: authz.NodesManage, panelOnly: true},
	"GET /api/node-profiles":                  {perm: authz.NodesRead, panelOnly: true},
	"POST /api/node-profiles":                 {perm: authz.NodesManage, panelOnly: true},
	"PATCH /api/node-profiles/{id}":           {perm: authz.NodesManage, panelOnly: true},
	"DELETE /api/node-profiles/{id}":          {perm: authz.NodesManage, panelOnly: true},
	"GET /api/audit":                          {perm: authz.AuditRead},
	"GET /api/audit/export":                   {perm: authz.AuditRead},

	"GET /api/notifications/channels":               {perm: authz.NotificationsManage, consoleOnly: true},
	"POST /api/notifications/channels":              {perm: authz.NotificationsManage, consoleOnly: true},
	"PATCH /api/notifications/channels/{id}":        {perm: authz.NotificationsManage, consoleOnly: true, object: store.ObjectChannel},
	"DELETE /api/notifications/channels/{id}":       {perm: authz.NotificationsManage, consoleOnly: true, object: store.ObjectChannel},
	"POST /api/notifications/channels/{id}/secret":  {perm: authz.NotificationsManage, consoleOnly: true, object: store.ObjectChannel},
	"POST /api/notifications/channels/{id}/test":    {perm: authz.NotificationsManage, consoleOnly: true, object: store.ObjectChannel},
	"GET /api/notifications/channels/{id}/attempts": {perm: authz.NotificationsManage, consoleOnly: true, object: store.ObjectChannel},
	"GET /api/notifications/events":                 {perm: authz.NotificationsManage, consoleOnly: true},
	"GET /api/notifications/settings":               {perm: authz.NotificationsManage, consoleOnly: true, panelOnly: true},
	"PUT /api/notifications/settings":               {perm: authz.NotificationsManage, consoleOnly: true, panelOnly: true},

	"GET /api/backups":           {perm: authz.BackupsManage, consoleOnly: true, panelOnly: true},
	"PUT /api/backups/settings":  {perm: authz.BackupsManage, consoleOnly: true, panelOnly: true},
	"POST /api/backups":          {perm: authz.BackupsManage, consoleOnly: true, panelOnly: true},
	"GET /api/backups/{name}":    {perm: authz.BackupsManage, consoleOnly: true, panelOnly: true},
	"DELETE /api/backups/{name}": {perm: authz.BackupsManage, consoleOnly: true, panelOnly: true},
}
