package serve

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	clipanel "github.com/redstone-md/veil/core/internal/cli/panel"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/nodesync"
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

// ownUsers opens a user store a server manages on its own, holding alice,
// who has a quota and has used 5000 bytes of it.
func ownUsers(t *testing.T, dir string) (*users.Store, *users.User) {
	t.Helper()
	ctx := context.Background()
	us, err := users.Open(filepath.Join(dir, "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = us.Close() })
	alice, err := us.CreateUser(ctx, "alice", "pk-alice")
	if err != nil {
		t.Fatal(err)
	}
	quota := int64(1 << 30)
	if err := us.SetQuota(ctx, alice.ID, &quota); err != nil {
		t.Fatal(err)
	}
	us.AccumulateBytes(alice.ID, 5000)
	if _, err := us.FlushAccumulator(ctx); err != nil {
		t.Fatal(err)
	}
	return us, alice
}

// A server that managed its own users and starts with --panel keeps them:
// the fresh panel takes them over before the node becomes its replica, so
// the first sync hands back the same users with the usage counted once.
func TestLocalPanelKeepsTheServersOwnUsers(t *testing.T) {
	ctx, fail := context.WithCancelCause(context.Background())
	defer fail(nil)
	dir := t.TempDir()
	us, alice := ownUsers(t, dir)
	cfg := &config.ServerConfig{UserDBPath: us.Path(), PanelCredentialPath: filepath.Join(dir, "panel.json"), PublicHost: "127.0.0.1"}
	listen := freePort(t)
	lp, err := startLocalPanel(ctx, fail, cfg, clipanel.Config{
		DB: filepath.Join(dir, "panel.db"), Secret: filepath.Join(dir, "panel.key"),
		Listen: listen, PublicURL: "https://" + listen,
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer lp.Close()
	link, err := linkPanel(ctx, cfg, us, "", lp)
	if err != nil {
		t.Fatal(err)
	}

	sessions := users.NewSessions()
	agent := &nodesync.Agent{
		Store: us, Sessions: sessions, Devices: users.NewDevices(sessions), Directory: &nodesync.Directory{},
		Cred: *link.cred, Client: link.client, Info: func() panelsync.NodeInfo { return panelsync.NodeInfo{} },
	}
	deadline := time.Now().Add(10 * time.Second)
	for _, err := agent.PollOnce(ctx); err != nil; _, err = agent.PollOnce(ctx) {
		if time.Now().After(deadline) {
			t.Fatalf("first sync: %v", err)
		}
		time.Sleep(50 * time.Millisecond) // the panel may not listen yet
	}

	got, err := us.GetUserByPubkey(ctx, "pk-alice")
	if err != nil {
		t.Fatalf("alice is gone after the first sync: %v", err)
	}
	if got.ID != alice.ID || got.UsedBytesCurrentMonth != 5000 || got.QuotaBytesPerMonth == nil {
		t.Fatalf("node holds %+v, want alice as the server kept her", got)
	}
	inPanel, err := lp.rt.Store.GetUser(ctx, store.AllWorkspaces(), alice.ID)
	if err != nil {
		t.Fatalf("alice is not in the panel: %v", err)
	}
	if inPanel.Used != 5000 {
		t.Fatalf("panel counts %d bytes for alice, want the server's 5000 once", inPanel.Used)
	}
}

// The node reaches its own panel over loopback, so the panel cannot learn
// from the connection where clients reach the server: --panel without
// public_host refuses to start, even with the panel's own URL given.
func TestLocalPanelNeedsPublicHost(t *testing.T) {
	ctx, fail := context.WithCancelCause(context.Background())
	defer fail(nil)
	dir := t.TempDir()
	cfg := &config.ServerConfig{UserDBPath: filepath.Join(dir, "users.db"), PanelCredentialPath: filepath.Join(dir, "panel.json")}
	_, err := startLocalPanel(ctx, fail, cfg, clipanel.Config{
		DB: filepath.Join(dir, "panel.db"), Secret: filepath.Join(dir, "panel.key"),
		Listen: ":8443", PublicURL: "https://panel.example:8443",
	}, "")
	if err == nil || !strings.Contains(err.Error(), "public_host") {
		t.Fatalf("start without public_host: %v, want an error naming public_host", err)
	}
}

// A panel that already has users is the authority: the server's own users
// are not added to it, and the first sync replaces them as on any join.
func TestLocalPanelWithUsersImportsNothing(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	us, _ := ownUsers(t, dir)
	ps, err := store.Open(filepath.Join(dir, "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ps.Close() })
	if _, err := ps.CreateUser(ctx, store.User{Name: "carol", PubkeyB64: "pk-carol", PrivkeySealed: []byte("k")}); err != nil {
		t.Fatal(err)
	}
	p := &panel.Panel{Store: ps, PublicURL: "https://vpn.example:8443"}
	if _, err := enrollLocal(ctx, p, us, filepath.Join(dir, "panel.json"), "vpn.example"); err != nil {
		t.Fatal(err)
	}
	list, err := ps.ListUsers(ctx, store.AllWorkspaces())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Name != "carol" {
		t.Fatalf("panel holds %+v, want carol alone", list)
	}
}
