package panel

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/redstone-md/veil/core/internal/panelsync"
)

// An owner records a node's details and reads them back with the fleet's
// costs; a node at its cap leaves the client directory and carries its
// country while in it.
func TestNodeDetailsCostsAndCap(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	n := f.addNode(t, "nl1", realityNode(), 0)
	body := map[string]any{
		"country": "nl", "region": "Amsterdam", "traffic_cap_bytes": 1000, "traffic_alert_pct": 80,
		"consumption_multiplier": 1.5, "provider": "Hetzner", "monthly_cost": 4.5, "currency": "EUR", "billing_day": 3,
	}
	var v nodeView
	mustDecode(t, f.call("PUT", "/api/nodes/"+n.ID+"/details", body), http.StatusOK, &v)
	if v.Country != "NL" || v.Traffic.Multiplier != 1.5 || v.Billing == nil || *v.Billing.MonthlyCost != 4.5 {
		t.Fatalf("details answer %+v billing %+v", v, v.Billing)
	}
	body["currency"] = "EURO"
	if rec := f.call("PUT", "/api/nodes/"+n.ID+"/details", body); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "invalid_currency") {
		t.Errorf("bad currency: %d %s", rec.Code, rec.Body)
	}

	dir, err := f.p.directory(context.Background())
	if err != nil || len(dir[defaultGroup(t, f.p.Store)]) != 1 || dir[defaultGroup(t, f.p.Store)][0].Country != "NL" {
		t.Fatalf("directory before the cap: %+v, %v", dir, err)
	}
	var user userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &user)
	if _, err := f.p.Store.RecordPoll(context.Background(), n.ID, panelsync.PollRequest{Seq: 2, Info: realityNode(),
		Usage: map[string]int64{user.ID: 1000}}, "203.0.113.5:40000", f.now); err != nil {
		t.Fatal(err)
	}
	if dir, _ := f.p.directory(context.Background()); len(dir) != 0 {
		t.Errorf("a node at its cap is still in the directory: %+v", dir)
	}

	var billing struct {
		Costs []currencyCost `json:"costs"`
	}
	mustDecode(t, f.call("GET", "/api/nodes/billing", nil), http.StatusOK, &billing)
	if len(billing.Costs) != 1 || billing.Costs[0].Currency != "EUR" || billing.Costs[0].CostPerTB == nil ||
		*billing.Costs[0].CostPerTB != 4.5e9 {
		t.Errorf("costs %+v", billing.Costs)
	}
}

// A workspace admin sees the nodes of their groups without what they cost,
// and can neither read the fleet's costs nor change a node's details.
func TestWorkspaceAdminSeesNoCosts(t *testing.T) {
	f := newTenancy(t)
	n := f.addNodeIn(t, "acme-node", f.acmeGroup, realityNode())
	mustDecode(t, f.call("PUT", "/api/nodes/"+n.ID+"/details", map[string]any{"provider": "Hetzner", "monthly_cost": 4.5,
		"currency": "EUR"}), http.StatusOK, nil)

	rec := f.send("GET", "/api/nodes", nil, f.res)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), n.ID) {
		t.Fatalf("workspace admin node list: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "billing") || strings.Contains(rec.Body.String(), "Hetzner") {
		t.Errorf("workspace admin sees costs: %s", rec.Body)
	}
	if rec := f.send("GET", "/api/nodes/billing", nil, f.res); rec.Code != http.StatusForbidden {
		t.Errorf("workspace admin reads fleet costs: %d", rec.Code)
	}
	if rec := f.send("PUT", "/api/nodes/"+n.ID+"/details", map[string]any{"country": "DE"}, f.res); rec.Code != http.StatusForbidden {
		t.Errorf("workspace admin sets details: %d", rec.Code)
	}
}
