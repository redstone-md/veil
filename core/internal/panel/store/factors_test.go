package store

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

// While the panel requires a second factor, an admin with a TOTP secret
// and one passkey who removes both at once keeps one of them: the check
// that another factor remains runs in the removal's transaction.
func TestConcurrentFactorRemovalKeepsOne(t *testing.T) {
	ctx, s, now := context.Background(), openStore(t), time.Unix(1_800_000_000, 0)
	mustAdmin(t, s, "root", authz.RoleOwner)
	if err := s.SaveAuthSettings(ctx, AuthSettings{Require2FA: true}); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		if err := s.StartTOTP(ctx, "root", []byte("sealed"), now); err != nil {
			t.Fatal(err)
		}
		if err := s.ConfirmTOTP(ctx, "root", 1, nil); err != nil {
			t.Fatal(err)
		}
		pk, err := s.AddPasskey(ctx, Passkey{Admin: "root", CredentialID: []byte(now.String()), Name: "key", Credential: []byte("{}")}, now)
		if err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Second)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		wg.Go(func() { errs[0] = s.RemovePasskey(ctx, "root", pk.ID, PasswordlessGuard{}) })
		wg.Go(func() { errs[1] = s.RemoveTOTP(ctx, "root") })
		wg.Wait()
		f, err := s.SecondFactorsOf(ctx, "root")
		if err != nil {
			t.Fatal(err)
		}
		if !f.Any() {
			t.Fatalf("both factors removed: %v", errs)
		}
		for _, err := range errs {
			if err != nil && !errors.Is(err, ErrLastFactor) {
				t.Fatalf("removal: %v", err)
			}
		}
		// Clear what is left for the next round.
		if err := s.ResetSecondFactors(ctx, "root", PasswordlessGuard{}); err != nil {
			t.Fatal(err)
		}
	}
}

// Without the requirement the last factor may go; with it, it may not.
func TestLastFactorRemoval(t *testing.T) {
	ctx, s, now := context.Background(), openStore(t), time.Unix(1_800_000_000, 0)
	mustAdmin(t, s, "root", authz.RoleOwner)
	pk, err := s.AddPasskey(ctx, Passkey{Admin: "root", CredentialID: []byte{1}, Name: "key", Credential: []byte("{}")}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAuthSettings(ctx, AuthSettings{Require2FA: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.RemovePasskey(ctx, "root", pk.ID, PasswordlessGuard{}); !errors.Is(err, ErrLastFactor) {
		t.Fatalf("last passkey while required: %v", err)
	}
	if err := s.RemovePasskey(ctx, "root", "missing", PasswordlessGuard{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown passkey: %v", err)
	}
	if err := s.SaveAuthSettings(ctx, AuthSettings{}); err != nil {
		t.Fatal(err)
	}
	if err := s.RemovePasskey(ctx, "root", pk.ID, PasswordlessGuard{}); err != nil {
		t.Fatalf("last passkey while not required: %v", err)
	}
}

// Requiring a second factor ends, with the same write, every session of
// the admins who have none; saving the settings again while it is
// required leaves the enrollment sessions opened since.
func TestRequiringSecondFactorEndsFactorlessSessions(t *testing.T) {
	ctx, s, now := context.Background(), openStore(t), time.Unix(1_800_000_000, 0)
	mustAdmin(t, s, "root", authz.RoleOwner)
	mustAdmin(t, s, "ops", authz.RoleOperator)
	if _, err := s.AddPasskey(ctx, Passkey{Admin: "root", CredentialID: []byte{1}, Name: "key", Credential: []byte("{}")}, now); err != nil {
		t.Fatal(err)
	}
	open := func(admin string, stage SessionStage) string {
		tok, err := s.OpenSession(ctx, admin, authz.RoleOwner, stage, now, now.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	rootTok, opsTok := open("root", StageFull), open("ops", StageFull)
	if err := s.SaveAuthSettings(ctx, AuthSettings{Require2FA: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(ctx, rootTok, now); err != nil {
		t.Fatalf("session of an admin with a factor: %v", err)
	}
	if _, err := s.Session(ctx, opsTok, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session of an admin without one: %v", err)
	}
	enroll := open("ops", StageEnroll)
	if err := s.SaveAuthSettings(ctx, AuthSettings{Require2FA: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(ctx, enroll, now); err != nil {
		t.Fatalf("enrollment session after saving again: %v", err)
	}
	if a, err := s.GetAuthSettings(ctx); err != nil || !a.Require2FA {
		t.Fatalf("settings = %+v, %v", a, err)
	}
}
