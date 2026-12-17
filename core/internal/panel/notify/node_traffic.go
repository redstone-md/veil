package notify

import (
	"strconv"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// RenewalWindow is how many days ahead node.renewal_due announces a
// node's renewal.
const RenewalWindow = 7

// TrafficData is a node's use of its traffic cap in the current period.
type TrafficData struct {
	NodeData
	CapBytes    int64     `json:"cap_bytes"`
	UsedBytes   int64     `json:"used_bytes"`
	Percent     int       `json:"percent"`
	PeriodStart time.Time `json:"period_start"`
}

// RenewalData is a node whose paid period renews within RenewalWindow
// days. The cost is in Currency, absent when not recorded.
type RenewalData struct {
	NodeData
	RenewsOn    string   `json:"renews_on"` // YYYY-MM-DD
	DaysLeft    int      `json:"days_left"`
	Provider    string   `json:"provider,omitempty"`
	MonthlyCost *float64 `json:"monthly_cost,omitempty"`
	Currency    string   `json:"currency,omitempty"`
}

// nodeConditions are the traffic and billing events of one node at now,
// each with the mark that makes it fire once: per cap period for the
// alert and the cap, per renewal date for the renewal. A node at its cap
// gets node.traffic_cap_reached only; node.traffic_alert is for the way
// there.
func nodeConditions(n store.Node, now time.Time) []condition {
	var out []condition
	if pct, ok := n.CapPercent(now); ok {
		start := store.CapPeriodStart(n.Details.TrafficResetDay, now)
		period := strconv.FormatInt(start.Unix(), 10)
		data := TrafficData{describeNode(n), *n.Details.TrafficCapBytes, n.CapUsedAt(now), pct, start}
		alert := n.Details.TrafficAlertPct
		switch {
		case n.CapReached(now):
			out = append(out, condition{NodeTrafficCapReached, data, &store.Mark{Kind: NodeTrafficCapReached, Subject: n.ID, Mark: period}})
		case alert != nil && pct >= *alert:
			out = append(out, condition{NodeTrafficAlert, data, &store.Mark{Kind: NodeTrafficAlert, Subject: n.ID, Mark: period}})
		}
	}
	if day := n.Details.BillingDay; day != nil {
		if next, left := store.NextRenewal(*day, now); left <= RenewalWindow {
			on := next.Format(time.DateOnly)
			data := RenewalData{NodeData: describeNode(n), RenewsOn: on, DaysLeft: left,
				Provider: n.Details.Provider, Currency: n.Details.Currency}
			if c := n.Details.MonthlyCostCents; c != nil {
				cost := float64(*c) / 100
				data.MonthlyCost = &cost
			}
			out = append(out, condition{NodeRenewalDue, data, &store.Mark{Kind: NodeRenewalDue, Subject: n.ID, Mark: on}})
		}
	}
	return out
}

// condition is one event a check found, with the mark that keeps it from
// firing twice.
type condition struct {
	typ  string
	data any
	once *store.Mark
}
