package panel

import (
	"net/http"
	"strings"
	"testing"
)

// A refused command answers a stable code the console translates, and the
// bulk answer keeps a sentence for API users beside it.
func TestNodeCommandRefusalsCarryCodes(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	n := newControlNode(t, f)
	n.poll(t)
	old := f.addNode(t, "old", realityNode(), 0)

	var refused struct {
		Error string `json:"error"`
	}
	mustDecode(t, f.call("POST", "/api/nodes/"+old.ID+"/commands", map[string]any{"kind": "restart"}), http.StatusConflict, &refused)
	if refused.Error != "command_unsupported" {
		t.Fatalf("single refusal = %q, want command_unsupported", refused.Error)
	}

	mustDecode(t, f.call("POST", "/api/nodes/"+n.id+"/commands", map[string]any{"kind": "logs"}), http.StatusCreated, nil)
	var bulk struct {
		Results []struct {
			NodeID string `json:"node_id"`
			Code   string `json:"code"`
			Error  string `json:"error"`
		} `json:"results"`
	}
	ids := []string{n.id, old.ID, "missing"}
	mustDecode(t, f.call("POST", "/api/nodes/commands", map[string]any{"kind": "logs", "node_ids": ids}), http.StatusOK, &bulk)
	want := map[string]string{n.id: "command_in_flight", old.ID: "command_unsupported", "missing": "unknown_node"}
	if len(bulk.Results) != len(want) {
		t.Fatalf("bulk = %+v, want one result per node", bulk)
	}
	for _, r := range bulk.Results {
		if r.Code != want[r.NodeID] || r.Error == "" || strings.Contains(r.Error, "_") {
			t.Fatalf("result %+v, want code %q and a sentence", r, want[r.NodeID])
		}
	}
}

func TestNodeCommandKindCheckNamesEveryKind(t *testing.T) {
	msg := commandRequest{Kind: "reboot"}.check()
	for _, kind := range []string{"restart", "update", "logs", "drain", "undrain"} {
		if !strings.Contains(msg, kind) {
			t.Fatalf("check() = %q, want it to name %s", msg, kind)
		}
	}
}
