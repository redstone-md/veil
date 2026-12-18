package panel

import (
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/notify"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// route is one operator API endpoint, declared once: its method and
// ServeMux path and its handler, who may call it, what a successful call
// records in the audit log, and what it does. apiHandler serves the routes
// apiRoutes declares and takes the access check and the audit entry from
// them.
type route struct {
	method  string
	path    string
	handler http.HandlerFunc
	rule    routeRule
	audit   auditAction // zero for a route whose success is not recorded
	summary string      // one line for API documentation
	// request and response are the types of the JSON bodies, for API
	// documentation; nil when there is none or it has no named type.
	request, response reflect.Type
	status            int // the success status; 0 is 200
	// alternate is a second success answer, as login's 200 beside its 204;
	// nil for a route with one.
	alternate *alternateAnswer
}

// alternateAnswer is a route's second success answer, for API
// documentation: its status, the type of its body and when it is given.
type alternateAnswer struct {
	status int
	body   reflect.Type
	when   string
}

// routeRule is who may call a route. public admits anyone, with no
// credentials; signedIn admits anyone signed in; otherwise the caller
// needs perm. A rule with none of the three refuses everyone, so a route
// stays closed until it is given one. consoleOnly refuses API tokens, for
// actions that belong to a person at the console; panelOnly refuses
// workspace admins, for what concerns the whole panel. object names the
// kind of thing the {id} path value is: the route then also needs perm in
// that thing's workspace, and a workspace admin gets 404 for one outside
// their workspaces (see guardObject). enroll admits a session that may
// only set up a second factor (see ADR-0010); every other route refuses
// one.
type routeRule struct {
	public      bool
	signedIn    bool
	perm        authz.Permission
	consoleOnly bool
	panelOnly   bool
	object      string
	enroll      bool
}

// auditAction is what a successful call of a route records: its action
// code, the kind of thing it acts on and the path value that names it.
// Handlers add the target's label and the detail through auditTarget and
// auditDetail.
type auditAction struct {
	action  string
	target  string
	idParam string
}

// records is the audit action of a route acting on a thing of kind target
// ("" for none); the route's first path value names the thing.
func records(action, target string) auditAction {
	return auditAction{action: action, target: target}
}

func newRoute(method, path string, h http.HandlerFunc, rule routeRule, summary string) route {
	return route{method: method, path: path, handler: h, rule: rule, summary: summary}
}

// pattern is rt's ServeMux pattern, "METHOD /path".
func (rt route) pattern() string { return rt.method + " " + rt.path }

// get declares a read, whose success is recorded only when audited says so.
func get(path string, h http.HandlerFunc, rule routeRule, summary string) route {
	return newRoute(http.MethodGet, path, h, rule, summary)
}

// post, put, patch and del declare writes, so each takes the audit action
// a successful call records. A delete answers 204.
func post(path string, h http.HandlerFunc, rule routeRule, a auditAction, summary string) route {
	return newRoute(http.MethodPost, path, h, rule, summary).audited(a)
}

func put(path string, h http.HandlerFunc, rule routeRule, a auditAction, summary string) route {
	return newRoute(http.MethodPut, path, h, rule, summary).audited(a)
}

func patch(path string, h http.HandlerFunc, rule routeRule, a auditAction, summary string) route {
	return newRoute(http.MethodPatch, path, h, rule, summary).audited(a)
}

func del(path string, h http.HandlerFunc, rule routeRule, a auditAction, summary string) route {
	return newRoute(http.MethodDelete, path, h, rule, summary).audited(a).answers(http.StatusNoContent)
}

// audited records a successful call of rt as a, naming the target by the
// path's first path value.
func (rt route) audited(a auditAction) route {
	if _, rest, ok := strings.Cut(rt.path, "{"); ok {
		a.idParam, _, _ = strings.Cut(rest, "}")
	}
	rt.audit = a
	return rt
}

// accepts and returns describe rt's JSON request and response bodies by
// a value of their type.
func (rt route) accepts(body any) route { rt.request = reflect.TypeOf(body); return rt }
func (rt route) returns(body any) route { rt.response = reflect.TypeOf(body); return rt }

// answers declares rt's success status when it is not 200.
func (rt route) answers(status int) route { rt.status = status; return rt }

// orAnswers declares rt's second success answer: status with a body of
// body's type, given when the sentence when says.
func (rt route) orAnswers(status int, body any, when string) route {
	rt.alternate = &alternateAnswer{status, reflect.TypeOf(body), when}
	return rt
}

func (rt route) successStatus() int {
	if rt.status == 0 {
		return http.StatusOK
	}
	return rt.status
}

// Common rules.
var (
	publicRule   = routeRule{public: true}
	signedInRule = routeRule{signedIn: true}
)

// apiRoutes declares every operator API endpoint.
func (p *Panel) apiRoutes() []route {
	return slices.Concat(p.accountRoutes(), p.userRoutes(), p.nodeRoutes(), p.logRoutes(), p.backupRoutes(), p.signInRoutes())
}

// accountRoutes are the routes of signing in, admins, API tokens and
// workspaces.
func (p *Panel) accountRoutes() []route {
	admins := routeRule{perm: authz.AdminsManage, consoleOnly: true}
	tokens := routeRule{perm: authz.TokensManage, consoleOnly: true}
	workspaces := routeRule{perm: authz.WorkspacesManage, panelOnly: true}
	return []route{
		post("/api/login", p.handleLogin, publicRule, records("auth.login", "admin"), "Sign in with a username and password").
			accepts(loginRequest{}).answers(http.StatusNoContent).orAnswers(http.StatusOK, secondStepView{},
			`Signed in only part way: next is "2fa" for an admin with a second factor, who finishes at POST /api/auth/2fa `+
				`or with a passkey, or "enroll" (and nothing else) when the panel requires a second factor the admin has yet to set up.`),
		post("/api/logout", p.handleLogout, routeRule{signedIn: true, consoleOnly: true, enroll: true},
			records("auth.logout", "admin"), "Sign out of the console").answers(http.StatusNoContent),
		get("/api/version", p.handleVersion, publicRule, "The panel's version").returns(versionView{}),
		get("/api/openapi.json", p.handleOpenAPI, signedInRule, "This API described as OpenAPI 3.1"),
		get("/api/me", p.handleMe, routeRule{signedIn: true, enroll: true}, "The caller, their role and workspaces").returns(meView{}),
		post("/api/me/password", p.handleChangeOwnPassword, routeRule{signedIn: true, consoleOnly: true},
			records("admin.password_change", "admin"), "Change the caller's password").accepts(passwordChange{}).
			answers(http.StatusNoContent),
		get("/api/roles", p.handleRoles, signedInRule, "The roles and the permissions each grants").returns(rolesView{}),

		get("/api/admins", p.handleListAdmins, admins, "List admins; a workspace admin sees theirs").returns([]adminView{}),
		post("/api/admins", p.handleCreateAdmin, admins, records("admin.create", "admin"), "Add an admin").
			accepts(adminRequest{}).returns(passwordAnswer{}).answers(http.StatusCreated),
		patch("/api/admins/{username}", p.handlePatchAdmin, admins, records("admin.update", "admin"),
			"Change an admin's role, workspaces or status").accepts(adminPatch{}).returns(adminView{}),
		post("/api/admins/{username}/password", p.handleResetAdminPassword, admins, records("admin.reset_password", "admin"),
			"Set or generate another admin's password").accepts(passwordRequest{}).returns(passwordAnswer{}),
		del("/api/admins/{username}", p.handleDeleteAdmin, admins, records("admin.delete", "admin"), "Remove an admin"),
		get("/api/tokens", p.handleListTokens, tokens, "List the API tokens the caller may see").returns([]tokenView{}),
		post("/api/tokens", p.handleCreateToken, tokens, records("token.create", "token"),
			"Issue an API token for a role or a list of scopes; the secret is answered once").
			accepts(tokenRequest{}).returns(tokenIssued{}).answers(http.StatusCreated),
		del("/api/tokens/{id}", p.handleDeleteToken, tokens, records("token.delete", "token"), "Revoke an API token"),

		get("/api/workspaces", p.handleListWorkspaces, signedInRule, "List the caller's workspaces with quotas and usage").
			returns([]workspaceView{}),
		post("/api/workspaces", p.handleCreateWorkspace, workspaces, records("workspace.create", "workspace"),
			"Create a workspace").accepts(workspaceRequest{}).returns(workspaceView{}).answers(http.StatusCreated),
		patch("/api/workspaces/{id}", p.handlePatchWorkspace, workspaces, records("workspace.update", "workspace"),
			"Rename a workspace or replace its quota").accepts(workspacePatch{}).returns(workspaceView{}),
		del("/api/workspaces/{id}", p.handleDeleteWorkspace, workspaces, records("workspace.delete", "workspace"),
			"Delete an empty workspace"),
	}
}

// userRule is the rule of a route on the user its {id} names.
func userRule(perm authz.Permission) routeRule {
	return routeRule{perm: perm, object: store.ObjectUser}
}

// userWriteRoutes are the single-user writes the bulk route also applies,
// each as its own route serves it (see bulkUserActions).
type userWriteRoutes struct {
	patch, resetUsage, delete route
}

func (p *Panel) userWriteRoutes() userWriteRoutes {
	return userWriteRoutes{
		// Fields past billing need users:write, checked by the handler.
		patch: patch("/api/users/{id}", p.handlePatchUser, userRule(authz.UsersBilling), records("user.update", "user"),
			"Change a user's settings").accepts(userPatch{}).returns(userView{}),
		resetUsage: post("/api/users/{id}/reset-usage", p.handleResetUsage, userRule(authz.UsersBilling),
			records("user.reset_usage", "user"), "Zero a user's traffic and start a new usage period").returns(userView{}),
		delete: del("/api/users/{id}", p.handleDeleteUser, userRule(authz.UsersDelete), records("user.delete", "user"),
			"Delete a user"),
	}
}

// userRoutes are the routes of users, groups and the defaults for them.
func (p *Panel) userRoutes() []route {
	writes := p.userWriteRoutes()
	group := routeRule{perm: authz.GroupsWrite, object: store.ObjectGroup}
	return []route{
		get("/api/overview", p.handleOverview, routeRule{perm: authz.OverviewRead}, "Fleet or workspace figures for the dashboard").
			returns(overviewView{}),
		// The scope's read permission is checked by the handler.
		get("/api/usage", p.handleUsage, signedInRule, "Traffic history of the fleet, a node or a user").returns(usageView{}),
		get("/api/usage/top", p.handleTopUsers, routeRule{perm: authz.UsersRead}, "The users with the most traffic in a range").
			returns(topUsersView{}),
		get("/api/users", p.handleListUsers, routeRule{perm: authz.UsersRead}, "List users").returns([]userView{}),
		post("/api/users", p.handleCreateUser, routeRule{perm: authz.UsersWrite}, records("user.create", "user"),
			"Create a user with a fresh key").accepts(userRequest{}).returns(userView{}).answers(http.StatusCreated),
		get("/api/users/count", p.handleCountUsers, routeRule{perm: authz.UsersRead}, "Count users without listing them").
			returns(userCount{}),
		get("/api/users/export", p.handleExportUsers, routeRule{perm: authz.UsersRead}, "Export users as CSV or JSON"),
		post("/api/users/import", p.handleImportUsers, routeRule{perm: authz.UsersWrite}, records("users.import", ""),
			"Import users from CSV or JSON, or check an import without writing").accepts(importRequest{}).returns(importReport{}),
		// The action's permission is checked by the handler, per user in
		// the user's workspace, and each user's change is recorded as its
		// own route records it.
		post("/api/users/bulk", p.handleBulkUsers, signedInRule, records("users.bulk", ""),
			"Edit, extend, tag, reset the usage of, or delete many users; each user answers on its own").
			accepts(bulkUsersRequest{}).returns(bulkUsersAnswer{}),
		writes.patch,
		post("/api/users/{id}/reset-key", p.handleResetKey, userRule(authz.UsersWrite), records("user.reset_key", "user"),
			"Give a user a new key, invalidating their links").returns(userView{}),
		writes.resetUsage,
		writes.delete,
		get("/api/users/{id}/link", p.handleUserLink, userRule(authz.UsersLinks), "A user's connection link and its QR code").
			returns(userLink{}),
		get("/api/users/{id}/devices", p.handleListDevices, userRule(authz.UsersRead), "List a user's devices").returns([]deviceView{}),
		del("/api/users/{id}/devices/{device}", p.handleRemoveDevice, userRule(authz.UsersWrite), records("user.remove_device", "user"),
			"Free a device's slot"),
		get("/api/groups", p.handleListGroups, routeRule{perm: authz.GroupsRead}, "List groups with their node and user counts").
			returns([]groupView{}),
		post("/api/groups", p.handleCreateGroup, routeRule{perm: authz.GroupsWrite}, records("group.create", "group"),
			"Create a group").accepts(groupBody{}).returns(groupView{}).answers(http.StatusCreated),
		patch("/api/groups/{id}", p.handleRenameGroup, group, records("group.update", "group"), "Rename a group").
			accepts(groupBody{}).returns(groupView{}),
		del("/api/groups/{id}", p.handleDeleteGroup, group, records("group.delete", "group"), "Delete a group no node is in"),
		get("/api/defaults", p.handleGetDefaults, routeRule{perm: authz.SettingsRead}, "The panel's defaults for new users and retention").
			returns(defaultsBody{}),
		put("/api/defaults", p.handlePutDefaults, routeRule{perm: authz.SettingsWrite, panelOnly: true}, records("defaults.update", ""),
			"Change the panel's defaults").accepts(defaultsBody{}).returns(defaultsBody{}),
	}
}

// nodeRoutes are the routes of nodes and node profiles, which belong to the
// panel.
func (p *Panel) nodeRoutes() []route {
	nodes := func(perm authz.Permission) routeRule { return routeRule{perm: perm, panelOnly: true} }
	return []route{
		// A workspace admin sees the nodes of their groups.
		get("/api/nodes", p.handleListNodes, routeRule{perm: authz.NodesRead}, "List nodes and the nodes waiting to join"),
		post("/api/nodes", p.handleCreateNode, nodes(authz.NodesWrite), records("node.create", "node"),
			"Add a node and answer its join command").accepts(nodeRequest{}).returns(joinCommandView{}).answers(http.StatusCreated),
		patch("/api/nodes/{id}", p.handlePatchNode, nodes(authz.NodesWrite), records("node.update", "node"),
			"Set the groups a node is in").accepts(nodeGroups{}).returns(nodeView{}),
		put("/api/nodes/{id}/details", p.handleSetNodeDetails, nodes(authz.NodesManage), records("node.set_details", "node"),
			"Set a node's location, costs and traffic cap").accepts(nodeDetailsRequest{}).returns(nodeView{}),
		// Costs are the panel's.
		get("/api/nodes/billing", p.handleNodeBilling, nodes(authz.NodesRead), "The fleet's costs and coming renewals").
			returns(fleetBillingView{}),
		del("/api/nodes/{id}", p.handleDeleteNode, nodes(authz.NodesWrite), records("node.delete", "node"), "Remove a node"),
		post("/api/nodes/{id}/join-command", p.handleNewJoinCommand, nodes(authz.NodesWrite), records("node.join_command", "node"),
			"Issue a new join command for a node").returns(joinCommandView{}),
		put("/api/nodes/{id}/profile", p.handleSetNodeProfile, nodes(authz.NodesManage), records("node.set_profile", "node"),
			"Apply a profile to a node").accepts(profileChoice{}).returns(nodeView{}),
		get("/api/nodes/{id}/commands", p.handleListCommands, nodes(authz.NodesManage), "List the commands sent to a node").
			returns([]commandView{}),
		post("/api/nodes/{id}/commands", p.handleQueueCommand, nodes(authz.NodesManage), records("node.command", "node"),
			"Send a command to a node").accepts(commandRequest{}).returns(commandView{}).answers(http.StatusCreated),
		// A logs command's output is the node's log.
		get("/api/nodes/{id}/commands/{command}", p.handleGetCommand, nodes(authz.NodesManage), "A command and its output").
			returns(commandView{}),
		post("/api/nodes/commands", p.handleBulkCommand, nodes(authz.NodesManage), records("nodes.command", ""),
			"Send a command to several nodes").accepts(bulkCommandRequest{}).returns(bulkCommandAnswer{}),
		get("/api/node-profiles", p.handleListProfiles, nodes(authz.NodesRead), "List node profiles").returns([]profileView{}),
		post("/api/node-profiles", p.handleCreateProfile, nodes(authz.NodesManage), records("profile.create", "profile"),
			"Create a node profile").accepts(profileRequest{}).returns(profileView{}).answers(http.StatusCreated),
		patch("/api/node-profiles/{id}", p.handlePatchProfile, nodes(authz.NodesManage), records("profile.update", "profile"),
			"Change a node profile").accepts(profileRequest{}).returns(profileView{}),
		del("/api/node-profiles/{id}", p.handleDeleteProfile, nodes(authz.NodesManage), records("profile.delete", "profile"),
			"Delete a node profile no node uses"),
	}
}

// logRoutes are the routes of the audit log and the notifications sent
// from it.
func (p *Panel) logRoutes() []route {
	channels := routeRule{perm: authz.NotificationsManage, consoleOnly: true}
	channel := routeRule{perm: authz.NotificationsManage, consoleOnly: true, object: store.ObjectChannel}
	// The thresholds are the panel's: a workspace admin reads the ones
	// their channels fire at, and only a panel-wide admin changes them.
	notifySettings := routeRule{perm: authz.NotificationsManage, consoleOnly: true, panelOnly: true}
	return []route{
		get("/api/audit", p.handleListAudit, routeRule{perm: authz.AuditRead}, "Page through the audit log").returns(auditPage{}),
		get("/api/audit/export", p.handleExportAudit, routeRule{perm: authz.AuditRead}, "Export the audit log as CSV or JSON"),

		get("/api/notifications/channels", p.handleListChannels, channels, "List notification channels").returns([]channelView{}),
		post("/api/notifications/channels", p.handleCreateChannel, channels, records("channel.create", "channel"),
			"Add a webhook or Telegram channel").accepts(channelBody{}).returns(channelView{}).answers(http.StatusCreated),
		patch("/api/notifications/channels/{id}", p.handlePatchChannel, channel, records("channel.update", "channel"),
			"Change a channel").accepts(channelBody{}).returns(channelView{}),
		del("/api/notifications/channels/{id}", p.handleDeleteChannel, channel, records("channel.delete", "channel"),
			"Delete a channel"),
		post("/api/notifications/channels/{id}/secret", p.handleRotateSecret, channel, records("channel.rotate_secret", "channel"),
			"Replace a webhook's signing secret; the new one is answered once").returns(channelView{}),
		post("/api/notifications/channels/{id}/test", p.handleTestChannel, channel, records("channel.test", "channel"),
			"Send a test message through a channel").returns(testAttempts{}),
		get("/api/notifications/channels/{id}/attempts", p.handleListAttempts, channel, "A channel's recent deliveries").
			returns([]attemptView{}),
		get("/api/notifications/events", p.handleEventTypes, channels, "The event types a channel can subscribe to").
			returns([]notify.EventType{}),
		get("/api/notifications/settings", p.handleGetNotifySettings, channels, "The panel's notification thresholds").
			returns(notifySettingsBody{}),
		put("/api/notifications/settings", p.handlePutNotifySettings, notifySettings, records("notifications.settings_update", ""),
			"Change the notification thresholds").accepts(notifySettingsBody{}).returns(notifySettingsBody{}),
	}
}
