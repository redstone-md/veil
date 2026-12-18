package panel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/auth"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/nodesync"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panel/store/storetest"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/users"
)

// TestPanelAndNodeEndToEnd runs a real panel store behind TLS and a real node
// replica against it: join with a pinned token, replicate a user created
// through the operator API, report usage, revoke, and survive a panel outage
// without losing or double-counting a byte.
func TestPanelAndNodeEndToEnd(t *testing.T) {
	ctx := context.Background()
	const gb, tenMB = int64(1) << 30, int64(10) << 20

	ps := storetest.Open(t)
	if err := ps.CreateAdmin(ctx, "root", "hunter2", "owner"); err != nil {
		t.Fatal(err)
	}
	// The store stamps join tokens with the wall clock, so the panel's fixed
	// clock must start there too.
	now := time.Now()
	p := &Panel{
		Store:  ps,
		Secret: bytes.Repeat([]byte{7}, secretSize),
		Now:    func() time.Time { return now },
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	// The panel's sync API behind TLS; the join token pins the leaf's key.
	srv1 := httptest.NewUnstartedServer(p.syncHandler())
	srv1.StartTLS()
	t.Cleanup(srv1.Close)
	leaf := srv1.Certificate()
	sum := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
	p.PublicURL, p.PinSHA256 = srv1.URL, hex.EncodeToString(sum[:])

	// Operator API, driven over HTTP with a session cookie.
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(p.apiHandler())
	t.Cleanup(api.Close)
	operator := &http.Client{Jar: jar}
	call := func(method, path string, in, out any) {
		t.Helper()
		body, _ := json.Marshal(in)
		req, _ := http.NewRequest(method, api.URL+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := operator.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			t.Fatalf("%s %s: status %d", method, path, resp.StatusCode)
		}
		if out != nil {
			if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
				t.Fatal(err)
			}
		}
	}
	call("POST", "/api/login", map[string]string{"username": "root", "password": "hunter2"}, nil)

	// Node joins with the token the operator copied from the panel.
	var created struct {
		Token string `json:"token"`
	}
	call("POST", "/api/nodes", map[string]string{"name": "nl1", "group_id": defaultGroup(t, ps)}, &created)
	token, err := panelsync.DecodeJoinToken(created.Token)
	if err != nil {
		t.Fatal(err)
	}
	if token.PinSHA256 == "" {
		t.Fatal("join token carries no pin")
	}
	cred, err := nodesync.Join(ctx, token, nil)
	if err != nil {
		t.Fatalf("join: %v", err)
	}

	nodeStore, err := users.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nodeStore.Close() })
	kp, err := crypto.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	sessions := users.NewSessions()
	agent := &nodesync.Agent{
		Store: nodeStore, Sessions: sessions, Cred: cred,
		Devices: users.NewDevices(sessions), Directory: &nodesync.Directory{},
		Info: func() panelsync.NodeInfo {
			return panelsync.NodeInfo{
				Version: "test", PublicHost: "nl1.example",
				StaticPubkeyB64: base64.StdEncoding.EncodeToString(kp.Public),
				Transports:      []panelsync.Transport{{Type: "reality", Addr: ":443", SNI: "example.com"}},
			}
		},
	}
	backend := auth.NewStoreBackend(nodeStore)
	poll := func() error { _, err := agent.PollOnce(ctx); return err }
	mustPoll := func() {
		t.Helper()
		if err := poll(); err != nil {
			t.Fatalf("poll: %v", err)
		}
	}
	panelUsed := func(id string) int64 {
		t.Helper()
		u, err := ps.GetUser(ctx, store.AllWorkspaces(), id)
		if err != nil {
			t.Fatal(err)
		}
		return u.Used
	}

	// A user created on the panel reaches the node and can authenticate.
	var view struct {
		ID string `json:"id"`
	}
	call("POST", "/api/users", map[string]string{"name": "alice"}, &view)
	alice, err := ps.GetUser(ctx, store.AllWorkspaces(), view.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backend.Verify(ctx, alice.PubkeyB64); !errors.Is(err, auth.ErrUnauthorized) {
		t.Fatalf("verify before first poll: %v, want ErrUnauthorized", err)
	}
	mustPoll()
	if _, err := backend.Verify(ctx, alice.PubkeyB64); err != nil {
		t.Fatalf("verify after poll: %v", err)
	}

	// Usage flows back and the panel's total is exact.
	nodeStore.AccumulateBytes(alice.ID, gb)
	if _, err := nodeStore.FlushAccumulator(ctx); err != nil {
		t.Fatal(err)
	}
	mustPoll()
	if got := panelUsed(alice.ID); got != gb {
		t.Fatalf("panel used = %d, want %d", got, gb)
	}

	// Panel outage: the node keeps authenticating from its replica, usage
	// stays queued, and the poll fails.
	srv1.Close()
	nodeStore.AccumulateBytes(alice.ID, tenMB)
	if _, err := nodeStore.FlushAccumulator(ctx); err != nil {
		t.Fatal(err)
	}
	if err := poll(); err == nil {
		t.Fatal("poll succeeded with the panel down")
	}
	if _, err := backend.Verify(ctx, alice.PubkeyB64); err != nil {
		t.Fatalf("verify during outage: %v", err)
	}

	// The panel returns on a new address with the same certificate and store.
	srv2 := httptest.NewUnstartedServer(p.syncHandler())
	srv2.TLS = srv1.TLS.Clone()
	srv2.StartTLS()
	t.Cleanup(srv2.Close)
	agent.Cred.URL = srv2.URL
	mustPoll()
	if got := panelUsed(alice.ID); got != gb+tenMB {
		t.Fatalf("panel used after outage = %d, want %d", got, gb+tenMB)
	}

	// A device removed in the panel while connected here loses its session
	// within one poll and stays removed: the node must not report it again.
	var dev session.Device
	dev.ID[0], dev.Name = 1, "phone"
	devID := dev.HexID()
	nodeAlice, err := nodeStore.GetUser(ctx, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := agent.Devices.Admit(nodeAlice, &dev); got != users.AdmitFull {
		t.Fatalf("admit = %v, want full", got)
	}
	deviceCtx, cancelDevice := context.WithCancel(ctx)
	defer cancelDevice()
	defer sessions.Add(alice.ID, devID, cancelDevice)()
	mustPoll()
	if devs, err := ps.ListDevices(ctx, store.AllWorkspaces(), alice.ID); err != nil || len(devs) != 1 || devs[0].Name != "phone" {
		t.Fatalf("panel devices = %+v, %v; want the phone", devs, err)
	}
	if err := ps.RemoveDevice(ctx, store.AllWorkspaces(), alice.ID, devID); err != nil {
		t.Fatal(err)
	}
	mustPoll()
	if deviceCtx.Err() == nil {
		t.Fatal("the removed device's session survived the poll")
	}
	mustPoll()
	if devs, err := ps.ListDevices(ctx, store.AllWorkspaces(), alice.ID); err != nil || len(devs) != 0 {
		t.Fatalf("panel devices after removal = %+v, %v; want none", devs, err)
	}

	// Revoking cuts the live session and the next authentication.
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	sessions.Add(alice.ID, "", cancel)
	call("PATCH", "/api/users/"+alice.ID, map[string]string{"status": "revoked"}, nil)
	mustPoll()
	if _, err := backend.Verify(ctx, alice.PubkeyB64); !errors.Is(err, auth.ErrUnauthorized) {
		t.Fatalf("verify after revoke: %v, want ErrUnauthorized", err)
	}
	select {
	case <-sessionCtx.Done():
	default:
		t.Fatal("live session survived the revoke")
	}
}
