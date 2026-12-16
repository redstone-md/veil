package panel

import "github.com/redstone-md/veil/core/internal/panel/authz"

// routeRule is what a route requires of its caller. An empty perm admits
// anyone signed in; consoleOnly refuses API tokens, for actions that belong
// to a person at the console.
type routeRule struct {
	perm        authz.Permission
	consoleOnly bool
}

// publicRoutes need no credentials.
var publicRoutes = map[string]bool{
	"POST /api/login":  true,
	"GET /api/version": true,
}

// routeRules is the permission table: every authenticated route and what it
// requires. A route missing here is refused with 403 (TestEveryRouteHasARule
// keeps the two lists in step).
var routeRules = map[string]routeRule{
	"POST /api/logout":      {consoleOnly: true},
	"GET /api/me":           {},
	"POST /api/me/password": {consoleOnly: true},
	"GET /api/roles":        {},

	"GET /api/admins":                         {perm: authz.AdminsManage, consoleOnly: true},
	"POST /api/admins":                        {perm: authz.AdminsManage, consoleOnly: true},
	"PATCH /api/admins/{username}":            {perm: authz.AdminsManage, consoleOnly: true},
	"POST /api/admins/{username}/password":    {perm: authz.AdminsManage, consoleOnly: true},
	"DELETE /api/admins/{username}":           {perm: authz.AdminsManage, consoleOnly: true},
	"GET /api/tokens":                         {perm: authz.TokensManage, consoleOnly: true},
	"POST /api/tokens":                        {perm: authz.TokensManage, consoleOnly: true},
	"DELETE /api/tokens/{id}":                 {perm: authz.TokensManage, consoleOnly: true},
	"GET /api/overview":                       {perm: authz.OverviewRead},
	"GET /api/usage":                          {}, // the scope's read permission, checked by the handler
	"GET /api/usage/top":                      {perm: authz.UsersRead},
	"GET /api/users":                          {perm: authz.UsersRead},
	"POST /api/users":                         {perm: authz.UsersWrite},
	"GET /api/users/export":                   {perm: authz.UsersRead},
	"POST /api/users/import":                  {perm: authz.UsersWrite},
	"PATCH /api/users/{id}":                   {perm: authz.UsersBilling}, // fields past billing need users:write
	"POST /api/users/{id}/reset-key":          {perm: authz.UsersWrite},
	"POST /api/users/{id}/reset-usage":        {perm: authz.UsersBilling},
	"DELETE /api/users/{id}":                  {perm: authz.UsersDelete},
	"GET /api/users/{id}/link":                {perm: authz.UsersLinks},
	"GET /api/users/{id}/devices":             {perm: authz.UsersRead},
	"DELETE /api/users/{id}/devices/{device}": {perm: authz.UsersWrite},
	"GET /api/groups":                         {perm: authz.GroupsRead},
	"POST /api/groups":                        {perm: authz.GroupsWrite},
	"PATCH /api/groups/{id}":                  {perm: authz.GroupsWrite},
	"DELETE /api/groups/{id}":                 {perm: authz.GroupsWrite},
	"GET /api/defaults":                       {perm: authz.SettingsRead},
	"PUT /api/defaults":                       {perm: authz.SettingsWrite},
	"GET /api/nodes":                          {perm: authz.NodesRead},
	"POST /api/nodes":                         {perm: authz.NodesWrite},
	"PATCH /api/nodes/{id}":                   {perm: authz.NodesWrite},
	"DELETE /api/nodes/{id}":                  {perm: authz.NodesWrite},
	"POST /api/nodes/{id}/join-command":       {perm: authz.NodesWrite},
	"PUT /api/nodes/{id}/profile":             {perm: authz.NodesManage},
	"GET /api/nodes/{id}/commands":            {perm: authz.NodesManage},
	"POST /api/nodes/{id}/commands":           {perm: authz.NodesManage},
	"GET /api/nodes/{id}/commands/{command}":  {perm: authz.NodesManage}, // a logs command's output is the node's log
	"POST /api/nodes/commands":                {perm: authz.NodesManage},
	"GET /api/node-profiles":                  {perm: authz.NodesRead},
	"POST /api/node-profiles":                 {perm: authz.NodesManage},
	"PATCH /api/node-profiles/{id}":           {perm: authz.NodesManage},
	"DELETE /api/node-profiles/{id}":          {perm: authz.NodesManage},
	"GET /api/audit":                          {perm: authz.AuditRead},
	"GET /api/audit/export":                   {perm: authz.AuditRead},

	"GET /api/notifications/channels":               {perm: authz.NotificationsManage, consoleOnly: true},
	"POST /api/notifications/channels":              {perm: authz.NotificationsManage, consoleOnly: true},
	"PATCH /api/notifications/channels/{id}":        {perm: authz.NotificationsManage, consoleOnly: true},
	"DELETE /api/notifications/channels/{id}":       {perm: authz.NotificationsManage, consoleOnly: true},
	"POST /api/notifications/channels/{id}/secret":  {perm: authz.NotificationsManage, consoleOnly: true},
	"POST /api/notifications/channels/{id}/test":    {perm: authz.NotificationsManage, consoleOnly: true},
	"GET /api/notifications/channels/{id}/attempts": {perm: authz.NotificationsManage, consoleOnly: true},
	"GET /api/notifications/events":                 {perm: authz.NotificationsManage, consoleOnly: true},
	"GET /api/notifications/settings":               {perm: authz.NotificationsManage, consoleOnly: true},
	"PUT /api/notifications/settings":               {perm: authz.NotificationsManage, consoleOnly: true},
}
