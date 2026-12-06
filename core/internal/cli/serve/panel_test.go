package serve

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/urfave/cli/v3"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// The installer's unit passes the same join token on every start, long after
// the token was redeemed, so a joined node must ignore it and keep running.
func TestJoinedNodeIgnoresSpentToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "panel.json")
	want := panelsync.Credential{URL: "https://panel.example", NodeID: "n1", NodeSecret: "s"}
	if err := want.Save(path); err != nil {
		t.Fatal(err)
	}
	cfg := &config.ServerConfig{PanelCredentialPath: path}
	if err := joinPanel(context.Background(), cfg, "vjt1.spent"); err != nil {
		t.Fatalf("restart with a spent token: %v", err)
	}
	if got, err := panelsync.LoadCredential(path); err != nil || got != want {
		t.Fatalf("credential = %+v, %v; want it unchanged", got, err)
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
