package panel

import (
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// trafficView is a node's traffic cap and multiplier. Used is the node's
// raw bytes in the cap period that started at PeriodStart.
type trafficView struct {
	CapBytes    *int64  `json:"cap_bytes"`
	AlertPct    *int    `json:"alert_pct"`
	ResetDay    int     `json:"reset_day"`
	Multiplier  float64 `json:"multiplier"`
	Used        int64   `json:"used"`
	PeriodStart int64   `json:"period_start"`
	CapReached  bool    `json:"cap_reached"`
}

// billingView is what a node costs. Only panel-wide readers get it.
type billingView struct {
	Provider    string   `json:"provider"`
	MonthlyCost *float64 `json:"monthly_cost"`
	Currency    string   `json:"currency"`
	BillingDay  *int     `json:"billing_day"`
	NextRenewal string   `json:"next_renewal,omitempty"` // YYYY-MM-DD
	Notes       string   `json:"notes"`
}

func trafficOf(n store.Node, now time.Time) trafficView {
	d := n.Details
	return trafficView{
		CapBytes: d.TrafficCapBytes, AlertPct: d.TrafficAlertPct, ResetDay: d.TrafficResetDay, Multiplier: d.Multiplier,
		Used: n.CapUsedAt(now), PeriodStart: store.CapPeriodStart(d.TrafficResetDay, now).Unix(), CapReached: n.CapReached(now),
	}
}

func billingOf(n store.Node, now time.Time) *billingView {
	d := n.Details
	b := &billingView{Provider: d.Provider, MonthlyCost: costOf(d.MonthlyCostCents), Currency: d.Currency,
		BillingDay: d.BillingDay, Notes: d.Notes}
	if d.BillingDay != nil {
		next, _ := store.NextRenewal(*d.BillingDay, now)
		b.NextRenewal = next.Format(time.DateOnly)
	}
	return b
}

func costOf(cents *int64) *float64 {
	if cents == nil {
		return nil
	}
	v := float64(*cents) / 100
	return &v
}

// maxMonthlyCost bounds a cost so that its hundredths fit an int64 with
// room for a fleet's sum.
const maxMonthlyCost = 1e12

// nodeDetailsRequest is the body of PUT /api/nodes/{id}/details: every
// field is replaced. A missing reset day is the 1st, a missing multiplier 1.
type nodeDetailsRequest struct {
	Country         string   `json:"country"`
	Region          string   `json:"region"`
	TrafficCapBytes *int64   `json:"traffic_cap_bytes"`
	TrafficAlertPct *int     `json:"traffic_alert_pct"`
	TrafficResetDay *int     `json:"traffic_reset_day"`
	Multiplier      *float64 `json:"consumption_multiplier"`
	Provider        string   `json:"provider"`
	MonthlyCost     *float64 `json:"monthly_cost"`
	Currency        string   `json:"currency"`
	BillingDay      *int     `json:"billing_day"`
	Notes           string   `json:"notes"`
}

func (req nodeDetailsRequest) details() (store.NodeDetails, error) {
	d := store.NodeDetails{
		Country: req.Country, Region: req.Region, TrafficCapBytes: req.TrafficCapBytes, TrafficAlertPct: req.TrafficAlertPct,
		TrafficResetDay: store.DefaultResetDay, Multiplier: 1, Provider: req.Provider, Currency: req.Currency,
		BillingDay: req.BillingDay, Notes: req.Notes,
	}
	if req.TrafficResetDay != nil {
		d.TrafficResetDay = *req.TrafficResetDay
	}
	if req.Multiplier != nil {
		d.Multiplier = *req.Multiplier
	}
	if c := req.MonthlyCost; c != nil {
		if math.IsNaN(*c) || *c < 0 || *c > maxMonthlyCost {
			return d, store.ErrBadCost
		}
		cents := int64(math.Round(*c * 100))
		d.MonthlyCostCents = &cents
	}
	return d, nil
}

// handleSetNodeDetails answers PUT /api/nodes/{id}/details. An invalid
// field is 400 with the field's error code.
func (p *Panel) handleSetNodeDetails(w http.ResponseWriter, r *http.Request) {
	var req nodeDetailsRequest
	if !readJSON(w, r, &req) {
		return
	}
	revs, err := p.profileRevisions(r.Context())
	if err != nil {
		p.fail(w, "list profiles", err)
		return
	}
	id := r.PathValue("id")
	d, err := req.details()
	var before store.Node
	if err == nil {
		before, err = p.Store.GetNode(r.Context(), id)
	}
	var n store.Node
	if err == nil {
		n, err = p.Store.SetNodeDetails(r.Context(), id, d, p.now())
	}
	if de := (*store.DetailError)(nil); errors.As(err, &de) {
		writeError(w, http.StatusBadRequest, de.Code)
		return
	}
	if !p.storeOK(w, "set node details", err) {
		return
	}
	auditTarget(r, "node", n.ID, n.Name)
	auditChanges(r, detailChanges(before.Details, n.Details))
	writeJSON(w, http.StatusOK, p.toNodeView(n, revs))
}

// detailChanges lists the fields that differ, notes by name only.
func detailChanges(a, b store.NodeDetails) changes {
	c := changes{}
	c.add("country", a.Country, b.Country)
	c.add("region", a.Region, b.Region)
	c.add("traffic_cap_bytes", a.TrafficCapBytes, b.TrafficCapBytes)
	c.add("traffic_alert_pct", a.TrafficAlertPct, b.TrafficAlertPct)
	c.add("traffic_reset_day", a.TrafficResetDay, b.TrafficResetDay)
	c.add("consumption_multiplier", a.Multiplier, b.Multiplier)
	c.add("provider", a.Provider, b.Provider)
	c.add("monthly_cost", costOf(a.MonthlyCostCents), costOf(b.MonthlyCostCents))
	c.add("currency", a.Currency, b.Currency)
	c.add("billing_day", a.BillingDay, b.BillingDay)
	c.fieldOnly("notes", a.Notes, b.Notes)
	return c
}
