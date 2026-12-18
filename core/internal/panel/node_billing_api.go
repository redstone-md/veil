package panel

import (
	"cmp"
	"net/http"
	"slices"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/notify"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// bytesPerTB is the terabyte providers bill by: decimal, not TiB.
const bytesPerTB = 1e12

// currencyCost is the fleet's monthly cost in one currency, from the
// nodes with a cost in it, and what a terabyte those nodes served this
// UTC month cost; CostPerTB is null before they served anything.
type currencyCost struct {
	Currency    string   `json:"currency"`
	MonthlyCost float64  `json:"monthly_cost"`
	Nodes       int      `json:"nodes"`
	BytesMonth  int64    `json:"bytes_month"`
	CostPerTB   *float64 `json:"cost_per_tb"`
}

// renewalView is a node that renews within notify.RenewalWindow days.
type renewalView struct {
	NodeID      string   `json:"node_id"`
	Name        string   `json:"name"`
	Provider    string   `json:"provider"`
	RenewsOn    string   `json:"renews_on"` // YYYY-MM-DD
	DaysLeft    int      `json:"days_left"`
	MonthlyCost *float64 `json:"monthly_cost"`
	Currency    string   `json:"currency"`
}

// handleNodeBilling answers GET /api/nodes/billing: the fleet's monthly
// cost per currency and the renewals due soon. Costs are the panel's, so
// the route is closed to workspace admins.
func (p *Panel) handleNodeBilling(w http.ResponseWriter, r *http.Request) {
	nodes, err := p.Store.ListNodes(r.Context())
	if err != nil {
		p.fail(w, "list nodes", err)
		return
	}
	costs, renewals := fleetBilling(nodes, p.now())
	writeJSON(w, http.StatusOK, fleetBillingView{costs, renewals})
}

// fleetBillingView is the answer of GET /api/nodes/billing.
type fleetBillingView struct {
	Costs    []currencyCost `json:"costs" nullable:"false"`
	Renewals []renewalView  `json:"renewals" nullable:"false"`
}

// fleetBilling sums costs by currency, in currency order, and lists the
// renewals due within the window, soonest first.
func fleetBilling(nodes []store.Node, now time.Time) ([]currencyCost, []renewalView) {
	byCur := map[string]*currencyCost{}
	cents := map[string]int64{}
	renewals := []renewalView{}
	for _, n := range nodes {
		d := n.Details
		if d.MonthlyCostCents != nil {
			c := byCur[d.Currency]
			if c == nil {
				c = &currencyCost{Currency: d.Currency}
				byCur[d.Currency] = c
			}
			cents[d.Currency] += *d.MonthlyCostCents
			c.Nodes++
			c.BytesMonth += n.UsedMonth
		}
		if d.BillingDay == nil {
			continue
		}
		if next, left := store.NextRenewal(*d.BillingDay, now); left <= notify.RenewalWindow {
			renewals = append(renewals, renewalView{NodeID: n.ID, Name: n.Name, Provider: d.Provider,
				RenewsOn: next.Format(time.DateOnly), DaysLeft: left, MonthlyCost: costOf(d.MonthlyCostCents), Currency: d.Currency})
		}
	}
	costs := make([]currencyCost, 0, len(byCur))
	for cur, c := range byCur {
		c.MonthlyCost = float64(cents[cur]) / 100
		if c.BytesMonth > 0 {
			per := c.MonthlyCost / (float64(c.BytesMonth) / bytesPerTB)
			c.CostPerTB = &per
		}
		costs = append(costs, *c)
	}
	slices.SortFunc(costs, func(a, b currencyCost) int { return cmp.Compare(a.Currency, b.Currency) })
	slices.SortStableFunc(renewals, func(a, b renewalView) int {
		return cmp.Or(cmp.Compare(a.DaysLeft, b.DaysLeft), cmp.Compare(a.Name, b.Name))
	})
	return costs, renewals
}
