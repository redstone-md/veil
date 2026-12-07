package serve

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/urfave/cli/v3"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

// joinFixture is a joined node: a saved credential and a replica store.
type joinFixture struct {
	cfg   *config.ServerConfig
	store *users.Store
	cred  panelsync.Credential
}

func newJoinFixture(t *testing.T, cred panelsync.Credential) *joinFixture {
	t.Helper()
	dir := t.TempDir()
	f := &joinFixture{cfg: &config.ServerConfig{PanelCredentialPath: filepath.Join(dir, "panel.json")}, cred: cred}
	if err := cred.Save(f.cfg.PanelCredentialPath); err != nil {
		t.Fatal(err)
	}
	var err error
	if f.store, err = users.Open(filepath.Join(dir, "users.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.store.Close() })
	alice := users.ReplicaUser{ID: "u1", Name: "alice", PubkeyB64: "k1", Status: users.StatusActive}
	if _, err := f.store.ApplyReplica(context.Background(), true, []users.ReplicaUser{alice}, nil, 9); err != nil {
		t.Fatal(err)
	}
	return f
}

// userCount is how many users the node would admit.
func (f *joinFixture) userCount(t *testing.T) int {
	t.Helper()
	list, err := f.store.ListUsers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(list)
}

func (f *joinFixture) credentialUnchanged(t *testing.T) {
	t.Helper()
	if got, err := panelsync.LoadCredential(f.cfg.PanelCredentialPath); err != nil || got != f.cred {
		t.Fatalf("credential = %+v, %v; want it unchanged", got, err)
	}
}

// joinServer is a panel that hands out node n2 to any join.
func joinServer(t *testing.T) (url, pin string) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != panelsync.JoinPath {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(panelsync.JoinResponse{NodeID: "n2", NodeSecret: "s2"})
	}))
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(srv.Certificate().RawSubjectPublicKeyInfo)
	return srv.URL, hex.EncodeToString(sum[:])
}

// The installer's unit passes the same join token on every start, long after
// the token was redeemed, so a joined node must ignore it and keep running.
func TestJoinedNodeIgnoresSpentToken(t *testing.T) {
	f := newJoinFixture(t, panelsync.Credential{URL: "https://panel.example", NodeID: "n1", NodeSecret: "s"})
	if _, err := joinPanel(context.Background(), f.cfg, f.store, "vjt1.spent"); err != nil {
		t.Fatalf("restart with a spent token: %v", err)
	}
	f.credentialUnchanged(t)
}

// A token for the panel the node already uses waits: the agent redeems it
// only if the panel refuses the saved credential, as it does for a node that
// was removed and added again. A trailing slash is the same panel.
func TestTokenForTheSamePanelIsKeptForRejoin(t *testing.T) {
	f := newJoinFixture(t, panelsync.Credential{URL: "https://panel.example", PinSHA256: "ab12", NodeID: "n1", NodeSecret: "s"})
	token := panelsync.JoinToken{URL: "https://panel.example/", PinSHA256: "AB12", Secret: "new"}
	rejoin, err := joinPanel(context.Background(), f.cfg, f.store, token.Encode())
	if err != nil {
		t.Fatal(err)
	}
	if rejoin == nil || *rejoin != token {
		t.Fatalf("rejoin token = %+v, want %+v", rejoin, token)
	}
	f.credentialUnchanged(t)
	if rev, _ := f.store.Revision(context.Background()); rev != 9 || f.userCount(t) != 1 {
		t.Fatalf("revision = %d, users %d; want both kept", rev, f.userCount(t))
	}
}

// A token that names another panel, by URL or by pin, moves the node there at
// once, and its first poll is a full snapshot of the new panel. The old
// panel's users are gone before then: an unreachable new panel must not
// leave them admitted.
func TestTokenForAnotherPanelJoinsIt(t *testing.T) {
	ctx := context.Background()
	url, pin := joinServer(t)
	f := newJoinFixture(t, panelsync.Credential{URL: url, PinSHA256: "0ld", NodeID: "n1", NodeSecret: "s"})
	rejoin, err := joinPanel(ctx, f.cfg, f.store, panelsync.JoinToken{URL: url, PinSHA256: pin, Secret: "new"}.Encode())
	if err != nil || rejoin != nil {
		t.Fatalf("joinPanel = %v, %v; want a join and nothing held back", rejoin, err)
	}
	got, err := panelsync.LoadCredential(f.cfg.PanelCredentialPath)
	if err != nil || got.NodeID != "n2" || got.PinSHA256 != pin {
		t.Fatalf("credential = %+v, %v; want the new panel's", got, err)
	}
	if rev, _ := f.store.Revision(ctx); rev != 0 {
		t.Fatalf("revision = %d, want 0", rev)
	}
	if n := f.userCount(t); n != 0 {
		t.Fatalf("%d users of the old panel kept", n)
	}
}

// A replica whose credential file is gone holds some panel's users, maybe
// another's than the token names, so joining drops them as a move does.
func TestJoinWithoutCredentialDropsAReplicasUsers(t *testing.T) {
	url, pin := joinServer(t)
	f := newJoinFixture(t, panelsync.Credential{URL: "https://old.example", NodeID: "n1", NodeSecret: "s"})
	if err := os.Remove(f.cfg.PanelCredentialPath); err != nil {
		t.Fatal(err)
	}
	if _, err := joinPanel(context.Background(), f.cfg, f.store, panelsync.JoinToken{URL: url, PinSHA256: pin, Secret: "new"}.Encode()); err != nil {
		t.Fatal(err)
	}
	if n := f.userCount(t); n != 0 {
		t.Fatalf("%d users of the previous panel kept", n)
	}
}

// Moving to another panel that refuses the token keeps the node on the panel
// it has: the node still starts, and the error is logged.
func TestFailedMoveKeepsTheSavedCredential(t *testing.T) {
	url, pin := joinServer(t)
	f := newJoinFixture(t, panelsync.Credential{URL: "https://old.example", NodeID: "n1", NodeSecret: "s"})
	token := panelsync.JoinToken{URL: url + "/nope", PinSHA256: pin, Secret: "spent"}
	if _, err := joinPanel(context.Background(), f.cfg, f.store, token.Encode()); err != nil {
		t.Fatalf("failed move aborted startup: %v", err)
	}
	f.credentialUnchanged(t)
	if n := f.userCount(t); n != 1 {
		t.Fatalf("%d users after a failed move, want the current panel's 1", n)
	}
}

// A container or unit can pass the token through the environment instead of
// the command line.
func TestJoinTokenFromEnvironment(t *testing.T) {
	t.Setenv("VEIL_JOIN_TOKEN", "vjt1.abc")
	cmd := Command()
	var got string
	cmd.Action = func(_ context.Context, c *cli.Command) error {
		got = c.String("join")
		return nil
	}
	if err := cmd.Run(context.Background(), []string{"serve", "--config", "server.yaml"}); err != nil {
		t.Fatal(err)
	}
	if got != "vjt1.abc" {
		t.Errorf("--join = %q, want the VEIL_JOIN_TOKEN value", got)
	}
}
