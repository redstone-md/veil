package panel

import (
	"net/http"
	"reflect"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// auditAction is what a successful call of a route records: its action
// code, the kind of thing it acts on and the path value that names it.
type auditAction struct {
	action  string
	target  string
	idParam string
}

// auditActions maps every state-changing route to its audit action
// (TestEveryWriteRouteIsAudited keeps it complete). Handlers add the
// target's label and the detail through auditTarget and auditDetail.
var auditActions = map[string]auditAction{
	"POST /api/login":       {"auth.login", "admin", ""},
	"POST /api/logout":      {"auth.logout", "admin", ""},
	"POST /api/me/password": {"admin.password_change", "admin", ""},

	"POST /api/auth/2fa":                    {"auth.login", "admin", ""},
	"POST /api/auth/passkey":                {"auth.login", "admin", ""},
	"POST /api/auth/passkey/begin":          {"auth.passkey_challenge", "", ""},
	"POST /api/auth/oidc/start":             {"auth.oidc_start", "", ""},
	"POST /api/me/2fa/totp":                 {"auth.2fa_started", "admin", ""},
	"POST /api/me/2fa/totp/confirm":         {"auth.2fa_enabled", "admin", ""},
	"POST /api/me/2fa/totp/disable":         {"auth.2fa_disabled", "admin", ""},
	"POST /api/me/2fa/recovery-codes":       {"auth.recovery_codes_renewed", "admin", ""},
	"POST /api/me/passkeys/begin":           {"auth.passkey_challenge", "", ""},
	"POST /api/me/passkeys":                 {"auth.passkey_added", "passkey", ""},
	"DELETE /api/me/passkeys/{id}":          {"auth.passkey_removed", "passkey", "id"},
	"POST /api/me/oidc/link":                {"auth.oidc_link_start", "", ""},
	"DELETE /api/me/oidc/{id}":              {"auth.oidc_unlinked", "identity", "id"},
	"PUT /api/auth/settings":                {"auth.settings_update", "", ""},
	"POST /api/admins/{username}/2fa/reset": {"admin.2fa_reset", "admin", "username"},

	"POST /api/admins":                     {"admin.create", "admin", ""},
	"PATCH /api/admins/{username}":         {"admin.update", "admin", "username"},
	"POST /api/admins/{username}/password": {"admin.reset_password", "admin", "username"},
	"DELETE /api/admins/{username}":        {"admin.delete", "admin", "username"},
	"POST /api/tokens":                     {"token.create", "token", ""},
	"DELETE /api/tokens/{id}":              {"token.delete", "token", "id"},

	"POST /api/workspaces":        {"workspace.create", "workspace", ""},
	"PATCH /api/workspaces/{id}":  {"workspace.update", "workspace", "id"},
	"DELETE /api/workspaces/{id}": {"workspace.delete", "workspace", "id"},

	"POST /api/users":                         {"user.create", "user", ""},
	"POST /api/users/import":                  {"users.import", "", ""},
	"PATCH /api/users/{id}":                   {"user.update", "user", "id"},
	"POST /api/users/{id}/reset-key":          {"user.reset_key", "user", "id"},
	"POST /api/users/{id}/reset-usage":        {"user.reset_usage", "user", "id"},
	"DELETE /api/users/{id}":                  {"user.delete", "user", "id"},
	"DELETE /api/users/{id}/devices/{device}": {"user.remove_device", "user", "id"},

	"POST /api/groups":                  {"group.create", "group", ""},
	"PATCH /api/groups/{id}":            {"group.update", "group", "id"},
	"DELETE /api/groups/{id}":           {"group.delete", "group", "id"},
	"PUT /api/defaults":                 {"defaults.update", "", ""},
	"POST /api/nodes":                   {"node.create", "node", ""},
	"PATCH /api/nodes/{id}":             {"node.update", "node", "id"},
	"PUT /api/nodes/{id}/details":       {"node.set_details", "node", "id"},
	"DELETE /api/nodes/{id}":            {"node.delete", "node", "id"},
	"POST /api/nodes/{id}/join-command": {"node.join_command", "node", "id"},
	"PUT /api/nodes/{id}/profile":       {"node.set_profile", "node", "id"},
	"POST /api/nodes/{id}/commands":     {"node.command", "node", "id"},
	"POST /api/nodes/commands":          {"nodes.command", "", ""},
	"POST /api/node-profiles":           {"profile.create", "profile", ""},
	"PATCH /api/node-profiles/{id}":     {"profile.update", "profile", "id"},
	"DELETE /api/node-profiles/{id}":    {"profile.delete", "profile", "id"},

	"POST /api/notifications/channels":             {"channel.create", "channel", ""},
	"PATCH /api/notifications/channels/{id}":       {"channel.update", "channel", "id"},
	"DELETE /api/notifications/channels/{id}":      {"channel.delete", "channel", "id"},
	"POST /api/notifications/channels/{id}/secret": {"channel.rotate_secret", "channel", "id"},
	"POST /api/notifications/channels/{id}/test":   {"channel.test", "channel", "id"},
	"PUT /api/notifications/settings":              {"notifications.settings_update", "", ""},

	"PUT /api/backups/settings":  {"backup.settings_update", "", ""},
	"POST /api/backups":          {"backup.create", "backup", ""},
	"GET /api/backups/{name}":    {"backup.download", "backup", "name"},
	"DELETE /api/backups/{name}": {"backup.delete", "backup", "name"},
}

// change is one field's old and new value in an audit detail.
type change struct {
	From any `json:"from"`
	To   any `json:"to"`
}

// changes collects the fields an edit changed, for the "changes" key of an
// audit detail.
type changes map[string]any

// add records field when from and to differ. Pointers are compared and
// recorded by what they point at; a nil pointer is null.
func (c changes) add(field string, from, to any) {
	from, to = deref(from), deref(to)
	if !same(from, to) {
		c[field] = change{from, to}
	}
}

// fieldOnly records that field changed without its values, for text that
// may be long or private.
func (c changes) fieldOnly(field string, from, to any) {
	if !same(deref(from), deref(to)) {
		c[field] = true
	}
}

// auditChanges adds c to the request's audit detail, when it holds any.
func auditChanges(r *http.Request, c changes) {
	if len(c) > 0 {
		auditDetail(r, "changes", c)
	}
}

// same reports whether a and b are equal, counting a nil and an empty
// slice as the same.
func same(a, b any) bool {
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	if va.Kind() == reflect.Slice && vb.Kind() == reflect.Slice && va.Len() == 0 && vb.Len() == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}

func deref(v any) any {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer {
		return v
	}
	if rv.IsNil() {
		return nil
	}
	return rv.Elem().Interface()
}

// groupLabel is a group's name for an audit entry, or "" when it cannot be
// read; the entry is still written without it.
func (p *Panel) groupLabel(r *http.Request, id string) string {
	names, err := p.groupNames(r.Context())
	if err != nil {
		return ""
	}
	return names[id]
}

// auditDefaults records what a settings change changed, reading the
// settings as they now are.
func (p *Panel) auditDefaults(r *http.Request, before store.Defaults) {
	after, err := p.Store.GetDefaults(r.Context())
	if err != nil {
		return
	}
	c := changes{}
	c.add("group_id", before.GroupID, after.GroupID)
	c.add("device_limit", before.DeviceLimit, after.DeviceLimit)
	c.add("reset_strategy", before.ResetStrategy, after.ResetStrategy)
	c.add("audit_retention_days", before.AuditRetentionDays, after.AuditRetentionDays)
	c.add("usage_hourly_retention_days", before.UsageHourlyDays, after.UsageHourlyDays)
	c.add("usage_daily_retention_days", before.UsageDailyDays, after.UsageDailyDays)
	auditChanges(r, c)
}

// nodeLabel is the name of a joined or waiting node, or "" when it cannot
// be read.
func (p *Panel) nodeLabel(r *http.Request, id string) string {
	nodes, pending, err := p.allNodes(r.Context())
	if err != nil {
		return ""
	}
	for _, n := range nodes {
		if n.ID == id {
			return n.Name
		}
	}
	for _, jt := range pending {
		if jt.ID == id {
			return jt.Name
		}
	}
	return ""
}
