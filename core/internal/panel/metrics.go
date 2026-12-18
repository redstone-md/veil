package panel

import (
	"context"
	"errors"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/redstone-md/veil/core/internal/buildinfo"
	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

// metricsPath is where the panel serves Prometheus metrics.
const metricsPath = "/metrics"

// scrapeTimeout bounds the store reads of one scrape.
const scrapeTimeout = 10 * time.Second

// panelStats counts events that are not stored: successful node polls,
// failed sync requests by HTTP status, and failed sign-ins. They start at 0
// with the process, as Prometheus counters may. The zero value is ready.
type panelStats struct {
	polls         atomic.Int64
	loginFailures atomic.Int64
	mu            sync.Mutex
	syncErrors    map[int]int64
}

func (s *panelStats) syncError(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.syncErrors == nil {
		s.syncErrors = map[int]int64{}
	}
	s.syncErrors[code]++
}

func (s *panelStats) syncErrorCounts() map[int]int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[int]int64, len(s.syncErrors))
	for k, v := range s.syncErrors {
		out[k] = v
	}
	return out
}

// countSync wraps the node sync handler to count successful polls and
// answers of 400 and above.
func (p *Panel) countSync(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		switch {
		case sw.status >= http.StatusBadRequest:
			p.stats.syncError(sw.status)
		case sw.status == http.StatusOK && r.URL.Path == panelsync.PollPath:
			p.stats.polls.Add(1)
		}
	})
}

func desc(name, help string, labels ...string) *prometheus.Desc {
	return prometheus.NewDesc("veil_panel_"+name, help, labels, nil)
}

var (
	descUsers       = desc("users", "Users by status.", "status")
	descNodes       = desc("nodes", "Joined nodes.")
	descNodesOnline = desc("nodes_online", "Nodes that polled within the last 30 seconds.")
	descNodeRate    = desc("node_rate_bytes_per_second", "A node's throughput over its last poll interval.", "node_id", "node")
	descNodeMonth   = desc("node_month_bytes", "Bytes a node carried this UTC month.", "node_id", "node")
	descBytes       = desc("bytes_total", "Every byte the panel has recorded across all nodes.")
	descPolls       = desc("polls_total", "Node polls answered since the panel started.")
	descSyncErrors  = desc("sync_errors_total", "Node sync requests answered with an error, by HTTP status.", "code")
	descLoginFails  = desc("login_failures_total", "Sign-ins refused for a wrong username or password.")
	descBuild       = desc("build_info", "The panel's build; always 1.", "version", "commit", "goversion")
)

// panelCollector reads the panel's state at scrape time.
type panelCollector struct{ p *Panel }

// Describe sends every metric the collector exports.
func (c panelCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{descUsers, descNodes, descNodesOnline, descNodeRate, descNodeMonth,
		descBytes, descPolls, descSyncErrors, descLoginFails, descBuild} {
		ch <- d
	}
}

// Collect sends the current values. A store failure leaves out the metrics
// it would have read and reports the error to the registry.
func (c panelCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), scrapeTimeout)
	defer cancel()
	p := c.p
	ch <- prometheus.MustNewConstMetric(descBuild, prometheus.GaugeValue, 1,
		buildinfo.Version, buildinfo.Commit, runtime.Version())
	ch <- prometheus.MustNewConstMetric(descPolls, prometheus.CounterValue, float64(p.stats.polls.Load()))
	ch <- prometheus.MustNewConstMetric(descLoginFails, prometheus.CounterValue, float64(p.stats.loginFailures.Load()))
	for code, n := range p.stats.syncErrorCounts() {
		ch <- prometheus.MustNewConstMetric(descSyncErrors, prometheus.CounterValue, float64(n), strconv.Itoa(code))
	}
	if counts, err := p.Store.UserStatusCounts(ctx); err != nil {
		ch <- prometheus.NewInvalidMetric(descUsers, err)
	} else {
		for _, st := range userStatuses {
			ch <- prometheus.MustNewConstMetric(descUsers, prometheus.GaugeValue, float64(counts[st]), string(st))
		}
	}
	if total, err := p.Store.BytesTotal(ctx); err != nil {
		ch <- prometheus.NewInvalidMetric(descBytes, err)
	} else {
		ch <- prometheus.MustNewConstMetric(descBytes, prometheus.CounterValue, float64(total))
	}
	nodes, err := p.Store.ListNodes(ctx)
	if err != nil {
		ch <- prometheus.NewInvalidMetric(descNodes, err)
		return
	}
	online, _ := p.fleetRate(nodes)
	ch <- prometheus.MustNewConstMetric(descNodes, prometheus.GaugeValue, float64(len(nodes)))
	ch <- prometheus.MustNewConstMetric(descNodesOnline, prometheus.GaugeValue, float64(online))
	for _, n := range nodes {
		rate := 0.0
		if p.online(n) {
			rate = n.RateBps
		}
		ch <- prometheus.MustNewConstMetric(descNodeRate, prometheus.GaugeValue, rate, n.ID, n.Name)
		ch <- prometheus.MustNewConstMetric(descNodeMonth, prometheus.GaugeValue, float64(n.UsedMonth), n.ID, n.Name)
	}
}

// userStatuses are the statuses always exported, at 0 when no user has one.
var userStatuses = []users.Status{
	users.StatusActive, store.StatusOnHold, users.StatusExpired, users.StatusQuotaExceeded, users.StatusRevoked,
}

// metricsHandler serves Prometheus metrics to a caller holding
// metrics:read: an API token (Authorization: Bearer) or a console session.
// Without credentials it answers 401, without the permission 403.
func (p *Panel) metricsHandler() http.Handler {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		panelCollector{p},
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)
	metrics := promhttp.HandlerFor(reg, promhttp.HandlerOpts{ErrorHandling: promhttp.ContinueOnError})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path != metricsPath || !slices.Contains([]string{http.MethodGet, http.MethodHead}, r.Method) {
			notFound(w, r)
			return
		}
		pr, err := p.authenticate(r)
		switch {
		case errors.Is(err, errNoCredentials):
			w.WriteHeader(http.StatusUnauthorized)
		case err != nil:
			p.fail(w, "authenticate", err)
		case pr.session.stage == store.StageEnroll || !pr.Perms.Has(authz.MetricsRead):
			// A session that still has to set up a second factor reads nothing.
			p.auditDenied(r, pr, "GET "+metricsPath)
			forbid(w)
		default:
			metrics.ServeHTTP(w, r)
		}
	})
}
