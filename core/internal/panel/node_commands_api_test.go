package panel

import (
	"net/http"
	"strings"
	"testing"
)

// A refused command answers a stable code the console translates, with a
// sentence for API users beside it, alone or in bulk.
func TestNodeCommandRefusalsCarryCodes(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	n := newControlNode(t, f)
	n.poll(t)
	old := f.addNode(t, "old", realityNode(), 0)

	var refused struct {
		Code  string `json:"code"`
		Error string `json:"error"`
	}
	rec := f.call("POST", "/api/nodes/"+old.ID+"/commands", map[string]any{"kind": "restart"})
	if body := rec.Body.String(); !strings.HasPrefix(body, `{"code":"command_unsupported","error":"`) {
		t.Errorf("single refusal body %s, want the code first", body)
	}
	mustDecode(t, rec, http.StatusConflict, &refused)
	if refused.Code != "command_unsupported" || !strings.Contains(refused.Error, "old cannot restart") {
		t.Fatalf("single refusal = %+v, want command_unsupported and a sentence", refused)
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
