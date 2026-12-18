package panel

import (
	"net/http"
	"strconv"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Error codes the usage routes answer with.
const (
	errBadScope = "bad_scope"
	errBadRange = "bad_range"
)

const (
	defaultTopUsers = 10
	maxTopUsers     = 100
)

// usageRange is a span of history the API answers for, and the bucket size
// it answers in.
type usageRange struct {
	span, step time.Duration
}

// usageRanges are the ranges GET /api/usage takes. Up to a week comes from
// hourly buckets, longer from daily ones.
var usageRanges = map[string]usageRange{
	"24h":  {24 * time.Hour, time.Hour},
	"7d":   {7 * 24 * time.Hour, time.Hour},
	"30d":  {30 * 24 * time.Hour, 24 * time.Hour},
	"90d":  {90 * 24 * time.Hour, 24 * time.Hour},
	"365d": {365 * 24 * time.Hour, 24 * time.Hour},
}

// scopePerm is the read permission a usage scope needs: the one that reads
// the thing it counts.
var scopePerm = map[store.UsageScope]authz.Permission{
	store.UsageFleet: authz.OverviewRead,
	store.UsageNode:  authz.NodesRead,
	store.UsageUser:  authz.UsersRead,
}

// usageView is the answer of GET /api/usage. Rate is the per-minute
// throughput, given for the fleet and nodes over 24h only, as samples are
// kept for two days.
type usageView struct {
	Scope      store.UsageScope    `json:"scope"`
	ID         string              `json:"id,omitempty"`
	Range      string              `json:"range"`
	Step       int64               `json:"step"` // bucket size in seconds
	Series     []store.UsageBucket `json:"series"`
	TotalBytes int64               `json:"total_bytes"`
	Rate       []store.RateSample  `json:"rate,omitempty"`
}

// rangeParam reads ?range=, answering 400 when it is not a known range.
func rangeParam(w http.ResponseWriter, r *http.Request) (string, usageRange, bool) {
	name := r.URL.Query().Get("range")
	if name == "" {
		name = "24h"
	}
	rg, ok := usageRanges[name]
	if !ok {
		writeError(w, http.StatusBadRequest, errBadRange)
	}
	return name, rg, ok
}

// since is where a range's first bucket starts: the bucket that holds now
// is the last of span/step buckets.
func (rg usageRange) since(now time.Time) time.Time { return now.Add(-rg.span + rg.step) }

func (p *Panel) handleUsage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	scope := store.UsageScope(q.Get("scope"))
	if scope == "" {
		scope = store.UsageFleet
	}
	if !scope.Valid() {
		writeError(w, http.StatusBadRequest, errBadScope)
		return
	}
	if !can(w, r, scopePerm[scope]) {
		return
	}
	name, rg, ok := rangeParam(w, r)
	if !ok {
		return
	}
	id, sc := "", listScope(r, authz.OverviewRead)
	if scope != store.UsageFleet {
		id = q.Get("id")
		if !p.usageTargetExists(w, r, scope, id) {
			return
		}
	}
	now := p.now()
	var (
		series []store.UsageBucket
		err    error
	)
	if scope == store.UsageFleet && !sc.All() {
		series, err = p.Store.WorkspaceUsageSeries(r.Context(), sc, rg.since(now), now, rg.step)
	} else {
		series, err = p.Store.UsageSeries(r.Context(), scope, id, rg.since(now), now, rg.step)
	}
	if err != nil {
		p.fail(w, "usage series", err)
		return
	}
	v := usageView{Scope: scope, ID: id, Range: name, Step: int64(rg.step / time.Second), Series: series}
	for _, b := range series {
		v.TotalBytes += b.Bytes
	}
	if scope != store.UsageUser && sc.All() && rg.span <= store.RateRetention/2 {
		if v.Rate, err = p.Store.RateSeries(r.Context(), id, now.Add(-rg.span)); err != nil {
			p.fail(w, "rate series", err)
			return
		}
	}
	writeJSON(w, http.StatusOK, v)
}

// usageTargetExists reports whether the node or user id exists and the
// caller may read it; otherwise it has answered 404. A node's traffic is
// every workspace's, so a workspace admin reads no node's; a user must be
// in a workspace where the caller reads users.
func (p *Panel) usageTargetExists(w http.ResponseWriter, r *http.Request, scope store.UsageScope, id string) bool {
	pr := principalFrom(r.Context())
	if scope == store.UsageNode {
		if pr.scoped() {
			w.WriteHeader(http.StatusNotFound)
			return false
		}
		_, err := p.Store.GetNode(r.Context(), id)
		return p.storeOK(w, "get usage target", err)
	}
	ws, err := p.Store.ObjectWorkspace(r.Context(), store.ObjectUser, id)
	if err == nil && !pr.permsIn(ws).Has(authz.UsersRead) {
		err = store.ErrNotFound
	}
	return p.storeOK(w, "get usage target", err)
}

// topUsersView is the answer of GET /api/usage/top: the range and its
// users with the most traffic, most first.
type topUsersView struct {
	Range string            `json:"range"`
	Users []store.UserUsage `json:"users"`
}

func (p *Panel) handleTopUsers(w http.ResponseWriter, r *http.Request) {
	name, rg, ok := rangeParam(w, r)
	if !ok {
		return
	}
	limit := defaultTopUsers
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxTopUsers {
			writeError(w, http.StatusBadRequest, errBadLimit)
			return
		}
		limit = n
	}
	now := p.now()
	top, err := p.Store.TopUsers(r.Context(), listScope(r, authz.UsersRead), rg.since(now), rg.step, limit)
	if err != nil {
		p.fail(w, "top users", err)
		return
	}
	writeJSON(w, http.StatusOK, topUsersView{name, top})
}
