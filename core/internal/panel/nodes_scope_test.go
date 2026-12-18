package panel

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panelsync"
)

// A workspace admin sees which nodes serve their groups, where they are and
// whether they are up, but not a node's address, load, setup, cap or cost:
// those are the panel's, and its load is every tenant's (ADR-0009).
func TestWorkspaceAdminSeesNodesWithoutTheirFigures(t *testing.T) {
	f := newTenancy(t)
	n := f.addNodeIn(t, "acme-node", f.acmeGroup, realityNode())
	f.now = f.now.Add(10 * time.Second)
	poll := panelsync.PollRequest{Seq: 2, Info: realityNode(), Usage: map[string]int64{f.acmeUser.ID: 10_000}}
	if _, err := f.p.Store.RecordPoll(context.Background(), n.ID, poll, "203.0.113.5:40000", f.now); err != nil {
		t.Fatal(err)
	}
	var owner []map[string]any
	mustDecode(t, f.call("GET", "/api/nodes", nil), http.StatusOK, &owner)
	if len(owner) != 1 || owner[0]["rate_bps"] == 0.0 {
		t.Fatalf("the owner's node list = %v, want the node with its rate", owner)
	}

	var nodes []map[string]any
	mustDecode(t, f.send("GET", "/api/nodes", nil, f.res), http.StatusOK, &nodes)
	if len(nodes) != 1 || nodes[0]["id"] != n.ID || nodes[0]["state"] != stateOnline {
		t.Fatalf("acme's node list = %v", nodes)
	}
	for _, key := range []string{"remote_addr", "info", "rate_bps", "used_month", "profile_id", "profile", "traffic", "billing"} {
		if v, ok := nodes[0][key]; ok {
			t.Errorf("acme's node shows %s = %v", key, v)
		}
	}
	// The owner's console narrowed to acme still shows the node in full,
	// bar its costs.
	var narrowed []map[string]any
	mustDecode(t, f.call("GET", "/api/nodes?workspace="+f.acme.ID, nil), http.StatusOK, &narrowed)
	if len(narrowed) != 1 || narrowed[0]["rate_bps"] == nil || narrowed[0]["traffic"] == nil || narrowed[0]["billing"] != nil {
		t.Errorf("the owner's node list narrowed to acme = %v", narrowed)
	}
	// Their overview counts the node but leaves out its rate rather than
	// answering 0; the owner's, narrowed to acme, has it.
	var ov map[string]any
	mustDecode(t, f.send("GET", "/api/overview", nil, f.res), http.StatusOK, &ov)
	if rate, ok := ov["rate_bps"]; ov["nodes_online"] != 1.0 || ok {
		t.Errorf("acme's overview: %v nodes online, rate_bps %v; want 1 and no rate", ov["nodes_online"], rate)
	}
	mustDecode(t, f.call("GET", "/api/overview?workspace="+f.acme.ID, nil), http.StatusOK, &ov)
	if ov["rate_bps"] == nil {
		t.Errorf("the owner's overview narrowed to acme has no rate: %v", ov)
	}
}
