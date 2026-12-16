package serve

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/redstone-md/veil/core/internal/panel"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

// The node of `veil serve --panel` joins its own panel on the first start
// and reuses that membership on every restart, so the panel never lists it
// twice; a new panel address reaches the saved credential.
func TestLocalPanelEnrollsTheNodeOnce(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	ps, err := store.Open(filepath.Join(dir, "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ps.Close() })
	us, err := users.Open(filepath.Join(dir, "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = us.Close() })
	credPath := filepath.Join(dir, "panel.json")
	p := &panel.Panel{Store: ps, PublicURL: "https://vpn.example:8443", PinSHA256: "ab12"}

	first, err := enrollLocal(ctx, p, us, credPath, "vpn.example")
	if err != nil {
		t.Fatal(err)
	}
	if !us.Replica() {
		t.Fatal("the node's user store is not a replica of the panel")
	}

	p.PublicURL = "https://vpn.example:9443" // the operator changed --panel-listen
	again, err := enrollLocal(ctx, p, us, credPath, "vpn.example")
	if err != nil {
		t.Fatal(err)
	}
	if again.NodeID != first.NodeID || again.NodeSecret != first.NodeSecret {
		t.Fatalf("restart joined again: node %s, want %s", again.NodeID, first.NodeID)
	}
	saved, err := panelsync.LoadCredential(credPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.URL != p.PublicURL || saved.NodeID != first.NodeID {
		t.Fatalf("saved credential %+v, want node %s at %s", saved, first.NodeID, p.PublicURL)
	}

	nodes, err := ps.ListNodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || nodes[0].ID != first.NodeID || nodes[0].Name != "vpn.example" {
		t.Fatalf("panel lists %+v, want the one node %s", nodes, first.NodeID)
	}
	if _, err := ps.AuthNode(ctx, saved.NodeID, saved.NodeSecret); err != nil {
		t.Fatalf("the panel refuses the saved credential: %v", err)
	}
}
