package panel

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// The break-glass commands turn password sign-in back on and clear an
// admin's second factors, with the console out of reach.
func TestBreakGlassCommands(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "panel.db")
	s, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateAdmin(ctx, "root", "hunter2!", "owner"); err != nil {
		t.Fatal(err)
	}
	if err := s.StartTOTP(ctx, "root", []byte("sealed"), time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.ConfirmTOTP(ctx, "root", 1, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAuthSettings(ctx, store.AuthSettings{PasswordLoginOff: true}); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	run := func(args ...string) error { return Command().Run(ctx, append([]string{"panel", "admin"}, args...)) }
	if err := run("allow-password-login", "--db", db); err != nil {
		t.Fatal(err)
	}
	if err := run("reset-2fa", "--db", db, "--username", "root"); err != nil {
		t.Fatal(err)
	}
	if err := run("reset-2fa", "--db", db, "--username", "nobody"); err == nil {
		t.Error("reset of an unknown admin succeeded")
	}
	s, err = store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, _ := s.GetAuthSettings(ctx)
	f, _ := s.SecondFactorsOf(ctx, "root")
	if a.PasswordLoginOff || f.Any() {
		t.Fatalf("settings %+v, factors %+v", a, f)
	}
}
