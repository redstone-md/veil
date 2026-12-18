package panel

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/users"
)

// --- overview ---

type ratePoint struct {
	T   int64   `json:"t"`
	Bps float64 `json:"bps"`
}

// rateRing keeps the last rateSeriesLen samples of the fleet's throughput. The
// zero value is ready to use.
type rateRing struct {
	mu  sync.Mutex
	pts []ratePoint
}

func (r *rateRing) add(pt ratePoint) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pts = append(r.pts, pt)
	if extra := len(r.pts) - rateSeriesLen; extra > 0 {
		r.pts = r.pts[extra:]
	}
}

func (r *rateRing) snapshot() []ratePoint {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]ratePoint{}, r.pts...)
}

// fleetRate sums the throughput of the online nodes.
func (p *Panel) fleetRate(nodes []store.Node) (online int, bps float64) {
	for _, n := range nodes {
		if p.online(n) {
			online++
			bps += n.RateBps
		}
	}
	return online, bps
}

// RunSampler records the fleet's throughput every sampleInterval, for the
// overview's live chart, and, while this replica leads, stores the fleet's
// and each node's rate once a minute for the usage history, until ctx is
// done. Every replica keeps its own chart, read from the shared node rows,
// so the charts agree once a replica has run for the chart's length.
func (p *Panel) RunSampler(ctx context.Context) {
	ticker := time.NewTicker(sampleInterval)
	defer ticker.Stop()
	var lastMinute int64
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			nodes, err := p.Store.ListNodes(ctx)
			if err != nil {
				if ctx.Err() == nil {
					p.logger().Error("rate sampler", "err", err)
				}
				continue
			}
			now := p.now()
			_, bps := p.fleetRate(nodes)
			p.rates.add(ratePoint{T: now.Unix(), Bps: bps})
			if minute := now.Unix() / 60; minute != lastMinute && p.leading.Load() {
				lastMinute = minute
				p.storeRates(ctx, now, nodes, bps)
			}
		}
	}
}

// storeRates keeps one minute's throughput sample: the fleet's and each
// node's, 0 for a node that is not answering.
func (p *Panel) storeRates(ctx context.Context, now time.Time, nodes []store.Node, fleet float64) {
	perNode := make(map[string]float64, len(nodes))
	for _, n := range nodes {
		if p.online(n) {
			perNode[n.ID] = n.RateBps
		} else {
			perNode[n.ID] = 0
		}
	}
	if err := p.Store.RecordRates(ctx, now, fleet, perNode); err != nil && ctx.Err() == nil {
		p.logger().Error("store rate sample", "err", err)
	}
}

// overviewView is the answer of GET /api/overview. UsersActive counts only
// active users; on-hold users, who have not connected yet, are UsersOnHold.
// BytesUsedMonth is every byte of the current UTC month across all nodes
// and users, whatever each user's reset strategy. RateBps is the counted
// nodes' throughput, left out for a workspace admin: a node's load is
// every tenant's (ADR-0009).
type overviewView struct {
	UsersTotal     int         `json:"users_total"`
	UsersActive    int         `json:"users_active"`
	UsersOnHold    int         `json:"users_on_hold"`
	UsersWithQuota int         `json:"users_with_quota"`
	UsersAtQuota   int         `json:"users_at_quota"`
	BytesUsedMonth int64       `json:"bytes_used_month"`
	NodesTotal     int         `json:"nodes_total"`
	NodesOnline    int         `json:"nodes_online"`
	RateBps        *float64    `json:"rate_bps,omitempty"`
	RateSeries     []ratePoint `json:"rate_series"`
}

// handleOverview answers the fleet's figures, or, for a workspace admin
// or a ?workspace= filter, those of the workspaces' users and of the nodes
// serving them, without the fleet's throughput chart and, for a workspace
// admin, without the nodes' rate.
func (p *Panel) handleOverview(w http.ResponseWriter, r *http.Request) {
	sc := listScope(r, authz.OverviewRead)
	list, err := p.Store.ListUsers(r.Context(), sc)
	if err != nil {
		p.fail(w, "list users", err)
		return
	}
	// Waiting nodes count among all nodes, as the Nodes page lists them; they
	// are never online.
	nodes, waiting, err := p.allNodes(r.Context())
	if err == nil && !sc.All() {
		waiting = nil
		nodes, err = p.nodesIn(r.Context(), sc, nodes)
	}
	if err != nil {
		p.fail(w, "list nodes", err)
		return
	}
	month, err := p.monthBytesIn(r.Context(), sc)
	if err != nil {
		p.fail(w, "month bytes", err)
		return
	}
	ov := overviewView{
		UsersTotal: len(list), NodesTotal: len(nodes) + len(waiting), BytesUsedMonth: month, RateSeries: []ratePoint{},
	}
	if sc.All() {
		ov.RateSeries = p.rates.snapshot()
	}
	for _, u := range list {
		switch u.Status {
		case users.StatusActive:
			ov.UsersActive++
		case store.StatusOnHold:
			ov.UsersOnHold++
		}
		if u.Quota != nil {
			ov.UsersWithQuota++
			if u.Used >= *u.Quota {
				ov.UsersAtQuota++
			}
		}
	}
	online, bps := p.fleetRate(nodes)
	ov.NodesOnline = online
	if !principalFrom(r.Context()).scoped() {
		ov.RateBps = &bps
	}
	writeJSON(w, http.StatusOK, ov)
}
