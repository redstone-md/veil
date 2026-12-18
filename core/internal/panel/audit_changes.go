package panel

import (
	"net/http"
	"reflect"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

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
