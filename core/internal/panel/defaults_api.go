package panel

import (
	"errors"
	"net/http"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// defaultsBody is the panel-wide settings on GET and PUT /api/defaults.
// On PUT an empty strategy and a zero retention keep the current value.
type defaultsBody struct {
	GroupID            string              `json:"group_id"`
	DeviceLimit        int                 `json:"device_limit"` // 0 = unlimited
	ResetStrategy      store.ResetStrategy `json:"reset_strategy,omitempty"`
	AuditRetentionDays int                 `json:"audit_retention_days,omitempty"`
	UsageHourlyDays    int                 `json:"usage_hourly_retention_days,omitempty"`
	UsageDailyDays     int                 `json:"usage_daily_retention_days,omitempty"`
}

func (b defaultsBody) toStore() store.Defaults {
	return store.Defaults{
		GroupID: b.GroupID, DeviceLimit: b.DeviceLimit, ResetStrategy: b.ResetStrategy,
		AuditRetentionDays: b.AuditRetentionDays, UsageHourlyDays: b.UsageHourlyDays, UsageDailyDays: b.UsageDailyDays,
	}
}

func (p *Panel) handleGetDefaults(w http.ResponseWriter, r *http.Request) {
	d, err := p.Store.GetDefaults(r.Context())
	if err != nil {
		p.fail(w, "read defaults", err)
		return
	}
	writeJSON(w, http.StatusOK, defaultsBody{
		GroupID: d.GroupID, DeviceLimit: d.DeviceLimit, ResetStrategy: d.ResetStrategy,
		AuditRetentionDays: d.AuditRetentionDays, UsageHourlyDays: d.UsageHourlyDays, UsageDailyDays: d.UsageDailyDays,
	})
}

func (p *Panel) handlePutDefaults(w http.ResponseWriter, r *http.Request) {
	var req defaultsBody
	if !readJSON(w, r, &req) {
		return
	}
	before, err := p.Store.GetDefaults(r.Context())
	if err != nil {
		p.fail(w, "read defaults", err)
		return
	}
	err = p.Store.SetDefaults(r.Context(), req.toStore())
	if err == nil {
		p.auditDefaults(r, before)
	}
	switch {
	case metaErrCode(err) != "":
		writeError(w, http.StatusBadRequest, metaErrCode(err))
	case errors.Is(err, store.ErrBadRetention):
		writeError(w, http.StatusBadRequest, errBadRetention)
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusBadRequest, errUnknownGroup)
	case err != nil:
		p.fail(w, "set defaults", err)
	default:
		p.handleGetDefaults(w, r)
	}
}
