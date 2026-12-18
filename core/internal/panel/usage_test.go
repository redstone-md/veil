package panel

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// pollUsage has node n report usage at the fixture's clock.
func (f *apiFixture) pollUsage(t *testing.T, n store.Node, seq int64, usage map[string]int64) {
	t.Helper()
	if _, err := f.p.Store.RecordPoll(context.Background(), n.ID, panelsync.PollRequest{Seq: seq, Usage: usage}, "", f.now); err != nil {
		t.Fatal(err)
	}
}

// The overview's month traffic counts every byte of the calendar month,
// including users on a per-user period whose own Used was reset mid-month.
// On-hold users are counted apart from active ones.
func TestOverviewMonthTrafficIgnoresResetStrategy(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var monthly, weekly, held userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "m"}), http.StatusCreated, &monthly)
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "w", "reset_strategy": "week"}), http.StatusCreated, &weekly)
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "h", "on_hold_days": 30}), http.StatusCreated, &held)
	n := f.addNode(t, "n1", realityNode(), 0)
	f.pollUsage(t, n, 1, map[string]int64{monthly.ID: 1000, weekly.ID: 500})
	mustDecode(t, f.call("POST", "/api/users/"+weekly.ID+"/reset-usage", nil), http.StatusOK, nil)

	var ov overviewView
	mustDecode(t, f.call("GET", "/api/overview", nil), http.StatusOK, &ov)
	if ov.BytesUsedMonth != 1500 {
		t.Errorf("bytes_used_month = %d, want 1500 whatever the users' periods", ov.BytesUsedMonth)
	}
	if ov.UsersActive != 2 || ov.UsersOnHold != 1 {
		t.Errorf("active %d, on hold %d; want 2 and 1", ov.UsersActive, ov.UsersOnHold)
	}
}

// Removing a node mid-month leaves the month's traffic as it was: the
// figure comes from usage history, which outlives the node.
func TestOverviewMonthTrafficSurvivesNodeRemoval(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "u"}), http.StatusCreated, &u)
	keep, gone := f.addNode(t, "n1", realityNode(), 0), f.addNode(t, "n2", realityNode(), 0)
	f.pollUsage(t, keep, 1, map[string]int64{u.ID: 1000})
	f.pollUsage(t, gone, 1, map[string]int64{u.ID: 500})
	mustDecode(t, f.call("DELETE", "/api/nodes/"+gone.ID, nil), http.StatusNoContent, nil)

	var ov overviewView
	mustDecode(t, f.call("GET", "/api/overview", nil), http.StatusOK, &ov)
	if ov.BytesUsedMonth != 1500 {
		t.Errorf("bytes_used_month = %d after removing a node, want 1500", ov.BytesUsedMonth)
	}
}

// Usage history reads with the scope's own read permission: a token with
// users:read gets a user's series and the top users, not the fleet's.
func TestUsageHistoryAPI(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &u)
	n := f.addNode(t, "n1", realityNode(), 0)
	f.pollUsage(t, n, 1, map[string]int64{u.ID: 4096})

	var fleet usageView
	mustDecode(t, f.call("GET", "/api/usage?scope=fleet&range=7d", nil), http.StatusOK, &fleet)
	if fleet.TotalBytes != 4096 || fleet.Step != 3600 || len(fleet.Series) != 168 {
		t.Errorf("fleet 7d: total %d, step %d, %d buckets", fleet.TotalBytes, fleet.Step, len(fleet.Series))
	}
	if rec := f.call("GET", "/api/usage?scope=user&id=nope", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown user: %d, want 404", rec.Code)
	}
	if rec := f.call("GET", "/api/usage?range=2y", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("bad range: %d, want 400", rec.Code)
	}

	var created struct {
		Secret string `json:"secret"`
	}
	mustDecode(t, f.call("POST", "/api/tokens", map[string]any{"name": "crm", "scopes": []string{"users:read"}}), http.StatusCreated, &created)
	tok := withToken(created.Secret)
	var mine usageView
	mustDecode(t, f.send("GET", "/api/usage?scope=user&id="+u.ID+"&range=30d", nil, tok), http.StatusOK, &mine)
	if mine.TotalBytes != 4096 || len(mine.Series) != 30 {
		t.Errorf("user 30d: total %d, %d buckets", mine.TotalBytes, len(mine.Series))
	}
	if rec := f.send("GET", "/api/usage?scope=fleet", nil, tok); rec.Code != http.StatusForbidden {
		t.Errorf("fleet with users:read: %d, want 403", rec.Code)
	}
	var top struct {
		Users []store.UserUsage `json:"users"`
	}
	mustDecode(t, f.send("GET", "/api/usage/top?range=24h&limit=5", nil, tok), http.StatusOK, &top)
	if len(top.Users) != 1 || top.Users[0].Name != "alice" || top.Users[0].Bytes != 4096 {
		t.Errorf("top users = %+v", top.Users)
	}
}

// /metrics answers 401 without credentials and 403 to a token without
// metrics:read; with it, the text exposition carries the panel's series.
func TestMetricsNeedsMetricsToken(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &u)
	n := f.addNode(t, "n1", realityNode(), 0)
	f.pollUsage(t, n, 1, map[string]int64{u.ID: 2048})
	f.p.stats.loginFailures.Add(1)
	h := f.p.metricsHandler()
	scrape := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", metricsPath, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	token := func(scope authz.Permission) string {
		var created struct {
			Secret string `json:"secret"`
		}
		mustDecode(t, f.call("POST", "/api/tokens", map[string]any{"name": string(scope), "scopes": []string{string(scope)}}), http.StatusCreated, &created)
		return created.Secret
	}
	if rec := scrape(""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d, want 401", rec.Code)
	}
	if rec := scrape(token(authz.UsersRead)); rec.Code != http.StatusForbidden {
		t.Fatalf("users:read token: %d, want 403", rec.Code)
	}
	f.now = f.now.Add(time.Second)
	rec := scrape(token(authz.MetricsRead))
	body, _ := io.ReadAll(rec.Body)
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics:read token: %d", rec.Code)
	}
	for _, want := range []string{
		`veil_panel_users{status="active"} 1`,
		`veil_panel_nodes_online 1`,
		`veil_panel_node_month_bytes{node="n1",node_id="` + n.ID + `"} 2048`,
		`veil_panel_bytes_total 2048`,
		`veil_panel_login_failures_total 1`,
		`veil_panel_build_info{`,
		`go_goroutines `,
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("metrics lack %q", want)
		}
	}
}

// Split listeners serve /metrics on the UI address, and on the public one
// only when PublicMetrics asks for it.
func TestMetricsOnPublicListenerOnlyWhenEnabled(t *testing.T) {
	f := newAPIFixture(t)
	for _, c := range []struct {
		public     bool
		wantPublic int
	}{{false, http.StatusNotFound}, {true, http.StatusUnauthorized}} {
		public, ui := f.p.handlers(testWeb, true, c.public)
		for i, h := range []http.Handler{public, ui} {
			want := []int{c.wantPublic, http.StatusUnauthorized}[i]
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", metricsPath, nil))
			if rec.Code != want {
				t.Errorf("public metrics %v, listener %d: %d, want %d", c.public, i, rec.Code, want)
			}
		}
	}
}
