package panel

import (
	"context"
	"net/http"
	"sync"
	"time"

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
// overview's rate chart, until ctx is done.
func (p *Panel) RunSampler(ctx context.Context) {
	ticker := time.NewTicker(sampleInterval)
	defer ticker.Stop()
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
			_, bps := p.fleetRate(nodes)
			p.rates.add(ratePoint{T: p.now().Unix(), Bps: bps})
		}
	}
}

func (p *Panel) handleOverview(w http.ResponseWriter, r *http.Request) {
	list, err := p.Store.ListUsers(r.Context())
	if err != nil {
		p.fail(w, "list users", err)
		return
	}
	// Waiting nodes count among all nodes, as the Nodes page lists them; they
	// are never online.
	nodes, waiting, err := p.allNodes(r.Context())
	if err != nil {
		p.fail(w, "list nodes", err)
		return
	}
	ov := struct {
		UsersTotal     int         `json:"users_total"`
		UsersActive    int         `json:"users_active"`
		UsersWithQuota int         `json:"users_with_quota"`
		UsersAtQuota   int         `json:"users_at_quota"`
		BytesUsedMonth int64       `json:"bytes_used_month"`
		NodesTotal     int         `json:"nodes_total"`
		NodesOnline    int         `json:"nodes_online"`
		RateBps        float64     `json:"rate_bps"`
		RateSeries     []ratePoint `json:"rate_series"`
	}{UsersTotal: len(list), NodesTotal: len(nodes) + len(waiting), RateSeries: p.rates.snapshot()}
	for _, u := range list {
		if u.Status == users.StatusActive {
			ov.UsersActive++
		}
		if u.Quota != nil {
			ov.UsersWithQuota++
			if u.Used >= *u.Quota {
				ov.UsersAtQuota++
			}
		}
		ov.BytesUsedMonth += u.Used
	}
	ov.NodesOnline, ov.RateBps = p.fleetRate(nodes)
	writeJSON(w, http.StatusOK, ov)
}
